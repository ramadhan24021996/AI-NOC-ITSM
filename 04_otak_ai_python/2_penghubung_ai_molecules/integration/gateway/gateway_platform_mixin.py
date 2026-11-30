"""Platform governance, review protocol, and knowledge lineage delegation mixin."""

from typing import Any, Dict, List, Optional


class GatewayPlatformMixin:
    """Exposes operational intelligence, review, and governance facade methods."""

    def get_multi_agent_health(self) -> Dict[str, Any]:
        return self._multi_agent_health_monitor.get_system_health().__dict__

    def compute_business_impact(self, action_name: str = "Restart PostgreSQL Container") -> Dict[str, Any]:
        return self._sla_business_impact_engine.compute_impact(action_name).__dict__

    def check_capability_health(self) -> Dict[str, Any]:
        return self._runtime_cap_health_registry.check_capability_health().__dict__

    def execute_closed_loop_review(self, contract_dict: Dict[str, Any], max_rounds: int = 3) -> Dict[str, Any]:
        session_id = contract_dict.get("incident_id", "INC-CLOSED-LOOP")
        trail = self._closed_loop_review_engine.execute_closed_loop_review(session_id, contract_dict, max_rounds)
        return {
            "session_id": trail.session_id,
            "total_rounds": trail.total_rounds,
            "final_verdict": trail.final_verdict,
            "iterations": [it.__dict__ for it in trail.iterations],
        }

    def get_review_audit_trail(self, session_id: str) -> Dict[str, Any]:
        return self._audit_trail_tracker.record_trail(session_id, []).__dict__

    def generate_recommendation_diff(self, ai_noc_action: str, jarvis_action: str) -> Dict[str, Any]:
        diff_table = self._recommendation_diff_engine.generate_diff(ai_noc_action, jarvis_action)
        return {
            "selected_winner": diff_table.selected_winner,
            "rows": [r.__dict__ for r in diff_table.rows],
        }

    def record_operator_feedback_choice(self, session_id: str, chosen_option: str, reason_category: str) -> Dict[str, Any]:
        cand = self._human_feedback_engine.record_feedback_choice(session_id, chosen_option, reason_category)
        return cand.__dict__

    def execute_ai_review_protocol(self, contract_dict: Dict[str, Any]) -> Dict[str, Any]:
        contract = self._contract_validator.build_contract(
            incident_id=contract_dict.get("incident_id", "INC-RAW"),
            hypothesis=contract_dict.get("hypothesis", []),
            evidence=contract_dict.get("evidence", []),
            recommended_actions=contract_dict.get("recommended_actions", []),
            ai_noc_confidence=float(contract_dict.get("confidence", 0.96)),
            missing_evidence=contract_dict.get("missing_evidence", []),
        )
        report = self._review_protocol_engine.audit_contract(contract)
        div = self._confidence_divergence_evaluator.evaluate_divergence(
            ai_noc_confidence_pct=int(contract.ai_noc_confidence * 100),
            jarvis_review_confidence_pct=91,
        )
        feedback = self._audit_rejection_manager.process_audit_result(
            contract=contract,
            is_audit_pass=(report.overall_protocol_verdict == "APPROVED" and div.audit_status == "ACCEPT"),
        )

        return {
            "review_contract": contract.__dict__,
            "review_protocol_report": report.__dict__,
            "confidence_divergence": div.__dict__,
            "rejection_feedback": feedback.__dict__,
        }

    def get_ai_governance_dashboard(self) -> Dict[str, Any]:
        return self._ai_governance_dashboard_builder.build_dashboard().__dict__

    def update_runtime_policy(self, updates: Dict[str, Any]) -> Dict[str, Any]:
        return self._runtime_policy_engine.update_policy(updates).__dict__

    def arbitrate_disagreement(
        self, incident_id: str, ai_noc_claim: str = "Backup Job", jarvis_claim: str = "Memory Leak"
    ) -> Dict[str, Any]:
        return self._multi_agent_arbitration.arbitrate_disagreement(incident_id, ai_noc_claim, jarvis_claim).__dict__

    def get_knowledge_lineage(self, sop_id: str = "SOP-ORACLE-RAC-v3.2") -> Dict[str, Any]:
        return self._knowledge_lineage.get_lineage(sop_id).__dict__

    def get_digital_twin_state(self) -> Dict[str, Any]:
        return self._digital_twin_builder.build_state().__dict__

    def get_mission_queue(self) -> Dict[str, Any]:
        return self._mission_manager.get_mission_queue().__dict__

    def run_multi_agent_dialogue(self, incident_id: str, query_text: str) -> Dict[str, Any]:
        sess = self._multi_agent_engine.run_collaboration_dialogue(incident_id, query_text)
        return {
            "peer_agreement_pct": sess.peer_agreement_pct,
            "peer_verdict": sess.peer_verdict,
            "dialogue_turns": [t.__dict__ for t in sess.dialogue_turns],
        }

    def generate_operational_plan(self, target: str, action: str) -> Dict[str, Any]:
        return self._workflow_planner.generate_plan(target, action).__dict__

    def record_human_override(
        self, incident_id: str, chosen_option: str, default_ai_option: str, override_reason: str = "", reason: str = ""
    ) -> Dict[str, Any]:
        eff_reason = override_reason or reason or "Operator preference based on site context"
        entry = self._human_override_engine.record_override(
            incident_id=incident_id,
            chosen_option=chosen_option,
            default_ai_option=default_ai_option,
            override_reason=eff_reason,
        )
        return entry.__dict__

    def record_action_outcome(
        self, incident_id: str, action_name: str, outcome: str, reason: str = ""
    ) -> Dict[str, Any]:
        res = self._outcome_tracker.record_outcome(
            incident_id=incident_id, action_name=action_name, outcome=outcome, reason=reason
        )
        return res.__dict__

    def get_decision_history(self, action_query: str = "") -> List[Dict[str, Any]]:
        return self._decision_memory.query_similar_decisions(action_query)

    def get_failure_warnings(self, candidate_actions: List[str]) -> List[Dict[str, Any]]:
        return self._failure_tracker.check_failure_warnings(candidate_actions)

    def get_knowledge_review_list(self, status_filter: Optional[str] = None) -> List[Dict[str, Any]]:
        return self._review_engine.list_items(status_filter)

    def get_knowledge_review_detail(self, filename: str) -> Dict[str, Any]:
        return self._review_engine.get_item_detail(filename)

    def approve_knowledge_review(
        self, filename: str, reviewer: str = "Rama", approval_reason: str = "SOP validated"
    ) -> Dict[str, Any]:
        return self._review_engine.approve_item(filename, reviewer=reviewer, approval_reason=approval_reason)

    def reject_knowledge_review(self, filename: str, reason: str = "", reviewer: str = "Operator") -> bool:
        return self._review_engine.reject_item(filename, reason=reason, reviewer=reviewer)

    def edit_knowledge_review(self, filename: str, updated_content: str) -> bool:
        return self._review_engine.edit_item(filename, updated_content)

    def merge_knowledge_review(self, filenames: List[str], target_sop_title: str) -> str:
        return self._review_engine.merge_items(filenames, target_sop_title)

    def rollback_knowledge_review_version(self, filename: str, target_version: str) -> bool:
        return self._review_engine.rollback_version(filename, target_version)
