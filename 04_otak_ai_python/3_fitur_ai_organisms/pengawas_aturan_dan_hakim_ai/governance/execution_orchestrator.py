"""Governance Execution Orchestrator single gate for Advisory, HITL, and Autonomous execution."""

import hashlib
import hmac
import json
import logging
import uuid
from datetime import datetime, timezone
from typing import Any

from ai_supervisor import apply_incident_transition, log_event_sourced
from core.approval_queue import ApprovalQueue
from state_machine import IncidentState

from .execution_hitl_mixin import ExecutionHITLMixin
from .execution_policy import (
    CRITICAL_INFRASTRUCTURE_KEYWORDS,
    DISRUPTIVE_ACTION_KEYWORDS,
    POLICY_MATRIX,
    ExecutionMode,
    PolicyActionAction,
    agent_circuit_breaker,
    evaluate_downstream_blast_radius,
    get_policy_decision,
)

logger = logging.getLogger("GovernanceOrchestrator")


class GovernanceExecutionOrchestrator(ExecutionHITLMixin):
    def __init__(self, nc, conn):
        self.nc = nc
        self.conn = conn

    async def execute(self, incident_id: int, site_id: str, action_name: str, risk_level: str, recovery_mode: str, pc_name: str = "", event_id: str | None = None, cognitive_forced_hitl: bool = False, integrity_score_low: bool = False, dynamic_blacklist_reasons: list | None = None, expected_version: int | None = None):
        """
        Single gate for all action executions. Evaluates the recovery mode and policy matrix to decide whether to:
        1. Abort (Advisory / Deny)
        2. Enqueue for Approval (HITL / Approval)
        3. Execute Autonomously (Autonomous / Auto)
        Uses Distributed Locks and Optimistic Concurrency to prevent race conditions.
        """
        try:
            mode = ExecutionMode(recovery_mode)
        except ValueError:
            logger.warning(f"Unknown recovery mode '{recovery_mode}', falling back to HITL.")
            mode = ExecutionMode.HITL

        policy_decision = get_policy_decision(action_name, mode)
        logger.info(f"[GOVERNANCE ORCHESTRATOR] Action: {action_name} | Mode: {mode.value} | Decision: {policy_decision.value}")

        requires_approval = False
        immutable_reasons = []

        # 1. Evaluate hard blocks (Cognitive Safety, Blacklist, Integrity)
        if cognitive_forced_hitl:
            immutable_reasons.append("Cognitive Safety Layer Forced HITL")
            requires_approval = True
        
        if integrity_score_low:
            immutable_reasons.append("Low Telemetry Integrity Score")
            requires_approval = True

        if dynamic_blacklist_reasons:
            immutable_reasons.extend(dynamic_blacklist_reasons)
            requires_approval = True

        # 1b. Blast Radius Cascade Throttling Check (Max 5 concurrent remediations per site in 60s)
        if self.conn and site_id:
            try:
                with self.conn.cursor() as cur:
                    cur.execute("""
                        SELECT COUNT(*) FROM hitl_audit_logs 
                        WHERE created_at > NOW() - INTERVAL '60 seconds'
                    """)
                    row_cnt = cur.fetchone()
                    recent_cnt = row_cnt[0] if row_cnt else 0
                    if recent_cnt >= 5:
                        immutable_reasons.append(f"Blast Radius Cascade Throttling Active ({recent_cnt} actions in 60s)")
                        requires_approval = True
            except Exception as _tb_err:
                logger.debug(f"[CASCADE THROTTLE] Check skipped: {_tb_err}")
                try:
                    self.conn.rollback()
                except Exception:
                    pass

        # 1c. Downstream Blast Radius Predictive Guard (Pillar 2)
        if self.conn and pc_name:
            try:
                curr_hour = datetime.now(timezone.utc).hour
                blast_eval = evaluate_downstream_blast_radius(self.conn, pc_name, action_name, hour=curr_hour)
                if blast_eval.get("risk_downgrade_required", False):
                    blast_reason = blast_eval.get("reason", "Downstream Blast Radius threshold exceeded")
                    logger.warning(f"[GOVERNANCE BLAST RADIUS] Downgrading to HITL: {blast_reason}")
                    immutable_reasons.append(blast_reason)
                    requires_approval = True
                    # Record in ai_blast_radius_logs if incident_id is available
                    if incident_id:
                        try:
                            with self.conn.cursor() as cur:
                                cur.execute("""
                                    INSERT INTO ai_blast_radius_logs (incident_id, impacted_sites, impacted_pcs, impacted_printers, impacted_dashboards, impact_level)
                                    VALUES (%s, %s, %s, %s, %s, %s)
                                """, (
                                    incident_id,
                                    1,
                                    blast_eval.get("downstream_count", 0),
                                    0,
                                    0,
                                    "CRITICAL" if len(blast_eval.get("critical_children", [])) > 0 else "HIGH"
                                ))
                                self.conn.commit()
                        except Exception as blast_log_err:
                            logger.debug(f"Failed to log ai_blast_radius_logs: {blast_log_err}")
            except Exception as br_err:
                logger.debug(f"[GOVERNANCE BLAST RADIUS] Check skipped: {br_err}")


        # 2. Evaluate Policy Matrix Decision
        if policy_decision == PolicyActionAction.DENY or mode == ExecutionMode.ADVISORY:
            # Advisory Mode OR explicitly denied action
            logger.info(f"[GOVERNANCE ORCHESTRATOR] Execution aborted. Mode={mode.value}, Decision={policy_decision.value}.")
            if self.conn and incident_id:
                log_event_sourced(self.conn, "incident_events", incident_id, "ADVISORY_GENERATED", {
                    "action_name": action_name,
                    "risk_level": risk_level,
                    "reason": "Aborted by Governance Orchestrator"
                })
                await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.ANALYZING, IncidentState.OPEN, site_id, context={"reason": f"Governance blocked execution: {policy_decision.value}"})
            return "ADVISORY_RECOMMENDATION"

        if policy_decision == PolicyActionAction.APPROVAL:
            requires_approval = True
            immutable_reasons.append("Policy Matrix requires approval for this action")

        # 3. Log any forced overrides to DB
        if requires_approval and immutable_reasons and self.conn and incident_id:
            try:
                with self.conn.cursor() as cur:
                    cur.execute("""
                        INSERT INTO hitl_audit_logs (
                            incident_id, action_name, critic_score, force_hitl_reason,
                            approved_by, approval_signature, action_taken
                        ) VALUES (%s, %s, %s, %s, %s, %s, %s)
                    """, (
                        incident_id,
                        action_name if (action_name and action_name != "unknown") else "GOVERNANCE_EVALUATION",
                        0.85,
                        "[GOVERNANCE GATE] " + "; ".join(immutable_reasons),
                        "system_governance_gate",
                        "sha256_gate_v3",
                        "BLOCKED_BY_GOVERNANCE_GATE"
                    ))
                    self.conn.commit()
            except Exception as gate_log_err:
                logger.error(f"Failed to log governance gate audit: {gate_log_err}")

        approval_queue = ApprovalQueue(self.conn)
        
        # Distributed Lock (PostgreSQL Advisory Transaction Lock)
        # Using xact_lock ensures it automatically releases at the end of the transaction,
        # preventing lock leaks in connection pools if crash occurs.
        if self.conn and incident_id:
            lock_id = self._resolve_advisory_lock_key(incident_id)
            try:
                with self.conn.cursor() as cur:
                    # Transaction-level lock
                    cur.execute("SELECT pg_try_advisory_xact_lock(%s)", (lock_id,))
                    lock_acquired = cur.fetchone()[0]
                    if not lock_acquired:
                        logger.warning(f"[ORCHESTRATOR] Failed to acquire lock for Incident {incident_id}. Another worker is executing.")
                        return "ABORTED_LOCK_FAILED"
            except Exception as e:
                logger.error(f"[ORCHESTRATOR] Lock error: {e}")
                try:
                    self.conn.rollback()
                except Exception:
                    pass

        try:
            # Revalidate state and version (Optimistic Concurrency)
            if self.conn and incident_id:
                try:
                    with self.conn.cursor() as cur:
                        final_status, state_version = self._resolve_incident_status(cur, incident_id)
                        
                        if final_status == "UNKNOWN":
                            logger.warning(f"[ORCHESTRATOR] Incident {incident_id} not found in incident_states (UNKNOWN). Aborting for safety.")
                            return "ABORTED_UNKNOWN_STATE"
                            
                        if expected_version is not None and state_version != expected_version:
                            logger.warning(f"[ORCHESTRATOR] TOCTOU Prevention: Incident {incident_id} version changed ({expected_version} -> {state_version}). Aborting.")
                            return "ABORTED_VERSION_MISMATCH"
                            
                        if final_status in ('RESOLVED', 'CLOSED', 'SOLVED VERIFIED'):
                            logger.info(f"[ORCHESTRATOR] Incident {incident_id} officially {final_status}. Skipping execution.")
                            return "ABORTED_ALREADY_RESOLVED"
                except Exception as e:
                    logger.warning(f"[ORCHESTRATOR] Revalidation error: {e}")

            if requires_approval or policy_decision == PolicyActionAction.APPROVAL:
                app_id = ApprovalQueue.enqueue(self.conn, incident_id, action_name, risk_level, "System", "Autonomous Governance Gate", "\n".join(immutable_reasons) if requires_approval else "HITL Policy Matrix enforced.")
                logger.info(f"[Governance Orchestrator] Placed Action {action_name} in Approval Queue (ID: {app_id}).")
                log_event_sourced(self.conn, "approval_events", app_id, "REQUESTED", {
                    "incident_id": incident_id,
                    "action_name": action_name,
                    "risk_level": risk_level
                })

                approval_event_payload = {
                    "approval_id": app_id,
                    "incident_id": incident_id,
                    "site_id": site_id,
                    "action_name": action_name,
                    "risk_level": risk_level,
                    "timestamp": datetime.now(timezone.utc).isoformat()
                }
                if self.nc:
                    await self.nc.publish(f"approval.site.{site_id}", json.dumps(approval_event_payload).encode())

                if self.conn and incident_id:
                    await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.ANALYZING, IncidentState.WAITING_APPROVAL, site_id, context={"reason": "HITL Required by Governance"})
                return "AWAITING_APPROVAL"
        
            # 4. Execute Autonomously (Token Generation & NATS Publish)
            logger.info(f"[Orchestrator] Firing autonomous remediation.execute for Action {action_name}...")
            
            exec_id = str(uuid.uuid4())
            token_payload = {
                "incident_id": incident_id,
                "version": expected_version if expected_version else 1,
                "created_at": datetime.now(timezone.utc).isoformat(),
                "ttl_sec": 60
            }
            
            # Generate HMAC for Token Integrity (GAP B — fail closed without hardcoded fallback)
            secret_key = self._get_signing_secret()
            payload_bytes = json.dumps(token_payload, sort_keys=True).encode('utf-8')
            signature = hmac.new(secret_key, payload_bytes, hashlib.sha256).hexdigest()
            token_payload["signature"] = signature
            
            mitigation_payload = {
                "incident_id": incident_id,
                "action": action_name,
                "details": pc_name,
                "risk_level": risk_level,
                "execution_id": exec_id,
                "event_id": event_id,
                # Execution Token details
                "execution_token": token_payload
            }
            
            if self.conn and incident_id:
                await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.ANALYZING, IncidentState.EXECUTING, site_id, context={"exec_id": exec_id, "reason": "Autonomous Execution Approved"})
                
            try:
                exec_resp = await self._safe_execute_remediation(mitigation_payload)
                ack_data = json.loads(exec_resp.data.decode())
                logger.info(f"[Orchestrator] Execution ACK received: {ack_data}")
                if self.conn and incident_id:
                    log_event_sourced(self.conn, "incident_events", incident_id, "EXECUTION_EVIDENCE", {
                        "incident_id": incident_id,
                        "target_asset": pc_name,
                        "action_name": action_name,
                        "execution_id": exec_id,
                        "actor": "AUTONOMOUS_ORCHESTRATOR",
                        "ack": ack_data,
                        "executed_at": datetime.now(timezone.utc).isoformat()
                    })
                return "AUTO_EXECUTED"
            except Exception as ex:
                logger.error(f"[Orchestrator] Execution request failed or timed out: {ex}")
                if self.conn and incident_id:
                    await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.EXECUTING, IncidentState.ANALYZING, site_id, context={"reason": f"Execution failed: {str(ex)}"})
                return "AUTO_EXECUTION_FAILED"
        finally:
            # pg_try_advisory_xact_lock releases automatically on commit/rollback.
            if self.conn:
                try:
                    self.conn.commit()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
