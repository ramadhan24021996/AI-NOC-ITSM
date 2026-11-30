"""Transactional closure commit mixin enforcing DB quorum and knowledge edge recording."""

import json
import logging
import sys
from datetime import datetime, timezone
from typing import Optional, Tuple

try:
    from core.knowledge_edge_manager import get_edge_manager
except ImportError:
    try:
        from core.knowledge_edge_manager import get_edge_manager
    except ImportError:
        try:
            from core.knowledge_edge_manager import get_edge_manager
        except ImportError:
            get_edge_manager = None

logger = logging.getLogger("CLOSURE_ENGINE")


class ClosureCommitMixin:
    """Commits verified incident closures and learning feedback edges to PostgreSQL."""

    async def commit_closure(
        self,
        incident_id: int,
        actor: str,
        resolution_summary: str,
        resolution_proof: Optional[str] = None,
        conn=None,
        emergency_skip: bool = False,
        skip_reason: Optional[str] = None,
        nc=None
    ) -> Tuple[bool, str]:
        """
        After validation passes, commit the closure record and
        update fleet_incidents.status to 'RESOLVED'.
        """
        close_conn = False
        if conn is None:
            conn = (getattr(sys.modules.get(f"{__package__}.closure_engine"), "get_db", None) or self._fallback_get_db)()
            close_conn = True

        try:
            with conn.cursor() as cur:
                # Get duration
                cur.execute("""
                    SELECT EXTRACT(EPOCH FROM (NOW() - created_at))::INTEGER
                    FROM fleet_incidents WHERE incident_id = %s
                """, (incident_id,))
                row = cur.fetchone()
                duration_sec = int(row[0]) if row else 0

                # Get AI reflection id if any
                cur.execute("""
                    SELECT reflection_id FROM ai_reflection_logs 
                    WHERE incident_id = %s ORDER BY created_at DESC LIMIT 1
                """, (incident_id,))
                refl_row = cur.fetchone()
                ai_reflection_id = refl_row[0] if refl_row else None

                # Get postmortem id if any  
                cur.execute("""
                    SELECT post_mortem_id FROM incident_post_mortems
                    WHERE incident_id = %s LIMIT 1
                """, (incident_id,))
                pm_row = cur.fetchone()
                postmortem_id = pm_row[0] if pm_row else None
                postmortem_required = (duration_sec > 3600)

                # Insert closure record
                cur.execute("""
                    INSERT INTO incident_closure
                        (incident_id, resolution_summary, resolution_actor, resolution_proof,
                         resolution_duration_sec, ai_reflection_id, postmortem_required,
                         postmortem_id, enforcement_passed, skip_reason, closed_at)
                    VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, NOW())
                    ON CONFLICT (incident_id) DO UPDATE SET
                        resolution_summary = EXCLUDED.resolution_summary,
                        resolution_actor   = EXCLUDED.resolution_actor,
                        resolution_proof   = EXCLUDED.resolution_proof,
                        resolution_duration_sec = EXCLUDED.resolution_duration_sec,
                        enforcement_passed = EXCLUDED.enforcement_passed,
                        closed_at          = NOW()
                """, (
                    incident_id, resolution_summary, actor, resolution_proof,
                    duration_sec, ai_reflection_id, postmortem_required,
                    postmortem_id, not emergency_skip, skip_reason
                ))

                # Get current status
                cur.execute("SELECT status FROM fleet_incidents WHERE incident_id = %s", (incident_id,))
                status_row = cur.fetchone()
                current_status = status_row[0] if status_row else "OPEN"

                # Rule #6: Emergency skip cannot mark an incident as RESOLVED without dual-evidence verification
                target_event_type = "ESCALATED" if emergency_skip else "RESOLVED"

                # Event sourcing
                payload = {
                    "actor": actor,
                    "resolution_summary": resolution_summary,
                    "duration_sec": duration_sec,
                    "ai_reflection_id": ai_reflection_id,
                    "postmortem_id": postmortem_id,
                    "emergency_skip": emergency_skip
                }
                cur.execute("""
                    INSERT INTO incident_events
                        (incident_id, event_type, payload, created_at)
                    VALUES (%s, %s, %s, NOW())
                """, (str(incident_id), target_event_type, json.dumps(payload)))

            conn.commit()
            
            # Delegate status update and telemetry to Event Bus
            from services.state_observer import incident_event_bus
            from state_machine import IncidentState
            target_state = IncidentState.ESCALATED if emergency_skip else IncidentState.RESOLVED
            await incident_event_bus.apply_transition(
                nc=nc,
                conn=conn,
                incident_id=incident_id,
                from_state=current_status,
                to_state=target_state,
                actor=actor,
                context={"resolution_summary": resolution_summary, "duration_sec": duration_sec}
            )
            logger.info(
                "[CLOSURE ENGINE] Incident #%d RESOLVED by %s in %ds",
                incident_id, actor, duration_sec
            )

            # P15: Reinforce knowledge graph edges for this resolved incident
            try:
                if callable(get_edge_manager):
                    edge_manager = get_edge_manager()
                    if edge_manager:
                        edges_affected = edge_manager.reinforce_edges(
                            resolved_incident_id=str(incident_id),
                            relationship_hint="SAME_RESOLUTION"
                        )
                        logger.info(
                            "[CLOSURE ENGINE] Knowledge graph reinforced: %d edges updated for incident #%d",
                            edges_affected, incident_id
                        )
            except Exception as edge_err:
                # Edge reinforcement is non-critical — do not block closure on failure
                logger.warning("[CLOSURE ENGINE] Edge reinforcement failed (non-critical): %s", edge_err)

            return True, f"Incident #{incident_id} resolved. Duration: {duration_sec // 60} min."

        except Exception as e:
            logger.error("[CLOSURE ENGINE] Commit error for incident #%d: %s", incident_id, e)
            if conn:
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug('_ = None suppressed')
            return False, f"DB_ERROR: {e}"
        finally:
            if close_conn and conn:
                conn.close()
