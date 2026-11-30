"""Async ReAct Agentic RAG pipeline mixin."""

import asyncio
import logging
import time
from typing import Optional

from .agentic_rag_models import AgenticRAGPlanDTO, CorrectiveRAGEvaluator

logger = logging.getLogger("AGENTIC_RAG_ENGINE")


class AgenticRAGAsyncMixin:
    """Executes asynchronous non-blocking ReAct + GraphRAG + CRAG loop."""

    async def run_agentic_rag_async(
        self,
        query: str,
        device: str = "",
        site_id: str = "",
        incident_id: str = "",
        severity: str = "INFO",
    ) -> AgenticRAGPlanDTO:
        """
        Eksekusi asynchronous 4-Step ReAct Loop Agentic RAG (P2-6).
        Menjalankan KEDB Vector Search & GraphRAG CMDB Traversal secara PARALEL (asyncio.gather)
        sehingga tidak mengunci asyncio event loop.
        """
        t0 = time.time()
        reasoning_steps = []
        evidence_sources = []

        target_dev = device or self._extract_device_from_text(query)
        reasoning_steps.append(f"[PLAN-ASYNC] Menganalisis query '{query}' (severity={severity}) untuk device='{target_dev}' site='{site_id}'")

        # ── STEP 2: ACT — Parallel Async Search (Vector KEDB + Graph CMDB Topology) ──
        reasoning_steps.append(f"[ACT-ASYNC] Parallel Search: Vector KEDB + GraphRAG CMDB Traversal...")

        async def _async_vector_search():
            return await asyncio.to_thread(self._search_vector_kedb, query, 5)

        async def _async_kg_traverse():
            if self.kg_service and target_dev and target_dev not in ("GLOBAL-SYSTEM", "SYSTEM-TARGET"):
                try:
                    return await asyncio.to_thread(self.kg_service.traverse, target_dev, 5)
                except Exception as kg_err:
                    logger.warning(f"[AGENTIC_RAG_ASYNC] GraphRAG warning: {kg_err}")
            return []

        vec_results, graph_nodes = await asyncio.gather(_async_vector_search(), _async_kg_traverse())

        for node in graph_nodes:
            evidence_sources.append({
                "source": "KNOWLEDGE_GRAPH_CMDB",
                "node_id": node.get("node_id", node.get("id")),
                "relationship": node.get("relationship", "CONNECTED_TO"),
                "impact_score": node.get("impact_score", 0.8),
            })

        # ── STEP 3: OBSERVE & REFLECT (CRAG Check dengan Adaptive Threshold) ──
        max_score, is_low_rel = CorrectiveRAGEvaluator.evaluate(vec_results, severity=severity)
        threshold = CorrectiveRAGEvaluator.get_threshold(severity)
        crag_triggered = False

        if is_low_rel:
            crag_triggered = True
            reasoning_steps.append(
                f"[OBSERVE-ASYNC] Relevance score ({max_score:.2f}) < {threshold:.2f} (Severity '{severity}'). "
                f"CRAG Terpicu! Memformulasi ulang sub-queries..."
            )
            sub_queries = CorrectiveRAGEvaluator.reformulate_query(query, target_dev)

            retry_tasks = [asyncio.to_thread(self._search_vector_kedb, sub_q, 3) for sub_q in sub_queries[1:]]
            if retry_tasks:
                retry_results_list = await asyncio.gather(*retry_tasks)
                for res_batch in retry_results_list:
                    vec_results.extend(res_batch)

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
        reasoning_steps.append(f"[REFLECT-ASYNC] Mengompilasi bukti ({len(evidence_sources)} sumber) menjadi Executable Action Plan...")

        if not evidence_sources or (target_dev in ("GLOBAL-SYSTEM", "SYSTEM-TARGET") and not vec_results):
            root_cause = "Pertanyaan di luar konteks telemetri/SOP NOC."
            actions = []
            risk = "LOW"
            confidence = 0.0
            voice_text = "Mohon maaf, saya belum dapat menjawab pertanyaan Anda. Silakan berikan konteks atau detail yang lebih spesifik."
        else:
            root_cause, actions, risk, confidence = await asyncio.to_thread(
                self._synthesize_actionable_plan, query, target_dev, vec_results, graph_nodes
            )
            voice_text = await asyncio.to_thread(
                self._build_voice_narration, target_dev, root_cause, actions, risk
            )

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
            "execution_mode": "ASYNC_PARALLEL",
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
            f"[AGENTIC_RAG_ASYNC] ✅ Parallel ReAct loop completed | device={target_dev} | "
            f"score={max_score:.2f} | P@K={precision_at_k} | CRAG={crag_triggered} | {latency}ms"
        )
        return plan_dto
