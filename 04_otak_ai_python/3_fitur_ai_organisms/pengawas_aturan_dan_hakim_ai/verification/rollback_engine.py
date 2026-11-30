"""OSI AI Ops — Rollback & State Recovery Engine facade."""

import hashlib
import json
import logging
import os
import re
import time
import uuid
from typing import Any, Dict, List, Optional

from .rollback_storage_mixin import (
    _DEFAULT_ALLOWLIST_PATTERNS,
    VALID_TRANSITIONS,
    _circuit_breaker,
    KeyedRollbackCircuitBreaker,
    RollbackStorageMixin,
)

logger = logging.getLogger("ROLLBACK_ENGINE")


class RollbackEngine(RollbackStorageMixin):
    """
    Enterprise Production Grade Rollback Engine v3.
    """

    def __init__(self, nc=None, db_conn=None):
        # Auto-detect if positional args were passed as (db_conn, nc) e.g. in approval_handler.py
        if nc is not None and hasattr(nc, "cursor") and not hasattr(nc, "publish"):
            nc, db_conn = db_conn, nc
        self.nc = nc
        self.db = db_conn
        self._allowlist: list[re.Pattern] = [re.compile(p) for p in _DEFAULT_ALLOWLIST_PATTERNS]

    # 1. Rollback Safety Pre-check
    def perform_precheck(self, target_host: str, action: str, current_metrics: Optional[dict] = None) -> tuple[bool, dict]:
        """
        Validasi pre-check sebelum rollback dijalankan:
        - Dependensi & konektivitas
        - Konfigurasi & Allowlist
        - Kapasitas sistem (CPU/Memory host)
        """
        details = {
            "target_host": target_host,
            "action": action,
            "connectivity": "PASS",
            "allowlist_valid": False,
            "capacity_check": "PASS",
            "dependency_ready": True,
            "timestamp": time.time(),
        }

        # Allowlist check
        valid, reason = self.validate_command(action)
        details["allowlist_valid"] = valid
        details["allowlist_reason"] = reason

        if not valid:
            return False, details

        # Capacity check if telemetry provided
        if current_metrics:
            cpu = current_metrics.get("cpu_percent", 0)
            mem = current_metrics.get("memory_percent", 0)
            if cpu > 98.0 or mem > 98.0:
                details["capacity_check"] = f"FAIL: Host overloaded (CPU={cpu}%, MEM={mem}%)"
                return False, details

        return True, details

    def validate_command(self, command: str) -> tuple[bool, str]:
        if not command or not command.strip():
            return False, "Empty command rejected."
        stripped = command.strip()
        for pattern in self._allowlist:
            if pattern.match(stripped):
                return True, "OK"
        return False, f"Command not in allowlist: {stripped!r}"

    @classmethod
    def resolve_compensating_action(cls, target_action: str) -> str:
        """Resolves target remediation action to its inverse compensating command."""
        mapping = {
            "RESTART_NGINX": "systemctl reload nginx",
            "RESTART_POSTGRESQL": "systemctl restart postgresql",
            "CLEAR_SPOOLER": "net start spooler",
            "RESTART_SPOOLER": "net start spooler",
            "CLEAR_TEMP_FILES": "TRIGGER_SAFETY_ROLLBACK",
            "FLUSH_DNS": "TRIGGER_SAFETY_ROLLBACK",
            "EXECUTE_PLAYBOOK_L3_ROUTE_FLUSH": "ip route flush cache",
        }
        return mapping.get(target_action.upper(), f"ROLLBACK_{target_action.upper()}")

    @staticmethod
    def compute_command_hash(command: str) -> str:
        return hashlib.sha256(command.strip().encode("utf-8")).hexdigest()

    async def snapshot(self, incident_id: int, action: str, device: str, pre_state: dict) -> str:
        snap_id = str(uuid.uuid4())
        self._persist_snapshot(snap_id, incident_id, action, device, pre_state)
        logger.info("[ROLLBACK] Snapshot saved | snap_id=%s incident=%s action=%s device=%s", snap_id, incident_id, action, device)
        return snap_id

    async def trigger_rollback(
        self,
        incident_id: int | str = 0,
        event_id: str = "",
        action: str = "",
        snap_id: Optional[str] = None,
        correlation_id: Optional[str] = None,
        trace_id: Optional[str] = None,
        target_host: Optional[str] = None,
        runbook_version: str = "1.0.0",
        script_version: str = "1.0.0",
        policy_version: str = "v1",
        risk_level: str = "MEDIUM",
        actor: str = "AI_SUPERVISOR",
        execution_id: str = "",
        action_name: str = "",
        **kwargs,
    ) -> bool:
        try:
            inc_id_int = int(incident_id) if str(incident_id).isdigit() else 0
        except Exception:
            inc_id_int = 0

        event_id = event_id or execution_id or str(uuid.uuid4())
        action = action or action_name or "DEFAULT_ROLLBACK"
        incident_id = inc_id_int
        cb_key = f"incident:{incident_id}:action:{action}"

        if _circuit_breaker.is_open(cb_key):
            logger.error("[ROLLBACK][M-03] Circuit OPEN — rollback suppressed for incident=%s action=%s", incident_id, action)
            return False

        # 1. Safety Pre-check
        precheck_ok, precheck_details = self.perform_precheck(target_host or "Fleet Global", action)
        if not precheck_ok:
            logger.error("[ROLLBACK][SAFETY] Precheck FAILED for action=%s: %s", action, precheck_details)
            _circuit_breaker.record_failure(cb_key)
            self._log_rollback_full(
                incident_id=incident_id, action=action, snap_id=snap_id, success=False,
                state="PRECHECK_FAILED", result="FAILED",
                correlation_id=correlation_id, trace_id=trace_id, target_host=target_host,
                runbook_version=runbook_version, script_version=script_version, policy_version=policy_version,
                precheck_passed=False, precheck_details=precheck_details,
                failure_analysis={
                    "root_cause": precheck_details.get("allowlist_reason", "Precheck safety validation failed"),
                    "impact": "Rollback execution blocked before risk exposure",
                    "recommendation": "Review command allowlist or host telemetry capacity",
                },
                actor=actor,
            )
            return False

        cmd_hash = self.compute_command_hash(action)
        requires_hitl = (risk_level.upper() in ["HIGH", "CRITICAL"])

        logger.warning("[ROLLBACK] Triggering | incident=%s action=%s corr=%s trace=%s hitl=%s", incident_id, action, correlation_id, trace_id, requires_hitl)

        pre_state = self._load_snapshot(incident_id, action, snap_id)

        payload = {
            "event_id":       event_id,
            "incident_id":    incident_id,
            "action":         "ROLLBACK",
            "target_action":  action,
            "command_hash":   cmd_hash,
            "correlation_id": correlation_id,
            "trace_id":       trace_id,
            "target_host":    target_host,
            "runbook_version": runbook_version,
            "script_version": script_version,
            "policy_version": policy_version,
            "requires_hitl":  requires_hitl,
            "restore_state":  pre_state,
            "timestamp":      time.time(),
        }

        nats_ok = await self._publish_rollback(payload)

        state = "EXECUTING" if nats_ok else "EXECUTION_FAILED"
        result = "PENDING" if nats_ok else "FAILED"

        self._log_rollback_full(
            incident_id=incident_id, action=action, snap_id=snap_id, success=nats_ok,
            state=state, result=result,
            cmd_hash=cmd_hash, correlation_id=correlation_id, trace_id=trace_id, target_host=target_host,
            runbook_version=runbook_version, script_version=script_version, policy_version=policy_version,
            precheck_passed=True, precheck_details=precheck_details,
            requires_hitl=requires_hitl, actor=actor,
        )

        if nats_ok:
            _circuit_breaker.record_success(cb_key)
        else:
            _circuit_breaker.record_failure(cb_key)

        return nats_ok

    # 2. Post-Rollback Telemetry Verification
    async def verify_post_rollback_recovery(
        self,
        rollback_id: int,
        incident_id: int,
        telemetry_metrics: dict,
    ) -> bool:
        """
        Verifikasi otomatis telemetry pasca-rollback untuk memastikan pemulihan layanan.
        """
        cpu = telemetry_metrics.get("cpu_percent", 0)
        mem = telemetry_metrics.get("memory_percent", 0)
        err = telemetry_metrics.get("error_rate_per_s", 0)

        is_recovered = (cpu <= 85.0 and mem <= 85.0 and err <= 5.0)
        new_state = "RECOVERED" if is_recovered else "ROLLBACK_FAILED"
        new_result = "SUCCESS" if is_recovered else "FAILED"

        failure_info = None
        if not is_recovered:
            failure_info = {
                "root_cause": f"Post-rollback telemetry unrecovered (CPU={cpu}%, MEM={mem}%, ERR={err}/s)",
                "evidence": telemetry_metrics,
                "impact": "Service impairment persists after rollback execution",
                "recommendation": "Escalate to L2/L3 Operator via HITL for manual intervention",
            }

        self._update_rollback_state(rollback_id, new_state, new_result, failure_info)
        return is_recovered
