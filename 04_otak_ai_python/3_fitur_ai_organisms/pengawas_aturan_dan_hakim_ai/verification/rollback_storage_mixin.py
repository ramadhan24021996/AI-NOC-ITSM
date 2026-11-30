"""Allowlists, state transitions, CircuitBreaker, and storage mixin for RollbackEngine."""

import json
import logging
import os
import re
import time
from typing import Any, Dict, Optional

logger = logging.getLogger("ROLLBACK_ENGINE")


_DEFAULT_ALLOWLIST_PATTERNS = [
    r"^net start \w[\w\s\-]{0,50}$",
    r"^net stop \w[\w\s\-]{0,50}$",
    r"^Restore [\w\-\.]+ backup config$",
    r"^systemctl (restart|reload|stop|start) [\w\-\.]{1,50}$",
    r"^docker (restart|stop|start) [\w\-\.]{1,50}$",
    r"^kubectl rollout undo [\w\-\./]{1,100}$",
    r"^TRIGGER_SAFETY_ROLLBACK$",
    # Enterprise Playbook Action Tokens & Compensation Handlers
    r"^(RESTART|STOP|START|RELOAD)_[A-Z0-9_\-]{1,50}$",
    r"^(ROLLBACK|REVERT|RESTORE)_[A-Z0-9_\-]{1,50}$",
    r"^(CLEAR|FLUSH|KILL)_[A-Z0-9_\-]{1,50}$",
    r"^EXECUTE_PLAYBOOK_[A-Z0-9_\-]{1,50}$",
    r"^SAGA_COMPENSATE_[A-Z0-9_\-]{1,50}$",
]

# Valid state transitions for State Machine Integrity
VALID_TRANSITIONS = {
    "INITIATED": ["PRECHECK", "CANCELLED", "FAILED"],
    "PRECHECK":  ["EXECUTING", "PRECHECK_FAILED", "CANCELLED"],
    "EXECUTING": ["VERIFYING", "EXECUTION_FAILED", "ROLLBACK_FAILED"],
    "VERIFYING": ["RECOVERED", "VERIFICATION_FAILED", "ROLLBACK_FAILED"],
    "RECOVERED": ["COMPLETED"],
    "PRECHECK_FAILED": ["CANCELLED", "FAILED"],
    "EXECUTION_FAILED": ["FAILED"],
    "VERIFICATION_FAILED": ["FAILED"],
    "ROLLBACK_FAILED": ["FAILED"],
    "FAILED":    [],
    "COMPLETED": [],
}


class KeyedRollbackCircuitBreaker:
    FAILURE_THRESHOLD = 3
    RECOVERY_TIMEOUT  = 300

    def __init__(self):
        self._failure_counts: dict[str, int] = {}
        self._open_since:     dict[str, float] = {}

    def is_open(self, key: str) -> bool:
        opened_at = self._open_since.get(key)
        if opened_at is None:
            return False
        if time.time() - opened_at > self.RECOVERY_TIMEOUT:
            self._open_since.pop(key, None)
            self._failure_counts[key] = 0
            return False
        return True

    def record_failure(self, key: str) -> None:
        self._failure_counts[key] = self._failure_counts.get(key, 0) + 1
        if self._failure_counts[key] >= self.FAILURE_THRESHOLD:
            self._open_since[key] = time.time()
            logger.error("[CIRCUIT_BREAKER] OPEN for key=%s after %d failures", key, self._failure_counts[key])

    def record_success(self, key: str) -> None:
        self._failure_counts.pop(key, None)
        self._open_since.pop(key, None)


_circuit_breaker = KeyedRollbackCircuitBreaker()


