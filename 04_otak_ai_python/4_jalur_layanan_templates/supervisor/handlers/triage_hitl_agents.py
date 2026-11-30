"""
Isolated Agent & Cognitive HITL Evaluation Stage for Incident Triage Pipeline:
Incident/Recovery/Security Agents, Clock Drift Freshness Check, Adversarial Critic,
Question Engine, and Counterfactual Engine.
"""
import json
import logging
import time

try:
    from schemas import ActionSchema, IncidentSchema
    from supervisor.core import parse_rfc3339_or_unix
except ImportError:
    from schemas import ActionSchema, IncidentSchema
    from supervisor.core import parse_rfc3339_or_unix

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")


def _compute_corroborated_count(data: dict, incident_details: dict, historical_context: list, asset_ctx: dict) -> int:
    count = 0
    if data.get("metrics") or incident_details.get("metadata"):
        count += 1
    if incident_details.get("symptoms") or incident_details.get("description"):
        count += 1
    if historical_context:
        count += min(len(historical_context), 2)
    if asset_ctx and asset_ctx.get("found"):
        count += 1
    return count


def _check_clock_drift_gate(rag, pc_name: str, telemetry_ts, force_hitl: bool, reasons: list) -> bool:
    freshness_limit_sec = 30.0
    if rag and rag.conn:
        try:
            with rag.conn.cursor() as f_cur:
                f_cur.execute("SELECT constraint_value FROM ai_execution_constraints WHERE constraint_key = 'required_freshness_sec'")
                f_row = f_cur.fetchone()
                if f_row and f_row[0]:
                    freshness_limit_sec = max(1.0, float(f_row[0]))
        except Exception:
            try:
                rag.conn.rollback()
            except Exception:
                pass

    if telemetry_ts:
        event_time_sec = parse_rfc3339_or_unix(telemetry_ts)
        if event_time_sec > 0:
            drift_sec = abs(time.time() - event_time_sec)
            if drift_sec > freshness_limit_sec:
                force_hitl = True
                reasons.append(f"CLOCK_DRIFT_EXCEEDED: skew is {drift_sec:.1f}s (> {freshness_limit_sec:.0f}s threshold)")
                logger.warning(f"[CLOCK DRIFT ALERT] Agent clock drift detected on PC: {pc_name}. Skew = {drift_sec:.1f}s (limit={freshness_limit_sec:.0f}s). Forcing Human-In-The-Loop gate.")
                if rag and rag.conn:
                    try:
                        with rag.conn.cursor() as cur:
                            cur.execute(
                                "INSERT INTO security_events (rule_name, event_type, payload) VALUES (%s, %s, %s)",
                                ("CLOCK_DRIFT_POLICY", "SKEW_DETECTED", json.dumps({"pc_name": pc_name, "drift_seconds": drift_sec})),
                            )
                            rag.conn.commit()
                    except Exception as sec_db_err:
                        logger.error(f"Failed to log clock drift security event: {sec_db_err}")
    return force_hitl


