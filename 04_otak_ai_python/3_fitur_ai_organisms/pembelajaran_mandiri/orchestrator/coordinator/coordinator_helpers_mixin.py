"""Pre-LLM pipeline helpers, knowledge retrieval, LLM invocation, and event bus mixin."""

import logging
import uuid
from typing import Any, Dict, List, Optional

from contracts.schemas import IncidentQueryContract, IncidentResponseContract
from orchestrator.conversation.conversation_planner import ConversationPlan
from shared.enums import ExecutionTrack

logger = logging.getLogger("orchestrator.coordinator.noc")

_SEVERITY_TRACK_MAP = {
    "critical": ExecutionTrack.CRITICAL_TRACK,
    "high":     ExecutionTrack.CRITICAL_TRACK,
    "medium":   ExecutionTrack.STANDARD_TRACK,
    "low":      ExecutionTrack.FAST_TRACK,
    "":         ExecutionTrack.STANDARD_TRACK,
}


class CoordinatorHelpersMixin:
    """Implements pre-LLM conversation context pipeline, retrieval, scoring, and NATS publish."""

    def _run_pre_llm_pipeline(
        self,
        contract: IncidentQueryContract,
        conv_id: str,
        rag_chunks: List[Dict[str, Any]],
    ) -> ConversationPlan:
        """
        Menjalankan 4 komponen Pre-LLM Pipeline:
        1. ConversationManager -> Ambil riwayat percakapan
        2. ContextBuilder -> Rakit payload konteks
        3. ContextAnalyzer -> Evaluasi kesehatan & budget konteks
        4. ConversationPlanner -> Formulasi strategi & prompt
        """
        # Step 1: Conversation History
        history = self._conv_manager.get_history(conv_id)

        # Step 2: Context Builder
        payload = self._context_builder.build(
            query_text=contract.query_text,
            conversation_history=history,
            rag_chunks=rag_chunks,
            telemetry_context=contract.telemetry_context,
            user_role=contract.user_role,
            site_location=contract.site_location or "",
        )

        # Step 3: Context Analyzer
        severity = str(contract.telemetry_context.get("severity", "medium")).lower()
        analysis_result = self._context_analyzer.analyze(
            payload=payload,
            severity_label=severity,
        )

        # Step 4: Conversation Planner
        plan = self._conv_planner.plan(analysis_result)
        return plan

    def _record_conversation_turns(
        self,
        conv_id: str,
        query_text: str,
        answer_text: str,
        trace_id: str,
        plan: ConversationPlan,
    ) -> None:
        """Simpan turn user dan assistant ke Conversation Manager."""
        try:
            self._conv_manager.add_turn(
                conversation_id=conv_id,
                role="user",
                content=query_text,
                trace_id=trace_id,
            )
            self._conv_manager.add_turn(
                conversation_id=conv_id,
                role="assistant",
                content=answer_text,
                trace_id=trace_id,
                metadata=plan.dispatch_metadata,
            )
        except Exception as exc:
            logger.warning(f"[NOCCoordinator] Failed recording conv turns: {exc}")

    # ── Internal Helpers ───────────────────────────────────────────────────────

    def _ensure_correlation_ids(
        self, contract: IncidentQueryContract
    ) -> IncidentQueryContract:
        if not contract.request_id:
            contract.request_id = f"REQ-{uuid.uuid4().hex[:8].upper()}"
        if not contract.trace_id:
            contract.trace_id = f"TRC-{uuid.uuid4().hex[:12].upper()}"
        return contract

    def _select_track(self, contract: IncidentQueryContract) -> ExecutionTrack:
        severity = str(
            contract.telemetry_context.get("severity", "") or ""
        ).lower()
        track = _SEVERITY_TRACK_MAP.get(severity, ExecutionTrack.STANDARD_TRACK)
        logger.debug(f"[NOCCoordinator] Track: {track.value} (severity={severity})")
        return track

    def _retrieve_knowledge_sync(self, contract: IncidentQueryContract) -> Dict[str, Any]:
        if not self._rag:
            return {}
        try:
            return self._rag.retrieve_sync(contract.query_text, limit=3)
        except Exception as exc:
            logger.warning(f"[NOCCoordinator] RAG sync failed: {exc} — continuing without context")
            return {}

    async def _retrieve_knowledge_async(self, contract: IncidentQueryContract) -> Dict[str, Any]:
        if not self._rag:
            return {}
        try:
            return await self._rag.retrieve_async(contract.query_text, limit=3)
        except Exception as exc:
            logger.warning(f"[NOCCoordinator] RAG async failed: {exc} — continuing without context")
            return {}

    def _invoke_llm_sync(
        self, contract: IncidentQueryContract, prompt: str
    ) -> Dict[str, Any]:
        if not self._llm:
            return {"response": "[No LLM configured] " + contract.query_text, "completion_tokens": 0}
        try:
            severity_score = self._severity_to_score(contract)
            return self._llm.dispatch_sync(severity_score=severity_score, prompt=prompt)
        except Exception as exc:
            logger.warning(f"[NOCCoordinator] LLM sync failed: {exc} — using fallback response")
            return {"response": f"Fallback analysis: {contract.query_text}", "completion_tokens": 0}

    @staticmethod
    def _calculate_evidence_score(llm_result: Dict[str, Any]) -> float:
        raw_tokens = llm_result.get("completion_tokens", 0)
        try:
            tokens_val = float(raw_tokens) if raw_tokens is not None else 0.0
        except (ValueError, TypeError):
            tokens_val = 0.0
        return min(1.0, (tokens_val / 500.0) + 0.5)

    @staticmethod
    def _severity_to_score(contract: IncidentQueryContract) -> int:
        severity = str(
            contract.telemetry_context.get("severity", "") or ""
        ).lower()
        mapping = {"critical": 90, "high": 75, "medium": 55, "low": 25}
        return mapping.get(severity, 50)

    def _publish_event(
        self,
        event_type: str,
        contract: IncidentQueryContract,
        response: Optional[IncidentResponseContract] = None,
    ) -> None:
        if not self._event_bus:
            return
        payload: Dict[str, Any] = {
            "event_type": event_type,
            "query_id": contract.query_id,
            "trace_id": contract.trace_id,
            "request_id": contract.request_id,
        }
        if response:
            payload["processing_ms"] = response.processing_ms
            payload["track"] = response.execution_track.value
        try:
            self._event_bus.publish(event_type, payload)
        except Exception as exc:
            logger.warning(f"[NOCCoordinator] Event publish failed (non-fatal): {exc}")
