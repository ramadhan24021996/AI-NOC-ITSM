"""
Consensus, Fast-Track, Anti-Hallucination & Debate Loop Stage for Incident Triage Pipeline.
"""
import json
import logging

try:
    from schemas import ActionSchema
    from supervisor.pipeline_logger import log_event_sourced
    from supervisor.handlers.triage_hitl_agents import evaluate_agents_and_cognitive_hitl
except ImportError:
    from schemas import ActionSchema
    from supervisor.pipeline_logger import log_event_sourced
    from supervisor.handlers.triage_hitl_agents import evaluate_agents_and_cognitive_hitl

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


def _try_fast_track_bypass(ctx: dict) -> bool:
    rag = ctx["rag"]
    _erg = ctx["_erg"]
    incident_id = ctx["incident_id"]
    severity_score = ctx["severity_score"]
    severity_str = ctx["severity_str"]
    historical_context = ctx["historical_context"]
    hypotheses = ctx["hypotheses"]
    blast_radius_result = ctx["blast_radius_result"]

    fast_track_bypassed = False
    fast_track_action = None
    fast_track_confidence = 0.0
    fast_track_reason = ""

    if severity_score < 70 and historical_context:
        for h in historical_context:
            try:
                sim = float(h.get("similarity", 0.0))
                if sim > 0.85 and h.get("remediation_effectiveness") == "SUCCESS":
                    fast_track_bypassed = True
                    fast_track_action = h.get("recommended_action", "UNKNOWN")
                    fast_track_confidence = float(h.get("similarity", 0.9)) * 100
                    fast_track_reason = f"System 1 Fast Track: High similarity historical match ({fast_track_confidence:.1f}%)"
                    logger.info(f"[SYSTEM 1 FAST TRACK] Bypassing Consensus. Action: {fast_track_action}")
                    break
            except Exception:
                logger.debug("_ = None suppressed")

    # Tier-1 Deterministic Hypothesis Fast-Track for Low/Medium Severity
    if (
        not fast_track_bypassed
        and severity_score < 70
        and hypotheses
        and getattr(hypotheses[0], "final_score", 0.0) >= 85.0
        and int(blast_radius_result.get("affected_count", 0) or 0) <= 1
    ):
        cand_action = getattr(hypotheses[0], "recommended_action", None) or getattr(hypotheses[0], "text", None)
        if cand_action and str(cand_action).upper() != "UNKNOWN":
            fast_track_bypassed = True
            fast_track_action = str(cand_action)
            fast_track_confidence = float(hypotheses[0].final_score)
            fast_track_reason = f"Tier-1 Deterministic Hypothesis Fast-Track ({fast_track_confidence:.1f}%)"
            logger.info(f"[TIER-1 FAST TRACK] Bypassing Multi-LLM Consensus via HypothesisEngine. Action: {fast_track_action}")

    if not fast_track_bypassed:
        return False

    consensus_verdict = {
        "recommended_action": fast_track_action,
        "confidence": fast_track_confidence / 100.0,
        "risk_level": "LOW",
        "reasoning": fast_track_reason,
    }
    confidence_score = min(99.0, max(10.0, fast_track_confidence))
    _erg.set_hypothesis(fast_track_action or "UNKNOWN", confidence_score / 100.0)
    _erg.set_knowledge(historical_context)
    log_event_sourced(rag.conn, "incident_events", incident_id or 0, "ANALYZED", {
        "verdict": consensus_verdict,
        "confidence": confidence_score,
        "severity": severity_str,
        "path": "FAST_TRACK_SYSTEM_1",
    })
    ctx.update({
        "consensus_verdict": consensus_verdict,
        "first_hypothesis": fast_track_action,
        "final_decision": fast_track_action,
        "confidence_score": confidence_score,
        "risk_level_str": "LOW",
        "second_hypothesis": fast_track_reason,
        "validated_action": ActionSchema(action_type="FAST_TRACK", recommended_action=fast_track_action or "UNKNOWN", risk_level="LOW"),
        "llm_response": {"status": "SUCCESS", "model": "system-1-fast-track", "response": json.dumps(consensus_verdict)},
    })
    return True


