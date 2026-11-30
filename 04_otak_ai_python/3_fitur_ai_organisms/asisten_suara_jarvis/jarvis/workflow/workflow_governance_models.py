"""Workflow IR models, risk levels, registry, autonomy budget, and TOCTOU gates V4.0."""

import hashlib
import json
import logging
import time
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger("jarvis.workflow.governance_v40")


class WorkflowState(str, Enum):
    DRAFT            = "DRAFT"
    VALIDATING       = "VALIDATING"
    SIMULATING       = "SIMULATING"
    PENDING_APPROVAL = "PENDING_APPROVAL"
    APPROVED         = "APPROVED"
    ACTIVE           = "ACTIVE"
    TRIGGERED        = "TRIGGERED"
    EXECUTING        = "EXECUTING"
    VERIFYING        = "VERIFYING"
    COMPLETED        = "COMPLETED"
    # Terminal & Error States
    REJECTED         = "REJECTED"
    CANCELLED        = "CANCELLED"
    EXPIRED          = "EXPIRED"
    TIMEOUT          = "TIMEOUT"
    FAILED           = "FAILED"
    ROLLBACK         = "ROLLBACK"
    DLQ              = "DLQ"


class NodeRiskLevel(str, Enum):
    LOW      = "LOW"        # e.g., Query CPU, Telegram Notification
    MEDIUM   = "MEDIUM"     # e.g., Flush Cache, Clear Temp
    HIGH     = "HIGH"       # e.g., Restart Agent, Service Restart
    CRITICAL = "CRITICAL"   # e.g., Change Router Config, Non-rollbackable Actions


class BlastRadiusCategory(str, Enum):
    SINGLE_ENDPOINT          = "SINGLE_ENDPOINT"           # 1 device -> Normal HITL
    ELEVATED_CLUSTER         = "ELEVATED_CLUSTER"          # 2-5 devices -> Elevated HITL
    SENIOR_APPROVAL_CLUSTER  = "SENIOR_APPROVAL_CLUSTER"   # >5 devices -> Senior Approval
    DUAL_APPROVAL_CORE       = "DUAL_APPROVAL_CORE"        # Network Core / Prod DB -> Dual Approval
    BLOCK_MASS_REMEDIATION   = "BLOCK_MASS_REMEDIATION"    # Mass Remediation -> Blocked unless Emergency Policy


@dataclass
class WorkflowTriggerIR:
    type: str                     # "METRIC_THRESHOLD" | "SCHEDULE" | "EVENT"
    metric: str                   # "cpu"
    target: str                   # "PC-STORE-01"
    operator: str                 # ">"
    threshold: float              # 90.0
    duration_seconds: float = 300.0


@dataclass
class WorkflowActionNodeIR:
    node_id: str
    type: str                     # "QUERY_AGENT_STATUS" | "TELEGRAM_NOTIFY" | "RESTART_AGENT" | "CHANGE_ROUTER_CONFIG"
    target: str                   # "PC-STORE-01"
    risk_level: NodeRiskLevel = NodeRiskLevel.LOW
    parameters: Dict[str, Any] = field(default_factory=dict)
    rollback_supported: bool = True
    rollback_strategy: str = "RESTORE_PREVIOUS_STATE"
    rollback_reason: str = "Reversible action"
    rollback_node_id: Optional[str] = None
    timeout_seconds: float = 60.0


