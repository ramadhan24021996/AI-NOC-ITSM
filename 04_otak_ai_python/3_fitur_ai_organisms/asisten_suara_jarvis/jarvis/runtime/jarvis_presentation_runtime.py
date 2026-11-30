"""
SERVER.jarvis.runtime - Jarvis Presentation Runtime (v2.0)
==========================================================
End-to-end presentation runtime: STT → Intent Router → NOC Bridge → Safety Gate
→ Response DTO → Persona Acknowledgment → TTS.

STRICTLY COMPLIANT WITH ADR-005: Zero direct DB/Repository imports in this domain.
All requests pass strictly through Integration Gateway or JarvisNOCBridge.
"""
import logging
import re
import time
from typing import Any, Dict, Optional

from contracts.schemas import (
    IncidentQueryContract, IncidentResponseContract, StructuredActionContext
)
from integration.gateway.unified_gateway import UnifiedGateway
from jarvis.audit.command_audit import JarvisCommandAudit
from jarvis.avatar.avatar_state_manager import AvatarStateManager, AvatarState
from jarvis.cognition.knowledge_graph_bridge import (
    JarvisBusinessImpactBridge, JarvisKnowledgeGraphBridge
)
from jarvis.cognition.nlu_bridge import JarvisNLUBridge, JarvisOpeningBridge
from jarvis.cognition.phonetic_corrector import JarvisPhoneticCorrector
from jarvis.command.intent_router import JarvisCommandIntentRouter, JarvisIntent
from jarvis.command.noc_keywords_id import NOCKeywordsID
from jarvis.conversation.conversation_manager import ConversationManager
from jarvis.diagnostics.deep_diagnostics_adapter import (
    JarvisBrowserMonitorBridge, JarvisDeepDiagnosticsAdapter
)
from jarvis.hitl.hitl_feedback import HITLDecision, JarvisHITLFeedback
from jarvis.interfaces.presentation_dtos import (
    ConversationContextDTO, VoiceAudioPayloadDTO, VoiceLatencyBreakdownDTO
)
from jarvis.knowledge.knowledge_learning_bridge import JarvisKnowledgeLearningBridge
from jarvis.noc.noc_bridge import JarvisNOCBridge
from jarvis.personas.persona_registry import PersonaRegistry
from jarvis.planning.action_catalog_validator import JarvisActionCatalogValidator
from jarvis.prompt.prompt_template_manager import PresentationPromptManager
from jarvis.remote.browser_control_bridge import JarvisBrowserControlBridge
from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
from jarvis.remote.remote_session_manager import JarvisRemoteSessionManager
from jarvis.runtime.intent_action_handler import IntentActionHandlerMixin
from jarvis.runtime.intent_chat_handler import IntentChatHandlerMixin
from jarvis.runtime.intent_query_handler import IntentQueryHandlerMixin
from jarvis.runtime.startup_reporter import JarvisStartupReporter
from jarvis.session.session_manager import SessionManager
from jarvis.voice.stt_service import STTService
from jarvis.voice.tts_service import TTSService
from jarvis.voice.wake_word_detector import WakeWordDetector
from shared.enums import ExecutionTrack

logger = logging.getLogger("jarvis.runtime")


from jarvis.runtime.runtime_properties_mixin import RuntimePropertiesMixin
from jarvis.runtime.runtime_voice_pipeline_mixin import RuntimeVoicePipelineMixin


