"""
SERVER.orchestrator.coordinator — NOC Execution Coordinator
============================================================
Tahap 2.5 — Dashboard AI NOC Wiring & Pre-LLM Cognitive Pipeline

Implementasi konkret dari ExecutionCoordinator.
Menjadi PUSAT WORKFLOW dengan alur Pre-LLM Pipeline:
  1. Receive Request (IncidentQueryContract)
  2. Publish Event: STARTED (EventBus sebagai observer)
  3. Track Selection (severity → ExecutionTrack)
  4. Retrieve Knowledge (RAGDispatcher)
  5. Conversation Manager: Ambil riwayat percakapan multi-turn
  6. Context Builder: Gabungkan query + history + RAG + telemetry
  7. Context Analyzer: Evaluasi token budget, deduplikasi RAG, deteksi missing NOC entity
  8. Conversation Planner: Tentukan strategi (Direct, Clarification, CoT, Action)
  9. Invoke LLM (LLMDispatcher) atau tangani preset response
  10. Record turn ke Conversation Manager
  11. Publish Event: COMPLETED (EventBus)
  12. Return DTO (IncidentResponseContract)
"""
import logging
import time
import uuid
from typing import Optional, Dict, Any, List

from contracts.schemas import IncidentQueryContract, IncidentResponseContract
from shared.enums import ExecutionTrack
from orchestrator.coordinator.execution_coordinator import ExecutionCoordinator
from orchestrator.conversation.conversation_manager import ConversationManager
from orchestrator.context.context_builder import ContextBuilder
from orchestrator.context.context_analyzer import ContextAnalyzer
from orchestrator.conversation.conversation_planner import ConversationPlanner, ConversationPlan

logger = logging.getLogger("orchestrator.coordinator.noc")


# ── Severity → ExecutionTrack Mapping ─────────────────────────────────────────
_SEVERITY_TRACK_MAP = {
    "critical": ExecutionTrack.CRITICAL_TRACK,
    "high":     ExecutionTrack.CRITICAL_TRACK,
    "medium":   ExecutionTrack.STANDARD_TRACK,
    "low":      ExecutionTrack.FAST_TRACK,
    "":         ExecutionTrack.STANDARD_TRACK,
}

from .coordinator_helpers_mixin import CoordinatorHelpersMixin


