"""Sub-millisecond TF-IDF & Character N-Gram Sparse Vector Embedder and storage mixin."""

import json
import logging
import math
import os
import re
from datetime import datetime, timezone
from typing import Any, Dict, List

from core.logger import get_deduplicated_logger

logger = get_deduplicated_logger("SEMANTIC_CACHE")

try:
    import redis
except ImportError:
    redis = None


class FastTextEmbedder:
    """
    Sub-millisecond TF-IDF & Character N-Gram Sparse Vector Embedder.
    Zero external heavy AI dependencies (pure Python math, < 2ms execution time).
    """

    @staticmethod
    def tokenize(text: str) -> List[str]:
        clean = re.sub(r"[^\w\s]", " ", text.lower())
        words = [w for w in clean.split() if len(w) > 1]
        # Add character 3-grams for typo-tolerant matching
        char_ngrams = []
        for w in words:
            if len(w) >= 3:
                for i in range(len(w) - 2):
                    char_ngrams.append(f"gram:{w[i:i+3]}")
        return words + char_ngrams

    @classmethod
    def get_vector(cls, text: str) -> Dict[str, float]:
        tokens = cls.tokenize(text)
        if not tokens:
            return {}
        
        counts: Dict[str, float] = {}
        for t in tokens:
            counts[t] = counts.get(t, 0.0) + 1.0

        # Term frequency L2 normalization
        magnitude = math.sqrt(sum(v * v for v in counts.values()))
        if magnitude == 0:
            return {}
        
        return {k: v / magnitude for k, v in counts.items()}

    @staticmethod
    def cosine_similarity(vec1: Dict[str, float], vec2: Dict[str, float]) -> float:
        if not vec1 or not vec2:
            return 0.0
        
        # Intersect keys for dot product
        common_keys = set(vec1.keys()).intersection(set(vec2.keys()))
        dot_product = sum(vec1[k] * vec2[k] for k in common_keys)
        return float(dot_product)


class SemanticCacheStorageMixin:
    """Handles disk spooling and Redis connection storage backend for SemanticCacheManager."""

    def _init_disk_spooler(self):
        """Initializes persistent disk spooling table in SQLite."""
        try:
            import sqlite3
            os.makedirs(os.path.dirname(self._spool_db_path), exist_ok=True)
            with sqlite3.connect(self._spool_db_path) as conn:
                conn.execute("""
                    CREATE TABLE IF NOT EXISTS semantic_cache_spool (
                        cache_key TEXT PRIMARY KEY,
                        data_json TEXT NOT NULL,
                        created_at TEXT NOT NULL
                    )
                """)
                conn.commit()
        except Exception as e:
            logger.warning(f"[SEMANTIC CACHE] Disk spooler init skipped: {e}")

    def _spool_to_disk(self, cache_key: str, entry: Dict[str, Any]):
        """Persists cache entry to SQLite disk spool."""
        try:
            import sqlite3
            with sqlite3.connect(self._spool_db_path) as conn:
                conn.execute(
                    "INSERT OR REPLACE INTO semantic_cache_spool (cache_key, data_json, created_at) VALUES (?, ?, ?)",
                    (cache_key, json.dumps(entry, ensure_ascii=False), datetime.now(timezone.utc).isoformat())
                )
                conn.commit()
        except Exception as e:
            logger.debug(f"[SEMANTIC CACHE] Disk spool write failed: {e}")

    def _load_from_disk(self):
        """Loads spooled cache entries from SQLite disk on startup."""
        try:
            import sqlite3
            if not os.path.exists(self._spool_db_path):
                return
            with sqlite3.connect(self._spool_db_path) as conn:
                conn.row_factory = sqlite3.Row
                cursor = conn.cursor()
                cursor.execute("SELECT cache_key, data_json FROM semantic_cache_spool LIMIT 500")
                rows = cursor.fetchall()
                for r in rows:
                    key = r["cache_key"]
                    entry = json.loads(r["data_json"])
                    self._memory_cache[key] = entry
                if rows:
                    logger.info(f"[SEMANTIC CACHE] Restored {len(rows)} cached entries from disk spool.")
        except Exception as e:
            logger.debug(f"[SEMANTIC CACHE] Disk spool load failed: {e}")

    def _connect_redis(self):
        if not redis:
            logger.warning("[SEMANTIC CACHE] redis-py not installed. Using local in-memory semantic cache.")
            return None

        redis_host = os.environ.get("REDIS_HOST", "redis")
        redis_port = int(os.environ.get("REDIS_PORT", "6379"))
        redis_pass = os.environ.get("REDIS_PASSWORD") or os.environ.get("OSI_SECURITY_KEY")

        try:
            r = redis.Redis(
                host=redis_host,
                port=redis_port,
                password=redis_pass,
                decode_responses=True,
                socket_timeout=1.5,
                socket_connect_timeout=1.5
            )
            r.ping()
            logger.info(f"[SEMANTIC CACHE] Connected to Redis ({redis_host}:{redis_port})")
            return r
        except Exception as e:
            logger.warning(f"[SEMANTIC CACHE] Redis unavailable ({e}). Fallback to local memory cache.")
            return None

    def _get_all_entries(self) -> List[Dict[str, Any]]:
        """Retrieve all candidate cache entries from Redis or local memory."""
        entries = []
        if self.redis:
            try:
                keys = self.redis.keys("semantic_cache:*")
                for k in keys[:500]:  # Cap scan to 500 candidate vectors for ultra-fast lookup
                    val = self.redis.get(k)
                    if val:
                        try:
                            entries.append(json.loads(val))
                        except Exception:
                            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                return entries
            except Exception as e:
                logger.error(f"[SEMANTIC CACHE] Error fetching keys from Redis: {e}")

        # Fallback local memory
        return list(self._memory_cache.values())
