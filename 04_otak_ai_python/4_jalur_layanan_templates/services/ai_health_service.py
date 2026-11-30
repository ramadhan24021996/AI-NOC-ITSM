"""
Enterprise Autonomous AI OS — Phase 6: Step 6.3
AI Health Monitor Service

Menyediakan API internal untuk AI OS health metrics:
  - Runtime states semua workers
  - Meta-cognition statistics
  - Knowledge freshness summary
  - Learning queue depth
  - Evolution proposals
  - System audit status

Dikonsumsi oleh Dashboard Server via NATS Request-Reply:
  Subject: "ai.health.status"
  Subject: "ai.health.cognition"
  Subject: "ai.health.knowledge"
  Subject: "ai.health.evolution"
"""

import asyncio
import json
import logging
import os

from shared.nats_helper import connect_nats_with_retry, mask_nats_url

logger = logging.getLogger("AI_HEALTH_MONITOR")

NATS_URL = os.getenv("NATS_URL", "nats://nats:4222")
DB_HOST  = os.getenv("DB_HOST",  "postgres")
DB_PORT  = os.getenv("DB_PORT",  "5432")
DB_NAME  = os.getenv("DB_NAME",  "osi_system")
DB_USER  = os.getenv("DB_USER",  "postgres")
DB_PASS  = os.getenv("DB_PASSWORD", "")


def _get_db():
    try:
        from shared.db_pool import get_db_connection
        return get_db_connection()
    except Exception:
        import psycopg2
        return psycopg2.connect(
            host=DB_HOST, port=DB_PORT, database=DB_NAME,
            user=DB_USER, password=DB_PASS, connect_timeout=5
        )


async def handle_health_status(msg):
    """Worker runtime states from Redis."""
    try:
        from runtime.ai_runtime_state import AIRuntimeRegistry
        states = await asyncio.to_thread(AIRuntimeRegistry.get_all_worker_states)
        events = await asyncio.to_thread(lambda: AIRuntimeRegistry.get_recent_events(limit=10))
        await msg.respond(json.dumps({
            "status":  "ok",
            "workers": states,
            "recent_events": events,
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def handle_cognition_metrics(msg):
    """Meta-cognition statistics."""
    def _query():
        conn = _get_db()
        try:
            from cognition.meta_cognition import MetaCognitionLayer
            mc = MetaCognitionLayer(db_conn=conn)
            metrics = mc.get_recent_metrics(limit=20)
            hallucination_rate = mc.get_hallucination_rate(last_n_days=7)
            return metrics, hallucination_rate
        finally:
            if conn:
                conn.close()

    try:
        metrics, hallucination_rate = await asyncio.to_thread(_query)
        await msg.respond(json.dumps({
            "status":           "ok",
            "recent":           metrics,
            "hallucination_pct_7d": hallucination_rate,
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def handle_knowledge_health(msg):
    """Knowledge freshness and gap report."""
    def _query():
        conn = _get_db()
        try:
            from knowledge.knowledge_fabric import KnowledgeFabric
            fabric = KnowledgeFabric(db_conn=conn)
            freshness = fabric.get_freshness_report()
            gaps = fabric.find_knowledge_gaps()
            return freshness, gaps
        finally:
            if conn:
                conn.close()

    try:
        freshness, gaps = await asyncio.to_thread(_query)
        await msg.respond(json.dumps({
            "status":   "ok",
            "freshness": freshness,
            "gaps":      gaps[:10],
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def handle_evolution_proposals(msg):
    """Pending evolution proposals."""
    def _query():
        conn = _get_db()
        try:
            from evolution.evolution_engine import EvolutionEngine
            engine = EvolutionEngine(db_conn=conn)
            return engine.get_pending_proposals()
        finally:
            if conn:
                conn.close()

    try:
        proposals = await asyncio.to_thread(_query)
        await msg.respond(json.dumps({
            "status":    "ok",
            "proposals": proposals,
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def handle_goals(msg):
    """Active AI goals and progress."""
    def _query():
        conn = _get_db()
        try:
            from planning.goal_engine import GoalEngine
            ge = GoalEngine(db_conn=conn)
            return ge.get_active_goals()
        finally:
            if conn:
                conn.close()

    try:
        goals = await asyncio.to_thread(_query)
        await msg.respond(json.dumps({
            "status": "ok",
            "goals":  goals,
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def handle_world_summary(msg):
    """Infrastructure world model summary."""
    def _query():
        conn = _get_db()
        try:
            from knowledge.world_model import WorldModel
            wm = WorldModel(db_conn=conn)
            return wm.get_infrastructure_summary()
        finally:
            if conn:
                conn.close()

    try:
        summary = await asyncio.to_thread(_query)
        await msg.respond(json.dumps({
            "status": "ok",
            "infrastructure": summary,
        }).encode())
    except Exception as e:
        await msg.respond(json.dumps({"status": "error", "error": str(e)}).encode())


async def main():
    logging.basicConfig(level=logging.INFO, format="%(asctime)s - %(name)s - %(levelname)s - %(message)s")
    logger.info("[AI_HEALTH_MONITOR] Starting service, connecting to NATS at %s", mask_nats_url(NATS_URL))

    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="AI_HEALTH_MONITOR",
    )

    await nc.subscribe("ai.health.status",       cb=handle_health_status)
    await nc.subscribe("ai.health.cognition",    cb=handle_cognition_metrics)
    await nc.subscribe("ai.health.knowledge",    cb=handle_knowledge_health)
    await nc.subscribe("ai.health.evolution",    cb=handle_evolution_proposals)
    await nc.subscribe("ai.health.goals",        cb=handle_goals)
    await nc.subscribe("ai.health.world",        cb=handle_world_summary)

    logger.info("[AI_HEALTH_MONITOR] Subscribed to ai.health.* subjects")

    try:
        while True:
            await asyncio.sleep(1)
    finally:
        await nc.close()


if __name__ == "__main__":
    asyncio.run(main())
