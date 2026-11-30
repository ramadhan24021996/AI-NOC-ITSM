"""
SERVER.python_ai_core.engines.agentic_rag_engine
=================================================
Enterprise Multi-Step Agentic RAG Engine.

Menerapkan 4 Pilar Utama Agentic RAG:
  1. ReAct Reasoning Loop (Plan -> Act -> Observe -> Reflect)
  2. Corrective RAG (CRAG): Auto-reformulate & Graph Fallback jika relevance < 0.70
  3. GraphRAG: High-resolution Topology Search via KnowledgeGraphService (CMDB & Causal DAG)
  4. Actionable Executable Plan DTO: Output berupa DTO siap eksekusi + Narasi Voice JARVIS
"""

import asyncio
import json
import logging
import os
import sys
import time
import re
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger("AGENTIC_RAG_ENGINE")

# Ensure python_ai_core modules are resolvable
sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

try:
    from engines.rag_engine import RAGEngine
except ImportError:
    try:
        from engines.rag_engine import RAGEngine
    except ImportError:
        from .rag_engine import RAGEngine

try:
    from services.knowledge_graph_service import KnowledgeGraphService
except ImportError:
    KnowledgeGraphService = None


from .agentic_rag_async_mixin import AgenticRAGAsyncMixin
from .agentic_rag_helpers_mixin import AgenticRAGHelpersMixin
from .agentic_rag_models import AgenticRAGPlanDTO, CorrectiveRAGEvaluator


