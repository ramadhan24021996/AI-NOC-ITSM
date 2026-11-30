import asyncio
import json
import logging
import os
import re
import sys
import nats

from pathlib import Path as _Path
_MOL_DIR = next(
    (str(_p / '2_penghubung_ai_molecules') for _p in _Path(__file__).resolve().parents if (_p / '2_penghubung_ai_molecules').is_dir()),
    '/app/2_penghubung_ai_molecules',
)
if _MOL_DIR not in sys.path:
    sys.path.insert(0, _MOL_DIR)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

from engines.rag_engine import RAGEngine

logging.basicConfig(level=logging.INFO, format="%(asctime)s - %(name)s - %(levelname)s - %(message)s")
logger = logging.getLogger("RAG_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")
_SAFE_NATS_URL = re.sub(r"://[^@]+@", "://***@", NATS_URL)


async def _connect_nats_with_retry():
    """Connect to NATS with exponential backoff so startup DNS races never crash-loop the service."""
    delay = 2.0
    attempt = 0
    while True:
        attempt += 1
        try:
            nc = await nats.connect(
                NATS_URL,
                reconnect_time_wait=2,
                max_reconnect_attempts=-1,
                connect_timeout=5,
            )
            logger.info("Connected to NATS at %s (attempt %d).", _SAFE_NATS_URL, attempt)
            return nc
        except Exception as exc:
            logger.warning(
                "NATS connect attempt %d failed (%s); retrying in %.1fs...",
                attempt, exc, delay,
            )
            await asyncio.sleep(delay)
            delay = min(15.0, delay * 1.5)


def _query_direct_vector_sync(embedding_vector, limit: int):
    with RAGEngine() as eng:
        return eng.query_similar_incidents(embedding_vector=embedding_vector, limit=limit)


def _backfill_sync(limit: int = 100, incident_ids=None):
    with RAGEngine() as eng:
        return eng.backfill_missing_embeddings(limit=limit, incident_ids=incident_ids)


async def main():
    nc = await _connect_nats_with_retry()

    # Warm up connection pool once on boot
    with RAGEngine() as boot_eng:
        if not boot_eng.conn:
            logger.warning("[RAG_SERVICE] Initial DB probe failed; requests will retry pool lazily.")

    async def _run_startup_backfill():
        try:
            res = await asyncio.to_thread(_backfill_sync, 100, None)
            logger.info("[RAG_SERVICE] Startup embedding backfill summary: %s", res)
        except Exception as exc:
            logger.warning("[RAG_SERVICE] Startup backfill error (non-fatal): %s", exc)

    asyncio.create_task(_run_startup_backfill())

    async def request_handler(msg):
        reply = msg.reply
        try:
            data = json.loads(msg.data.decode("utf-8"))
            logger.info("Processing RAG query for similar incidents...")

            query_text = (
                data.get("incident_text")
                or data.get("symptoms")
                or data.get("title")
                or data.get("description")
                or ""
            )
            limit = int(data.get("limit") or 3)
            host_os = data.get("host_os")

            if not query_text and data.get("embedding_vector"):
                results = await asyncio.to_thread(
                    _query_direct_vector_sync, data.get("embedding_vector"), limit
                )
                response = {"status": "success", "results": results}
            else:
                if not query_text:
                    query_text = json.dumps(data)

                def _exec_query():
                    with RAGEngine() as req_eng:
                        return req_eng.embed_and_query(
                            incident_text=query_text,
                            limit=limit,
                            host_os=host_os,
                        )

                result_data = await asyncio.to_thread(_exec_query)
                response = {
                    "status": "success",
                    "results": result_data.get("results", []),
                    "embedding_vector": result_data.get("embedding_vector"),
                    "graph_context": result_data.get("graph_context", ""),
                    "metadata": result_data.get("metadata", {}),
                }
        except Exception as e:
            logger.error("Error processing RAG request: %s", e)
            response = {"status": "error", "error": str(e)}

        if reply:
            await nc.publish(reply, json.dumps(response).encode("utf-8"))

    async def self_learned_handler(msg):
        """Phase 3 subscriber: embed newly ingested Rule #6 Post-Mortems & clear RAG cache."""
        try:
            payload = json.loads(msg.data.decode("utf-8")) if msg.data else {}
            vector_id = str(payload.get("vector_id") or "").strip()
            ids = [vector_id] if vector_id else None
            res = await asyncio.to_thread(_backfill_sync, 10, ids)
            logger.info("[RAG_SERVICE] Processed ai.knowledge.self_learned (%s): %s", vector_id or "all", res)
        except Exception as exc:
            logger.warning("[RAG_SERVICE] Error handling ai.knowledge.self_learned: %s", exc)

    async def reindex_handler(msg):
        """Reindex subscriber: embed all NULL rows in knowledge_vectors & clear Redis RAG cache."""
        try:
            payload = json.loads(msg.data.decode("utf-8")) if msg.data else {}
            limit = int(payload.get("limit") or 200)
            res = await asyncio.to_thread(_backfill_sync, limit, None)
            logger.info("[RAG_SERVICE] Processed ai.engine.rag.reindex: %s", res)
            if msg.reply:
                await nc.publish(msg.reply, json.dumps(res).encode("utf-8"))
        except Exception as exc:
            logger.warning("[RAG_SERVICE] Error handling ai.engine.rag.reindex: %s", exc)
            if msg.reply:
                await nc.publish(msg.reply, json.dumps({"status": "error", "error": str(exc)}).encode("utf-8"))

    await nc.subscribe("ai.engine.rag", queue="rag-service-group", cb=request_handler)
    await nc.subscribe("ai.knowledge.self_learned", queue="rag-service-group", cb=self_learned_handler)
    await nc.subscribe("ai.engine.rag.reindex", queue="rag-service-group", cb=reindex_handler)
    logger.info(
        "RAG Service active on 'ai.engine.rag', 'ai.knowledge.self_learned', 'ai.engine.rag.reindex' (group: rag-service-group)."
    )

    while True:
        await asyncio.sleep(3600)


if __name__ == "__main__":
    asyncio.run(main())
