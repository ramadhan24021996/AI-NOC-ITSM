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

from SERVER.contracts.schemas import (
    IncidentQueryContract, IncidentResponseContract, StructuredActionContext
)
from SERVER.integration.gateway.unified_gateway import UnifiedGateway
from SERVER.jarvis.audit.command_audit import JarvisCommandAudit
from SERVER.jarvis.avatar.avatar_state_manager import AvatarStateManager, AvatarState
from SERVER.jarvis.cognition.knowledge_graph_bridge import (
    JarvisBusinessImpactBridge, JarvisKnowledgeGraphBridge
)
from SERVER.jarvis.cognition.nlu_bridge import JarvisNLUBridge, JarvisOpeningBridge
from SERVER.jarvis.cognition.phonetic_corrector import JarvisPhoneticCorrector
from SERVER.jarvis.command.intent_router import JarvisCommandIntentRouter, JarvisIntent
from SERVER.jarvis.command.noc_keywords_id import NOCKeywordsID
from SERVER.jarvis.conversation.conversation_manager import ConversationManager
from SERVER.jarvis.diagnostics.deep_diagnostics_adapter import (
    JarvisBrowserMonitorBridge, JarvisDeepDiagnosticsAdapter
)
from SERVER.jarvis.hitl.hitl_feedback import HITLDecision, JarvisHITLFeedback
from SERVER.jarvis.interfaces.presentation_dtos import (
    ConversationContextDTO, VoiceAudioPayloadDTO, VoiceLatencyBreakdownDTO
)
from SERVER.jarvis.knowledge.knowledge_learning_bridge import JarvisKnowledgeLearningBridge
from SERVER.jarvis.noc.noc_bridge import JarvisNOCBridge
from SERVER.jarvis.personas.persona_registry import PersonaRegistry
from SERVER.jarvis.planning.action_catalog_validator import JarvisActionCatalogValidator
from SERVER.jarvis.prompt.prompt_template_manager import PresentationPromptManager
from SERVER.jarvis.remote.browser_control_bridge import JarvisBrowserControlBridge
from SERVER.jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
from SERVER.jarvis.remote.remote_session_manager import JarvisRemoteSessionManager
from SERVER.jarvis.runtime.intent_action_handler import IntentActionHandlerMixin
from SERVER.jarvis.runtime.intent_chat_handler import IntentChatHandlerMixin
from SERVER.jarvis.runtime.intent_query_handler import IntentQueryHandlerMixin
from SERVER.jarvis.runtime.startup_reporter import JarvisStartupReporter
from SERVER.jarvis.session.session_manager import SessionManager
from SERVER.jarvis.voice.stt_service import STTService
from SERVER.jarvis.voice.tts_service import TTSService
from SERVER.jarvis.voice.wake_word_detector import WakeWordDetector
from SERVER.shared.enums import ExecutionTrack

logger = logging.getLogger("jarvis.runtime")