class AgenticRAGEngine(AgenticRAGAsyncMixin, AgenticRAGHelpersMixin):
    """
    Enterprise Multi-Step Agentic RAG Engine.
    Mengeksekusi ReAct Reasoning Cycle:
      Plan -> Act -> Observe -> Reflect -> Output Executable DTO
    """

    def __init__(self):
        self.rag_vector_engine = RAGEngine()
        self.kg_service = KnowledgeGraphService() if KnowledgeGraphService else None
        logger.info("[AGENTIC_RAG] AgenticRAGEngine initialized with Dense RAG & GraphRAG Facade.")

    def run_agentic_rag(
        self,
        query: str,
        device: str = "",
        site_id: str = "",
        incident_id: str = "",
        severity: str = "INFO",
    ) -> AgenticRAGPlanDTO:
        """
        Eksekusi penuh 4-Step ReAct Loop Agentic RAG dengan Adaptive CRAG Threshold.
        """
        t0 = time.time()
        reasoning_steps = []
        evidence_sources = []
        executable_actions = []

        # ── STEP 1: PLAN — Urutkan intent & ruang lingkup investigasi ─────────
        reasoning_steps.append(f"[PLAN] Menganalisis query '{query}' (severity={severity}) untuk device='{device}' site='{site_id}'")
        target_dev = device or self._extract_device_from_text(query)

        # ── STEP 2: ACT — Parallel Search (Vector KEDB + Graph CMDB Topology) ──
        reasoning_steps.append(f"[ACT] Melakukan Dense Vector Search di KEDB...")
        vec_results = self._search_vector_kedb(query, limit=5)

        graph_nodes = []
        if self.kg_service and target_dev and target_dev not in ("GLOBAL-SYSTEM", "SYSTEM-TARGET"):
            reasoning_steps.append(f"[ACT] GraphRAG: Traversal topologi CMDB untuk '{target_dev}'...")
            try:
                graph_nodes = self.kg_service.traverse(target_dev, top_n=5)
                for node in graph_nodes:
                    evidence_sources.append({
                        "source": "KNOWLEDGE_GRAPH_CMDB",
                        "node_id": node.get("node_id", node.get("id")),
                        "relationship": node.get("relationship", "CONNECTED_TO"),
                        "impact_score": node.get("impact_score", 0.8),
                    })
            except Exception as kg_err:
                logger.warning(f"[AGENTIC_RAG] GraphRAG traversal warning: {kg_err}")

        # ── STEP 3: OBSERVE & REFLECT (CRAG Check dengan Adaptive Threshold) ──
        max_score, is_low_rel = CorrectiveRAGEvaluator.evaluate(vec_results, severity=severity)
        threshold = CorrectiveRAGEvaluator.get_threshold(severity)
        crag_triggered = False

        if is_low_rel:
            crag_triggered = True
            reasoning_steps.append(
                f"[OBSERVE] Relevance score ({max_score:.2f}) < {threshold:.2f} (Threshold severity '{severity}'). "
                f"CRAG Terpicu! Memformulasi ulang sub-queries..."
            )
            sub_queries = CorrectiveRAGEvaluator.reformulate_query(query, target_dev)

            for sub_q in sub_queries[1:]:
                reasoning_steps.append(f"[CRAG RETRY] Query ulang KEDB dengan: '{sub_q}'")
                retry_results = self._search_vector_kedb(sub_q, limit=3)
                vec_results.extend(retry_results)

            max_score, _ = CorrectiveRAGEvaluator.evaluate(vec_results, severity=severity)

        # Collect evidence dari Vector Search
        for r in vec_results[:5]:
            raw_score = r.get("similarity_score") or r.get("score") or 0.75
            try:
                score_val = float(raw_score)
            except (ValueError, TypeError):
                score_val = 0.75

            evidence_sources.append({
                "source": "KEDB_VECTOR_DB",
                "title": r.get("title", r.get("incident_title", "KEDB Entry")),
                "similarity_score": round(score_val, 3),
                "solution": r.get("solution", r.get("remediation", "")),
            })

        # ── STEP 4: REFLECT & BUILD EXECUTABLE ACTION PLAN DTO ────────────────
        reasoning_steps.append(f"[REFLECT] Mengompilasi bukti ({len(evidence_sources)} sumber) menjadi Executable Action Plan...")
        
        # If no evidence sources were found from Vector KEDB nor Graph CMDB:
        if not evidence_sources or (target_dev in ("GLOBAL-SYSTEM", "SYSTEM-TARGET") and not vec_results):
            root_cause = "Pertanyaan di luar konteks telemetri/SOP NOC."
            actions = []
            risk = "LOW"
            confidence = 0.0
            voice_text = "Mohon maaf, saya belum dapat menjawab pertanyaan Anda. Silakan berikan konteks atau detail yang lebih spesifik."
        else:
            root_cause, actions, risk, confidence = self._synthesize_actionable_plan(query, target_dev, vec_results, graph_nodes)
            voice_text = self._build_voice_narration(target_dev, root_cause, actions, risk)

        latency = int((time.time() - t0) * 1000)

        # Observability Metrics (P2-5)
        rel_count = sum(
            1 for r in vec_results
            if float(r.get("similarity_score") or r.get("score") or r.get("similarity") or r.get("rrf_score") or 0.0) >= threshold
        )
        precision_at_k = round(rel_count / float(len(vec_results) or 1), 3)

        obs_metrics = {
            "precision_at_k": precision_at_k,
            "top1_score": round(max_score, 3),
            "total_candidates_retrieved": len(vec_results),
            "relevant_candidates_count": rel_count,
            "crag_triggered": crag_triggered,
            "severity": severity,
            "severity_threshold_applied": threshold,
            "latency_ms": latency,
            "kg_nodes_retrieved": len(graph_nodes),
            "evidence_sources_count": len(evidence_sources),
            "execution_mode": "SYNC",
        }

        plan_dto = AgenticRAGPlanDTO(
            query=query,
            target_device=target_dev,
            root_cause_hypothesis=root_cause,
            relevance_score=max_score,
            is_crag_triggered=crag_triggered,
            evidence_sources=evidence_sources,
            executable_actions=actions,
            risk_level=risk,
            confidence_score=confidence,
            narrative_for_voice=voice_text,
            latency_ms=latency,
            reasoning_steps=reasoning_steps,
            observability_metrics=obs_metrics,
        )

        logger.info(
            f"[AGENTIC_RAG] ✅ Executed ReAct loop | device={target_dev} | "
            f"score={max_score:.2f} | P@K={precision_at_k} | CRAG={crag_triggered} | actions={len(actions)} | {latency}ms"
        )
        return plan_dto

__all__ = [
    "AgenticRAGPlanDTO",
    "CorrectiveRAGEvaluator",
    "AgenticRAGEngine",
]
