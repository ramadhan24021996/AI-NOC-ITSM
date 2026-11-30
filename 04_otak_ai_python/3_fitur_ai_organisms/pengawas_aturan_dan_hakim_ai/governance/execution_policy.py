"""Governance execution policy modes, matrix, circuit breaker, and blast radius evaluator."""

import logging
import os
from enum import Enum

from shared.circuit_breaker import CircuitBreaker

logger = logging.getLogger("GovernanceOrchestrator")

agent_circuit_breaker = CircuitBreaker(failure_threshold=3, recovery_timeout_sec=30)


class ExecutionMode(Enum):
    ADVISORY = "Advisory"
    HITL = "HITL"
    AUTONOMOUS = "Autonomous"

class PolicyActionAction(Enum):
    AUTO = "Auto"
    APPROVAL = "Approval"
    DENY = "Deny"

# Fallback matrix if the action is not matched perfectly.
# Any unrecognized action will fall back to APPROVAL in HITL/Autonomous, and DENY in Advisory.
POLICY_MATRIX = {
    "NOTIFY": {ExecutionMode.ADVISORY: PolicyActionAction.AUTO, ExecutionMode.HITL: PolicyActionAction.AUTO, ExecutionMode.AUTONOMOUS: PolicyActionAction.AUTO},
    "TICKET": {ExecutionMode.ADVISORY: PolicyActionAction.AUTO, ExecutionMode.HITL: PolicyActionAction.AUTO, ExecutionMode.AUTONOMOUS: PolicyActionAction.AUTO},
    "RESTART AGENT": {ExecutionMode.ADVISORY: PolicyActionAction.DENY, ExecutionMode.HITL: PolicyActionAction.APPROVAL, ExecutionMode.AUTONOMOUS: PolicyActionAction.AUTO},
    "RESTART SERVICE": {ExecutionMode.ADVISORY: PolicyActionAction.DENY, ExecutionMode.HITL: PolicyActionAction.APPROVAL, ExecutionMode.AUTONOMOUS: PolicyActionAction.APPROVAL},
    "DB MIGRATION": {ExecutionMode.ADVISORY: PolicyActionAction.DENY, ExecutionMode.HITL: PolicyActionAction.APPROVAL, ExecutionMode.AUTONOMOUS: PolicyActionAction.DENY},
    "FIREWALL CHANGE": {ExecutionMode.ADVISORY: PolicyActionAction.DENY, ExecutionMode.HITL: PolicyActionAction.APPROVAL, ExecutionMode.AUTONOMOUS: PolicyActionAction.DENY},
}

DISRUPTIVE_ACTION_KEYWORDS = (
    "RESTART", "REBOOT", "STOP", "KILL", "FLUSH", "CLEAR",
    "FIREWALL", "UPGRADE", "PATCH", "MIGRATE", "DISCONNECT", "ISOLATE", "RESET"
)

CRITICAL_INFRASTRUCTURE_KEYWORDS = (
    "pos", "gateway", "router", "switch", "server", "db", "core", "dns", "auth"
)

def evaluate_downstream_blast_radius(
    conn, target_host: str, action_name: str, hour: int | None = None
) -> dict:
    """
    Evaluates downstream blast radius of executing an action on target_host.
    Checks device_dependencies where depends_on = target_host.
    If the action is disruptive and disrupts >= 3 downstream hosts or >= 1 critical host during peak hours,
    demands HITL downgrade to protect business continuity.
    """
    result = {
        "target_host": target_host,
        "action_name": action_name,
        "downstream_count": 0,
        "critical_children": [],
        "dependent_hosts": [],
        "is_disruptive_action": False,
        "risk_downgrade_required": False,
        "reason": ""
    }
    if not target_host:
        return result

    act_upper = (action_name or "").upper()
    is_disruptive = any(kw in act_upper for kw in DISRUPTIVE_ACTION_KEYWORDS)
    result["is_disruptive_action"] = is_disruptive

    if not is_disruptive or not conn:
        return result

    try:
        with conn.cursor() as cur:
            cur.execute("""
                SELECT pc_name, dep_type, criticality
                FROM device_dependencies
                WHERE LOWER(depends_on) = LOWER(%s)
                ORDER BY criticality DESC, pc_name ASC
                LIMIT 50
            """, (target_host,))
            rows = cur.fetchall()
            
            dependent_hosts = []
            critical_children = []
            for row in rows:
                child_pc = str(row[0])
                crit = str(row[2] or "MEDIUM").upper()
                dependent_hosts.append(child_pc)
                child_lower = child_pc.lower()
                if crit in ("CRITICAL", "HIGH") or any(kw in child_lower for kw in CRITICAL_INFRASTRUCTURE_KEYWORDS):
                    critical_children.append(child_pc)

            downstream_count = len(dependent_hosts)
            result["downstream_count"] = downstream_count
            result["dependent_hosts"] = dependent_hosts
            result["critical_children"] = critical_children

            # Evaluate Peak Hour (08:00 - 21:00)
            is_peak = True
            if hour is not None:
                is_peak = (8 <= hour <= 21)

            # Downgrade condition 1: >= 3 downstream dependent hosts
            if downstream_count >= 3:
                result["risk_downgrade_required"] = True
                result["reason"] = (
                    f"Downstream Blast Radius Risk: Action '{action_name}' on '{target_host}' "
                    f"will disrupt {downstream_count} dependent hosts ({', '.join(dependent_hosts[:5])})"
                )
            # Downgrade condition 2: Critical child node during peak hours
            elif len(critical_children) >= 1 and is_peak:
                result["risk_downgrade_required"] = True
                result["reason"] = (
                    f"Downstream Blast Radius Peak Hour Risk: Action '{action_name}' on '{target_host}' "
                    f"affects critical infrastructure {critical_children} during business hours (hour={hour})"
                )
            # Downgrade condition 3: Multiple critical children even off-peak
            elif len(critical_children) >= 2:
                result["risk_downgrade_required"] = True
                result["reason"] = (
                    f"Downstream Blast Radius High Severity Risk: Action '{action_name}' on '{target_host}' "
                    f"affects multiple critical downstream nodes {critical_children}"
                )
    except Exception as err:
        logger.warning(f"[BLAST RADIUS EVALUATOR] Error evaluating downstream impact for {target_host}: {err}")
        try:
            conn.rollback()
        except Exception:
            pass

    return result

def get_policy_decision(action_name: str, mode: ExecutionMode) -> PolicyActionAction:
    action_upper = action_name.upper()
    for key, matrix in POLICY_MATRIX.items():
        if key in action_upper:
            return matrix[mode]
    # Default Fallback for unknown actions: DENY for Advisory, APPROVAL for HITL/Autonomous
    if mode == ExecutionMode.ADVISORY:
        return PolicyActionAction.DENY
    return PolicyActionAction.APPROVAL
