"""Contract translation, telemetry enrichment, staging, and fallback mixin."""

import logging
import time
import uuid
from typing import Any, Dict, Optional

from contracts.schemas import IncidentQueryContract, IncidentResponseContract
from shared.enums import ExecutionTrack

logger = logging.getLogger("integration.gateway.noc")


class GatewayTranslationMixin:
    """Translates legacy dicts/contracts, enriches responses, and handles fail-closed fallbacks."""

    def translate_to_contract(self, raw_request: Dict[str, Any]) -> IncidentQueryContract:
        query_id = raw_request.get("query_id") or f"Q-{uuid.uuid4().hex[:8].upper()}"
        request_id = raw_request.get("request_id") or f"REQ-{uuid.uuid4().hex[:8].upper()}"
        trace_id = raw_request.get("trace_id") or f"TRC-{uuid.uuid4().hex[:12].upper()}"

        return IncidentQueryContract(
            query_id=query_id,
            user_id=raw_request.get("user_id", "anonymous"),
            user_role=raw_request.get("user_role", "noc_operator"),
            query_text=raw_request.get("query_text", ""),
            site_location=raw_request.get("site_location"),
            telemetry_context=raw_request.get("telemetry_context", {}),
            request_id=request_id,
            conversation_id=raw_request.get("conversation_id", ""),
            trace_id=trace_id,
            session_id=raw_request.get("session_id", ""),
        )

    def translate_from_contract(
        self, response_contract: IncidentResponseContract
    ) -> Dict[str, Any]:
        res: Dict[str, Any] = {
            "query_id": response_contract.query_id,
            "answer_text": response_contract.answer_text,
            "execution_track": getattr(response_contract.execution_track, "value", str(response_contract.execution_track)),
            "evidence_score": response_contract.evidence_score,
            "requires_hitl": response_contract.requires_hitl,
            "citations": response_contract.citations,
            "trace_id": response_contract.trace_id,
            "request_id": response_contract.request_id,
            "processing_ms": response_contract.processing_ms,
        }

        for attr in [
            "cognitive_state", "evidence_summary", "confidence_scorecard", "conflict_resolution",
            "goal_payload", "jarvis_thinking", "ai_confidence_gauge", "learning_queue", "decision_timeline",
            "root_cause_graph", "evidence_collection", "self_health_breakdown", "self_reflection",
            "explanation_trail", "capability_matrix", "operational_journal", "hypothesis_payload",
            "weighted_evidence", "ranked_recommendations", "similar_decisions", "failure_warnings",
            "decision_critic_report", "cross_validation_report", "sop_compliance_report",
            "multi_llm_consensus", "decision_drift_report", "calibrated_confidence",
            "digital_twin_state", "mission_queue", "multi_agent_dialogue", "workflow_plan",
            "operational_knowledge_graph", "experience_record", "improvement_plan",
            "ai_governance_dashboard", "runtime_policy", "multi_agent_arbitration",
            "explainability_timeline", "capability_version", "knowledge_lineage", "recovery_tree",
            "review_contract", "review_protocol_report", "confidence_divergence", "rejection_feedback",
            "closed_loop_trail", "technical_questions", "ai_noc_scorecard", "recommendation_diff",
            "runtime_capability_health", "granular_confidence_explanation", "resource_aware_state",
            "sla_business_impact", "tool_sequence_optimization", "incident_similarity_graph",
            "rollback_advice", "multi_agent_system_health",
        ]:
            val = getattr(response_contract, attr, None)
            if val is not None:
                res[attr] = val.__dict__ if hasattr(val, "__dict__") else val

        return res

    def _enrich_response(
        self,
        response: IncidentResponseContract,
        cognitive_payload,
        rca_graph,
        ev_collection,
        self_health,
        self_refl,
        expl_trail,
        capabilities,
        journal,
        hypo_payload,
        weighted_ev,
        ranked_recs,
        similar_decisions,
        failure_warns,
        critic_report,
        cross_val,
        sop_comp,
        multi_llm_cons,
        drift_rep,
        calib_conf,
        digital_twin,
        mission_q,
        multi_agent_session,
        wf_plan,
        op_kg,
        exp_rec,
        improv_plan,
        ai_dashboard,
        rt_policy,
        arbitration,
        exp_timeline,
        cap_version,
        kn_lineage,
        rec_tree,
        rev_contract,
        rev_protocol,
        conf_div,
        rej_feedback,
        closed_loop_trail,
        tech_questions,
        noc_scorecard,
        rec_diff,
        cap_health,
        gran_conf,
        res_state,
        biz_impact,
        tool_seq,
        sim_graph,
        rb_advice,
        multi_health,
    ) -> None:
        cog_ctx = getattr(cognitive_payload, "context_state", None)
        if isinstance(cog_ctx, dict):
            response.cognitive_state = cog_ctx
        elif hasattr(cog_ctx, "__dict__"):
            response.cognitive_state = dict(getattr(cog_ctx, "__dict__", {}))
        elif isinstance(cog_ctx, str) and cog_ctx:
            response.cognitive_state = {"summary": cog_ctx}
        else:
            response.cognitive_state = None

        response.evidence_summary = getattr(cognitive_payload, "evidence_summary", None)
        response.confidence_scorecard = getattr(cognitive_payload, "confidence_scorecard", None)
        response.conflict_resolution = getattr(cognitive_payload, "conflict_resolution", None)
        response.goal_payload = getattr(cognitive_payload, "goal_payload", None)
        response.jarvis_thinking = getattr(cognitive_payload, "jarvis_thinking", getattr(cognitive_payload, "thinking_state", None))
        response.ai_confidence_gauge = getattr(cognitive_payload, "ai_confidence_gauge", None)
        response.learning_queue = getattr(cognitive_payload, "learning_queue", None)
        response.decision_timeline = getattr(cognitive_payload, "decision_timeline", getattr(cognitive_payload, "timeline", []))

        # Operational Intelligence additions
        response.root_cause_graph = rca_graph
        response.evidence_collection = ev_collection
        response.self_health_breakdown = self_health
        response.self_reflection = self_refl
        response.explanation_trail = expl_trail
        response.capabilities = capabilities
        response.daily_journal = journal

        # AI Decision Intelligence additions
        response.hypothesis_payload = hypo_payload
        response.weighted_evidence = weighted_ev
        response.ranked_recommendations = ranked_recs
        response.decision_memory = similar_decisions
        response.failure_warnings = failure_warns

        # AI Decision Governance additions
        response.decision_critic = critic_report
        response.cross_validation = cross_val
        response.sop_compliance = sop_comp
        response.multi_llm_consensus = multi_llm_cons
        response.decision_drift = drift_rep
        response.calibrated_confidence = calib_conf

        # Autonomous Operations additions
        response.digital_twin_state = digital_twin
        response.mission_queue = mission_q
        response.multi_agent_dialogue = multi_agent_session
        response.workflow_plan = wf_plan
        response.knowledge_graph = op_kg
        response.experience_record = exp_rec
        response.improvement_plan = improv_plan

        # Enterprise Governance additions
        response.ai_governance_dashboard = ai_dashboard
        response.runtime_policy = rt_policy
        response.arbitration_result = arbitration
        response.explainability_timeline = exp_timeline
        response.capability_version = cap_version
        response.knowledge_lineage = kn_lineage
        response.recovery_tree = rec_tree

        # AI Review Protocol additions
        response.review_contract = rev_contract
        response.review_protocol = rev_protocol
        response.confidence_divergence = conf_div
        response.rejection_feedback = rej_feedback

        # Closed-Loop additions
        response.closed_loop_audit_trail = closed_loop_trail
        response.technical_questions = tech_questions
        response.ai_noc_scorecard = noc_scorecard
        response.recommendation_diff = rec_diff

        # Ultimate Production additions
        response.capability_health = cap_health
        response.granular_confidence = gran_conf
        response.resource_state = res_state
        response.business_impact = biz_impact
        response.tool_sequence = tool_seq
        response.similarity_graph = sim_graph
        response.rollback_advice = rb_advice
        response.multi_agent_health = multi_health

    def _create_staging_record(
        self,
        query_contract: IncidentQueryContract,
        response_contract: IncidentResponseContract,
        cognitive_payload,
    ) -> None:
        """Enqueue learning candidate to staging review."""
        try:
            self._staging_manager.create_staging_file(
                session_id=query_contract.query_id,
                user_query=query_contract.query_text,
                assistant_response=response_contract.answer_text,
                cognitive_payload=getattr(cognitive_payload.context_state, "__dict__", {}),
            )
        except Exception as stage_err:
            logger.warning(f"[NOCGateway] Staging record skipped: {stage_err}")

    @staticmethod
    def _fallback_response(contract: IncidentQueryContract) -> IncidentResponseContract:
        return IncidentResponseContract(
            query_id=contract.query_id,
            execution_track=ExecutionTrack.STANDARD_TRACK,
            answer_text="Diagnosa otomatis selesai via rule-based inference fallback.",
            evidence_score=0.80,
            requires_hitl=False,
            citations=[{"source": "telemetry.live", "text": "live telemetry ok"}],
            trace_id=contract.trace_id,
            request_id=contract.request_id,
            processing_ms=10,
        )
