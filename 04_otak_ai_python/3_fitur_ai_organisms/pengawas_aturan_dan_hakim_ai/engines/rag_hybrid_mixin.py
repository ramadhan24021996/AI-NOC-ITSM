"""RRF hybrid search ranking and RAG 3.0 canary evaluation mixin."""

import logging
import sys
from typing import Optional

try:
    from .reranker import get_reranker
except ImportError:
    from engines.reranker import get_reranker

logger = logging.getLogger("RAG_ENGINE")


def _get_reranker_fn():
    facade = sys.modules.get(f"{__package__}.rag_engine") if __package__ else None
    return getattr(facade, "get_reranker", get_reranker) if facade else get_reranker


class RAGHybridMixin:
    """Handles RRF hybrid fusion, OS-affinity weighting, and RAG 3.0 canary rollout checks."""

    def reciprocal_rank_fusion(self, vector_results: list, bm25_results: list, k: int = 60, host_os: Optional[str] = None) -> list:
        """
        Multi-Factor Reciprocal Rank Fusion (RRF) with Pillar 4 Environment Compatibility:
        Blends Vector semantic rank + BM25 keyword rank + Historical Resolution Success Rate (RLOF weight)
        + Semantic Environment & Constraint Tagging (host OS affinity boost / cross-OS penalization).
        Final Score = Base_RRF * (0.55 + 0.25 * Success_Rate + 0.20 * Confidence) * status_boost * os_multiplier
        """
        doc_map = {}

        # Process Vector ranks
        for rank, doc in enumerate(vector_results):
            doc_id = str(doc.get("incident_id") or doc.get("id"))
            if doc_id not in doc_map:
                doc_map[doc_id] = dict(doc)
                doc_map[doc_id]["rrf_score"] = 0.0
            doc_map[doc_id]["rrf_score"] += 1.0 / (k + (rank + 1))
            doc_map[doc_id]["vector_rank"] = rank + 1

        # Process BM25 ranks
        for rank, doc in enumerate(bm25_results):
            doc_id = str(doc.get("incident_id") or doc.get("id"))
            if doc_id not in doc_map:
                doc_map[doc_id] = dict(doc)
                doc_map[doc_id]["rrf_score"] = 0.0
            doc_map[doc_id]["rrf_score"] += 1.0 / (k + (rank + 1))
            doc_map[doc_id]["bm25_rank"] = rank + 1

        norm_host_os = (host_os or "").lower().strip()
        filtered_doc_map = {}

        # Apply Multi-Factor Success, Freshness, Rule #6 Golden SOP & Pillar 4 Environment Calibration
        for doc_id, doc in doc_map.items():
            freshness = float(doc.get("freshness_score", 1.0) or 1.0)
            success_rate = float(doc.get("success_rate", freshness) or freshness)
            confidence = float(doc.get("calibrated_probability") or doc.get("similarity_score") or doc.get("confidence") or 0.85)
            status_val = str(doc.get("status", "ACTIVE") or "ACTIVE").upper()
            if status_val in self._EXCLUDED_STATUSES:
                continue
            tags_val = doc.get("tags") or []
            if not isinstance(tags_val, list):
                tags_val = []

            # Check OS environment constraint compatibility (Pillar 4)
            os_multiplier = 1.0
            if norm_host_os:
                is_win_target = any("windows" in t.lower() for t in tags_val if "target_os:" in t.lower())
                is_linux_target = any("linux" in t.lower() for t in tags_val if "target_os:" in t.lower())
                
                is_win_host = "win" in norm_host_os
                is_linux_host = "linux" in norm_host_os or "ubuntu" in norm_host_os or "debian" in norm_host_os
                
                if (is_win_host and is_linux_target) or (is_linux_host and is_win_target):
                    # Incompatible OS: Heavily penalize cross-OS SOP recommendations
                    os_multiplier = 0.05
                    logger.debug(f"[RAG RRF] Suppressing incompatible SOP {doc_id} (Host OS: {norm_host_os}, SOP tags: {tags_val})")
                elif (is_win_host and is_win_target) or (is_linux_host and is_linux_target):
                    # Compatible OS affinity bonus
                    os_multiplier = 1.25

            is_golden = (
                status_val in ("GOLDEN", "CANONICAL_GOLDEN_SOP")
                or ("GOLDEN_SOP_TIER1" in tags_val)
                or ("VERIFIED_RULE6" in tags_val)
            )
            status_boost = 1.25 if is_golden else (1.0 if status_val == "ACTIVE" else 0.85)
            calibration_multiplier = (0.55 + (0.25 * min(1.5, success_rate)) + (0.20 * min(1.0, confidence))) * status_boost * os_multiplier
            doc["calibrated_score"] = round(doc["rrf_score"] * calibration_multiplier, 4)
            doc["success_rate"] = success_rate
            doc["confidence"] = confidence
            doc["is_golden_sop"] = is_golden
            doc["os_compatibility_score"] = os_multiplier

            # Keep candidate unless it is completely incompatible cross-OS
            if os_multiplier > 0.1:
                filtered_doc_map[doc_id] = doc

        raw_list = list(filtered_doc_map.values()) if filtered_doc_map else list(doc_map.values())
        raw_list.sort(key=lambda x: x.get("calibrated_score", x["rrf_score"]), reverse=True)

        seen_content = set()
        fusion_list = []
        for doc in raw_list:
            sig = (
                str(doc.get("title") or "").strip().lower(),
                str(doc.get("symptoms") or "").strip().lower(),
                str(doc.get("root_cause") or "").strip().lower(),
                str(doc.get("resolution") or "").strip().lower(),
            )
            if any(sig) and sig in seen_content:
                continue
            if any(sig):
                seen_content.add(sig)
            fusion_list.append(doc)
        return fusion_list

    def query_hybrid_search(self, query_text: str, embedding_vector: list, limit=3, host_os: Optional[str] = None) -> list:
        """
        RAG 2.0 Hybrid Search Pipeline with Smart Redis Caching (5-minute TTL) & Pillar 4 OS Affinity:
          1. Redis Cache Check ('cache:rag:search:<hash>')
          2. Vector Top-10 (pgvector cosine similarity)
          3. BM25 Top-10 (PostgreSQL Full-Text Search literal keywords)
          4. Reciprocal Rank Fusion (RRF with host_os affinity)
          5. Cross-Encoder Reranker (Top-3 output)
        """
        from core.cache_manager import get_cache_manager
        cache_mgr = get_cache_manager()
        cache_key = f"{query_text}:os={host_os or 'any'}"
        cached_results = cache_mgr.get_rag_cache(cache_key)
        if cached_results:
            logger.info("[RAG 2.0] Returning cached hybrid reranked search results (TTL 5m active)")
            return cached_results[:limit]

        vec_top10 = self.query_similar_incidents(embedding_vector, limit=10)
        bm25_top10 = self.query_bm25_search(query_text, limit=10)

        # Handle empty cases gracefully
        if not vec_top10 and not bm25_top10:
            return [{"status": "DEGRADED", "source": "rag_engine_2.0", "error": "no_matching_vectors"}]

        rrf_candidates = self.reciprocal_rank_fusion(vec_top10, bm25_top10, host_os=host_os)
        
        # Step 5: Kirim candidate ke Cross-Encoder Reranker
        reranker = _get_reranker_fn()()
        top3_reranked = reranker.rerank(query_text, rrf_candidates, top_k=limit)
        
        # Cache results in Redis with 5-minute TTL (300s)
        cache_mgr.set_rag_cache(cache_key, top3_reranked, ttl=300)

        logger.info("[RAG 2.0] Hybrid Search complete. Vector: %d | BM25: %d | RRF: %d -> Reranked Top-%d (Cached 5m)",
                    len(vec_top10), len(bm25_top10), len(rrf_candidates), len(top3_reranked))
        return top3_reranked

    def evaluate_rag3_canary_decision(self, reranked_sops: list, fleet_count: int = 20) -> dict:
        """
        RAG 3.0 Canary A/B Rollout Decision Evaluator:
        If top 2 candidate SOPs have score delta <= 0.15, tags decision with rollout_mode: 'CANARY_5_PERCENT'.
        """
        from governance.prompt_canary_deployer import PromptCanaryDeployer
        deployer = PromptCanaryDeployer()
        return deployer.evaluate_playbook_canary_rollout(reranked_sops, fleet_size=fleet_count, delta_threshold=0.15)

