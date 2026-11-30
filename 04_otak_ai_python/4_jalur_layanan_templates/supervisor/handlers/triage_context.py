"""
Cognitive Context Enrichment Stage for Incident Triage Pipeline:
Asset Context, Temporal Reasoning, Multi-Host Correlation, Evidence Fabric,
Parallel Cognitive Engines, Merge Engine, Hypothesis Ranking, Blast Radius, and OCAI Deliberation.
"""
import asyncio
import datetime as dt_mod
import logging

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


def _import_merge_and_adapters():
    try:
        import engine_adapters
    except ImportError:
        from engines import engine_adapters
    from core.merge_engine import get_merge_engine
    return engine_adapters, get_merge_engine


def _extract_root_cause(data: dict, incident_details: dict, parallel_results: list) -> tuple[str, float]:
    extracted_root_cause = "Unknown / Multiple Sources"
    causal_confidence = 50.0
    for res in parallel_results:
        findings = res.get("findings", {})
        eng_name = res.get("engine")
        if eng_name == "CausalEngine":
            causal_confidence = float(findings.get("confidence", 50.0))
            if findings.get("probable_root_cause") and findings["probable_root_cause"] not in ("Unknown", "Unknown Root Cause"):
                extracted_root_cause = findings["probable_root_cause"]
                break
            if findings.get("root_cause_incident"):
                root_inc = findings["root_cause_incident"]
                comp = root_inc.get("component") or root_inc.get("service") or root_inc.get("pc_name")
                layer = root_inc.get("osi_layer", "L1-L7")
                extracted_root_cause = f"Layer {layer}: {comp}" if comp else findings.get("explanation", extracted_root_cause)
                break
        elif eng_name == "CorrelationEngine" and findings.get("root_event") and findings["root_event"] not in ("Unknown", "Unknown Root Cause"):
            extracted_root_cause = findings["root_event"]
            break
        elif eng_name == "OSITaxonomyEngine" and findings.get("root_cause_hypothesis"):
            extracted_root_cause = f"Layer {findings.get('layer', 'L1-L7')}: {findings['root_cause_hypothesis']}"
            break

    logger.info(f"[ROOT CAUSE DEBUG] Parallel results engines: {[res.get('engine') for res in parallel_results]}")
    for res in parallel_results:
        logger.info(f"[ROOT CAUSE DEBUG] Engine {res.get('engine')} findings: {res.get('findings')}")

    if extracted_root_cause == "Unknown / Multiple Sources":
        component_name = data.get("component") or data.get("service") or data.get("pc_name")
        raw_sym = incident_details.get("symptoms") or incident_details.get("title") or data.get("message")
        if isinstance(raw_sym, dict):
            raw_sym = raw_sym.get("symptoms") or raw_sym.get("title") or str(raw_sym)
        symptoms_desc = str(raw_sym) if raw_sym else ""
        if component_name and symptoms_desc:
            extracted_root_cause = f"{component_name} — {symptoms_desc[:60]}"
        elif component_name:
            extracted_root_cause = f"Telemetry Anomaly on {component_name}"

    logger.info(f"[ROOT CAUSE DEBUG] Final extracted_root_cause = {extracted_root_cause}")
    return extracted_root_cause, causal_confidence


