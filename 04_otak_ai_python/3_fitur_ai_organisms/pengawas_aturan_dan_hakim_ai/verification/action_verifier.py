"""
OSI AI Ops — Action Verification Engine
Independent Outcome Verification Post-Execution

Pipeline: Execute -> VERIFYING State -> Active Event Listener + Polling Watchdog -> Commit OR Rollback
"""

import asyncio
import logging
import json
import time
from datetime import datetime, timezone
from typing import Dict, Any, Optional

logger = logging.getLogger("ACTION_VERIFIER")

from .action_verifier_probes_mixin import ActionVerifierProbesMixin, VERIFICATION_POLICY


class ActionVerifier(ActionVerifierProbesMixin):
    def __init__(self, db_conn=None, rollback_engine=None, shadow_mode: bool = True, nc=None):
        self.db = db_conn
        if rollback_engine is None:
            try:
                from verification.rollback_engine import RollbackEngine
                self.rollback_engine = RollbackEngine()
            except Exception:
                self.rollback_engine = None
        else:
            self.rollback_engine = rollback_engine
        self.shadow_mode = shadow_mode
        self.nc = nc


    async def verify_execution(
        self,
        incident_id: str | int = 0,
        execution_id: str = "",
        action_name: str = "",
        pc_name: str = "",
        expected_outcome: Optional[Dict[str, Any]] = None,
        timeout_seconds: Optional[int] = None,
        **kwargs,
    ) -> Dict[str, Any]:
        try:
            inc_id_int = int(incident_id) if str(incident_id).isdigit() else 0
        except Exception:
            inc_id_int = 0

        return await self.wait_and_verify(
            incident_id=inc_id_int,
            action=action_name or kwargs.get("action", "DEFAULT"),
            device=pc_name or kwargs.get("device", "UNKNOWN"),
            snapshot_id=execution_id,
            expected_outcome=expected_outcome or {},
            timeout_seconds=timeout_seconds,
        )

    async def wait_and_verify(
        self, 
        incident_id: int, 
        action: str, 
        device: str, 
        snapshot_id: str, 
        expected_outcome: Dict[str, Any],
        timeout_seconds: Optional[int] = None,
    ) -> Dict[str, Any]:
        """
        Active Listener + Polling Watchdog for verification.
        Uses absolute deadlines, Pre-Remediation Snapshot comparison, Rule #6 T_post >= T_exec
        causal timestamp check, and predicate evaluation.
        """
        exec_timestamp = datetime.now(timezone.utc)
        pre_snapshot = self.capture_pre_remediation_snapshot(device)

        # 1. State: VERIFYING (Checkpoint)
        self._log_verification(incident_id, action, device, "VERIFYING", "Verification started", metrics={"pre_snapshot": pre_snapshot}, snapshot_id=snapshot_id)
        
        policy = VERIFICATION_POLICY.get(action.upper(), VERIFICATION_POLICY["DEFAULT"])
        deadline_sec = int(timeout_seconds) if timeout_seconds and int(timeout_seconds) >= 5 else policy["deadline_sec"]
        start_time = time.time()
        deadline = start_time + deadline_sec
        
        logger.info(f"[VERIFIER] Starting verification for '{action}' on {device}. Deadline: {deadline_sec}s")

        # 2. Setup NATS Subscriber for Event-Driven updates
        incoming_metrics = asyncio.Queue()
        sub = None
        if self.nc:
            async def msg_handler(msg):
                try:
                    data = json.loads(msg.data.decode())
                    await incoming_metrics.put(data)
                except Exception as e:
                    logger.error(f"[VERIFIER] Error parsing NATS message: {e}")
            # Listen to this device's telemetry specifically
            sub = await self.nc.subscribe(f"telemetry.site.*.device.{device}", cb=msg_handler)

        try:
            # 2.5 Immediate Fast-Track Verification (Requires fresh post-exec timestamp T_post >= T_exec)
            current_metrics = self._fetch_current_metrics(device, exec_timestamp=exec_timestamp)
            if current_metrics and current_metrics.get("is_fresh_post_exec", True):
                is_regressed, reg_reason = self._detect_post_remediation_regression(pre_snapshot, current_metrics)
                if is_regressed:
                    logger.error(f"[VERIFIER] Post-remediation REGRESSION detected on {device}: {reg_reason}")
                    return await self._handle_failure(incident_id, action, device, snapshot_id, 0, 85, True, f"POST_REMEDIATION_REGRESSION: {reg_reason}")
                is_success, conf, reason = self._evaluate_predicates(action, current_metrics)
                if is_success:
                    canary_res = await self._run_synthetic_canary_probe(action, device)
                    if not canary_res.get("canary_passed", True):
                        logger.warning(f"[VERIFIER] Fast-track canary failed for '{action}': {canary_res.get('failure_reason')}")
                    else:
                        logger.info(f"[VERIFIER] Passed Fast-Track Predicate & Canary Verification for '{action}'")
                        self._log_verification(incident_id, action, device, "VERIFIED", f"Passed predicates: {reason} | Canary: {canary_res.get('probe_type')}", metrics=current_metrics, snapshot_id=snapshot_id)
                        return {"status": "SUCCESS", "success": True, "score": 100, "confidence": conf, "metrics": current_metrics, "pre_snapshot": pre_snapshot, "canary_probe": canary_res}

            # 3. Watchdog + Event Loop
            while time.time() < deadline:
                current_metrics = {}
                
                try:
                    # Active Listening (Timeout every 2s to force Watchdog poll)
                    current_metrics = await asyncio.wait_for(incoming_metrics.get(), timeout=2.0)
                    current_metrics["is_fresh_post_exec"] = True
                    logger.debug(f"[VERIFIER] Received event-driven metrics for {device}")
                except asyncio.TimeoutError:
                    # Polling Watchdog (Fallback)
                    current_metrics = self._fetch_current_metrics(device, exec_timestamp=exec_timestamp)
                    logger.debug(f"[VERIFIER] Polled watchdog metrics for {device}")
                
                if current_metrics:
                    # 4. Checkpoint State
                    self._update_checkpoint(incident_id, current_metrics, int(deadline - time.time()))

                    # 4.5 Check for Post-Remediation Regression vs Pre-Snapshot
                    is_regressed, reg_reason = self._detect_post_remediation_regression(pre_snapshot, current_metrics)
                    if is_regressed:
                        logger.error(f"[VERIFIER] Post-remediation REGRESSION detected on {device}: {reg_reason}")
                        return await self._handle_failure(incident_id, action, device, snapshot_id, 0, 85, True, f"POST_REMEDIATION_REGRESSION: {reg_reason}")
                    
                    # 5. Evaluate Predicates (Axiom Rule #6: requires fresh telemetry T_post >= T_exec)
                    if not current_metrics.get("is_fresh_post_exec", True):
                        continue
                    is_success, conf, reason = self._evaluate_predicates(action, current_metrics)
                    
                    if is_success:
                        canary_res = await self._run_synthetic_canary_probe(action, device)
                        if not canary_res.get("canary_passed", True):
                            logger.warning(f"[VERIFIER] Synthetic canary pending/failed for '{action}': {canary_res.get('failure_reason')}")
                            continue
                        logger.info(f"[VERIFIER] Passed Predicate & Canary Verification for '{action}' in {int(time.time() - start_time)}s")
                        self._log_verification(incident_id, action, device, "VERIFIED", f"Passed predicates: {reason} | Canary: {canary_res.get('probe_type')}", metrics=current_metrics, snapshot_id=snapshot_id)
                        return {"status": "SUCCESS", "success": True, "score": 100, "confidence": conf, "metrics": current_metrics, "pre_snapshot": pre_snapshot, "canary_probe": canary_res}

            # 6. Timeout / Absolute Deadline Reached
            logger.warning(f"[VERIFIER] Verification TIMEOUT for '{action}' after {deadline_sec}s")
            return await self._handle_failure(incident_id, action, device, snapshot_id, 0, 50, policy["auto_rollback_allowed"], "VERIFY_TIMEOUT")
            
        finally:
            if sub:
                await sub.unsubscribe()
