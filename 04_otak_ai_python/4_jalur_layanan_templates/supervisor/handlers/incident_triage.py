"""
supervisor/handlers/incident_triage.py
--------------------------------------
Telemetry Reasoning Pipeline orchestrator delegating to modular stage handlers:
  - triage_llm_schema.py : execute_validated_llm
  - triage_preflight.py  : security shield, episode dedup gate, probe, DAG, inbox check
  - triage_context.py    : asset, temporal, multi-host, parallel engines, hypothesis, OCAI
  - triage_debate.py     : fast-track bypass & multi-round consensus debate
  - triage_hitl_agents.py: isolated agents, clock drift, adversarial critic, question/CFE
  - triage_execution.py  : safety layer, decision package, Rule #6 execution & graph audit
"""
import asyncio
import datetime as dt_mod
import json
import logging
import time
import traceback

try:
    from telemetry import telemetry
    from supervisor.handlers.triage_llm_schema import execute_validated_llm
    from supervisor.handlers.triage_preflight import run_preflight_stage
    from supervisor.handlers.triage_context import gather_cognitive_context
    from supervisor.handlers.triage_debate import run_consensus_and_debate_stage
    from supervisor.handlers.triage_execution import execute_governance_and_persist
except ImportError:
    from telemetry import telemetry
    from supervisor.handlers.triage_llm_schema import execute_validated_llm
    from supervisor.handlers.triage_preflight import run_preflight_stage
    from supervisor.handlers.triage_context import gather_cognitive_context
    from supervisor.handlers.triage_debate import run_consensus_and_debate_stage
    from supervisor.handlers.triage_execution import execute_governance_and_persist

logger = logging.getLogger("AI_SUPERVISOR.incident_handler")

__all__ = ["execute_validated_llm", "message_handler"]


async def _handle_triage_failure(msg, nc, ctx: dict, exc: Exception) -> None:
    logger.error(f"Error processing message: {exc}\n{traceback.format_exc()}")
    rag = ctx.get("rag")
    incident_id = ctx.get("incident_id")
    event_id = ctx.get("event_id")
    data = ctx.get("data") or {}

    err_str = str(exc)
    if ("validation error" in err_str.lower() or exc.__class__.__name__ == "ValidationError") and rag and rag.conn:
        try:
            with rag.conn.cursor() as cur:
                cur.execute(
                    """
                    INSERT INTO ai_audit_trail (incident_id, event_id, raw_prompt, llm_response, action_executed, created_at)
                    VALUES (%s, %s, %s, %s, %s, NOW())
                    """,
                    (incident_id or 0, event_id, "SCHEMA_ENFORCEMENT_AGENT", err_str[:1000], "SCHEMA_INVALID_EXCEPTION"),
                )
                rag.conn.commit()
        except Exception as audit_err:
            logger.error(f"Failed to log schema validation to audit trail: {audit_err}")

    try:
        site_id_dlq = "global"
        try:
            raw_site = data.get("site_id") or data.get("message", {}).get("site_id", "global")
            site_id_dlq = str(raw_site).lower().replace(".", "_").replace(" ", "_")
        except Exception:
            logger.debug("_ = None suppressed")
        dlq_payload = {
            "failed_at": dt_mod.datetime.now(dt_mod.timezone.utc).isoformat(),
            "error_reason": str(exc),
            "raw_data": msg.data.decode() if msg.data else "",
            "site_id": site_id_dlq,
        }
        dlq_subject = f"dlq.site.{site_id_dlq}"
        if nc:
            await nc.publish(dlq_subject, json.dumps(dlq_payload).encode())
        logger.info(f"Event successfully pushed to AI Dead Letter Queue ({dlq_subject})")
        if not ctx.get("msg_acknowledged"):
            await msg.ack()
            ctx["msg_acknowledged"] = True
    except Exception as dlq_err:
        logger.critical(f"Failed to push to DLQ: {dlq_err}")
        if not ctx.get("msg_acknowledged"):
            await msg.nak()
            ctx["msg_acknowledged"] = True


async def message_handler(msg, nc=None):
    """End-to-end telemetry triage pipeline handler."""
    if nc is None:
        nc = getattr(msg, "_nc", None) or getattr(msg, "nc", None)
    latencies = {"retrieval_ms": 0.0, "embedding_ms": 0.0, "llm_ms": 0.0, "total_latency_ms": 0.0}
    ctx: dict = {
        "start_time": time.time(),
        "telemetry_trace_id": None,
        "telemetry_t0": time.monotonic(),
        "latencies": latencies,
        "telemetry_confidence": 0.0,
        "rag": None,
        "msg_acknowledged": False,
        "data": {},
        "critic_res": {},
        "cfe_res": None,
        "event_id": None,
        "incident_id": None,
        "severity_str": "UNKNOWN",
    }
    try:
        should_continue = await run_preflight_stage(msg, nc, ctx)
        if not should_continue:
            return
        await gather_cognitive_context(nc, ctx)
        await run_consensus_and_debate_stage(nc, ctx)
        await execute_governance_and_persist(nc, msg, ctx)
    except json.JSONDecodeError:
        logger.error("Failed to decode message JSON.")
        if not ctx["msg_acknowledged"]:
            await msg.nak()
            ctx["msg_acknowledged"] = True
    except Exception as exc:
        await _handle_triage_failure(msg, nc, ctx, exc)
    finally:
        telemetry_trace_id = ctx.get("telemetry_trace_id")
        if telemetry_trace_id:
            try:
                latencies["total_latency_ms"] = (time.monotonic() - ctx["telemetry_t0"]) * 1000
                asyncio.create_task(telemetry.record_incident_resolved(
                    incident_id=str(ctx.get("incident_id") or telemetry_trace_id),
                    trace_id=telemetry_trace_id,
                    confidence=ctx["telemetry_confidence"],
                    latencies=latencies,
                    is_false_positive=False,
                ))
            except Exception as t_err:
                logger.error(f"[Telemetry] Final emission failed: {t_err}")

        rag = ctx.get("rag")
        if rag and rag.conn:
            try:
                rag.close()
                logger.info("Closed DB connection in message_handler.")
            except Exception:
                logger.debug("_ = None suppressed")