class JarvisPresentationRuntime(
    IntentQueryHandlerMixin,
    IntentActionHandlerMixin,
    IntentChatHandlerMixin,
    RuntimePropertiesMixin,
    RuntimeVoicePipelineMixin,
):
    """
    Jarvis Presentation Runtime Orchestrator v2.0.
    Consumes ONLY UnifiedGateway, JarvisNOCBridge, and Contract DTOs.
    """

    def __init__(
        self,
        gateway: Optional[UnifiedGateway] = None,
        stt_service: Optional[STTService] = None,
        tts_service: Optional[TTSService] = None,
        noc_bridge: Optional[JarvisNOCBridge] = None,
    ):
        if gateway is None:
            try:
                from integration.gateway.noc_integration_gateway import NOCIntegrationGateway
                gateway = NOCIntegrationGateway()
            except Exception:
                gateway = None
        self.gateway = gateway
        self.stt_service = stt_service
        self.tts_service = tts_service

        # Core presentation components
        self.session_mgr = SessionManager()
        self.persona_reg = PersonaRegistry()
        self.prompt_mgr = PresentationPromptManager()
        self.conv_mgr = ConversationManager()
        self.avatar_mgr = AvatarStateManager()
        self.wake_word_detector = WakeWordDetector()

        # P1: Intent Router & Pluggable Skill Registry (Pilar 1)
        self.intent_router = JarvisCommandIntentRouter()
        from jarvis.skills.skill_registry import get_skill_registry
        self.skill_registry = get_skill_registry()

        # P2: NOC Bridge
        self.noc_bridge = noc_bridge or JarvisNOCBridge()

        # P4: HITL Feedback Loop
        self.hitl_feedback = JarvisHITLFeedback(
            notify_callback=self._hitl_notify
        )

        # P5: Startup Reporter
        self.startup_reporter = JarvisStartupReporter(noc_bridge=self.noc_bridge)

        # P6: Remote Session Manager & Browser Control
        self.remote_mgr = JarvisRemoteSessionManager(noc_bridge=self.noc_bridge)
        self.browser_control = JarvisBrowserControlBridge()

        # P9: Audit Trail
        self.audit = JarvisCommandAudit()

        # P10-P19 Bridges & Validators
        from jarvis.cognition.llm_command_translator import LLMVoiceCommandTranslator
        from jarvis.remediation.one_click_remediator import JarvisOneClickRemediator
        from jarvis.telegram.field_dispatcher import TelegramFieldDispatcher
        from jarvis.sandbox.sandbox_verifier import JarvisSandboxVerifier
        from jarvis.proactive.predictive_forecaster import PredictiveAnomalyForecaster

        self.voice_translator = LLMVoiceCommandTranslator()
        self.nlu_bridge = JarvisNLUBridge()
        self.opening_bridge = JarvisOpeningBridge()
        self.kg_bridge = JarvisKnowledgeGraphBridge()
        self.bi_bridge = JarvisBusinessImpactBridge()
        self.catalog_validator = JarvisActionCatalogValidator()
        self.deep_diag_adapter = JarvisDeepDiagnosticsAdapter(noc_bridge=self.noc_bridge)
        self.browser_bridge = JarvisBrowserMonitorBridge(noc_bridge=self.noc_bridge)
        self.kb_learning_bridge = JarvisKnowledgeLearningBridge(noc_bridge=self.noc_bridge)

        # Enterprise AI NOC v3.0 Next-Gen Modules
        self.one_click_remediator = JarvisOneClickRemediator()
        self.field_dispatcher = TelegramFieldDispatcher(noc_bridge=self.noc_bridge)
        self.sandbox_verifier = JarvisSandboxVerifier(noc_bridge=self.noc_bridge)
        self.predictive_forecaster = PredictiveAnomalyForecaster()

        # ── SENIOR AI MODULES — LAZY LOADING (REC-2 optimization) ────────────
        # Sentinel value: _UNINITIALIZED artinya "belum dicoba load".
        # None artinya "dicoba tapi gagal / tidak tersedia".
        # Ini memangkas cold start ~500ms karena import + init hanya terjadi
        # saat module pertama kali diakses via property.
        _UNINITIALIZED = object()
        self._UNINITIALIZED = _UNINITIALIZED

        self._lazy_cot_engine = _UNINITIALIZED
        self._lazy_episodic_memory = _UNINITIALIZED
        self._lazy_alert_dedup = _UNINITIALIZED
        self._lazy_task_planner = _UNINITIALIZED
        self._lazy_shift_briefer = _UNINITIALIZED
        self._lazy_event_correlator = _UNINITIALIZED
        self._lazy_xai_engine = _UNINITIALIZED
        self._lazy_capacity_planner = _UNINITIALIZED
        self._lazy_vendor_diag = _UNINITIALIZED

        # ── EAGER: MultiLang (dipakai di SETIAP request untuk normalisasi) ───
        self._multilang = None
        try:
            from jarvis.cognition.multilang_normalizer import get_multilang_normalizer
            self._multilang = get_multilang_normalizer()
            logger.info("[JarvisRuntime] ✅ MultiLang Normalizer connected (ID+EN seamless).")
        except Exception as _e:
            logger.warning("[JarvisRuntime] MultiLang not available: %s", _e)

        logger.info("[JarvisRuntime v3.3] Core modules initialized. "
                    "Senior AI modules will load on first access (lazy).")

        # ── PILAR AGENTIC AI v4.0: LLM Tool Calling + Multi-Turn Memory + Proactive Reasoning ──
        # Inisialisasi lazy & graceful — tidak merusak apapun jika Gemini tidak tersedia
        self._agentic_dispatcher = None
        try:
            from jarvis.agentic.agentic_dispatcher import AgenticDispatcher
            self._agentic_dispatcher = AgenticDispatcher(runtime_instance=self)
            if self._agentic_dispatcher._enabled:
                logger.info("[JarvisRuntime] ✅ AgenticDispatcher ACTIVE — Gemini Tool Calling + Multi-Turn Memory + Proactive Reasoning enabled.")
            else:
                logger.info("[JarvisRuntime] AgenticDispatcher loaded (Gemini key not set — fallback-only mode).")
        except Exception as _agentic_err:
            logger.warning("[JarvisRuntime] AgenticDispatcher not available: %s", _agentic_err)

    @staticmethod
    def _build_concise_spoken_summary(
        answer_text: str, max_sentences: int = 2, max_chars: int = 240
    ) -> str:
        """
        [WS-J3] Split full UI narrative (`answer_text`) from concise voice narration (`spoken_text`).
        Strips markdown, CoT blocks, episodic memory footnotes, emojis, and bullet formatting,
        returning a natural 1-2 sentence spoken summary so TTS latency stays <800ms.
        """
        if not answer_text:
            return ""
        # Strip CoT / Episodic Memory trailing sections before speaking
        base_text = answer_text.split("\n\n🧠")[0].split("\n\n💡")[0].split("\n\n---")[0].strip()
        # Remove markdown code blocks and formatting symbols
        clean = re.sub(r"```[\s\S]*?```", "", base_text)
        clean = re.sub(r"[`*_#>~|]", " ", clean)
        # Strip common decorative emojis that cause unnatural TTS pauses
        clean = re.sub(r"[\U0001F300-\U0001FAFF\u2600-\u27BF]+", " ", clean)
        # Collapse newlines and bullets into clean sentence boundaries
        clean = re.sub(r"\s*\n+\s*[-•*]?\s*", ". ", clean)
        clean = re.sub(r"\.{2,}", ".", clean)
        clean = re.sub(r"\s+", " ", clean).strip(" .")
        if not clean:
            return ""

        sentences = [s.strip() for s in re.split(r"(?<=[.!?])\s+", clean) if s.strip()]
        selected = ". ".join(sentences[:max_sentences])
        if not selected.endswith((".", "!", "?")):
            selected += "."
        if len(selected) > max_chars:
            truncated = selected[:max_chars].rsplit(" ", 1)[0].rstrip(".,;:")
            selected = truncated + "."
        return selected

    def _dispatch_by_intent(
        self, intent, intent_result, query_text, session_id, session, persona, action_context
    ):
        """
        Route perintah ke handler yang sesuai berdasarkan intent.

        [WS-J3 / WS-J5 / WS-J6] Safety-Critical Governance First:
        Perintah dengan intent REMEDIATE, HITL, atau REMOTE wajib langsung melewati
        jalur deterministik (_handle_remediate, _handle_hitl, _handle_remote) agar
        10 Control Gates V4.0, RBAC, Axiom Rule #6, dan Kebijakan K-07 tidak pernah
        di-bypass atau ditimpa oleh sintesis LLM probabilistik.
        """
        if intent == JarvisIntent.REMEDIATE:
            return self._handle_remediate(
                query_text, intent_result, session_id, session, action_context
            )

        elif intent == JarvisIntent.HITL:
            return self._handle_hitl(query_text, intent_result, session, action_context)

        elif intent == JarvisIntent.REMOTE:
            return self._handle_remote(query_text, intent_result, session, action_context)

        # ── PILAR 1+2+3: Agentic Dispatch (Gemini Tool Calling + Multi-Turn Memory + Proactive) ──
        if self._agentic_dispatcher is not None:
            try:
                # Ambil conversation history untuk Deep Multi-Turn Memory (Pilar 2)
                conv_history = self.conv_mgr.get_messages_for_llm(session_id, limit=10)
                ctx_dict = self.conv_mgr.get_context_dict(session_id)

                agentic_answer, agentic_ctx = self._agentic_dispatcher.dispatch(
                    query_text=query_text,
                    session_id=session_id,
                    action_context=action_context,
                    conversation_history=conv_history,
                    context_dict=ctx_dict,
                )

                # Jika AgenticDispatcher berhasil (returned non-None answer)
                if agentic_answer is not None:
                    return agentic_answer, agentic_ctx

                # Jika dispatch() return (None, ctx) → sinyal untuk gunakan legacy router
                logger.debug("[JarvisRuntime] AgenticDispatcher signaled legacy fallback.")
            except Exception as _agentic_e:
                logger.warning(
                    "[JarvisRuntime] AgenticDispatcher exception (%s) — using legacy IntentRouter.",
                    _agentic_e
                )

        # ── FALLBACK: Legacy IntentRouter (existing regex/rules — ZERO DELETION) ──
        if intent == JarvisIntent.QUERY:
            return self._handle_query(query_text, intent_result, persona, action_context, session_id=session_id)

        elif intent == JarvisIntent.REMEDIATE:
            return self._handle_remediate(
                query_text, intent_result, session_id, session, action_context
            )

        elif intent == JarvisIntent.HITL:
            return self._handle_hitl(query_text, intent_result, session, action_context)

        elif intent == JarvisIntent.REMOTE:
            return self._handle_remote(query_text, intent_result, session, action_context)

        elif intent == JarvisIntent.CHAT:
            return self._handle_chat(query_text, intent_result, action_context, session_id=session_id)

        elif intent == JarvisIntent.ISSUE:
            return self._handle_issue(query_text, intent_result, action_context)

        else:
            return self._handle_gateway_fallback(
                query_text, session_id, session, action_context
            )
