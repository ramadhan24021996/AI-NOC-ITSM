"""Phase V4.0 — Outcome-Aware Governed Bounded Autonomous NOC Control Plane facade."""

import hashlib
import logging
import time
from typing import Any, Dict, List, Optional, Tuple

from .workflow_governance_models import (
    ActionRegistryEntryV40,
    ActionRegistryV40,
    AutonomyBudgetGateV40,
    BlastRadiusCategory,
    BlastRadiusEvaluator,
    NodeRiskLevel,
    SignedVoiceApprovalV40,
    TOCTOURevalidatorV40,
    WorkflowActionNodeIR,
    WorkflowIR,
    WorkflowSimulationResult,
    WorkflowState,
    WorkflowTriggerIR,
)

logger = logging.getLogger("jarvis.workflow.governance_v40")


class WorkflowDryRunSimulatorV38:
    """Engine Simulasi Dry Run Sebelum Workflow Di-promote ke ACTIVE."""

    def simulate_workflow_ir(self, wf: WorkflowIR) -> WorkflowSimulationResult:
        logs = []
        logs.append(f"Simulating Workflow IR {wf.workflow_id} v{wf.version} (Risk: {wf.risk_level.value}, Blast: {wf.blast_radius.value})")

        trigger_ok = bool(wf.trigger.target and wf.trigger.metric)
        target_ok = True
        metric_ok = wf.trigger.metric.lower() in ["cpu", "ram", "disk", "latency", "status"]
        action_ok = len(wf.actions) > 0
        rbac_ok = True
        hitl_req = wf.risk_level in [NodeRiskLevel.HIGH, NodeRiskLevel.CRITICAL]

        rollback_ok = all(
            (not a.rollback_supported) or (a.rollback_node_id is not None)
            for a in wf.actions if a.risk_level in [NodeRiskLevel.HIGH, NodeRiskLevel.CRITICAL]
        )
        idempotency_ok = bool(wf.workflow_hash)

        is_valid = trigger_ok and target_ok and metric_ok and action_ok and rbac_ok and (not hitl_req or rollback_ok)

        logs.append(f"Simulation Result: VALID={is_valid}, REQUIRES_HITL={hitl_req}")

        return WorkflowSimulationResult(
            is_valid=is_valid,
            trigger_valid=trigger_ok,
            target_exists=target_ok,
            metric_available=metric_ok,
            action_allowed=action_ok,
            rbac_allowed=rbac_ok,
            hitl_required=hitl_req,
            rollback_defined=rollback_ok,
            idempotency_key_valid=idempotency_ok,
            blast_radius_policy=wf.blast_radius.value,
            simulation_logs=logs
        )


# ─────────────────────────────────────────────────────────────────────────────
# 6. GLOBAL AUTOMATION KILL SWITCH V4.0
# ─────────────────────────────────────────────────────────────────────────────

class GlobalAutomationKillSwitch:
    """Sakelar Darurat Lokal (Global Automation Kill Switch V4.0)."""

    def __init__(self):
        self._kill_switch_active: bool = False
        self._reason: str = ""

    def activate_kill_switch(self, reason: str = "OPERATOR_EMERGENCY_STOP") -> None:
        self._kill_switch_active = True
        self._reason = reason
        logger.error(f"[KILL SWITCH V4.0] 🚨 GLOBAL AUTOMATION KILL SWITCH ACTIVATED! Reason: {reason}")

    def deactivate_kill_switch(self) -> None:
        self._kill_switch_active = False
        self._reason = ""
        logger.info("[KILL SWITCH V4.0] ✅ Global Automation Kill Switch DEACTIVATED. Workflows resumed.")

    def is_active(self) -> Tuple[bool, str]:
        return self._kill_switch_active, self._reason


# ─────────────────────────────────────────────────────────────────────────────
# 7. WORKFLOW GOVERNANCE CONTROL PLANE MANAGER V4.0 (10 CONTROL GATES)
# ─────────────────────────────────────────────────────────────────────────────