class NOCExecutionCoordinator(CoordinatorHelpersMixin, ExecutionCoordinator):
    """
    Implementasi konkret ExecutionCoordinator untuk AI NOC Platform.
    Menerima IncidentQueryContract, mengorkestrasikan Pre-LLM Cognitive Pipeline:
    ConversationManager → ContextBuilder → ContextAnalyzer → ConversationPlanner → LLMDispatcher
    """

    def __init__(
        self,
        llm_dispatcher=None,
        rag_dispatcher=None,
        tool_dispatcher=None,
        event_bus=None,
        conversation_manager: Optional[ConversationManager] = None,
        context_builder: Optional[ContextBuilder] = None,
        context_analyzer: Optional[ContextAnalyzer] = None,
        conversation_planner: Optional[ConversationPlanner] = None,
    ):
        """
        Dependency injection untuk dispatcher dan pre-LLM cognitive pipeline.
        Jika pre-LLM pipeline tidak diinject, komponen default di-instansiasi secara otomatis.
        """
        self._llm = llm_dispatcher
        self._rag = rag_dispatcher
        self._tool = tool_dispatcher
        self._event_bus = event_bus

        # Pre-LLM Cognitive Pipeline Components
        self._conv_manager = conversation_manager or ConversationManager()
        self._context_builder = context_builder or ContextBuilder()
        self._context_analyzer = context_analyzer or ContextAnalyzer()
        self._conv_planner = conversation_planner or ConversationPlanner()

    @classmethod
    def from_container(cls, container) -> "NOCExecutionCoordinator":
        """
        Factory method: membangun koordinator dari DIContainer.
        """
        from orchestrator.dispatcher.llm_dispatcher import LLMDispatcher
        from orchestrator.dispatcher.rag_dispatcher import RAGDispatcher
        from tools.dispatcher.tool_dispatcher import ToolDispatcher
        from ai_kernel.message_bus.event_bus_interface import EventBusInterface

        def _safe_resolve(t):
            try:
                return container.resolve(t)
            except (KeyError, Exception):
                return None

        return cls(
            llm_dispatcher=_safe_resolve(LLMDispatcher),
            rag_dispatcher=_safe_resolve(RAGDispatcher),
            tool_dispatcher=_safe_resolve(ToolDispatcher),
            event_bus=_safe_resolve(EventBusInterface),
            conversation_manager=_safe_resolve(ConversationManager),
            context_builder=_safe_resolve(ContextBuilder),
            context_analyzer=_safe_resolve(ContextAnalyzer),
            conversation_planner=_safe_resolve(ConversationPlanner),
        )

    # ── Synchronous API ────────────────────────────────────────────────────────

    def coordinate_execution(
        self, query_contract: IncidentQueryContract
    ) -> IncidentResponseContract:
        return self.execute(query_contract)

    def execute(self, query_contract: IncidentQueryContract) -> IncidentResponseContract:
        """
        Synchronous execution pipeline dengan Pre-LLM Cognitive Processing.
        """
        t0 = time.monotonic()
        query_contract = self._ensure_correlation_ids(query_contract)

        logger.info(
            f"[NOCCoordinator] STARTED | query_id={query_contract.query_id} | "
            f"trace_id={query_contract.trace_id} | conv_id={query_contract.conversation_id or query_contract.session_id}"
        )

        self._publish_event("noc.incident.analysis.started", query_contract)

        # 1. Track Selection
        track = self._select_track(query_contract)

        # 2. Retrieve Knowledge (sync)
        rag_context = self._retrieve_knowledge_sync(query_contract)
        rag_chunks = rag_context.get("results", []) or []

        # 3. Pre-LLM Cognitive Pipeline
        conv_id = query_contract.conversation_id or query_contract.session_id or query_contract.query_id
        plan = self._run_pre_llm_pipeline(query_contract, conv_id, rag_chunks)

        # 4. Invoke LLM or use Preset Response
        if plan.should_bypass_llm and plan.preset_response:
            answer_text = plan.preset_response
            llm_result = {"response": answer_text, "completion_tokens": 10}
            logger.info(f"[NOCCoordinator] Bypassed LLM | strategy={plan.strategy.value}")
        else:
            final_prompt = f"{plan.system_instructions}\n\n{plan.optimized_prompt}"
            llm_result = self._invoke_llm_sync(query_contract, final_prompt)
            answer_text = llm_result.get("response", "Analysis unavailable.")

        # 5. Record Turn ke Conversation Manager
        self._record_conversation_turns(conv_id, query_contract.query_text, answer_text, query_contract.trace_id, plan)

        # 6. Build response
        processing_ms = int((time.monotonic() - t0) * 1000)
        response = IncidentResponseContract(
            query_id=query_contract.query_id,
            execution_track=track,
            answer_text=answer_text,
            evidence_score=self._calculate_evidence_score(llm_result),
            requires_hitl=(track == ExecutionTrack.CRITICAL_TRACK),
            request_id=query_contract.request_id,
            trace_id=query_contract.trace_id,
            processing_ms=processing_ms,
        )

        self._publish_event("noc.incident.analysis.completed", query_contract, response)

        logger.info(
            f"[NOCCoordinator] COMPLETED | query_id={query_contract.query_id} | "
            f"track={track.value} | strategy={plan.strategy.value} | ms={processing_ms}"
        )
        return response

    # ── Asynchronous API ───────────────────────────────────────────────────────

    async def execute_async(
        self, query_contract: IncidentQueryContract
    ) -> IncidentResponseContract:
        """
        Asynchronous execution pipeline dengan Pre-LLM Cognitive Processing.
        """
        t0 = time.monotonic()
        query_contract = self._ensure_correlation_ids(query_contract)

        logger.info(
            f"[NOCCoordinator] ASYNC STARTED | query_id={query_contract.query_id} | "
            f"trace_id={query_contract.trace_id}"
        )

        self._publish_event("noc.incident.analysis.started", query_contract)

        # 1. Track Selection
        track = self._select_track(query_contract)

        # 2. Retrieve Knowledge (async)
        rag_context = await self._retrieve_knowledge_async(query_contract)
        rag_chunks = rag_context.get("results", []) or []

        # 3. Pre-LLM Cognitive Pipeline
        conv_id = query_contract.conversation_id or query_contract.session_id or query_contract.query_id
        plan = self._run_pre_llm_pipeline(query_contract, conv_id, rag_chunks)

        # 4. Invoke LLM or use Preset Response
        if plan.should_bypass_llm and plan.preset_response:
            answer_text = plan.preset_response
            llm_result = {"response": answer_text, "completion_tokens": 10}
            logger.info(f"[NOCCoordinator] ASYNC Bypassed LLM | strategy={plan.strategy.value}")
        else:
            final_prompt = f"{plan.system_instructions}\n\n{plan.optimized_prompt}"
            severity_score = self._severity_to_score(query_contract)
            llm_result = {}
            if self._llm:
                try:
                    llm_result = await self._llm.dispatch_async(
                        severity_score=severity_score,
                        prompt=final_prompt,
                        incident_id=query_contract.query_id,
                    )
                except Exception as exc:
                    logger.warning(f"[NOCCoordinator] LLM async failed: {exc} — using fallback")
            answer_text = llm_result.get("response", "Analysis unavailable.")

        # 5. Record Turn ke Conversation Manager
        self._record_conversation_turns(conv_id, query_contract.query_text, answer_text, query_contract.trace_id, plan)

        # 6. Build response
        processing_ms = int((time.monotonic() - t0) * 1000)
        response = IncidentResponseContract(
            query_id=query_contract.query_id,
            execution_track=track,
            answer_text=answer_text,
            evidence_score=self._calculate_evidence_score(llm_result),
            requires_hitl=(track == ExecutionTrack.CRITICAL_TRACK),
            request_id=query_contract.request_id,
            trace_id=query_contract.trace_id,
            processing_ms=processing_ms,
        )

        self._publish_event("noc.incident.analysis.completed", query_contract, response)

        logger.info(
            f"[NOCCoordinator] ASYNC COMPLETED | query_id={query_contract.query_id} | ms={processing_ms}"
        )
        return response
