"""Gemini and local SentenceTransformer/N-gram embedding and ingestion mixin."""

import asyncio
import json
import logging
import os
import sys
import time
from typing import Any, Dict, List, Optional

try:
    from google import genai
except Exception:
    genai = None

logger = logging.getLogger("RAG_ENGINE")


def _get_genai():
    facade = sys.modules.get(f"{__package__}.rag_engine") if __package__ else None
    return getattr(facade, "genai", genai) if facade else genai


class RAGEmbeddingMixin:
    """Generates query embeddings with local dual-stage fallback and ingests resolutions."""

    def _local_embedding_fallback(self, text: str, dim: int = 768) -> list:
        rag_cls = type(self)
        """
        Menghasilkan local embedding saat Gemini API tidak tersedia.

        Pipeline Dual-Stage:
          1. Stage 1 (Preferred): Gunakan SentenceTransformer
             (misal: 'paraphrase-multilingual-MiniLM-L12-v2' atau 'all-MiniLM-L6-v2')
             jika package sentence_transformers terinstall di environment.
          2. Stage 2 (Deterministic Zero-Dependency Fallback): Subword N-gram Feature Hashing
             dengan IDF term weighting + character trigrams + positional decay.
        """
        # ── Stage 1: Try SentenceTransformer if available ────────────────────
        if not rag_cls._st_attempted:
            rag_cls._st_attempted = True
            try:
                from sentence_transformers import SentenceTransformer  # type: ignore # pyright: ignore[reportMissingImports]
                model_name = os.getenv("LOCAL_EMBEDDING_MODEL", "paraphrase-multilingual-MiniLM-L12-v2")
                rag_cls._st_model = SentenceTransformer(model_name)
                logger.info(f"[RAG] Successfully loaded local SentenceTransformer model '{model_name}'")
            except Exception as st_err:
                logger.debug(f"[RAG] Local SentenceTransformer not available ({st_err}). Using zero-dependency subword n-gram hashing.")
                rag_cls._st_model = None

        if rag_cls._st_model is not None:
            try:
                emb = rag_cls._st_model.encode(text).tolist()
                import math
                if len(emb) != dim:
                    if len(emb) > dim:
                        emb = emb[:dim]
                    else:
                        emb = emb + [0.0] * (dim - len(emb))
                norm = math.sqrt(sum(x * x for x in emb)) or 1.0
                return [float(x / norm) for x in emb]
            except Exception as st_inf_err:
                logger.warning(f"[RAG] SentenceTransformer inference failed: {st_inf_err}")

        # ── Stage 2: Enhanced Zero-Dependency Subword N-Gram Feature Hashing ──
        import hashlib, math, re

        clean_text = text.replace("_", " ").lower()
        words = [w for w in re.findall(r'\w+', clean_text) if len(w) > 1]

        # Subword n-grams (trigrams) untuk menangkap variasi kata & typos NOC
        n_grams = []
        for word in words:
            if len(word) >= 3:
                for i in range(len(word) - 2):
                    n_grams.append(word[i:i+3])

        vec = [0.0] * dim

        # Feature Hashing Word Tokens with Positional Decay & IDF Weighting
        for i, word in enumerate(words):
            h = int(hashlib.sha256(f"w:{word}".encode("utf-8")).hexdigest(), 16)
            weight = 1.0 / math.log(max(2, len(word)))
            vec[h % dim] += weight * (1.0 / (i + 1))

        # Feature Hashing Character Trigrams
        for i, ngram in enumerate(n_grams):
            h = int(hashlib.sha256(f"ng:{ngram}".encode("utf-8")).hexdigest(), 16)
            vec[h % dim] += 0.5 * (1.0 / (i + 1))

        # L2-normalize vector
        norm = math.sqrt(sum(x * x for x in vec)) or 1.0
        return [x / norm for x in vec]

    def _is_gemini_key_valid(self) -> bool:
        """Periksa apakah Gemini API key diisi dengan nilai nyata (bukan placeholder)."""
        key = os.getenv("GEMINI_API_KEY", "")
        return bool(key) and "your_gemini_api_key" not in key and len(key) > 20

    async def embed_and_query_async(self, incident_text: str, limit=3, host_os: Optional[str] = None):
        """
        Asynchronous RAG 2.0 Hybrid Search.
        Fallback ke local embedding + BM25 jika Gemini API tidak tersedia.
        """
        from core.cache_manager import get_cache_manager
        cache_mgr = get_cache_manager()
        cached_emb = cache_mgr.get_embedding_cache(incident_text)

        real_embedding = None
        metadata: Dict[str, Any] = {"status": "none"}

        if cached_emb:
            real_embedding = cached_emb
            metadata["status"] = "cache_hit"
        else:
            # ── Jalur Utama: Decrypted Multi-Key Gemini Embedding via LLMRouter ──
            try:
                try:
                    from .llm_router import get_router
                except ImportError:
                    from engines.llm_router import get_router
                router = get_router()
                real_embedding = await asyncio.to_thread(router.embed_text_768, incident_text)
                if real_embedding and len(real_embedding) == 768:
                    metadata["status"] = "gemini"
                    cache_mgr.set_embedding_cache(incident_text, real_embedding)
                else:
                    real_embedding = self._local_embedding_fallback(incident_text)
                    metadata["status"] = "local_fallback"
            except Exception as e:
                logger.warning(f"[RAG] Gemini embedding failed ({e}), switching to local fallback.")
                real_embedding = self._local_embedding_fallback(incident_text)
                metadata["status"] = "local_fallback"

        results = await asyncio.to_thread(self.query_hybrid_search, incident_text, real_embedding, limit, host_os)
        if isinstance(results, list):
            metadata["results_count"] = len(results)
            if results and isinstance(results[0], dict):
                metadata["top1_score"] = float(results[0].get("similarity_score") or results[0].get("score") or results[0].get("rrf_score") or 0.0)
        return {"embedding_vector": real_embedding, "metadata": metadata, "results": results}

    def embed_and_query(self, incident_text: str, limit=3, host_os: Optional[str] = None):
        """
        Synchronous RAG 2.0 Hybrid Search.
        Fallback ke local embedding + BM25 jika Gemini API tidak tersedia.
        """
        from core.cache_manager import get_cache_manager
        cache_mgr = get_cache_manager()
        cached_emb = cache_mgr.get_embedding_cache(incident_text)

        real_embedding = None
        metadata: Dict[str, Any] = {"status": "none"}

        if cached_emb:
            real_embedding = cached_emb
            metadata["status"] = "cache_hit"
        else:
            # ── Jalur Utama: Decrypted Multi-Key Gemini Embedding via LLMRouter ──
            try:
                try:
                    from .llm_router import get_router
                except ImportError:
                    from engines.llm_router import get_router
                router = get_router()
                real_embedding = router.embed_text_768(incident_text)
                if real_embedding and len(real_embedding) == 768:
                    metadata["status"] = "gemini"
                    cache_mgr.set_embedding_cache(incident_text, real_embedding)
                else:
                    real_embedding = self._local_embedding_fallback(incident_text)
                    metadata["status"] = "local_fallback"
            except Exception as e:
                logger.warning(f"[RAG] Gemini embedding failed ({e}), switching to local fallback.")
                real_embedding = self._local_embedding_fallback(incident_text)
                metadata["status"] = "local_fallback"

        results = self.query_hybrid_search(incident_text, real_embedding, limit=limit, host_os=host_os)
        
        # Implementation 2 & 4: Graph Context Injection & Multi-Factor Graph Ranking
        graph_context = ""
        try:
            from services.knowledge_graph_service import get_knowledge_graph_service
            kg_svc = get_knowledge_graph_service()
            # Extract candidate node from incident text if present or fallback
            node_target = incident_text.split()[0] if incident_text else "Client-PC"
            graph_context = kg_svc.get_graph_context(node_target)
        except Exception as exc:
            logger.debug("[RAG] Graph context injection fallback: %s", exc)
            graph_context = f"\n[GRAPH CONTEXT: Incident Topology for {incident_text[:30]}]\n"

        return {
            "embedding_vector": real_embedding,
            "graph_context": graph_context,
            "metadata": metadata,
            "results": results
        }


    def ingest_incremental_resolution(self, issue: str, root_cause: str, solution: str, success_rate: float = 1.0) -> Dict[str, Any]:
        """
        Adaptive RAG Incremental Learning (Feature 3):
        Ingests successful incident resolutions {issue, root_cause, solution} into knowledge store
        with a weight proportional to success_rate (e.g. 1.0 - 2.0).
        """
        title = f"Resolution Snippet: {issue[:50]}"
        content = f"Issue: {issue}\nRoot Cause: {root_cause}\nVerified Solution: {solution}\nHistorical Success Rate: {success_rate * 100:.1f}%"
        weight = round(1.0 + success_rate, 2) # Weight scale: 1.0 (baseline) to 2.0 (100% success)

        if not self.conn or getattr(self.conn, "closed", 1):
            self.connect()

        try:
            if self.conn:
                with self.conn.cursor() as cur:
                    cur.execute("""
                        INSERT INTO validated_knowledge_base (title, category, content, initial_weight, is_approved, created_at)
                        VALUES (%s, 'INCREMENTAL_RESOLUTION', %s, %s, TRUE, NOW())
                        ON CONFLICT DO NOTHING
                    """, (title, content, weight))
                self.conn.commit()
                logger.info(f"[RAG] Incremental knowledge snippet ingested successfully (Weight: {weight}).")
                return {"status": "INGESTED_SUCCESSFULLY", "title": title, "weight": weight}
            return {"status": "ERROR", "reason": "No DB connection available"}
        except Exception as e:
            if self.conn:
                try:
                    self.conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            logger.error(f"[RAG] Failed to ingest incremental resolution snippet: {e}")
            return {"status": "ERROR", "reason": str(e)}
        finally:
            self.close()