async def evaluate_agents_and_cognitive_hitl(nc, ctx: dict) -> None:
    """Runs isolated Incident/Recovery/Security agents and Critic/Question/Counterfactual HITL evaluation."""
    data = ctx["data"]
    rag = ctx["rag"]
    pc_name = ctx["pc_name"]
    incident_id = ctx["incident_id"]
    severity_str = ctx["severity_str"]
    incident_details = ctx["incident_details"]
    historical_context = ctx["historical_context"]
    asset_ctx = ctx["asset_ctx"]
    final_decision = ctx["final_decision"]
    confidence_score = ctx["confidence_score"]
    consensus_verdict = ctx["consensus_verdict"]
    real_embedding = ctx["real_embedding"]
    rag_vector_metadata = ctx["rag_vector_metadata"]

    inc_payload = {"incident_id": incident_id, "description": final_decision, "metadata": {"severity": severity_str}}
    inc_resp = await nc.request("agent.incident.analyze", json.dumps(inc_payload).encode(), timeout=2.0)
    validated_incident = IncidentSchema(**json.loads(inc_resp.data.decode()))
    if validated_incident.incident_id:
        try:
            val = int(validated_incident.incident_id)
            if val > 0:
                incident_id = val
                ctx["incident_id"] = incident_id
        except ValueError:
            logger.debug("_ = None suppressed")

    rec_resp = await nc.request("agent.recovery.prepare", json.dumps({"recommended_action": final_decision}).encode(), timeout=2.0)
    validated_action = ActionSchema(**json.loads(rec_resp.data.decode()))
    ctx["validated_action"] = validated_action

    force_hitl_by_cognitive = False
    cognitive_reasons = []
    security_requires_approval = False

    telemetry_ts = data.get("timestamp") or incident_details.get("timestamp")
    telemetry_age_sec = None
    if telemetry_ts:
        parsed_ev_ts = parse_rfc3339_or_unix(telemetry_ts)
        if parsed_ev_ts > 0:
            telemetry_age_sec = max(0.0, time.time() - parsed_ev_ts)

    sec_payload = {
        "action": validated_action.recommended_action,
        "confidence": confidence_score,
        "severity": severity_str,
        "evidence_count": _compute_corroborated_count(data, incident_details, historical_context, asset_ctx),
        "telemetry_age_sec": telemetry_age_sec,
    }
    sec_resp = await nc.request("agent.security.validate", json.dumps(sec_payload).encode(), timeout=2.0)
    security_data = json.loads(sec_resp.data.decode())
    if not security_data.get("is_safe", True):
        raise Exception(f"Security Policy Blocked: {security_data.get('reason', 'Unknown safety violation')}")

    if security_data.get("requires_approval") or str(security_data.get("action_allowed", "")).upper() == "REQUIRE_APPROVAL":
        security_requires_approval = True
        force_hitl_by_cognitive = True
        cognitive_reasons.append(f"SECURITY_POLICY_HITL: {security_data.get('reason', 'Requires human approval')}")

    force_hitl_by_cognitive = _check_clock_drift_gate(rag, pc_name, telemetry_ts, force_hitl_by_cognitive, cognitive_reasons)

    try:
        logger.info(f"[HITL COGNITIVE] Starting evaluation for Incident ID: {incident_id}")
        try:
            critic_req = {
                "action": final_decision, "severity": severity_str, "confidence": confidence_score,
                "incident_details": incident_details, "embedding": real_embedding,
            }
            critic_res_bytes = await nc.request("ai.engine.critic", json.dumps(critic_req).encode(), timeout=5.0)
            critic_res_parsed = json.loads(critic_res_bytes.data.decode())
            if critic_res_parsed.get("status") != "success":
                raise Exception(critic_res_parsed.get("error"))
            critic_res = critic_res_parsed.get("result")
        except Exception as critic_err:
            logger.warning(f"NATS Critic request failed: {critic_err}. Falling back to in-process evaluation.")
            from engines.critic_engine import AdversarialCriticEngine
            critic_res = await AdversarialCriticEngine().evaluate_action(
                action=final_decision, severity=severity_str, confidence=confidence_score,
                incident_details=incident_details, embedding=real_embedding,
            )

        ctx["critic_res"] = critic_res
        ctx["critic_score_val"] = critic_res["critic_score"]
        if rag and rag.conn and incident_id:
            with rag.conn.cursor() as cur:
                cur.execute(
                    """
                    INSERT INTO critic_logs (
                        incident_id, critic_score, critic_reason, risk_amplification,
                        missing_evidence, rollback_risk, dependency_risk, force_hitl
                    ) VALUES (%s, %s, %s, %s, %s, %s, %s, %s)
                    """,
                    (
                        incident_id, critic_res["critic_score"], critic_res["critic_reason"],
                        critic_res["risk_amplification"], critic_res["missing_evidence"],
                        critic_res["rollback_risk"], critic_res["dependency_risk"], critic_res["force_hitl"],
                    ),
                )
                rag.conn.commit()

        if critic_res["force_hitl"]:
            force_hitl_by_cognitive = True
            cognitive_reasons.extend(critic_res["reasons"])

        consensus_confidence = confidence_score
        critic_penalty = max(0.0, (critic_res["critic_score"] - 30.0) * 0.4)
        rb_lvl = critic_res["rollback_risk"].upper()
        rollback_penalty = 25.0 if rb_lvl == "HIGH" else (12.0 if rb_lvl == "MEDIUM" else 0.0)
        has_trust_anomaly = any("trust" in r.lower() or "spoof" in r.lower() or "integrity" in r.lower() for r in critic_res["reasons"]) or (critic_res["dependency_risk"].upper() == "HIGH")
        trust_penalty = 20.0 if has_trust_anomaly else 0.0
        novelty_penalty = 15.0 if critic_res["missing_evidence"] > 30.0 else 0.0

        final_confidence = max(5.0, consensus_confidence - critic_penalty - rollback_penalty - trust_penalty - novelty_penalty)
        logger.info(
            f"[CRITIC GOVERNOR] Confidence Calibrated: {consensus_confidence:.1f}% -> {final_confidence:.1f}% "
            f"(Critic Penalty: {critic_penalty:.1f}, Rollback Penalty: {rollback_penalty:.1f}, "
            f"Trust Penalty: {trust_penalty:.1f}, Novelty Penalty: {novelty_penalty:.1f})"
        )
        confidence_score = final_confidence

        try:
            from services.question_engine import QuestionEngine
        except ImportError:
            try:
                from engines.question_engine import QuestionEngine
            except ImportError:
                from services.question_engine import QuestionEngine
        qe = QuestionEngine(conn=rag.conn if rag else None)
        distinct_actions = set(v.get("recommended_action", "").lower().strip() for v in consensus_verdict.get("verdicts", []))
        qe_res = qe.evaluate_clarification_needs(
            confidence=confidence_score,
            evidence_completeness=100.0 - critic_res["missing_evidence"],
            incident_similarity=float(rag_vector_metadata.get("retrieved_count", 0)) * 30.0,
            hypothesis_conflict=0.0 if len(distinct_actions) <= 1 else 50.0,
            incident_details=incident_details,
        )
        if qe_res["requires_clarification"]:
            if incident_id:
                qe.log_questions(incident_id, qe_res["questions"], qe_res["triggers"])
            force_hitl_by_cognitive = True
            cognitive_reasons.append(f"Question Engine Triggered: {', '.join(qe_res['triggers'])}")

        from engines.counterfactual_engine import CounterfactualEngine
        cfe = CounterfactualEngine(conn=rag.conn)
        cfe_res = cfe.simulate_alternatives(primary_action=final_decision)
        ctx["cfe_res"] = cfe_res
        if incident_id:
            cfe.log_counterfactual_matrix(incident_id, cfe_res["matrix"], final_decision)
        if cfe_res["force_hitl"]:
            force_hitl_by_cognitive = True
            cognitive_reasons.extend(cfe_res["reasons"])
    except Exception as cog_err:
        logger.error(f"Error in HITL Cognitive Modules evaluation: {cog_err}")
        if rag and rag.conn:
            try:
                rag.conn.rollback()
            except Exception:
                logger.debug("_ = None suppressed")

    ctx.update({
        "confidence_score": confidence_score,
        "force_hitl_by_cognitive": force_hitl_by_cognitive,
        "security_requires_approval": security_requires_approval,
        "cognitive_reasons": cognitive_reasons,
    })
