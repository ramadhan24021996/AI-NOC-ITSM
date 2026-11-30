"""Lock helpers, status resolution, and HITL decision handling mixin."""

import asyncio
import hashlib
import hmac
import json
import logging
import os
import uuid
from datetime import datetime, timezone
from typing import Any

from ai_supervisor import apply_incident_transition, log_event_sourced
from core.approval_queue import ApprovalQueue
from shared.circuit_breaker import retry_with_backoff, with_circuit_breaker
from state_machine import IncidentState

from .execution_policy import agent_circuit_breaker

logger = logging.getLogger("GovernanceOrchestrator")


class ExecutionHITLMixin:
    """Provides advisory lock keys, token signing, NATS transport, and human approval handling."""

    @staticmethod
    def _get_signing_secret() -> bytes:
        key = os.getenv("OSI_SECURITY_KEY", "").strip()
        if not key:
            raise RuntimeError("OSI_SECURITY_KEY environment variable is required to sign execution tokens")
        return key.encode("utf-8")

    @staticmethod
    def _resolve_advisory_lock_key(incident_id: Any) -> int:
        if isinstance(incident_id, int) and not isinstance(incident_id, bool):
            return incident_id
        if isinstance(incident_id, str) and incident_id.isdigit():
            return int(incident_id)
        digest = hashlib.sha256(str(incident_id).encode("utf-8")).digest()
        return int.from_bytes(digest[:8], byteorder="big", signed=True)

    @with_circuit_breaker(agent_circuit_breaker)
    @retry_with_backoff(max_retries=1, initial_delay=2.0)
    async def _safe_execute_remediation(self, mitigation_payload: dict, timeout: float = 20.0):
        """Execute remediation with Timeout, Retry, and Circuit Breaker"""
        if not self.nc:
            raise Exception("NATS connection not initialized.")
        return await self.nc.request("remediation.execute", json.dumps(mitigation_payload).encode(), timeout=timeout)

    def _resolve_incident_status(self, cur, incident_id: int):
        """
        Incident Status Resolver: Uses ONLY incident_states as the Single Source of Truth.
        Retrieves state_version for Optimistic Concurrency Validation.
        Returns (final_status: str, state_version: int)
        """
        cur.execute("""
            SELECT status FROM incident_states 
            WHERE incident_id = %s ORDER BY created_at DESC LIMIT 1
        """, (incident_id,))
        state_row = cur.fetchone()
        
        cur.execute("SELECT state_version FROM fleet_incidents WHERE incident_id = %s", (incident_id,))
        version_row = cur.fetchone()
        
        if not state_row:
            final_status = "UNKNOWN"
        else:
            final_status = str(state_row[0]).upper()
        state_version = version_row[0] if version_row and version_row[0] is not None else 1
        
        return final_status, state_version

    async def handle_human_decision(self, incident_id: int, approval_id: int, decision: str, operator_id: str, site_id: str):
        """
        Handles the event when a human makes an approval/rejection decision.
        Enforces idempotency and revalidates the entire incident state before executing.
        """
        try:
            with self.conn.cursor() as cur:
                # 1. Idempotency Check & Retrieve action_name (with fallback by incident_id for Portal approval_queue IDs)
                resolved_approval_id = approval_id
                row = None
                if approval_id:
                    cur.execute("SELECT id, action_name, approval_status, approval_expiry FROM ai_approval_logs WHERE id = %s", (approval_id,))
                    row = cur.fetchone()
                if not row and incident_id:
                    cur.execute(
                        "SELECT id, action_name, approval_status, approval_expiry FROM ai_approval_logs WHERE incident_id = %s ORDER BY id DESC LIMIT 1",
                        (incident_id,)
                    )
                    row = cur.fetchone()
                if not row:
                    logger.warning(f"[Orchestrator] Approval ID {approval_id} (Incident {incident_id}) not found in ai_approval_logs.")
                    return

                resolved_approval_id, action_name, current_status, expiry = row

                if current_status == "CONSUMED":
                    logger.warning(f"[Orchestrator] Approval ID {resolved_approval_id} already CONSUMED. Skipping.")
                    return

                # Check Expiry
                import datetime as _dt
                if expiry and _dt.datetime.now(_dt.timezone.utc).replace(tzinfo=None) > expiry:
                    logger.warning(f"[Orchestrator] Approval ID {resolved_approval_id} EXPIRED. Cannot execute.")
                    cur.execute("UPDATE ai_approval_logs SET approval_status = 'EXPIRED' WHERE id = %s", (resolved_approval_id,))
                    self.conn.commit()
                    await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.WAITING_APPROVAL, IncidentState.OPEN, site_id, context={"reason": "Approval Expired"})
                    return

                # Update status to CONSUMED (Idempotency Lock)
                cur.execute("UPDATE ai_approval_logs SET approval_status = 'CONSUMED' WHERE id = %s", (resolved_approval_id,))
                self.conn.commit()

                if decision != "APPROVED" and decision != "EMERGENCY_OVERRIDE_APPROVED":
                    logger.info(f"[Orchestrator] Action {action_name} for Incident {incident_id} REJECTED by {operator_id}.")
                    log_event_sourced(self.conn, "incident_events", incident_id, "APPROVAL_DENIED", {
                        "action_name": action_name,
                        "actor": operator_id,
                        "decision": decision
                    })
                    await apply_incident_transition(self.nc, self.conn, incident_id, IncidentState.WAITING_APPROVAL, IncidentState.OPEN, site_id, context={"reason": f"Approval {decision}"})
                    return

                # 2. Revalidate Incident State via Resolver (Single Source of Truth)
                final_status, state_version = self._resolve_incident_status(cur, incident_id)
                if final_status == "UNKNOWN":
                    return

                inc_status = final_status

                # Accept WAITING_APPROVAL, APPROVAL_PENDING, or IN_PROGRESS (set by Go Portal upon HITL click)
                valid_hitl_states = {
                    IncidentState.WAITING_APPROVAL,
                    IncidentState.APPROVAL_PENDING,
                    "IN_PROGRESS",
                    "OPEN",
                    "TRIGGERED",
                    "ANALYZING",
                }
                if inc_status not in valid_hitl_states:
                    logger.warning(f"[Orchestrator] Incident {incident_id} is in {inc_status} state. Execution skipped (Stale Approval).")
                    return

                # Resolve target device name for verification & execution binding
                target_device = action_name
                try:
                    cur.execute("SELECT device_name FROM incidents WHERE incident_id = %s LIMIT 1", (incident_id,))
                    dev_row = cur.fetchone()
                    if dev_row and dev_row[0]:
                        target_device = dev_row[0]
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

                exec_id = str(uuid.uuid4())

                token_payload = {
                    "incident_id": incident_id,
                    "version": state_version,
                    "created_at": datetime.now(timezone.utc).isoformat(),
                    "ttl_sec": 120
                }

                secret_key = self._get_signing_secret()
                payload_bytes = json.dumps(token_payload, sort_keys=True).encode('utf-8')
                signature = hmac.new(secret_key, payload_bytes, hashlib.sha256).hexdigest()
                token_payload["signature"] = signature

                mitigation_payload = {
                    "incident_id": incident_id,
                    "action": action_name,
                    "details": target_device,
                    "execution_id": exec_id,
                    "execution_token": token_payload
                }

                # Update State to EXECUTING
                await apply_incident_transition(self.nc, self.conn, incident_id, inc_status, IncidentState.EXECUTING, site_id, context={"exec_id": exec_id, "approval_id": resolved_approval_id})

                # Execute!
                logger.info(f"[Orchestrator] Revalidation passed. Firing remediation.execute for Action {action_name} on {target_device}...")

                try:
                    exec_resp = await self._safe_execute_remediation(mitigation_payload, timeout=20.0)
                    ack_data = json.loads(exec_resp.data.decode())
                    logger.info(f"[Orchestrator] Execution ACK received: {ack_data}")

                    log_event_sourced(self.conn, "incident_events", incident_id, "AUTO_MITIGATE", {
                        "action_name": action_name,
                        "actor": operator_id,
                        "note": "HITL Executed"
                    })
                    log_event_sourced(self.conn, "incident_events", incident_id, "EXECUTION_EVIDENCE", {
                        "incident_id": incident_id,
                        "target_asset": target_device,
                        "action_name": action_name,
                        "execution_id": exec_id,
                        "actor": operator_id,
                        "ack": ack_data,
                        "executed_at": datetime.now(timezone.utc).isoformat()
                    })

                    # Axiom Rule #6: Trigger post-remediation background verification before resolving
                    try:
                        from supervisor.handlers.approval_handler import run_background_verification
                        asyncio.create_task(
                            run_background_verification(
                                nc=self.nc,
                                incident_id=incident_id,
                                validated_action_name=action_name,
                                pc_name=target_device,
                                exec_id=exec_id,
                                site_id_str=site_id,
                                event_id=f"hitl-{resolved_approval_id}",
                                incident_details={}
                            )
                        )
                    except Exception as ver_err:
                        logger.error(f"[Orchestrator] Failed to schedule post-HITL verification: {ver_err}")
                except Exception as ex:
                    logger.error(f"[Orchestrator] Execution request failed or timed out: {ex}")
                    
        except Exception as e:
            logger.error(f"[Orchestrator] Error handling human decision: {e}")
            if self.conn:
                self.conn.rollback()
