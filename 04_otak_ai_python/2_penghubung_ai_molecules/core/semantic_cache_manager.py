"""
Enterprise Agentic AI OS — Semantic Cache Manager
Sprint Q: Semantic Vector Cache Layer (Latensi < 20ms & Biaya -80%)

Menyimpan dan mencocokkan hasil penalaran AI untuk insiden/anomali serupa
berdasarkan Cosine Similarity pada TF-IDF n-gram vector embeddings.

Fitur:
  1. Cosine Similarity threshold matching (Default > 0.95)
  2. Latensi pencarian < 20ms (eliminasi latensi cloud LLM 1.5s)
  3. Redis vector storage dengan automatic TTL (7 hari) + Local Memory Fallback
  4. Metrics tracking: total_hits, total_misses, hit_rate_pct, cost_saved_usd
"""

import os
import re
import json
import time
import math
import hashlib
import logging
from typing import Dict, List, Any, Optional, Tuple
from datetime import datetime, timezone
from core.logger import get_deduplicated_logger

logger = get_deduplicated_logger("SEMANTIC_CACHE")

from .semantic_cache_storage import FastTextEmbedder, SemanticCacheStorageMixin


class SemanticCacheManager(SemanticCacheStorageMixin):
    """
    Production-grade Semantic Cache Manager for Enterprise Agentic AI.
    
    If query Cosine Similarity >= threshold (default 0.95):
        Return cached reasoning in < 20ms with 0% LLM cost.
    Else:
        Cache Miss -> Query LLM -> Store vector + response in Redis.
    """

    def __init__(
        self,
        similarity_threshold: float = float(os.environ.get("SEMANTIC_CACHE_THRESHOLD", "0.95")),
        default_ttl_sec: int = int(os.environ.get("SEMANTIC_CACHE_TTL_SEC", "604800")),  # 7 hari
        max_memory_entries: int = 1000,
    ):
        self.threshold = similarity_threshold
        self.default_ttl = default_ttl_sec
        self.max_memory_entries = max_memory_entries
        self.redis = self._connect_redis()
        
        from shared.runtime_paths import get_spool_db_path
        self._memory_cache: Dict[str, Dict[str, Any]] = {}
        self._spool_db_path = get_spool_db_path()
        self._init_disk_spooler()
        self._load_from_disk()

        # Cache statistics
        self._stats = {
            "total_queries": 0,
            "cache_hits": 0,
            "cache_misses": 0,
            "hit_rate_pct": 0.0,
            "total_latency_saved_ms": 0.0,
            "total_cost_saved_usd": 0.0,
            "average_lookup_latency_ms": 0.0,
        }

    _HOST_ENTITY_RE = re.compile(r"\b(?:pc|pos|srv|web|app|db|node|kasir|host)[-_]?[a-z0-9]{1,24}\b", re.IGNORECASE)
    _IPV4_ENTITY_RE = re.compile(r"\b(?:\d{1,3}\.){3}\d{1,3}\b")

    @classmethod
    def extract_entity_fingerprint(cls, text: str) -> List[str]:
        """Extracts exact normalized host identifiers and IPv4 addresses to prevent cross-host cache collisions."""
        raw = str(text or "")
        entities = set()
        for m in cls._HOST_ENTITY_RE.findall(raw):
            entities.add("host:" + m.lower())
        for m in cls._IPV4_ENTITY_RE.findall(raw):
            entities.add("ip:" + m)
        return sorted(entities)

    def get(self, query_text: str, tenant_id: str = "default", site_id: str = "default") -> Optional[Dict[str, Any]]:
        """
        Check if query matches an existing cached response with Cosine Similarity >= threshold.
        P3-1 Hardening: Enforces strict tenant_id, site_id, and host/IPv4 entity-fingerprint isolation
        so distinct hosts (e.g. PC-01 vs PC-02 or 10.0.0.1 vs 10.0.0.2) or tenants NEVER collide.
        """
        start_time = time.monotonic()
        self._stats["total_queries"] += 1

        if not query_text or len(query_text.strip()) < 5:
            self._stats["cache_misses"] += 1
            return None

        query_vec = FastTextEmbedder.get_vector(query_text)
        if not query_vec:
            self._stats["cache_misses"] += 1
            return None

        norm_tenant = str(tenant_id or "default").strip().lower()
        norm_site = str(site_id or "default").strip().lower()
        query_entities = self.extract_entity_fingerprint(query_text)

        candidates = self._get_all_entries()
        best_match: Optional[Dict[str, Any]] = None
        best_score = 0.0

        for entry in candidates:
            if str(entry.get("tenant_id", "default")).strip().lower() != norm_tenant:
                continue
            if str(entry.get("site_id", "default")).strip().lower() != norm_site:
                continue
            cached_entities = entry.get("entity_fingerprint")
            if cached_entities is None:
                cached_entities = self.extract_entity_fingerprint(entry.get("query_text", ""))
            if list(cached_entities) != query_entities:
                continue

            cached_vec = entry.get("vector", {})
            score = FastTextEmbedder.cosine_similarity(query_vec, cached_vec)
            if score > best_score:
                best_score = score
                best_match = entry

        elapsed_ms = round((time.monotonic() - start_time) * 1000, 2)
        self._stats["average_lookup_latency_ms"] = elapsed_ms

        if best_match and best_score >= self.threshold:
            self._stats["cache_hits"] += 1
            self._stats["total_latency_saved_ms"] += 1480.0  # Approx 1.5s saved per hit
            self._stats["total_cost_saved_usd"] += 0.005     # Approx $0.005 API cost saved
            self._stats["hit_rate_pct"] = round((self._stats["cache_hits"] / self._stats["total_queries"]) * 100, 1)

            logger.info(
                f"⚡ [SEMANTIC CACHE HIT] Similarity: {best_score:.3f} >= {self.threshold} | "
                f"Lookup: {elapsed_ms}ms | Cost Saved: $0.005"
            )

            response = dict(best_match.get("response", {}))
            response["_semantic_cache_hit"] = True
            response["_similarity"] = round(best_score, 4)
            response["_lookup_latency_ms"] = elapsed_ms
            response["_cached_at"] = best_match.get("timestamp")
            return response

        self._stats["cache_misses"] += 1
        self._stats["hit_rate_pct"] = round((self._stats["cache_hits"] / self._stats["total_queries"]) * 100, 1)
        logger.debug(f"[SEMANTIC CACHE MISS] Best similarity: {best_score:.3f} < {self.threshold} (Lookup: {elapsed_ms}ms)")
        return None

    def set(
        self,
        query_text: str,
        response: Dict[str, Any],
        ttl_sec: Optional[int] = None,
        tenant_id: str = "default",
        site_id: str = "default",
    ) -> bool:
        """
        Store a query vector and its reasoning response into Semantic Cache with tenant/site & entity binding.
        """
        if not query_text or not response:
            return False

        query_vec = FastTextEmbedder.get_vector(query_text)
        if not query_vec:
            return False

        norm_tenant = str(tenant_id or "default").strip().lower()
        norm_site = str(site_id or "default").strip().lower()
        entities = self.extract_entity_fingerprint(query_text)

        ttl = ttl_sec or self.default_ttl
        scoped_key_material = f"{norm_tenant}|{norm_site}|{'|'.join(entities)}|{query_text}"
        doc_id = hashlib.sha256(scoped_key_material.encode("utf-8")).hexdigest()[:32]
        cache_key = f"semantic_cache:{norm_tenant}:{norm_site}:{doc_id}"

        entry = {
            "id": doc_id,
            "tenant_id": norm_tenant,
            "site_id": norm_site,
            "entity_fingerprint": entities,
            "query_text": query_text,
            "vector": query_vec,
            "response": response,
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "hit_count": 0,
        }

        serialized = json.dumps(entry)

        if self.redis:
            try:
                self.redis.setex(cache_key, ttl, serialized)
                logger.info(f"💾 [SEMANTIC CACHE SET] Stored entry '{doc_id[:8]}' in Redis (TTL: {ttl}s)")
                return True
            except Exception as e:
                logger.error(f"[SEMANTIC CACHE] Redis set failed: {e}")

        # Local memory fallback
        if len(self._memory_cache) >= self.max_memory_entries:
            # Evict oldest entry (FIFO)
            first_key = next(iter(self._memory_cache))
            self._memory_cache.pop(first_key, None)

        self._memory_cache[cache_key] = entry
        self._spool_to_disk(cache_key, entry)
        logger.info(f"💾 [SEMANTIC CACHE SET] Stored entry '{doc_id[:8]}' in local memory cache & disk spool")
        return True

    def clear(self):
        """Flush semantic cache."""
        if self.redis:
            try:
                keys = self.redis.keys("semantic_cache:*")
                if keys:
                    self.redis.delete(*keys)
            except Exception as e:
                logger.error(f"[SEMANTIC CACHE] Clear error: {e}")

        self._memory_cache.clear()
        logger.info("[SEMANTIC CACHE] Cleared all cache entries.")

    def get_stats(self) -> Dict[str, Any]:
        """Return cache performance metrics."""
        return {
            **self._stats,
            "redis_connected": self.redis is not None,
            "threshold": self.threshold,
            "ttl_sec": self.default_ttl,
        }


# ── Global Singleton Factory ───────────────────────────────────────────────────
_semantic_cache_instance: Optional[SemanticCacheManager] = None

def get_semantic_cache_manager() -> SemanticCacheManager:
    global _semantic_cache_instance
    if _semantic_cache_instance is None:
        _semantic_cache_instance = SemanticCacheManager()
    return _semantic_cache_instance
