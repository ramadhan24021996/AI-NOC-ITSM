"""Hybrid RAG 2.0/3.0 Engine facade combining pooling, BM25, and semantic retrieval."""

import logging
import os
from typing import Any, Dict, Optional

try:
    from .reranker import get_reranker
except ImportError:
    from engines.reranker import get_reranker

try:
    from google import genai
except Exception:
    genai = None

from .rag_bm25_mixin import RAGBM25Mixin
from .rag_db_mixin import (
    _POOL_LOCK,
    _POOL_MAX,
    _POOL_MAX_AGE,
    _POOL_MIN,
    _POOL_TIMEOUT,
    RAGConnectionMixin,
)
from .rag_embedding_mixin import RAGEmbeddingMixin
from .rag_hybrid_mixin import RAGHybridMixin

logger = logging.getLogger("RAG_ENGINE")


class RAGEngine(RAGConnectionMixin, RAGBM25Mixin, RAGHybridMixin, RAGEmbeddingMixin):
    _pool = None
    _pool_init_time = None
    _st_model = None
    _st_attempted = False
    _EXCLUDED_STATUSES = (
        "ARCHIVED",
        "REJECTED",
        "REJECTED_SANDBOX",
        "PENDING_HITL_REVIEW",
        "DEPRECATED",
    )

    def __init__(self):
        self.db_host = os.getenv("DB_HOST", "127.0.0.1")
        self.db_port = os.getenv("DB_PORT", "5432")
        self.db_name = os.getenv("DB_NAME", "osi_system")
        self.user = os.getenv("DB_USER", "postgres")
        self.password = os.getenv("DB_PASSWORD", "")
        self.conn = None
        self._conn_from_pool = False
        self._init_pool()

    async def embed_and_query_async(self, incident_text: str, limit=3, host_os: Optional[str] = None):
        return await super().embed_and_query_async(incident_text, limit=limit, host_os=host_os)

    def embed_and_query(self, incident_text: str, limit=3, host_os: Optional[str] = None):
        return super().embed_and_query(incident_text, limit=limit, host_os=host_os)

    def ingest_incremental_resolution(self, issue: str, root_cause: str, solution: str, success_rate: float = 1.0) -> Dict[str, Any]:
        return super().ingest_incremental_resolution(issue, root_cause, solution, success_rate=success_rate)


def get_rag_engine() -> RAGEngine:
    return RAGEngine()
