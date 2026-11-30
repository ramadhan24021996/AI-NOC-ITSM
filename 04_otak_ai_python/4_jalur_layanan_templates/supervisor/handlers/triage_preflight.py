"""
Preflight Stage for Incident Triage Pipeline:
Prompt-injection sanitization, telemetry initialization, episode deduplication gate,
read-only diagnostic probing, Causal DAG construction, and Inbox Pattern idempotency.
"""
import asyncio
import datetime as dt_mod
import json
import logging
import uuid
from datetime import datetime, timezone

try:
    from state_machine import IncidentState
    from supervisor.pipeline_logger import log_event_sourced
    from supervisor.handlers.approval_handler import apply_incident_transition
    from telemetry import telemetry
except ImportError:
    from state_machine import IncidentState
    from supervisor.pipeline_logger import log_event_sourced
    from supervisor.handlers.approval_handler import apply_incident_transition
    from telemetry import telemetry

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


async def run_preflight_stage(msg, nc, ctx: dict) -> bool:
    """
    Runs input sanitization, episode deduplication, incident pre-creation,
    active probing, causal DAG loading, and inbox idempotency checks.
    Returns True if caller should continue pipeline, False if early short-circuit occurred.
    """
    data = json.loads(msg.data.decode())
    # ── ZERO-TRUST INPUT SECURITY SHIELD (PROMPT INJECTION & JAILBREAK FILTER) ──
    try:
        from security.prompt_injection_shield import sanitize_input_payload
        is_clean, data, threat_reason = sanitize_input_payload(data)
        if not is_clean:
            logger.warning(f"[SECURITY SHIELD] Neutralized prompt injection threat: {threat_reason}")
    except Exception as shield_err:
        logger.error(f"[SECURITY SHIELD] Shield execution failure: {shield_err}. Event rejected (Fail Closed).")
        return False

    ctx["data"] = data
    event_id = data.get("event_id")
    if not event_id or event_id == "UNKNOWN_EVENT_ID":
        event_id = f"sys-{uuid.uuid4().hex[:8]}"
    ctx["event_id"] = event_id

    telemetry_trace_id = event_id
    ctx["telemetry_trace_id"] = telemetry_trace_id
    asyncio.create_task(telemetry.record_incident_lifecycle("incident_received", str(data.get("incident_id", event_id)), telemetry_trace_id))

    pc_name = data.get("pc_name", "UNKNOWN")
    ctx["pc_name"] = pc_name
    logger.info(f"[INCIDENT DETECTED] Processing Event ID: {event_id} on PC: {pc_name}")

    incident_details = data.get("message", {})
    ctx["incident_details"] = incident_details
    incident_id = data.get("incident_id") or incident_details.get("incident_id")
    try:
        incident_id = int(incident_id) if incident_id else None
    except Exception:
        incident_id = None
    ctx["incident_id"] = incident_id

    raw_site_id = data.get("site_id") or incident_details.get("site_id", "global")
    site_id_str = str(raw_site_id).lower().replace(".", "_").replace(" ", "_")
    ctx["site_id_str"] = site_id_str

    from engines.rag_engine import get_rag_engine
    from cognition.evidence_reasoning_graph import ReasoningRecorder
    from cognition.apm_knowledge_graph import extract_apm_syndromes

    rag = get_rag_engine()
    rag.connect()
    ctx["rag"] = rag

    severity_str = incident_details.get("metadata", {}).get("severity", "LOW")
    ctx["severity_str"] = severity_str

    _erg = ReasoningRecorder(db_conn=rag.conn, incident_id=str(incident_id or event_id))
    _erg.begin(
        title=incident_details.get("title", ""),
        symptoms=incident_details.get("symptoms", ""),
        severity=severity_str,
        metadata=incident_details.get("metadata", {}),
    )
    ctx["_erg"] = _erg

    # ── WS-IA7: Topological Alert Suppression & Episode Deduplication Gate ──
    raw_incoming_incident_id = incident_id
    prober_cls = None
    try:
        from cognition.diagnostic_prober import EpisodeDeduplicator, ActiveDiagnosticProber
        prober_cls = ActiveDiagnosticProber
        dedup_res = EpisodeDeduplicator(db_conn=rag.conn).find_or_correlate_active_episode(
            device_name=pc_name,
            symptoms=str(incident_details.get("symptoms", "")),
        )
        if not incident_id and dedup_res.get("existing_incident_id"):
            incident_id = dedup_res["existing_incident_id"]
            ctx["incident_id"] = incident_id
            incident_details["episode_deduplicated"] = True
            logger.info(f"[EPISODE DEDUP] {dedup_res.get('suppression_note')}")
        if dedup_res.get("upstream_root_incident"):
            incident_details["upstream_root_incident"] = dedup_res["upstream_root_incident"]
            incident_details["symptoms"] = (
                str(incident_details.get("symptoms", "")) + f"\n{dedup_res.get('suppression_note', '')}"
            )
            logger.warning(f"[TOPOLOGICAL SUPPRESSION] {dedup_res.get('suppression_note')}")

        if (
            not raw_incoming_incident_id
            and not data.get("force_reanalyze")
            and dedup_res.get("should_suppress_pipeline")
        ):
            logger.warning(
                f"[STORM & FLAP SUPPRESSION GATE] Suppressing downstream/flapping pipeline for '{pc_name}' "
                f"(reason={dedup_res.get('suppression_reason')}, bound_incident_id={incident_id})."
            )
            if hasattr(msg, "ack") and callable(msg.ack):
                try:
                    await msg.ack()
                    ctx["msg_acknowledged"] = True
                except Exception:
                    logger.debug("Suppressed exception", exc_info=True)
            return False
    except Exception as dedup_err:
        logger.debug(f"[EPISODE DEDUP] Gate note: {dedup_err}")

    if not incident_id:
        try:
            if rag.conn is not None:
                with rag.conn.cursor() as cur:
                    cur.execute(
                        """
                        INSERT INTO incidents (device_name, layer, flag, evidence, confidence, rag_status)
                        VALUES (%s, 1, 'INGESTED', 'Ingested telemetry anomaly', 100.0, 'GREEN')
                        RETURNING incident_id
                        """,
                        (pc_name,),
                    )
                    incident_id = cur.fetchone()[0]
                    ctx["incident_id"] = incident_id
                    rag.conn.commit()
                    logger.info(f"[DB] Pre-created incident {incident_id} for telemetry stream.")
        except Exception as db_err:
            logger.error(f"[DB] Failed to pre-create incident: {db_err}")
            try:
                if rag.conn is not None:
                    rag.conn.rollback()
            except Exception:
                logger.debug("_ = None suppressed")

    # ── WS-IA7: Active Read-Only Diagnostic Prober (Before Hypothesis Generation) ──
    try:
        if prober_cls is None:
            from cognition.diagnostic_prober import ActiveDiagnosticProber as prober_cls
        prober = prober_cls(db_conn=rag.conn, nc=nc)
        probe_report = await prober.run_pre_triage_probes(
            hostname=pc_name,
            metadata=incident_details.get("metadata", {}),
        )
        incident_details["diagnostic_probe"] = probe_report
        if probe_report.get("prompt_block"):
            incident_details["symptoms"] = (
                str(incident_details.get("symptoms", "")) + "\n" + probe_report["prompt_block"]
            )
    except Exception as probe_err:
        logger.debug(f"[DIAGNOSTIC PROBER] Pre-triage probe note: {probe_err}")

    # ── Tahap 3: Causal DAG Engine & APM Deep Cognition (P3) ──
    if incident_id:
        combined_text = incident_details.get("title", "") + " " + incident_details.get("symptoms", "")
        apm_syndromes = extract_apm_syndromes(combined_text, incident_details.get("metadata", {}))
        if apm_syndromes:
            logger.warning(f"[APM COGNITION] Detected advanced syndromes: {apm_syndromes}")
            incident_details["symptoms"] += f"\n[AI-DETECTED APM SYNDROMES]: {', '.join(apm_syndromes)}"

        try:
            from engines.causal_dag_engine import get_causal_dag_engine
            dag_engine = get_causal_dag_engine(rag.conn)
            dag_res = dag_engine.build_causal_graph(
                incident_id=incident_id, root_device=pc_name, incident_data=incident_details
            )
            logger.info(f"[CAUSAL DAG] Computed for Incident {incident_id}: {dag_res.get('nodes_count')} nodes, {dag_res.get('edges_count')} edges.")
        except Exception as dag_err:
            logger.error(f"[CAUSAL DAG] Error building DAG: {dag_err}")

        try:
            try:
                from phase3.causal.evidence_graph import EvidenceGraph
                from phase3.causal.counterfactual.state_snapshot_builder import StateSnapshotBuilder
            except ImportError:
                from phase3.causal.evidence_graph import EvidenceGraph
                from phase3.causal.counterfactual.state_snapshot_builder import StateSnapshotBuilder
            p3_graph = EvidenceGraph(str(incident_id))
            p3_res = p3_graph.load_from_db_records(str(event_id))
            p3_snap = StateSnapshotBuilder.build_historical_snapshot(
                str(incident_id), datetime.now(timezone.utc).isoformat()
            )
            incident_details["phase3_evidence_graph"] = p3_res
            incident_details["state_snapshot_hash"] = p3_snap.snapshot_hash
        except Exception as p3_err:
            logger.debug(f"[PHASE3 CAUSAL] Evidence graph/snapshot note: {p3_err}")

    log_event_sourced(rag.conn, "incident_events", incident_id or 0, "INGESTED", {
        "event_id": event_id,
        "subject": msg.subject or "telemetry.critical",
        "metadata": incident_details.get("metadata", {}),
    })

    site_event_payload = {
        "event_id": event_id,
        "incident_id": incident_id,
        "site_id": site_id_str,
        "status": "INGESTED",
        "timestamp": dt_mod.datetime.now(dt_mod.timezone.utc).isoformat(),
    }
    if nc:
        await nc.publish(f"incident.site.{site_id_str}.create", json.dumps(site_event_payload).encode())

    subject = msg.subject or "telemetry.critical"
    if event_id and not event_id.startswith("sys-"):
        try:
            if rag.conn is not None:
                with rag.conn.cursor() as cur:
                    cur.execute(
                        "INSERT INTO processed_messages (message_id, subject, processed_at) VALUES (%s, %s, NOW())",
                        (event_id, subject),
                    )
                    rag.conn.commit()
        except Exception as db_err:
            try:
                if rag.conn is not None:
                    rag.conn.rollback()
            except Exception:
                logger.debug("_ = None suppressed")
            err_str = str(db_err)
            if "UniqueViolation" in err_str or "duplicate key" in err_str or "23505" in err_str:
                logger.info(f"[INBOX PATTERN] Duplicate message detected (Event ID: {event_id}). Acknowledging and skipping.")
                if not ctx["msg_acknowledged"]:
                    await msg.ack()
                    ctx["msg_acknowledged"] = True
                return False
            logger.error(f"[INBOX PATTERN] DB error on inbox check: {db_err}")
            if not ctx["msg_acknowledged"]:
                await msg.nak()
                ctx["msg_acknowledged"] = True
            return False

    await apply_incident_transition(nc, rag.conn, incident_id or 0, IncidentState.OPEN, IncidentState.ANALYZING, site_id_str)
    severity_map = {"LOW": 30, "MEDIUM": 60, "HIGH": 85, "CRITICAL": 100}
    ctx["severity_score"] = severity_map.get(severity_str.upper(), 30)
    return True
