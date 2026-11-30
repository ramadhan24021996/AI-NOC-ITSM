"""
Governance Execution, Verification Trigger (Rule #6), Decision Graph Persistence & Output Adapter Hook.
"""
import asyncio
import hashlib
import json
import logging
import uuid

try:
    from supervisor.core import get_active_recovery_mode
    from supervisor.pipeline_logger import log_ai_pipeline
    from supervisor.handlers.approval_handler import run_background_verification
except ImportError:
    from supervisor.core import get_active_recovery_mode
    from supervisor.pipeline_logger import log_ai_pipeline
    from supervisor.handlers.approval_handler import run_background_verification

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


def _compute_integrity_hitl_flag(incident_details: dict) -> bool:
    _incident_metadata = incident_details.get("metadata") or {}
    _raw_integrity = _incident_metadata.get("integrity_score", 1.0)
    try:
        _integ_val = float(_raw_integrity)
        if _integ_val > 1.0:
            _integ_val /= 100.0
        _low_integrity = _integ_val < 0.60
    except (TypeError, ValueError):
        _low_integrity = True
    return bool(_incident_metadata.get("requires_hitl") or _low_integrity)


def _persist_decision_graph(ctx: dict, action_executed: str, exec_id, decision_package_json) -> None:
    rag = ctx["rag"]
    incident_id = ctx["incident_id"]
    pc_name = ctx["pc_name"]
    incident_details = ctx["incident_details"]
    consensus_verdict = ctx.get("consensus_verdict") or {}
    critic_res = ctx.get("critic_res") or {}
    cfe_res = ctx.get("cfe_res")
    try:
        if not (rag and rag.conn and incident_id):
            return
        with rag.conn.cursor() as dg_cur:
            dg_cur.execute(
                "SELECT policy_version, matched_rule, effect FROM policy_audit_trail WHERE incident_id = %s ORDER BY id DESC LIMIT 1",
                (incident_id,),
            )
            pat_row = dg_cur.fetchone()
            policy_info = {"policy_version": pat_row[0], "matched_rule": pat_row[1], "policy_effect": pat_row[2]} if pat_row else {}

            dg_cur.execute(
                "SELECT force_hitl_reason, approved_by, action_taken FROM hitl_audit_logs WHERE incident_id = %s ORDER BY id DESC LIMIT 1",
                (incident_id,),
            )
            hitl_row = dg_cur.fetchone()
            hitl_info = {"force_hitl_reason": hitl_row[0], "approved_by": hitl_row[1], "action_taken": hitl_row[2]} if hitl_row else {}

            dg_cur.execute("SELECT policy_snapshot_id FROM incidents WHERE incident_id = %s", (incident_id,))
            psnp_row = dg_cur.fetchone()
            if psnp_row and psnp_row[0]:
                policy_info["policy_snapshot_id"] = psnp_row[0]

            critic_feedback_val = dict(critic_res) if isinstance(critic_res, dict) else {}
            if cfe_res:
                critic_feedback_val["counterfactual_simulation"] = cfe_res

            evidence_data = {
                "telemetry": incident_details,
                "integrity_score": incident_details.get("metadata", {}).get("integrity_score", "1.0"),
                "missing_evidence_score": critic_feedback_val.get("missing_evidence", 0),
            }
            dg_cur.execute(
                """
                INSERT INTO decision_graphs (
                    incident_id, root_incident, consensus_output, critic_feedback,
                    evidence_used, policy_applied, hitl_details, final_action_taken, created_at
                ) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, NOW())
                """,
                (
                    incident_id, json.dumps(incident_details), json.dumps(consensus_verdict),
                    json.dumps(critic_feedback_val), json.dumps(evidence_data), json.dumps(policy_info),
                    json.dumps(hitl_info), action_executed,
                ),
            )
            rag.conn.commit()
            logger.info(f"[DECISION GRAPH] Successfully persisted execution lineage for incident {incident_id}")

            if decision_package_json:
                try:
                    evidence_hash = hashlib.sha256(json.dumps(evidence_data, sort_keys=True).encode()).hexdigest()
                    dp = json.loads(decision_package_json)
                    dg_cur.execute(
                        """
                        INSERT INTO autonomous_decision_records (
                            decision_id, incident_id, agent_id, policy_version, prompt_version,
                            reasoning_version, knowledge_version, evidence_hash, evidence_timestamp,
                            evidence_freshness_sec, confidence, expected_version, execution_id,
                            execution_token_hash, verification_result, average_confidence, final_outcome,
                            reasoning_summary, created_at
                        ) VALUES (
                            %s, %s, %s, %s, %s, %s, %s, %s, NOW(),
                            0.0, %s, 1, %s, NULL, 'PENDING', 0.0, 'PENDING', %s, NOW()
                        )
                        """,
                        (
                            str(uuid.uuid4()), incident_id, pc_name,
                            policy_info.get("policy_version", "v1"), "v1.2", "v3", "kg-2026-07-20",
                            evidence_hash, float(dp.get("confidence", 0.0)), exec_id,
                            json.dumps({"decision": dp.get("root_cause", "UNKNOWN"), "reason_summary": dp.get("summary", "")}),
                        ),
                    )
                    rag.conn.commit()
                    logger.info(f"[GOVERNANCE AUDIT] Immutable Decision Record created for incident {incident_id}")
                except Exception as audit_err:
                    logger.error(f"[GOVERNANCE AUDIT] Failed to save Decision Record: {audit_err}")
    except Exception as dg_err:
        logger.error(f"[DECISION GRAPH] Failed to write decision graph trace: {dg_err}")