class JarvisPresentationRuntime(
    IntentQueryHandlerMixin,
    IntentActionHandlerMixin,
    IntentChatHandlerMixin,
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
                from SERVER.integration.gateway.noc_integration_gateway import NOCIntegrationGateway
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
        from SERVER.jarvis.skills.skill_registry import get_skill_registry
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
        from SERVER.jarvis.cognition.llm_command_translator import LLMVoiceCommandTranslator
        from SERVER.jarvis.remediation.one_click_remediator import JarvisOneClickRemediator
        from SERVER.jarvis.telegram.field_dispatcher import TelegramFieldDispatcher
        from SERVER.jarvis.sandbox.sandbox_verifier import JarvisSandboxVerifier
        from SERVER.jarvis.proactive.predictive_forecaster import PredictiveAnomalyForecaster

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

        self.__cot_engine = _UNINITIALIZED
        self.__episodic_memory = _UNINITIALIZED
        self.__alert_dedup = _UNINITIALIZED
        self.__task_planner = _UNINITIALIZED
        self.__shift_briefer = _UNINITIALIZED
        self.__event_correlator = _UNINITIALIZED
        self.__xai_engine = _UNINITIALIZED
        self.__capacity_planner = _UNINITIALIZED
        self.__vendor_diag = _UNINITIALIZED

        # ── EAGER: MultiLang (dipakai di SETIAP request untuk normalisasi) ───
        self._multilang = None
        try:
            from SERVER.jarvis.cognition.multilang_normalizer import get_multilang_normalizer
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
            from SERVER.jarvis.agentic.agentic_dispatcher import AgenticDispatcher
            self._agentic_dispatcher = AgenticDispatcher(runtime_instance=self)
            if self._agentic_dispatcher._enabled:
                logger.info("[JarvisRuntime] ✅ AgenticDispatcher ACTIVE — Gemini Tool Calling + Multi-Turn Memory + Proactive Reasoning enabled.")
            else:
                logger.info("[JarvisRuntime] AgenticDispatcher loaded (Gemini key not set — fallback-only mode).")
        except Exception as _agentic_err:
            logger.warning("[JarvisRuntime] AgenticDispatcher not available: %s", _agentic_err)

    # ── LAZY PROPERTY ACCESSORS ───────────────────────────────────────────────
    # Setiap property: import + init hanya saat pertama kali diakses.
    # Jika gagal → set ke None (tidak akan retry).

    @property
    def _cot_engine(self):
        if self.__cot_engine is self._UNINITIALIZED:
            try:
                from SERVER.jarvis.cognition.chain_of_thought_engine import ChainOfThoughtEngine
                self.__cot_engine = ChainOfThoughtEngine(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Chain-of-Thought Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] CoT Engine not available: %s", e)
                self.__cot_engine = None
        return self.__cot_engine

    @_cot_engine.setter
    def _cot_engine(self, value):
        self.__cot_engine = value

    @property
    def _episodic_memory(self):
        if self.__episodic_memory is self._UNINITIALIZED:
            try:
                from SERVER.jarvis.memory.episodic_memory import get_episodic_memory
                self.__episodic_memory = get_episodic_memory()
                try:
                    self.__episodic_memory.sync_from_noc_bridge(self.noc_bridge)
                except Exception as sync_err:
                    logger.debug("[JarvisRuntime] Episodic Memory NOC sync non-fatal: %s", sync_err)
                logger.info("[JarvisRuntime] ✅ Episodic Memory connected (lazy, %d devices, %d operators, %d facts).",
                            len(self.__episodic_memory._devices),
                            len(self.__episodic_memory._operators),
                            len(self.__episodic_memory._facts))
            except Exception as e:
                logger.warning("[JarvisRuntime] Episodic Memory not available: %s", e)
                self.__episodic_memory = None
        return self.__episodic_memory

    @_episodic_memory.setter
    def _episodic_memory(self, value):
        self.__episodic_memory = value

    @property
    def _alert_dedup(self):
        if self.__alert_dedup is self._UNINITIALIZED:
            try:
                from SERVER.jarvis.proactive.alert_dedup_engine import get_alert_dedup_engine
                self.__alert_dedup = get_alert_dedup_engine()
                logger.info("[JarvisRuntime] ✅ Alert Dedup Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Alert Dedup not available: %s", e)
                self.__alert_dedup = None
        return self.__alert_dedup

    @_alert_dedup.setter
    def _alert_dedup(self, value):
        self.__alert_dedup = value

    @property
    def _task_planner(self):
        if self.__task_planner is self._UNINITIALIZED:
            try:
                from SERVER.jarvis.planning.autonomous_task_planner import get_task_planner
                self.__task_planner = get_task_planner(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Autonomous Task Planner connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Task Planner not available: %s", e)
                self.__task_planner = None
        return self.__task_planner

    @_task_planner.setter
    def _task_planner(self, value):
        self.__task_planner = value

    @property
    def _shift_briefer(self):
        if self.__shift_briefer is self._UNINITIALIZED:
            try:
                from SERVER.jarvis.runtime.shift_handoff_briefer import get_shift_briefer
                self.__shift_briefer = get_shift_briefer(noc_bridge=self.noc_bridge)
                logger.info("[JarvisRuntime] ✅ Shift Handoff Briefer connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Shift Briefer not available: %s", e)
                self.__shift_briefer = None
        return self.__shift_briefer

    @_shift_briefer.setter
    def _shift_briefer(self, value):
        self.__shift_briefer = value

    @property
    def _event_correlator(self):
        if self.__event_correlator is self._UNINITIALIZED:
            try:
                from SERVER.python_ai_core.engines.event_correlation_engine import get_correlation_engine
                self.__event_correlator = get_correlation_engine()
                logger.info("[JarvisRuntime] ✅ Event Correlation Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Event Correlator not available: %s", e)
                self.__event_correlator = None
        return self.__event_correlator

    @_event_correlator.setter
    def _event_correlator(self, value):
        self.__event_correlator = value

    @property
    def _xai_engine(self):
        if self.__xai_engine is self._UNINITIALIZED:
            try:
                from SERVER.python_ai_core.engines.xai_engine import get_xai_engine
                self.__xai_engine = get_xai_engine(episodic_memory=self._episodic_memory)
                logger.info("[JarvisRuntime] ✅ XAI Engine connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] XAI Engine not available: %s", e)
                self.__xai_engine = None
        return self.__xai_engine

    @_xai_engine.setter
    def _xai_engine(self, value):
        self.__xai_engine = value

    @property
    def _capacity_planner(self):
        if self.__capacity_planner is self._UNINITIALIZED:
            try:
                from SERVER.python_ai_core.planning.capacity_planner import get_capacity_planner
                self.__capacity_planner = get_capacity_planner()
                logger.info("[JarvisRuntime] ✅ Capacity Planner connected (lazy).")
            except Exception as e:
                logger.warning("[JarvisRuntime] Capacity Planner not available: %s", e)
                self.__capacity_planner = None
        return self.__capacity_planner

    @_capacity_planner.setter
    def _capacity_planner(self, value):
        self.__capacity_planner = value

    @property
    def _vendor_diag(self):
        if self.__vendor_diag is self._UNINITIALIZED:
            try:
                from SERVER.python_ai_core.services.vendor_diagnostics_engine import get_vendor_diagnostics_engine
                self.__vendor_diag = get_vendor_diagnostics_engine()
                logger.info("[JarvisRuntime] ✅ Vendor Diagnostics connected (lazy, %d profiles).",
                            len(self.__vendor_diag._profiles))
            except Exception as e:
                logger.warning("[JarvisRuntime] Vendor Diagnostics not available: %s", e)
                self.__vendor_diag = None
        return self.__vendor_diag

    @_vendor_diag.setter
    def _vendor_diag(self, value):
        self.__vendor_diag = value

    # ── Runtime Provider & Healthcheck Compatibility Properties [WS-J2] ───────

    @property
    def stt_provider(self):
        return getattr(self.stt_service, "provider", None) if self.stt_service else None

    @property
    def tts_provider(self):
        return getattr(self.tts_service, "provider", None) if self.tts_service else None

    @property
    def hitl_approver(self):
        return self.hitl_feedback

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

    def process_voice_query(
        self,
        session_id: str,
        audio_payload: VoiceAudioPayloadDTO,
        operator_id: str = "voice_user",
        operator_role: str = "noc_operator",
        **kwargs: Any,
    ) -> Dict[str, Any]:
        """
        Main pipeline: STT → MultiLang → IntentRouter → Dispatch → PersonaFormat → TTS → Audit.
        """
        if (not operator_id or operator_id == "voice_user") and kwargs.get("operator_user"):
            operator_id = str(kwargs["operator_user"])
        t_start = time.time()
        self.avatar_mgr.set_state(AvatarState.LISTENING)

        # 1. STT
        t_stt_start = time.time()
        raw_text: str = ""
        if self.stt_service:
            raw_text = self.stt_service.transcribe(audio_payload) or ""
        if not raw_text:
            raw_text = audio_payload.text_caption or "status sistem"

        # 1b. MultiLang Normalization (ID+EN seamless)
        if self._multilang:
            try:
                normalized_text, detected_lang = self._multilang.normalize(raw_text)
                if detected_lang != "id" and normalized_text != raw_text:
                    logger.debug("[MultiLang] Normalized %r → %r (lang=%s)",
                                 raw_text, normalized_text, detected_lang)
                    raw_text = normalized_text
            except Exception as _ml_err:
                logger.debug("[MultiLang] Normalize error: %s", _ml_err)

        # 2. Wake Word Detection, Strip & Phonetic Auto-Correction
        t_translate_start = time.time()
        stt_ms = int((t_translate_start - t_stt_start) * 1000)


        is_wake_detected, detected_word = self.wake_word_detector.detect_in_text(raw_text)
        stripped_text = self.wake_word_detector.strip_wake_word(raw_text)

        # [WS-J3] Fast deterministic phonetic correction & privacy redaction (<1ms, zero redundant LLM call)
        if hasattr(self.voice_translator, "sanitize_only"):
            query_text = self.voice_translator.sanitize_only(stripped_text) or stripped_text
        else:
            session_context = self.conv_mgr.get_context_dict(session_id)
            voice_dto = self.voice_translator.translate(stripped_text, session_context=session_context)
            query_text = voice_dto.sanitized_transcript or stripped_text

        # 2b. Multi-Turn Anaphora & Reference Resolution V3.2
        memory_mgr = get_multi_turn_memory_manager_v31()
        resolved_query, session_mem, was_resolved, binding, clarification, inv_type = memory_mgr.resolve_query_context_v31(session_id, query_text)

        if clarification:
            logger.info(f"[PresentationRuntime V3.1] Ambiguous context or clarification requested: '{clarification}'")
            t_tts_c = time.time()
            audio_out_c = None
            if self.tts_service:
                try:
                    audio_out_c = self.tts_service.synthesize(clarification, persona_id="noc_engineer")
                except Exception as _tts_ce:
                    logger.debug("[PresentationRuntime V3.1] Clarification TTS error: %s", _tts_ce)
            tts_c_ms = int((time.time() - t_tts_c) * 1000)
            return {
                "session_id": session_id,
                "query_text": query_text,
                "intent": "clarification",
                "answer_text": clarification,
                "spoken_text": clarification,
                "audio_output": audio_out_c,
                "audio_bytes": getattr(audio_out_c, "audio_bytes", None) if audio_out_c else None,
                "audio_mime": (f"audio/{audio_out_c.audio_format}" if audio_out_c and audio_out_c.audio_format else "audio/wav"),
                "action_context": StructuredActionContext(
                    detected_intent="clarification",
                    intent_confidence=0.5,
                    risk_level="LOW",
                    execution_status="CLARIFICATION_REQUIRED"
                ),
                "latency": VoiceLatencyBreakdownDTO(
                    stt_ms=stt_ms, translate_ms=0, dispatch_ms=0, tts_ms=tts_c_ms,
                    total_ms=int((time.time() - t_stt_start) * 1000)
                ),
                "execution_status": "CLARIFICATION_REQUIRED"
            }

        if was_resolved:
            logger.info(f"[PresentationRuntime V3.1] Resolved anaphora: '{query_text}' -> '{resolved_query}' (Binding: {binding.entity if binding else None})")
            query_text = resolved_query

        # 3. Session & Persona Resolution + Operator RBAC Binding [WS-J4]
        t_dispatch_start = time.time()
        translate_ms = int((t_dispatch_start - t_translate_start) * 1000)

        session = self.session_mgr.get_session(session_id)
        is_new_session = session is None
        if not session:
            session = self.session_mgr.create_session(session_id, user_id=operator_id or "voice_user")
        elif operator_id and operator_id != "voice_user":
            session.user_id = operator_id
        setattr(session, "user_role", operator_role or "noc_operator")
        persona = self.persona_reg.get(session.active_persona_id or "noc_engineer")

        # 4. Add User Turn
        self.conv_mgr.add_turn(session_id, "user", query_text)
        self.avatar_mgr.set_state(AvatarState.THINKING)

        # 5. P1: Intent Classification
        intent_result = self.intent_router.classify(query_text)
        intent = intent_result.intent

        # 6. Dispatch Berdasarkan Intent
        action_context = StructuredActionContext(
            detected_intent=intent.value if hasattr(intent, "value") else str(intent),
            intent_confidence=intent_result.confidence if hasattr(intent_result, "confidence") else 0.95,
            risk_level="LOW",
        )

        answer_text, action_context = self._dispatch_by_intent(
            intent=intent,
            intent_result=intent_result,
            query_text=query_text,
            session_id=session_id,
            session=session,
            persona=persona,
            action_context=action_context,
        )

        target_dev = getattr(intent_result, "target_device", "") or ""
        target_inc = getattr(intent_result, "target_incident", "") or ""

        # 6a. [PILAR 2] Adaptive Operator Profiling & Brevity Control
        op_brevity = "NORMAL"
        max_sentences, max_chars = 2, 240
        if self._episodic_memory:
            try:
                op_prof = self._episodic_memory.infer_and_update_operator_preferences(
                    operator_id=operator_id or "voice_user",
                    query_text=query_text,
                )
                self._episodic_memory.record_session_interaction(
                    operator_id=operator_id or "voice_user",
                    device=target_dev,
                    incident=target_inc,
                )
                op_brevity = str(op_prof.get("preferred_brevity", "NORMAL")).upper()
                if op_brevity == "SHORT":
                    max_sentences, max_chars = 1, 160
                elif op_brevity == "DETAILED":
                    max_sentences, max_chars = 4, 420
            except Exception as _op_err:
                logger.debug("[JarvisRuntime] Adaptive operator profiling error: %s", _op_err)

        # 6b-pre. [WS-J3] Build concise spoken summary from the core answer BEFORE CoT preambles/footnotes are added
        formatted_speech = (
            self._build_concise_spoken_summary(
                answer_text, max_sentences=max_sentences, max_chars=max_chars
            )
            or answer_text
        )

        # 6b. Record Multi-Turn Memory Context V3.1 with Provenance Binding
        memory_mgr.record_turn(
            session_id=session_id,
            speaker="user",
            raw_query=stripped_text,
            resolved_query=query_text,
            jarvis_answer=answer_text,
            target_device=getattr(intent_result, "target_device", None),
            target_incident=getattr(intent_result, "target_incident", None),
            target_site=getattr(intent_result, "target_site", None),
            intent=str(intent),
            binding=binding
        )

        # 6c. ── CHAIN-OF-THOUGHT ENHANCEMENT (Pilar 3: Real-Telemetry Grounded) ──
        if self._cot_engine and answer_text:
            try:
                dev_risk_hist = (
                    self._episodic_memory.get_device_risk_level(target_dev)
                    if self._episodic_memory and target_dev
                    else "LOW"
                )
                live_telemetry_ctx = {
                    "target_device": target_dev,
                    "target_incident": target_inc,
                    "action_taken": getattr(action_context, "action_taken", "") or "",
                    "execution_status": getattr(action_context, "execution_status", "") or "",
                    "risk_level": getattr(action_context, "risk_level", "LOW"),
                    "device_risk_history": dev_risk_hist,
                    "_sources": ["runtime_action_context", "episodic_memory"],
                }
                cot_result = self._cot_engine.enhance_response(
                    raw_response=answer_text,
                    query=query_text,
                    live_data=live_telemetry_ctx,
                    show_reasoning=(op_brevity == "DETAILED"),
                )
                answer_text = cot_result.final_response
            except Exception as _cot_e:
                logger.debug("[JarvisRuntime] CoT enhance error (non-fatal): %s", _cot_e)

        # 6d. ── EPISODIC MEMORY UPDATE (Cross-session awareness) ─────────────
        if self._episodic_memory and target_dev and action_context.action_taken:
            try:
                issue_type = query_text[:60]
                self._episodic_memory.record_device_incident(
                    device_id=target_dev,
                    action=action_context.action_taken,
                    issue_type=issue_type,
                )
                # Inject memory context ke respons jika device punya history
                mem_ctx = self._episodic_memory.get_device_context(target_dev)
                if mem_ctx and mem_ctx not in answer_text:
                    answer_text = answer_text.rstrip() + f"\n\n🧠 {mem_ctx}"
            except Exception as _mem_e:
                logger.debug("[JarvisRuntime] Episodic memory update error: %s", _mem_e)

        t_tts_start = time.time()
        dispatch_ms = int((t_tts_start - t_dispatch_start) * 1000)

        # 8. P3: Response DTO
        self.conv_mgr.add_turn(session_id, "assistant", answer_text)

        # 9. TTS Synthesis (skip_tts=True supported for Duplex Clause-Level Streaming - Pilar 5)
        self.avatar_mgr.set_state(AvatarState.SPEAKING)
        audio_out = None
        skip_tts = bool(kwargs.get("skip_tts", False))
        if self.tts_service and not skip_tts:
            audio_out = self.tts_service.synthesize(
                formatted_speech, persona_id=session.active_persona_id or "noc_engineer"
            )

        t_end = time.time()
        tts_ms = int((t_end - t_tts_start) * 1000)
        total_ms = int((t_end - t_start) * 1000)
        self.avatar_mgr.set_state(AvatarState.IDLE)

        # 10. P9: Record Command Audit
        self.audit.record(
            session_id=session_id,
            operator_id=session.user_id if session else "voice_user",
            query_text=query_text,
            detected_intent=intent.value if hasattr(intent, "value") else str(intent),
            intent_confidence=intent_result.confidence if hasattr(intent_result, "confidence") else 0.95,
            query_text_raw=raw_text,
            target_device=getattr(intent_result, "target_device", None),
            risk_level=action_context.risk_level,
            execution_status=action_context.execution_status,
            action_taken=action_context.action_taken,
            response_text=formatted_speech,
            latency_ms=total_ms,
        )

        latency = VoiceLatencyBreakdownDTO(
            stt_ms=stt_ms,
            translate_ms=translate_ms,
            dispatch_ms=dispatch_ms,
            tts_ms=tts_ms,
            total_ms=total_ms,
        )

        return {
            "session_id": session_id,
            "query_text": query_text,
            "intent": intent.value if hasattr(intent, "value") else str(intent),
            "intent_confidence": intent_result.confidence if hasattr(intent_result, "confidence") else 0.95,
            "answer_text": answer_text,
            "spoken_text": formatted_speech,
            "audio_output": audio_out,
            "audio_bytes": getattr(audio_out, "audio_bytes", None) if audio_out else None,
            "audio_mime": (f"audio/{audio_out.audio_format}" if audio_out and audio_out.audio_format else "audio/wav"),
            "action_context": action_context,
            "latency": latency,
            "execution_status": action_context.execution_status,
        }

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
