import asyncio
import json
import logging
from datetime import datetime, timezone
import time

logger = logging.getLogger("POST_VERIFICATION")

from .post_verification_probes_mixin import PostVerificationProbesMixin


class PostVerificationEngine(PostVerificationProbesMixin):
    def __init__(self, nc, db_conn, state_machine=None):
        self.nc = nc
        self.conn = db_conn
        self.state_machine = state_machine
        self.STABILIZATION_DELAY_SEC = 15
        self.SAMPLE_COUNT = 3
        self.SAMPLE_INTERVAL_SEC = 15

    async def start(self):
        if self.nc:
            await self.nc.subscribe("agent.execution.>", queue="post-verification-group", cb=self._on_execution_event)
            logger.info("[POST VERIFICATION] Subscribed to agent.execution.>")

    async def _on_execution_event(self, msg):
        try:
            topic = msg.subject
            if "queued" in topic:
                return  # handled by Recovery Worker

            payload = json.loads(msg.data.decode())
            incident_id = payload.get("incident_id")
            exec_id = payload.get("execution_id")
            action = payload.get("action")
            target_pc = payload.get("pc_name")
            status = payload.get("status")
            job_id = payload.get("job_id")  # may be None if not passed all the way

            logger.info(f"[POST VERIFICATION] Received execution result for Incident {incident_id}: {status}")

            if status != "SUCCESS":
                await self._handle_execution_failure(incident_id, action, target_pc, payload, exec_id=exec_id)
                return

            exec_ts = time.time()
            # Record Rule #6 Execution Evidence bound to incident_id and target_pc
            self._record_incident_event(
                incident_id,
                "EXECUTION_EVIDENCE",
                {
                    "incident_id": incident_id,
                    "target_asset": target_pc,
                    "execution_id": exec_id,
                    "action": action,
                    "status": "SUCCESS",
                    "executed_at_epoch": exec_ts,
                    "executed_at": datetime.now(timezone.utc).isoformat(),
                },
            )

            # If SUCCESS, start Verification Pipeline
            # 1. Update State to WAITING_VERIFICATION
            self._update_state(incident_id, "WAITING_VERIFICATION")
            
            # 2. Spawn Verification Task
            asyncio.create_task(
                self._run_multi_sample_verification(
                    incident_id, action, target_pc, job_id, exec_id=exec_id, exec_ts=exec_ts
                )
            )

        except Exception as e:
            logger.error(f"[POST VERIFICATION] Error processing execution result: {e}")

    def _record_incident_event(self, incident_id, event_type: str, payload_dict: dict):
        if not self.conn or incident_id is None:
            return
        try:
            with self.conn.cursor() as cur:
                cur.execute(
                    """
                    INSERT INTO incident_events (incident_id, event_type, payload, created_at)
                    VALUES (%s, %s, %s::jsonb, NOW())
                    """,
                    (str(incident_id), event_type, json.dumps(payload_dict)),
                )
            self.conn.commit()
        except Exception as e:
            logger.debug(f"[POST VERIFICATION] Failed to record {event_type} for {incident_id}: {e}")
            try:
                self.conn.rollback()
            except Exception:
                pass

    def _update_state(self, incident_id, new_state: str):
        if not self.conn or incident_id is None:
            return
        try:
            now_iso = datetime.now(timezone.utc).isoformat()
            with self.conn.cursor() as cur:
                cur.execute(
                    """
                    INSERT INTO incident_states (incident_id, flag, status, to_state, created_at, last_updated, resolved_at)
                    VALUES (%s, %s, %s, %s, %s, NOW(), CASE WHEN %s = 'RESOLVED' THEN NOW() ELSE NULL END)
                    ON CONFLICT (incident_id) DO UPDATE
                    SET status = EXCLUDED.status,
                        to_state = EXCLUDED.to_state,
                        flag = EXCLUDED.flag,
                        last_updated = NOW(),
                        resolved_at = CASE WHEN EXCLUDED.status = 'RESOLVED' THEN NOW() ELSE incident_states.resolved_at END
                    """,
                    (incident_id, new_state, new_state, new_state, now_iso, new_state),
                )
                # Synchronize incidents & fleet_incidents to prevent split-brain state
                if new_state == "RESOLVED":
                    cur.execute(
                        """
                        UPDATE incidents
                        SET flag = 'RESOLVED',
                            verification_time = NOW(),
                            raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '"RESOLVED"'::jsonb)
                        WHERE incident_id = %s
                        """,
                        (incident_id,),
                    )
                    cur.execute(
                        """
                        UPDATE fleet_incidents
                        SET status = 'RESOLVED',
                            resolved_at = NOW(),
                            state_version = COALESCE(state_version, 0) + 1
                        WHERE incident_id = %s
                        """,
                        (incident_id,),
                    )
                else:
                    cur.execute(
                        """
                        UPDATE incidents
                        SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', to_jsonb(%s::text))
                        WHERE incident_id = %s
                        """,
                        (new_state, incident_id),
                    )
                    cur.execute(
                        """
                        UPDATE fleet_incidents
                        SET status = %s,
                            state_version = COALESCE(state_version, 0) + 1
                        WHERE incident_id = %s
                        """,
                        (new_state, incident_id),
                    )
            self.conn.commit()
            logger.info(f"[POST VERIFICATION] Transitioned Incident {incident_id} to {new_state}")
        except Exception as e:
            logger.error(f"[POST VERIFICATION] Failed to update state for {incident_id}: {e}")
            try:
                self.conn.rollback()
            except Exception:
                pass

    async def _handle_execution_failure(self, incident_id, action, target_pc, payload, exec_id=None):
        self._update_state(incident_id, "FAILED")
        self._update_decision_record(exec_id, incident_id, 'FAILED_AT_AGENT', 'FAILED')
        logger.warning(f"[POST VERIFICATION] Incident {incident_id} Execution FAILED. Check DLQ or Retry mechanisms.")