async def execute_governance_and_persist(nc, msg, ctx: dict) -> None:
    """Runs Safety Layer, DecisionPackage, ExecutionOrchestrator, Rule #6 Verification, Audit Graph & OutputAdapter."""
    data = ctx["data"]
    rag = ctx["rag"]
    _erg = ctx["_erg"]
    pc_name = ctx["pc_name"]
    incident_id = ctx["incident_id"]
    event_id = ctx["event_id"]
    site_id_str = ctx["site_id_str"]
    incident_details = ctx["incident_details"]
    historical_context = ctx["historical_context"]
    evidence_pkg = ctx["evidence_pkg"]
    final_decision = ctx["final_decision"]
    confidence_score = ctx["confidence_score"]
    validated_action = ctx["validated_action"]
    security_requires_approval = ctx["security_requires_approval"]
    force_hitl_by_cognitive = ctx["force_hitl_by_cognitive"]

    from ai_safety_layer import get_safety_layer
    safety_decision = get_safety_layer(db_conn=rag.conn).evaluate_action(
        incident_id=incident_id or 0, device_id=pc_name,
        candidate_action=final_decision or "UNKNOWN", llm_confidence=confidence_score, action_target=pc_name,
    )
    if security_requires_approval:
        force_hitl_by_cognitive = True
    risk_level_str = safety_decision.get("risk_level", "MEDIUM")

    decision_package_json = None
    try:
        from decision_orchestrator import get_decision_orchestrator
        from engines.llm_router import get_router
        d_pkg = await get_decision_orchestrator().generate_decision_package(
            router=get_router(), severity_score=ctx["severity_score"], incident_details=incident_details,
            historical_context=historical_context, evidence_pkg=evidence_pkg,
            causal_dag={"nodes": _erg._graph.nodes, "edges": _erg._graph.edges} if _erg is not None and getattr(_erg, "_graph", None) else {},
            critic_res=ctx.get("critic_res") or {}, consensus_verdict=ctx.get("consensus_verdict") or {},
        )
        decision_package_json = d_pkg.model_dump_json()
        logger.info(f"[DECISION ORCHESTRATOR] Successfully built Enterprise Decision Package for incident {incident_id}")
        if d_pkg.requires_human:
            force_hitl_by_cognitive = True
    except Exception as d_err:
        logger.error(f"[DECISION ORCHESTRATOR] Failed to build Decision Package: {d_err}")

    _dynamic_blacklist_reasons = []
    if rag and rag.conn:
        try:
            with rag.conn.cursor() as cur:
                cur.execute(
                    """
                    SELECT COUNT(*) FROM incident_post_mortems
                    WHERE device_name = %s AND flag = 'HUMAN_REJECTION'
                      AND (report_data->>'failed_action' = %s OR rca_summary ILIKE %s)
                      AND created_at >= NOW() - INTERVAL '6 hours'
                    """,
                    (pc_name, final_decision, f"%{final_decision}%"),
                )
                rejections_count = cur.fetchone()[0]
                if rejections_count >= 4:
                    _dynamic_blacklist_reasons.append(
                        f"[DYNAMIC BLACKLIST] Mitigation '{final_decision}' was rejected {rejections_count} times recently on '{pc_name}' within 6 hours. "
                        f"Autonomous action is temporarily denied."
                    )
        except Exception as black_err:
            logger.error(f"[GOVERNANCE] Failed to query dynamic blacklist: {black_err}")

    _requires_hitl_due_to_integrity = _compute_integrity_hitl_flag(incident_details)
    recovery_mode = get_active_recovery_mode(rag.conn)
    logger.info(f"[GOVERNANCE] Active Recovery Mode: {recovery_mode}")

    from governance.execution_orchestrator import GovernanceExecutionOrchestrator
    action_executed = await GovernanceExecutionOrchestrator(nc, rag.conn if rag else None).execute(
        incident_id=incident_id or 0, site_id=site_id_str,
        action_name=validated_action.recommended_action, risk_level=risk_level_str,
        recovery_mode=recovery_mode, pc_name=pc_name, event_id=event_id,
        cognitive_forced_hitl=force_hitl_by_cognitive,
        integrity_score_low=_requires_hitl_due_to_integrity,
        dynamic_blacklist_reasons=_dynamic_blacklist_reasons,
    )

    if isinstance(action_executed, str) and (
        action_executed.startswith("AUTO_EXECUTED")
        or action_executed.startswith("EXECUTING_")
    ):
        _erg.set_action("AUTO_MITIGATE", validated_action.recommended_action)
        if ":" in action_executed:
            exec_id = action_executed.split(":", 1)[1]
        elif action_executed.startswith("EXECUTING_"):
            exec_id = action_executed.split("EXECUTING_", 1)[1]
        else:
            exec_id = f"auto-{incident_id or 0}"

        asyncio.create_task(
            run_background_verification(
                nc=nc, incident_id=incident_id,
                validated_action_name=validated_action.recommended_action,
                pc_name=data.get("pc_name", "UNKNOWN"), exec_id=exec_id,
                site_id_str=site_id_str, event_id=event_id, incident_details=incident_details,
            )
        )
    else:
        exec_id = None

    if not ctx["msg_acknowledged"]:
        await msg.ack()
        ctx["msg_acknowledged"] = True
    logger.info(f"[INCIDENT PROCESSED] Event ID: {event_id} - Action: {action_executed} - Acknowledged.")

    _persist_decision_graph(ctx, action_executed, exec_id, decision_package_json)

    llm_response = ctx.get("llm_response")
    models_used = (
        llm_response.get("model", "unknown") if isinstance(llm_response, dict)
        else str(llm_response)[:64] if llm_response else "consensus-engine"
    )
    clean_final_decision = final_decision
    try:
        from adapters.output_synthesizer import OutputAdapterFacade, SynthesizerConfig, LLMRouterSynthesizer
        raw_str = str(final_decision or "").strip()
        needs_synthesis = bool(not raw_str or "{" in raw_str or len(raw_str) > 500)
        adapter_config = SynthesizerConfig(
            enabled=needs_synthesis, model_version="gemini-3.1-flash-lite-preview",
            prompt_version="v1.2", adapter_version="2.0",
        )
        adapter_resp = OutputAdapterFacade(config=adapter_config, synthesizer=LLMRouterSynthesizer(adapter_config)).process(
            raw_final_decision=final_decision,
            evidence=str(incident_details.get("symptoms", "") or incident_details.get("description", "")),
            confidence=confidence_score / 100.0 if confidence_score > 1.0 else confidence_score,
            incident_id=incident_id, device_name=pc_name or "SYSTEM",
        )
        clean_final_decision = adapter_resp.clean_final_decision
        logger.info(
            f"[OUTPUT ADAPTER HOOK Phase 2B] Successfully processed Incident #{incident_id}. "
            f"IsSynthesized: {adapter_resp.is_synthesized}, Score: {adapter_resp.quality_score}, Metadata: {adapter_resp.telemetry_metadata}"
        )
    except Exception as adapter_err:
        logger.error(f"[OUTPUT ADAPTER HOOK Phase 2B] Exception in adapter process: {adapter_err}. Falling back to raw_final_decision.")

    start_val = ctx["start_time"]
    elapsed_ms_param = int(start_val) if isinstance(start_val, (int, float)) and start_val < 100000 else 150
    log_ai_pipeline(
        conn=rag.conn, incident_id=incident_id, event_id=event_id,
        reasoning_dag=ctx["reasoning_dag"], rag_vectors=ctx["rag_vector_metadata"],
        raw_prompt="CONSENSUS_ENGINE_PROMPT", llm_response=clean_final_decision,
        confidence_score=confidence_score, action_executed=action_executed,
        first_hypothesis=ctx["first_hypothesis"], second_hypothesis=ctx["second_hypothesis"],
        final_decision=clean_final_decision, models_used=models_used, elapsed_ms=elapsed_ms_param,
    )

    try:
        from governance.cycle import trigger_governance_cycle
        await trigger_governance_cycle(
            incident_id=int(incident_id) if incident_id else 0,
            telemetry_data=incident_details, ai_prediction=final_decision or "UNKNOWN",
            human_resolution="PENDING_VERIFICATION", conn=rag.conn,
        )
    except Exception as gov_err:
        logger.error(f"[Sprint O] Governance Hook Failed: {gov_err}")

    _erg.flush()