async def gather_cognitive_context(nc, ctx: dict) -> None:
    """Enriches triage context with Asset, Temporal, Multi-Host, Parallel Engines, Hypotheses, Blast Radius & OCAI."""
    data = ctx["data"]
    rag = ctx["rag"]
    pc_name = ctx["pc_name"]
    incident_id = ctx["incident_id"]
    event_id = ctx["event_id"]
    site_id_str = ctx["site_id_str"]
    incident_details = ctx["incident_details"]
    severity_score = ctx["severity_score"]

    engine_adapters, get_merge_engine = _import_merge_and_adapters()

    # ── GAP 1A: Asset Context Engine ──
    asset_ctx = {"found": False}
    asset_context_prompt = ""
    try:
        from cognition.asset_context_engine import get_asset_context_engine
        ace = get_asset_context_engine(db_conn=rag.conn)
        asset_ctx = ace.fetch(hostname=pc_name, ip_address=data.get("ip_address"))
        asset_context_prompt = ace.build_risk_context_prompt(asset_ctx)
        incident_details["asset_context"] = asset_ctx
        incident_details["asset_context_prompt"] = asset_context_prompt
        logger.info(f"[ASSET CTX] Loaded: criticality={asset_ctx.get('criticality')}, SLA={asset_ctx.get('sla')}%")
    except Exception as ace_err:
        logger.error(f"[ASSET CTX] Failed: {ace_err}")

    # ── GAP 1B: Temporal Reasoning Engine ──
    temporal_result = {}
    temporal_prompt = ""
    try:
        from cognition.temporal_reasoning_engine import get_temporal_engine
        temporal_eng = get_temporal_engine(db_conn=rag.conn)
        temporal_result = temporal_eng.build_timeline(
            hostname=pc_name, anchor_time=dt_mod.datetime.now(dt_mod.timezone.utc)
        )
        temporal_prompt = temporal_eng.build_prompt_snippet(temporal_result)
        incident_details["temporal_chain"] = temporal_result.get("causal_chain", "")
        incident_details["root_signal"] = temporal_result.get("root_signal", "UNKNOWN")
        logger.info(f"[TEMPORAL] {len(temporal_result.get('events', []))} events in timeline. Root signal: {temporal_result.get('root_signal')}")
    except Exception as temp_err:
        logger.error(f"[TEMPORAL] Failed: {temp_err}")

    # ── GAP 1E: Multi-Host Correlation ──
    multi_host_result = {}
    try:
        from cognition.correlation_engine import get_multi_host_correlator
        mhc = get_multi_host_correlator(db_conn=rag.conn)
        multi_host_result = mhc.analyze(current_hostname=pc_name)
        if multi_host_result.get("multi_host_detected"):
            incident_details["multi_host_alert"] = multi_host_result["summary"]
            incident_details["common_parent_hypothesis"] = multi_host_result.get("common_parent_hypothesis")
            logger.warning(f"[MULTI-HOST] {multi_host_result['summary']}")
    except Exception as mhc_err:
        logger.error(f"[MULTI-HOST] Failed: {mhc_err}")

    # 1. Evidence Fabric + Governance EvidenceQualityEngine
    evidence_pkg = None
    try:
        from cognition.evidence_fabric import EnterpriseEvidenceFabric
        fabric = EnterpriseEvidenceFabric(incident_id=data.get("id", "unknown"))
        fabric.ingest_telemetry(
            source=data.get("service", "generic_telemetry"),
            host=data.get("host", "unknown_host"),
            raw_data=data,
            trace_id=data.get("id", "unknown_trace"),
            timestamp_str=data.get("timestamp"),
        )
        evidence_pkg = fabric.validate_and_package()
    except Exception as fab_err:
        logger.error(f"Evidence Fabric failed: {fab_err}")

    try:
        from governance.evidence_quality import EvidenceQualityEngine
        if rag and rag.conn:
            eq_eng = EvidenceQualityEngine(db_conn=rag.conn)
            eq_report = eq_eng.calculate_evidence_score(
                str(incident_id or event_id),
                {
                    "metrics": data.get("metrics") or incident_details.get("metadata", {}),
                    "logs": {"raw": incident_details.get("symptoms", ""), "db": True},
                    "topology": asset_ctx if asset_ctx.get("found") else {},
                },
            )
            incident_details["governance_evidence_quality"] = eq_report
    except Exception as eq_err:
        logger.debug(f"[EVIDENCE QUALITY] Governance score note: {eq_err}")

    # 2. Parallel Engine Execution & Merge
    parallel_tasks = [
        engine_adapters.run_correlation_engine(data, rag.conn),
        engine_adapters.run_intent_engine(data),
        engine_adapters.run_osi_engine(data, evidence_pkg),
        engine_adapters.run_knowledge_graph(data, rag.conn),
        engine_adapters.run_timeline(data, rag.conn),
        engine_adapters.run_dependency(data),
        engine_adapters.run_blast_radius(data),
        engine_adapters.run_rag(data, nc),
        engine_adapters.run_causal(data),
        engine_adapters.run_health_score(data, rag.conn),
    ]
    parallel_results = await asyncio.gather(*parallel_tasks)

    merge_engine = get_merge_engine()
    unified_context = merge_engine.merge(parallel_results, evidence_pkg)
    incident_details["description"] = "Merged Parallel Unified Context"
    incident_details["unified_context"] = unified_context

    extracted_root_cause, causal_confidence = _extract_root_cause(data, incident_details, parallel_results)
    reasoning_dag = {
        "stages": ["parallel_gather", "merge_engine", "rag_retrieval", "llm_routing", "confidence_calibration", "policy_evaluation"],
        "root_event": extracted_root_cause,
        "unified_context_summary": list(unified_context["findings"].keys()),
    }

    # ── GAP 1C+1D: Hypothesis Engine ──
    hypotheses = []
    best_hypothesis = None
    try:
        osi_layer_num = 7
        for res in parallel_results:
            if res.get("engine") == "OSITaxonomyEngine":
                osi_layer_num = int(res.get("findings", {}).get("layer", 7))
                break

        from cognition.hypothesis_engine import get_hypothesis_engine
        hyp_eng = get_hypothesis_engine(db_conn=rag.conn)
        symptoms_text = incident_details.get("symptoms", "") + " " + incident_details.get("title", "")
        hypotheses = hyp_eng.generate(
            osi_layer=osi_layer_num,
            symptoms_text=symptoms_text,
            evidence_pkg=evidence_pkg.to_dict() if hasattr(evidence_pkg, "to_dict") and evidence_pkg else None,
            hostname=pc_name,
            max_hypotheses=5,
        )
        incident_details["hypothesis_ranking"] = hyp_eng.build_ranked_summary(hypotheses)
        best_hypothesis = hypotheses[0].text if hypotheses else None
        incident_details["best_hypothesis"] = best_hypothesis

        if hypotheses and hypotheses[0].final_score > 70:
            severity_score = min(100, severity_score + int(getattr(hypotheses[0], "historical_score", 0)))
        if best_hypothesis:
            extracted_root_cause = f"{best_hypothesis} (Score: {hypotheses[0].final_score:.1f})"
            reasoning_dag["root_event"] = extracted_root_cause
        logger.info(f"[HYPOTHESIS] Best: '{best_hypothesis}' (score={hypotheses[0].final_score:.1f})" if hypotheses else "[HYPOTHESIS] No hypotheses generated")
    except Exception as hyp_err:
        logger.error(f"[HYPOTHESIS] Failed: {hyp_err}")

    # ── GAP 1F: Blast Radius ──
    blast_radius_result = {}
    try:
        for res in parallel_results:
            if res.get("engine") == "BlastRadiusEngine" and res.get("status") == "SUCCESS":
                blast_radius_result = res.get("findings", {})
                break
        if not blast_radius_result and pc_name:
            from engines.blast_radius_engine import BlastRadiusEngine
            blast_radius_result = BlastRadiusEngine().calculate_blast_radius(incident_id=incident_id or 0, root_device=pc_name)
        incident_details["blast_radius"] = blast_radius_result
        logger.info(f"[BLAST RADIUS] Result: {blast_radius_result.get('affected_count', 'N/A')} affected components")
    except Exception as br_err:
        logger.warning(f"[BLAST RADIUS] Failed to calculate: {br_err}")

    # ── OCAI Deliberative Super-Reasoning Engine ──
    try:
        from cognition.ocai_deliberative_engine import get_ocai_deliberative_engine
        ocai_eng = get_ocai_deliberative_engine(rag.conn)
        ocai_deliberation = ocai_eng.deliberate(
            incident_id=incident_id or event_id,
            target_node=pc_name,
            symptoms=incident_details.get("symptoms", "") or incident_details.get("title", ""),
            telemetry_metrics=data.get("metrics") or incident_details.get("metadata", {}),
            operator_context={"site_id": site_id_str},
        )
        logger.info(f"[OCAI DELIBERATION] Completed in {ocai_deliberation.get('duration_ms')}ms | Tier: {ocai_deliberation.get('autonomy_tier')}")
        incident_details["ocai_deliberation"] = ocai_deliberation
        reasoning_dag["ocai_deliberation"] = ocai_deliberation
        reasoning_dag["think_trace"] = ocai_deliberation.get("deliberation_trace")
    except Exception as _ocai_err:
        logger.warning(f"[OCAI DELIBERATION] Skipped: {_ocai_err}")

    if asset_context_prompt:
        incident_details["system_context"] = asset_context_prompt
    if temporal_prompt:
        incident_details["temporal_analysis"] = temporal_prompt
    if multi_host_result.get("multi_host_detected"):
        incident_details["multi_host_info"] = multi_host_result.get("summary", "")

    historical_context = []
    for res in parallel_results:
        if res["engine"] == "RAGEngine" and res["status"] == "SUCCESS":
            historical_context = res.get("findings", {}).get("results", [])
        elif res["engine"] == "IntentEngine" and res["status"] == "SUCCESS":
            intents = res.get("findings", {}).get("intents", [])
            if intents:
                data["routing_strategy"] = intents[0].get("routing")

    ctx.update({
        "asset_ctx": asset_ctx,
        "evidence_pkg": evidence_pkg,
        "causal_confidence": causal_confidence,
        "extracted_root_cause": extracted_root_cause,
        "reasoning_dag": reasoning_dag,
        "hypotheses": hypotheses,
        "blast_radius_result": blast_radius_result,
        "severity_score": severity_score,
        "historical_context": historical_context,
        "real_embedding": [0.0] * 768,
        "rag_vector_metadata": {
            "status": "resolved",
            "retrieved_count": len(historical_context),
            "retrieved_ids": [h.get("incident_id") for h in historical_context if h.get("incident_id")],
        },
    })
