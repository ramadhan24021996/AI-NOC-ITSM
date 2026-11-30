"""End-to-end voice query pipeline execution mixin for JarvisPresentationRuntime."""

import logging
import time
from typing import Any, Dict, Optional

from contracts.schemas import (
    IncidentQueryContract,
    IncidentResponseContract,
    StructuredActionContext,
)
from jarvis.avatar.avatar_state_manager import AvatarState
from jarvis.interfaces.presentation_dtos import (
    VoiceAudioPayloadDTO,
    VoiceLatencyBreakdownDTO,
)
from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
from shared.enums import ExecutionTrack

logger = logging.getLogger("jarvis.runtime")


class RuntimeVoicePipelineMixin:
    """Executes STT -> NLU -> Intent Dispatch -> Confirmation -> TTS narration pipeline."""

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