class RollbackStorageMixin:
    """Handles rollback forensic DB audit logging, snapshot persistence, and NATS broadcast."""

    def _log_rollback_full(
        self,
        incident_id: int, action: str, snap_id: Optional[str], success: bool,
        state: str, result: str,
        cmd_hash: Optional[str] = None, correlation_id: Optional[str] = None, trace_id: Optional[str] = None,
        target_host: Optional[str] = None,
        runbook_version: str = "1.0.0", script_version: str = "1.0.0", policy_version: str = "v1",
        precheck_passed: bool = True, precheck_details: Optional[dict] = None,
        requires_hitl: bool = False, failure_analysis: Optional[dict] = None, actor: str = "AI_SUPERVISOR",
    ) -> None:
        if not self.db:
            return
        try:
            with self.db.cursor() as cur:
                cur.execute(
                    """
                    INSERT INTO rollback_logs
                        (incident_id, original_action, rollback_command, trigger_reason,
                         state_machine, rollback_result, command_hash,
                         correlation_id, trace_id, target_host,
                         rollback_type, runbook_version, script_version, policy_version,
                         precheck_passed, precheck_details, requires_hitl, failure_analysis,
                         state_history, created_at)
                    VALUES (%s, %s, %s, 'AUTO_VERIFICATION_FAILED',
                            %s, %s, %s,
                            %s, %s, %s,
                            'AUTO', %s, %s, %s,
                            %s, %s::jsonb, %s, %s::jsonb,
                            %s::jsonb, NOW())
                    """,
                    (
                        incident_id, action, action,
                        state, result, cmd_hash,
                        correlation_id, trace_id, target_host,
                        runbook_version, script_version, policy_version,
                        precheck_passed, json.dumps(precheck_details or {}), requires_hitl,
                        json.dumps(failure_analysis) if failure_analysis else None,
                        json.dumps([{"from": "INITIATED", "to": state, "ts": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "actor": actor}]),
                    ),
                )
            self.db.commit()
        except Exception as e:
            logger.error("[ROLLBACK] Full log write failed: %s", e)
            try:
                self.db.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    def _update_rollback_state(self, rollback_id: int, new_state: str, new_result: str, failure_analysis: Optional[dict] = None) -> None:
        if not self.db:
            return
        try:
            with self.db.cursor() as cur:
                cur.execute(
                    """
                    UPDATE rollback_logs
                    SET state_machine = %s, rollback_result = %s, failure_analysis = COALESCE(%s::jsonb, failure_analysis), completion_time = NOW()
                    WHERE id = %s
                    """,
                    (new_state, new_result, json.dumps(failure_analysis) if failure_analysis else None, rollback_id),
                )
            self.db.commit()
        except Exception as e:
            logger.error("[ROLLBACK] Update state failed: %s", e)

    def _persist_snapshot(self, snap_id: str, incident_id: int, action: str, device: str, pre_state: dict) -> None:
        if not self.db:
            return
        try:
            with self.db.cursor() as cur:
                cur.execute(
                    "INSERT INTO rollback_snapshots (snap_id, incident_id, action, device, pre_state, created_at) VALUES (%s, %s, %s, %s, %s, NOW()) ON CONFLICT (snap_id) DO NOTHING",
                    (snap_id, incident_id, action, device, json.dumps(pre_state)),
                )
            self.db.commit()
        except Exception as e:
            logger.error("[ROLLBACK] Failed to persist snapshot: %s", e)

    def _load_snapshot(self, incident_id: int, action: str, snap_id: Optional[str]) -> dict:
        if not self.db:
            return {}
        try:
            with self.db.cursor() as cur:
                if snap_id:
                    cur.execute("SELECT pre_state FROM rollback_snapshots WHERE snap_id = %s", (snap_id,))
                else:
                    cur.execute("SELECT pre_state FROM rollback_snapshots WHERE incident_id = %s AND action = %s ORDER BY created_at DESC LIMIT 1", (incident_id, action))
                row = cur.fetchone()
                return row[0] if row else {}
        except Exception as e:
            logger.error("[ROLLBACK] Failed to load snapshot: %s", e)
            return {}

    async def _publish_rollback(self, payload: dict) -> bool:
        if not self.nc:
            return False
        try:
            await self.nc.publish("remediation.rollback", json.dumps(payload).encode())
            return True
        except Exception as e:
            logger.error("[ROLLBACK] NATS publish failed: %s", e)
            return False
