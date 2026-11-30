"""Chat compaction and post-remediation verification NATS handlers."""

import asyncio
import json
import logging
import time
from datetime import datetime, timezone

from state_machine import IncidentState
from supervisor.core import set_runtime_state
from supervisor.pipeline_logger import log_event_sourced

logger = logging.getLogger("AI_SUPERVISOR.approval_handler")


async def apply_incident_transition(nc, conn, incident_id: int, from_state: str, to_state: str, site_id: str = "global", actor: str = "system", context: dict | None = None) -> bool:
    """Helper to apply incident state transition via IncidentEventBus."""
    from services.state_observer import incident_event_bus
    if incident_event_bus:
        return await incident_event_bus.apply_transition(nc, conn, incident_id, from_state, to_state, site_id, actor, context)
    return False


async def chat_compaction_handler(nc, msg):
    """Summarizes chat message history for long-running incident conversations."""
    from engines.rag_engine import get_rag_engine
    from engines.llm_router import get_router
    try:
        data = json.loads(msg.data.decode())
        incident_id = data.get("incident_id")
        if not incident_id:
            return
        
        logger.info(f"[CHAT COMPACTION] Compacting chat history for Incident ID: {incident_id}")
        
        db = get_rag_engine()
        db.connect()
        if not db.conn:
            return
        
        try:
            with db.conn.cursor() as cur:
                cur.execute("""
                    SELECT id FROM chat_messages 
                    WHERE incident_id = %s AND sender = 'SYSTEM' AND message LIKE '[CHAT SUMMARY CHECKPOINT]%'
                    ORDER BY created_at DESC LIMIT 1
                """, (incident_id,))
                last_checkpoint_row = cur.fetchone()
                
                if last_checkpoint_row:
                    last_id = last_checkpoint_row[0]
                    cur.execute("""
                        SELECT sender, message, created_at FROM chat_messages
                        WHERE incident_id = %s AND id > %s AND message NOT LIKE '[CHAT SUMMARY CHECKPOINT]%'
                        ORDER BY created_at ASC
                    """, (incident_id, last_id))
                else:
                    cur.execute("""
                        SELECT sender, message, created_at FROM chat_messages
                        WHERE incident_id = %s AND message NOT LIKE '[CHAT SUMMARY CHECKPOINT]%'
                        ORDER BY created_at ASC
                    """, (incident_id,))
                
                rows = cur.fetchall()
                if len(rows) < 10:
                    logger.info(f"[CHAT COMPACTION] Incident ID {incident_id} only has {len(rows)} messages since last checkpoint. Skipping.")
                    return
                
                chat_history_str = ""
                for sender, message, _ in rows:
                    chat_history_str += f"{sender}: {message}\n"
                
                prompt = (
                    "You are the Sovereign AI NOC Incident Analysis Copilot. Summarize the following incident chat history "
                    "between the Client (operator/user) and Operator/AI. Extract the key symptoms reported, "
                    "steps taken, and the current status. Do NOT lose diagnostic details. Keep the summary "
                    "under 150 words.\n\n"
                    f"Chat History:\n{chat_history_str}\n\n"
                    "Summary (start with '[CHAT SUMMARY CHECKPOINT]'):"
                )
                
                router = get_router()
                res = await router.execute_with_retry(50, prompt)
                if res["status"] == "SUCCESS":
                    summary_text = str(res.get("response", "")).strip()
                    if not summary_text.startswith("[CHAT SUMMARY CHECKPOINT]"):
                        summary_text = "[CHAT SUMMARY CHECKPOINT] " + summary_text
                    
                    cur.execute("SELECT client_id FROM chat_messages WHERE incident_id = %s LIMIT 1", (incident_id,))
                    client_row = cur.fetchone()
                    client_id = client_row[0] if client_row else "system"
                    
                    cur.execute("""
                        INSERT INTO chat_messages (client_id, sender, message, attachment_path, read_status, incident_id, is_system_msg, created_at)
                        VALUES (%s, 'SYSTEM', %s, '', 'SENT', %s, TRUE, NOW())
                    """, (client_id, summary_text, incident_id))
                    db.conn.commit()
                    logger.info(f"[CHAT COMPACTION] Successfully saved summary checkpoint for incident {incident_id}")
        except Exception as sub_err:
            logger.error(f"[CHAT COMPACTION] Database/LLM error: {sub_err}")
            try:
                db.conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        finally:
            if db and db.conn:
                db.close()
    except Exception as e:
        logger.error(f"[CHAT COMPACTION] Handler exception: {e}")


async def verification_handler(nc, msg):
    """NATS subscriber for verification scheduler tasks."""
    from engines.rag_engine import get_rag_engine
    from verification.rollback_engine import RollbackEngine
    try:
        db = get_rag_engine()
        db.connect()
        if not db.conn:
            return
        try:
            re = RollbackEngine(db.conn, nc)
            def _fetch_execs():
                with db.conn.cursor() as cur:
                    cur.execute("""
                        SELECT incident_id, id, action_name FROM approval_queue 
                        WHERE status = 'EXECUTED' AND created_at < NOW() - INTERVAL '3 minutes'
                        LIMIT 5
                    """)
                    return cur.fetchall()
            
            execs = await asyncio.to_thread(_fetch_execs)
            for row in execs:
                inc_id, state_id, action = row
                logger.info(f"[SCHEDULER VERIFY] Verifying execution state for Incident ID {inc_id}")
                
                verify_payload = {
                    "incident_id": str(inc_id),
                    "event_id": str(state_id),
                    "action": action,
                    "timestamp": datetime.now(timezone.utc).isoformat()
                }
                
                try:
                    ver_resp = await nc.request(
                        "agent.verify.result",
                        json.dumps(verify_payload).encode(),
                        timeout=2.0
                    )
                    verify_data = json.loads(ver_resp.data.decode())
                    rollback_needed = bool(verify_data.get("rollback_needed", False))
                    status_str = str(verify_data.get("verification_status") or "FAILED")
                    
                    def _update_verification():
                        with db.conn.cursor() as cur:
                            cur.execute("""
                                INSERT INTO verification_logs (
                                    incident_id, verification_status, service_alive, port_open,
                                    cpu_normalized, memory_normalized, logs_clean, rollback_needed, created_at
                                ) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, NOW())
                            """, (
                                inc_id, status_str,
                                bool(verify_data.get("service_alive", True)),
                                bool(verify_data.get("port_open", True)),
                                bool(verify_data.get("cpu_normalized", True)),
                                bool(verify_data.get("memory_normalized", True)),
                                bool(verify_data.get("logs_clean", True)),
                                rollback_needed
                            ))
                            
                            if rollback_needed:
                                cur.execute("UPDATE approval_queue SET status = 'FAILED' WHERE incident_id = %s", (inc_id,))
                            else:
                                cur.execute("UPDATE approval_queue SET status = 'VERIFIED' WHERE incident_id = %s", (inc_id,))
                            db.conn.commit()
                    
                    await asyncio.to_thread(_update_verification)
                    
                    if rollback_needed:
                        await re.trigger_rollback(inc_id, str(state_id), action)
                except Exception as ver_err:
                    logger.error(f"[SCHEDULER VERIFY] Verification request failed for incident {inc_id}: {ver_err}")
        except Exception as db_err:
            logger.error(f"[SCHEDULER VERIFY] Error in DB query: {db_err}")
        finally:
            if db and db.conn:
                db.close()
    except Exception as e:
        logger.error(f"[SCHEDULER VERIFY] Exception: {e}")
