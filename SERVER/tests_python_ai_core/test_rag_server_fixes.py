"""
Unit tests for RAG Server fixes:
  1. RAGEngine._EXCLUDED_STATUSES blocks ARCHIVED/REJECTED_SANDBOX/PENDING_HITL_REVIEW/DEPRECATED
  2. RAGEngine.reciprocal_rank_fusion boosts status='GOLDEN' (1.25x) & VERIFIED_RULE6 tags and deduplicates identical content
  3. CrossEncoderReranker properly normalizes calibrated RRF scores so GOLDEN SOPs retain priority
"""
import os
import sys
import unittest

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from engines.rag_engine import RAGEngine
from engines.reranker import CrossEncoderReranker


class TestRAGServerFixes(unittest.TestCase):
    def test_excluded_statuses_covers_sandbox_and_deprecated(self):
        for st in ("ARCHIVED", "REJECTED", "REJECTED_SANDBOX", "PENDING_HITL_REVIEW", "DEPRECATED"):
            self.assertIn(st, RAGEngine._EXCLUDED_STATUSES)

    def test_rrf_boosts_golden_and_deduplicates_content(self):
        eng = object.__new__(RAGEngine)
        vec_res = [
            {
                "incident_id": "KNOW-DUP-1",
                "title": "SOP Restart Spooler",
                "symptoms": "printer stuck",
                "root_cause": "spooler hang",
                "resolution": "restart spooler",
                "status": "APPROVED",
                "similarity_score": 0.90,
                "freshness_score": 1.0,
            },
            {
                "incident_id": "KNOW-DUP-2",
                "title": "SOP Restart Spooler",
                "symptoms": "printer stuck",
                "root_cause": "spooler hang",
                "resolution": "restart spooler",
                "status": "APPROVED",
                "similarity_score": 0.89,
                "freshness_score": 1.0,
            },
            {
                "incident_id": "SOP-VEC-18",
                "title": "SOP Restart Print Spooler",
                "symptoms": "print queue stuck",
                "root_cause": "service spooler stopped",
                "resolution": "RESTART_SPOOLER",
                "status": "GOLDEN",
                "tags": ["VERIFIED_RULE6"],
                "similarity_score": 0.88,
                "freshness_score": 1.0,
            },
        ]
        fused = eng.reciprocal_rank_fusion(vec_res, [], k=60)
        ids = [d["incident_id"] for d in fused]
        # Duplicate KNOW-DUP-2 must be deduplicated out
        self.assertEqual(len(fused), 2)
        self.assertNotIn("KNOW-DUP-2", ids)
        # GOLDEN Rule #6 SOP must be marked is_golden_sop=True and ranked first
        self.assertEqual(fused[0]["incident_id"], "SOP-VEC-18")
        self.assertTrue(fused[0]["is_golden_sop"])

    def test_reranker_preserves_normalized_calibrated_golden_score(self):
        reranker = CrossEncoderReranker()
        reranker.model = None  # Force heuristic path
        cands = [
            {
                "incident_id": "SOP-VEC-18",
                "title": "SOP Restart Print Spooler",
                "symptoms": "printer stuck spooler stopped",
                "root_cause": "spooler hang",
                "resolution": "restart spooler",
                "rrf_score": 0.031,
                "calibrated_score": 0.042,
                "is_golden_sop": True,
            },
            {
                "incident_id": "NOISE-1",
                "title": "Random Excel Note",
                "symptoms": "printer ok",
                "root_cause": "other",
                "resolution": "none",
                "rrf_score": 0.016,
                "calibrated_score": 0.014,
                "is_golden_sop": False,
            },
        ]
        ranked = reranker.rerank("printer spooler hang", cands, top_k=2)
        self.assertEqual(ranked[0]["incident_id"], "SOP-VEC-18")
        self.assertGreater(ranked[0]["rerank_score"], ranked[1]["rerank_score"])


if __name__ == "__main__":
    unittest.main()