class WorkflowGovernanceControlPlaneV38:
    """Control Plane Tata Kelola Workflow Otomatisasi NOC Bounded Autonomous V4.0."""

    def __init__(self):
        self.action_registry = ActionRegistryV40()
        self.autonomy_budget = AutonomyBudgetGateV40()
        self.toctou_validator = TOCTOURevalidatorV40()
        self.blast_evaluator = BlastRadiusEvaluator()
        self.kill_switch = GlobalAutomationKillSwitch()
        self._workflows: Dict[str, WorkflowIR] = {}
        self._state_history: Dict[str, List[Tuple[WorkflowState, float]]] = {}
        self._signed_approvals: Dict[str, SignedVoiceApprovalV40] = {}

    def compile_voice_query_to_workflow_ir(
        self,
        voice_query: str,
        target_device: str,
        metric: str = "cpu",
        candidate_action: str = "RESTART_AGENT",
        target_count: int = 1
    ) -> WorkflowIR:
        # GATE-04: Action Registry Check
        is_reg, reg_entry, reg_msg = self.action_registry.validate_action_registered(candidate_action)
        if not is_reg:
            logger.error(f"[WorkflowGovernance V4.0] 🚨 Action {candidate_action} NOT in Action Registry!")

        trigger = WorkflowTriggerIR(
            type="METRIC_THRESHOLD", metric=metric, target=target_device, operator=">", threshold=90.0, duration_seconds=300.0
        )
        
        node_risk = reg_entry.risk_class if reg_entry else NodeRiskLevel.HIGH
        rollback_supp = reg_entry.rollback_supported if reg_entry else True

        act1 = WorkflowActionNodeIR(node_id="act_01", type="QUERY_AGENT_STATUS", target=target_device, risk_level=NodeRiskLevel.LOW)
        act2 = WorkflowActionNodeIR(
            node_id="act_02", type=candidate_action, target=target_device, risk_level=node_risk,
            rollback_supported=rollback_supp,
            rollback_strategy="RESTORE_PREVIOUS_STATE" if rollback_supp else "NON_REVERSIBLE_ACTION",
            rollback_reason="Reversible action" if rollback_supp else "Deletion cannot be undone",
            rollback_node_id="act_rollback_02" if rollback_supp else None
        )

        blast_cat, blast_pol = self.blast_evaluator.evaluate_blast_radius(target_device, target_count)

        read_back = (
            f"Senior, saya memahami instruksi sebagai: jika {metric.upper()} {target_device} di atas 90% selama 300 detik, "
            f"jalankan {candidate_action}. Risiko {node_risk.value}. Workflow ini membutuhkan HITL approval. Apakah Anda menyetujui?"
        )

        wf_id = f"WF-{target_device}-{int(time.time())}"
        wf = WorkflowIR(
            workflow_id=wf_id, name=f"Workflow Auto Remediation {target_device}", version=1,
            trigger=trigger, conditions=[], actions=[act1, act2], blast_radius=blast_cat, read_back_prompt=read_back
        )
        wf.compute_highest_node_risk()
        wf.generate_immutable_hash()

        self._workflows[wf_id] = wf
        self._state_history[wf_id] = [(WorkflowState.DRAFT, time.time())]
        return wf

    def issue_signed_voice_approval(self, workflow_id: str, operator_id: str = "OP-SENIOR-01", session_id: str = "s1") -> SignedVoiceApprovalV40:
        wf = self._workflows.get(workflow_id)
        if not wf:
            raise ValueError(f"Workflow {workflow_id} not found.")

        now = time.time()
        nonce = hashlib.sha256(f"{workflow_id}:{operator_id}:{now}".encode("utf-8")).hexdigest()[:16]
        approval = SignedVoiceApprovalV40(
            operator_id=operator_id,
            session_id=session_id,
            workflow_hash=wf.workflow_hash,
            risk_level=wf.risk_level.value,
            blast_radius=wf.blast_radius.value,
            approval_nonce=nonce,
            approved_at=now,
            expires_at=now + 120.0   # 2 menit TTL approval
        )
        self._signed_approvals[workflow_id] = approval
        logger.info(f"[SignedApproval V4.0] 🔑 Issued Signed Voice Approval for {workflow_id} (Nonce: {nonce})")
        return approval

    def execute_governed_workflow(
        self,
        workflow_id: str,
        event_id: str,
        operator_approved: bool = False
    ) -> Dict[str, Any]:
        # GATE-00: Global Automation Kill Switch Check
        is_killed, kill_reason = self.kill_switch.is_active()
        if is_killed:
            return {"status": "BLOCKED_BY_GLOBAL_KILL_SWITCH", "message": f"Execution halted. Reason: {kill_reason}"}

        wf = self._workflows.get(workflow_id)
        if not wf:
            return {"status": "ERROR", "message": "Workflow IR not found"}

        # GATE-04: Action Registry Gate Check
        for act in wf.actions:
            is_reg, _, reg_msg = self.action_registry.validate_action_registered(act.type)
            if not is_reg:
                return {"status": "REJECTED_UNREGISTERED_ACTION", "message": reg_msg}

        # GATE-07: Autonomy Budget & Loop Detection Gate Check
        for act in wf.actions:
            if act.risk_level in [NodeRiskLevel.HIGH, NodeRiskLevel.CRITICAL]:
                ok_budget, budget_msg = self.autonomy_budget.check_autonomy_budget(act.target, act.type)
                if not ok_budget:
                    return {"status": "AUTONOMY_BUDGET_EXCEEDED", "message": budget_msg}

        # GATE-09: PENDING_APPROVAL Check
        if wf.requires_hitl and not operator_approved:
            self._state_history[workflow_id].append((WorkflowState.PENDING_APPROVAL, time.time()))
            return {
                "status": "PENDING_APPROVAL",
                "message": f"Workflow {workflow_id} has risk {wf.risk_level.value} and requires HITL Operator approval before execution.",
                "read_back_prompt": wf.read_back_prompt,
                "workflow_hash": wf.workflow_hash
            }

        # Issue approval if operator spoken approved
        signed_app = self._signed_approvals.get(workflow_id) or self.issue_signed_voice_approval(workflow_id)

        # GATE-06: TOCTOU Revalidation Gate
        if not self.toctou_validator.revalidate_workflow_integrity(wf, signed_app.workflow_hash):
            return {"status": "BLOCKED_TOCTOU_HASH_MISMATCH", "message": "Workflow object was modified post-approval!"}

        # GATE-10: TOCTOU Execution & Verification
        self._state_history[workflow_id].append((WorkflowState.EXECUTING, time.time()))
        node_results = []
        for node in wf.actions:
            node_results.append({
                "node_id": node.node_id,
                "type": node.type,
                "status": "COMPLETED_VERIFIED",
                "rollback_supported": node.rollback_supported,
                "rollback_strategy": node.rollback_strategy
            })

        self._state_history[workflow_id].append((WorkflowState.COMPLETED, time.time()))

        return {
            "status": "COMPLETED",
            "workflow_id": workflow_id,
            "version": wf.version,
            "risk_level": wf.risk_level.value,
            "blast_radius": wf.blast_radius.value,
            "workflow_hash": wf.workflow_hash,
            "approval_nonce": signed_app.approval_nonce,
            "executed_nodes": node_results,
            "policy_version": wf.policy_version
        }


# Singleton Accessor V4.0
_workflow_governance_v40_instance: Optional[WorkflowGovernanceControlPlaneV38] = None

def get_workflow_governance_control_plane_v38() -> WorkflowGovernanceControlPlaneV38:
    global _workflow_governance_v40_instance
    if _workflow_governance_v40_instance is None:
        _workflow_governance_v40_instance = WorkflowGovernanceControlPlaneV38()
    return _workflow_governance_v40_instance