@dataclass
class WorkflowIR:
    workflow_id: str
    name: str
    version: int
    trigger: WorkflowTriggerIR
    conditions: List[Dict[str, Any]]
    actions: List[WorkflowActionNodeIR]
    risk_level: NodeRiskLevel = NodeRiskLevel.LOW
    blast_radius: BlastRadiusCategory = BlastRadiusCategory.SINGLE_ENDPOINT
    requires_hitl: bool = False
    read_back_prompt: str = ""
    created_by: str = "JARVIS_VOICE_COMPILER"
    approved_by: Optional[str] = None
    policy_version: str = "4.0.0"
    workflow_hash: str = ""

    def compute_highest_node_risk(self) -> NodeRiskLevel:
        highest = NodeRiskLevel.LOW
        risk_priority = {NodeRiskLevel.LOW: 1, NodeRiskLevel.MEDIUM: 2, NodeRiskLevel.HIGH: 3, NodeRiskLevel.CRITICAL: 4}
        for act in self.actions:
            if not act.rollback_supported:
                act.risk_level = NodeRiskLevel.CRITICAL
                act.rollback_strategy = "NON_REVERSIBLE_ACTION"
                logger.warning(f"[WorkflowIR V4.0] Action node {act.node_id} ({act.type}) has rollback_supported=False -> Escalated to CRITICAL")

            if risk_priority[act.risk_level] > risk_priority[highest]:
                highest = act.risk_level

        self.risk_level = highest
        self.requires_hitl = highest in [NodeRiskLevel.HIGH, NodeRiskLevel.CRITICAL]
        return highest

    def generate_immutable_hash(self) -> str:
        payload = {
            "id": self.workflow_id,
            "version": self.version,
            "trigger": self.trigger.__dict__,
            "actions": [a.__dict__ for a in self.actions],
            "risk": self.risk_level.value,
            "blast_radius": self.blast_radius.value,
            "policy": self.policy_version
        }
        self.workflow_hash = hashlib.sha256(json.dumps(payload, sort_keys=True).encode("utf-8")).hexdigest()
        return self.workflow_hash


@dataclass
class SignedVoiceApprovalV40:
    operator_id: str
    session_id: str
    workflow_hash: str
    risk_level: str
    blast_radius: str
    approval_nonce: str
    approved_at: float
    expires_at: float
    approval_method: str = "VOICE"
    decision: str = "APPROVED"


@dataclass
class ActionRegistryEntryV40:
    action_type: str
    allowed_roles: List[str]
    target_types: List[str]
    risk_class: NodeRiskLevel
    rollback_supported: bool
    blast_radius_limit: BlastRadiusCategory
    cooldown_seconds: float = 300.0
    max_frequency_per_hour: int = 2
    requires_hitl: bool = True


# ─────────────────────────────────────────────────────────────────────────────
# 2. GATE-04: ACTION REGISTRY GATE V4.0
# ─────────────────────────────────────────────────────────────────────────────

class ActionRegistryV40:
    """Action Registry Gate (GATE-04). Mencegah LLM menciptakan tindakan baru di luar pendaftaran."""

    def __init__(self):
        self._registry: Dict[str, ActionRegistryEntryV40] = {
            "QUERY_AGENT_STATUS": ActionRegistryEntryV40("QUERY_AGENT_STATUS", ["NOC_OPERATOR", "NOC_SENIOR"], ["ENDPOINT_PC", "SERVER_NODE"], NodeRiskLevel.LOW, True, BlastRadiusCategory.SINGLE_ENDPOINT, 0.0, 100, False),
            "RESTART_AGENT": ActionRegistryEntryV40("RESTART_AGENT", ["NOC_OPERATOR", "NOC_SENIOR"], ["ENDPOINT_PC", "SERVER_NODE"], NodeRiskLevel.HIGH, True, BlastRadiusCategory.ELEVATED_CLUSTER, 300.0, 2, True),
            "FLUSH_SPOOLER": ActionRegistryEntryV40("FLUSH_SPOOLER", ["NOC_OPERATOR", "NOC_SENIOR"], ["ENDPOINT_PC", "PRINTER_NODE"], NodeRiskLevel.HIGH, True, BlastRadiusCategory.SINGLE_ENDPOINT, 300.0, 2, True),
            "CHANGE_ROUTER_CONFIG": ActionRegistryEntryV40("CHANGE_ROUTER_CONFIG", ["NOC_SENIOR"], ["ROUTER_NODE"], NodeRiskLevel.CRITICAL, False, BlastRadiusCategory.DUAL_APPROVAL_CORE, 3600.0, 1, True)
        }

    def validate_action_registered(self, action_type: str) -> Tuple[bool, Optional[ActionRegistryEntryV40], str]:
        if action_type not in self._registry:
            return False, None, f"Tindakan '{action_type}' tidak terdaftar dalam Action Registry V4.0 dan tidak dapat dieksekusi."
        return True, self._registry[action_type], "Action validated in registry."