async def run_consensus_and_debate_stage(nc, ctx: dict) -> None:
    """Runs fast-track check or multi-round NATS consensus debate + anti-hallucination + HITL agent evaluation."""
    ctx.setdefault("force_hitl_by_cognitive", False)
    ctx.setdefault("security_requires_approval", False)
    ctx.setdefault("cognitive_reasons", [])
    ctx.setdefault("critic_score_val", 0.0)
    ctx.setdefault("validated_action", ActionSchema(action_type="UNKNOWN", recommended_action="UNKNOWN", risk_level="UNKNOWN"))

    if _try_fast_track_bypass(ctx):
        return

    rag = ctx["rag"]
    _erg = ctx["_erg"]
    incident_id = ctx["incident_id"]
    event_id = ctx["event_id"]
    severity_score = ctx["severity_score"]
    severity_str = ctx["severity_str"]
    incident_details = ctx["incident_details"]
    historical_context = ctx["historical_context"]
    evidence_pkg = ctx["evidence_pkg"]
    causal_confidence = ctx["causal_confidence"]

    debate_context = ""
    max_debate_rounds = 2 if severity_score >= 85 else 1
    for debate_round in range(max_debate_rounds):
        if debate_context:
            incident_details["debate_context"] = debate_context
        logger.info(f"Initiating Multi-Agent Debate (Round {debate_round+1})")
        try:
            debate_req = {
                "incident_details": incident_details,
                "historical_context": historical_context,
                "debate_context": debate_context,
            }
            debate_res_bytes = await nc.request("ai.engine.multi_agent.debate", json.dumps(debate_req).encode(), timeout=12.0)
            debate_res = json.loads(debate_res_bytes.data.decode())
            if debate_res.get("status") != "success":
                raise Exception(debate_res.get("error"))
            consensus_verdict = debate_res.get("verdict")
            logger.info("[MULTI-AGENT] Debate completed successfully. Expert & Critic consensus reached.")
        except Exception as debate_err:
            logger.warning(f"NATS Multi-Agent Debate request failed: {debate_err}. Falling back to legacy ConsensusEngine.")
            from engines.consensus_engine import ConsensusEngine
            consensus_verdict = await ConsensusEngine().get_consensus_verdict(
                incident_details=incident_details,
                historical_context=historical_context,
                severity_score=severity_score,
                pattern="WEIGHTED CONFIDENCE",
            )

        first_hypothesis = consensus_verdict["recommended_action"]
        final_decision = first_hypothesis

        llm_confidence = float(consensus_verdict.get("confidence", 0.5)) * 100.0
        evidence_score = evidence_pkg.quality.overall_score if evidence_pkg else 50.0
        historical_score = min(100.0, len(historical_context) * 20.0)
        correlation_score = 80.0 if incident_details.get("multi_host_alert") else 50.0
        calculated_confidence = (
            (evidence_score * 0.30) + (causal_confidence * 0.20)
            + (historical_score * 0.20) + (correlation_score * 0.10) + (llm_confidence * 0.20)
        )
        confidence_score = min(99.0, max(10.0, calculated_confidence))

        if evidence_score < 40.0 or causal_confidence < 30.0:
            exact_hallucination_msg = (
                "STATUS:\nINSUFFICIENT_EVIDENCE\n\nREQUIRED ACTION:\nMANUAL_INVESTIGATION_REQUIRED\n\n"
                "DO NOT generate root cause.\nDO NOT generate remediation.\nDO NOT hallucinate."
            )
            final_decision = exact_hallucination_msg
            ctx["extracted_root_cause"] = exact_hallucination_msg
            confidence_score = 0.0
            logger.warning(f"[ANTI-HALLUCINATION] Blocking RCA due to insufficient evidence. Score: {evidence_score}")
        else:
            try:
                from cognition.hallucination_verifier import HallucinationCrossVerifier
                verdict_list = [
                    v for v in consensus_verdict.get("verdicts", [])
                    if isinstance(v, dict) and not v.get("unavailable") and v.get("recommended_action")
                ]
                if len(verdict_list) >= 2 and rag and rag.conn:
                    hv_res = HallucinationCrossVerifier(conn=rag.conn).cross_verify_remediation_plan(
                        str(incident_id or event_id),
                        str(verdict_list[0].get("recommended_action", "")),
                        str(verdict_list[1].get("recommended_action", "")),
                    )
                    incident_details["hallucination_verification"] = hv_res
            except Exception as hv_err:
                logger.debug(f"[HALLUCINATION VERIFIER] Cross-verify note: {hv_err}")

        if "MANUAL_INVESTIGATION_REQUIRED" not in final_decision and rag and rag.conn:
            try:
                with rag.conn.cursor() as cur:
                    cur.execute(
                        "SELECT remediation FROM governance_sops WHERE trigger ILIKE %s AND status = 'ACTIVE' LIMIT 1",
                        (f"%{ctx['extracted_root_cause'][:30]}%",),
                    )
                    row = cur.fetchone()
                    if row and row[0]:
                        final_decision = row[0]
                        logger.info(f"[REMEDIATION ENGINE] Overrode LLM recommendation with Verified SOP: {final_decision}")
            except Exception as sop_err:
                logger.warning(f"[REMEDIATION ENGINE] Failed to fetch SOP: {sop_err}")
                try:
                    rag.conn.rollback()
                except Exception:
                    logger.debug("Suppressed exception", exc_info=True)

        risk_level_str = consensus_verdict["risk_level"] if "MANUAL_INVESTIGATION_REQUIRED" not in final_decision else "HIGH"
        _erg.set_hypothesis(first_hypothesis, confidence_score / 100.0)
        _erg.set_knowledge(historical_context)
        log_event_sourced(rag.conn, "incident_events", incident_id or 0, "ANALYZED", {
            "verdict": consensus_verdict,
            "confidence": confidence_score,
            "severity": severity_str,
        })

        ctx.update({
            "consensus_verdict": consensus_verdict,
            "first_hypothesis": first_hypothesis,
            "final_decision": final_decision,
            "confidence_score": confidence_score,
            "risk_level_str": risk_level_str,
            "second_hypothesis": f"Consensus reasoning: {consensus_verdict['reasoning']}",
            "llm_response": {"status": "SUCCESS", "model": "consensus-engine", "response": json.dumps(consensus_verdict)},
        })

        await evaluate_agents_and_cognitive_hitl(nc, ctx)
        if not ctx["force_hitl_by_cognitive"] and ctx["confidence_score"] >= 80.0:
            break
        logger.warning(f"Debate round {debate_round+1} failed. Retrying...")
        debate_context += f"Round {debate_round+1} Critic: {ctx['cognitive_reasons']}. "