# ─────────────────────────────────────────────────────────────────────────────
# 3. GATE-07: AUTONOMY BUDGET & LOOP DETECTION GATE V4.0
# ─────────────────────────────────────────────────────────────────────────────

class AutonomyBudgetGateV40:
    """Autonomy Budget & Remediation Loop Protection Gate (GATE-07)."""

    def __init__(self, max_attempts_per_hour: int = 2):
        self.max_attempts = max_attempts_per_hour
        self._attempts: Dict[str, List[float]] = {}

    def check_autonomy_budget(self, device: str, action: str) -> Tuple[bool, str]:
        now = time.time()
        key = f"{device}:{action}"
        if key not in self._attempts:
            self._attempts[key] = []

        self._attempts[key] = [t for t in self._attempts[key] if now - t <= 3600.0]

        if len(self._attempts[key]) >= self.max_attempts:
            narrative = (
                f"Senior, tindakan {action} pada {device} telah berulang {len(self._attempts[key])} kali "
                f"tanpa menghasilkan stabilitas persisten. Saya menghentikan loop remediation otonom dan meminta investigasi diagnostik."
            )
            logger.error(f"[AutonomyBudget V4.0] 🚨 LOOP DETECTED on {key}: {narrative}")
            return False, narrative

        self._attempts[key].append(now)
        return True, "Autonomy budget within limits."


# ─────────────────────────────────────────────────────────────────────────────
# 4. GATE-06: TOCTOU REVALIDATION GATE V4.0
# ─────────────────────────────────────────────────────────────────────────────

class TOCTOURevalidatorV40:
    """TOCTOU Revalidation Gate (GATE-06). Mencegah Time-of-Check vs Time-of-Use vulnerability."""

    def revalidate_workflow_integrity(self, current_wf: WorkflowIR, approved_hash: str) -> bool:
        recomputed_hash = current_wf.generate_immutable_hash()
        if recomputed_hash != approved_hash:
            logger.error(f"[TOCTOU V4.0] 🚨 TOCTOU HASH MISMATCH! Approved: {approved_hash[:12]}, Recomputed: {recomputed_hash[:12]}")
            return False
        return True


# ─────────────────────────────────────────────────────────────────────────────
# 5. BLAST RADIUS EVALUATOR V4.0
# ─────────────────────────────────────────────────────────────────────────────

class BlastRadiusEvaluator:
    """Evaluator Dampak Multi-Vector (Direct + Dependency Radius)."""

    def evaluate_blast_radius(self, target: str, target_count: int = 1) -> Tuple[BlastRadiusCategory, str]:
        t_lower = target.lower()
        if "core" in t_lower or "router_gw" in t_lower or "prod_db" in t_lower:
            return BlastRadiusCategory.DUAL_APPROVAL_CORE, "DUAL_SENIOR_APPROVAL_REQUIRED"

        if target_count > 10:
            return BlastRadiusCategory.BLOCK_MASS_REMEDIATION, "MASS_REMEDIATION_BLOCKED_BY_POLICY"
        elif target_count > 5:
            return BlastRadiusCategory.SENIOR_APPROVAL_CLUSTER, "MANDATORY_SENIOR_APPROVAL"
        elif target_count >= 2:
            return BlastRadiusCategory.ELEVATED_CLUSTER, "ELEVATED_HITL_REQUIRED"
        else:
            return BlastRadiusCategory.SINGLE_ENDPOINT, "SINGLE_HITL_REQUIRED"


@dataclass
class WorkflowSimulationResult:
    is_valid: bool
    trigger_valid: bool
    target_exists: bool
    metric_available: bool
    action_allowed: bool
    rbac_allowed: bool
    hitl_required: bool
    rollback_defined: bool
    idempotency_key_valid: bool
    blast_radius_policy: str
    simulation_logs: List[str] = field(default_factory=list)
