"""
Health Probe & Voice Command Query Handler Mixin for JARVIS Voice API Server.
"""
import base64
import dataclasses
import logging
import time
import traceback

from jarvis.api.voice_runtime_loader import get_runtime, get_runtime_status

logger = logging.getLogger("jarvis.api.voice_server")


def _normalize_action_context(action_ctx) -> dict:
    if action_ctx is None:
        return {}
    if dataclasses.is_dataclass(action_ctx):
        return dataclasses.asdict(action_ctx)
    if isinstance(action_ctx, dict):
        return action_ctx
    fields = (
        ("detected_intent", "query"), ("intent_confidence", 0.0),
        ("action_taken", None), ("execution_status", None),
        ("hitl_queue_id", None), ("requires_hitl_approval", False),
        ("risk_level", None), ("risk_score", None), ("blast_radius", None),
        ("policy_effect", None), ("requires_followup", False), ("followup_message", ""),
        ("noc_bridge_data", None), ("remote_session_id", None),
        ("remote_tool", None), ("remote_host", None), ("target_panel", None),
    )
    return {k: getattr(action_ctx, k, default) for k, default in fields}


class JarvisVoiceQueryMixin:
    """Health readiness and main /jarvis/voice/query pipeline handler."""

    def _handle_health(self):
        runtime = get_runtime()
        _runtime_ready, _runtime_init_error = get_runtime_status()
        is_ready = runtime is not None and _runtime_ready

        tts_provider = getattr(getattr(runtime, "tts_service", None), "provider", None) if is_ready and runtime else None
        stt_provider = getattr(getattr(runtime, "stt_service", None), "provider", None) if is_ready and runtime else None

        payload = {
            "status": "ready" if is_ready else "initializing",
            "service": "JARVIS Voice API",
            "runtime_ready": is_ready,
            "init_error": _runtime_init_error,
            "timestamp": time.time(),
            "components": {
                "intent_router": ("active" if getattr(runtime, "intent_router", None) else "unavailable") if is_ready else "pending",
                "noc_bridge": ("active" if getattr(runtime, "noc_bridge", None) else "unavailable") if is_ready else "pending",
                "stt_service": (f"active ({getattr(stt_provider, 'provider_name', type(stt_provider).__name__)})" if stt_provider else "unavailable") if is_ready else "pending",
                "tts_service": (f"active ({getattr(tts_provider, 'provider_name', type(tts_provider).__name__)})" if tts_provider else "unavailable") if is_ready else "pending",
                "hitl_feedback": ("active" if getattr(runtime, "hitl_approver", None) else "unavailable") if is_ready else "pending",
                "llm_translator": ("active" if getattr(runtime, "translator", None) or getattr(runtime, "_agentic_dispatcher", None) else "unavailable") if is_ready else "pending",
                "cot_engine": ("active" if getattr(runtime, "_cot_engine", None) else "unavailable") if is_ready else "pending",
                "episodic_memory": ("active" if getattr(runtime, "_episodic_memory", None) else "unavailable") if is_ready else "pending",
            },
        }
        self._send_json(200 if is_ready else 503, payload)

    def _handle_voice_query(self):
        t_start = time.time()
        payload = self._read_body()
        question = payload.get("question", "").strip()
        session_id = payload.get("session_id") or f"voice_{int(time.time())}"
        audio_b64_raw = payload.get("audio_b64", "")
        tts_only_text = payload.get("tts_only_text", "").strip()

        if not question and not audio_b64_raw and not tts_only_text:
            self._send_json(400, {"error": "Bad Request: 'question' (text) or 'audio_b64' (base64 audio) is required.", "session_id": session_id})
            return

        runtime = get_runtime()
        _, _runtime_init_error = get_runtime_status()
        if runtime is None:
            logger.error("[JarvisVoiceServer] Runtime not available.")
            self._send_json(503, {
                "error": "JARVIS Runtime unavailable",
                "detail": _runtime_init_error or "Runtime initialization failed",
                "answer_text": "Sistem JARVIS sedang dalam proses inisialisasi. Mohon coba lagi dalam beberapa saat.",
                "session_id": session_id,
                "source": "ERROR_FALLBACK",
            })
            return

        if tts_only_text and getattr(runtime, "tts_service", None):
            try:
                audio_out = runtime.tts_service.synthesize(tts_only_text, persona_id="noc_engineer")
                audio_bytes_raw = getattr(audio_out, "audio_bytes", None) if audio_out else None
                audio_b64_out = base64.b64encode(audio_bytes_raw).decode("utf-8") if audio_bytes_raw else ""
                audio_fmt_out = (getattr(audio_out, "audio_format", "mp3") or "mp3").replace("audio/", "")
                self._send_json(200, {
                    "answer_text": tts_only_text, "spoken_text": tts_only_text,
                    "audio_b64": audio_b64_out, "audio_format": audio_fmt_out,
                    "intent": payload.get("intent_hint", "CHAT"), "intent_confidence": 1.0,
                    "avatar_state": "SPEAKING" if audio_b64_out else "IDLE", "action_context": {},
                    "session_id": session_id, "latency_ms": int((time.time() - t_start) * 1000),
                    "source": "JARVIS_NEURAL_TTS_DIRECT",
                })
                return
            except Exception as tts_err:
                logger.warning("[JarvisVoiceServer] tts_only_text synthesis fallback: %s", tts_err)

        try:
            from jarvis.interfaces.presentation_dtos import VoiceAudioPayloadDTO
            audio_bytes = b""
            if audio_b64_raw:
                try:
                    audio_bytes = base64.b64decode(audio_b64_raw)
                except Exception:
                    logger.warning("[JarvisVoiceServer] audio_b64 decode failed — treating as text-only.")
            voice_payload = VoiceAudioPayloadDTO(
                session_id=session_id,
                audio_format="wav" if audio_bytes else "text",
                sample_rate=16000,
                audio_bytes=audio_bytes,
                text_caption=question,
            )
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] DTO build failed: {e}")
            self._send_json(500, {"error": f"DTO build error: {e}", "session_id": session_id})
            return

        operator_user, operator_role = self._resolve_operator_identity()
        try:
            result = runtime.process_voice_query(
                session_id, voice_payload, operator_id=operator_user, operator_role=operator_role,
            )
        except TypeError:
            result = runtime.process_voice_query(session_id, voice_payload)
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] process_voice_query failed: {e}\n{traceback.format_exc()}")
            self._send_json(500, {
                "error": f"Pipeline error: {e}",
                "answer_text": "Terjadi kesalahan internal pada sistem JARVIS. Tim teknis telah diberitahu.",
                "session_id": session_id, "source": "ERROR_FALLBACK",
                "latency_ms": int((time.time() - t_start) * 1000),
            })
            return

        audio_bytes_raw = result.get("audio_bytes")
        audio_b64_out = ""
        audio_format_out = "mp3"
        if audio_bytes_raw and len(audio_bytes_raw) > 0:
            try:
                audio_b64_out = base64.b64encode(audio_bytes_raw).decode("utf-8")
                audio_format_out = result.get("audio_mime", "audio/mp3").replace("audio/", "")
                logger.info(f"[JarvisVoiceServer] ✅ TTS audio encoded: {len(audio_bytes_raw)} bytes ({audio_format_out})")
            except Exception as e:
                logger.warning(f"[JarvisVoiceServer] TTS base64 encode failed: {e}")
        else:
            logger.warning("[JarvisVoiceServer] ⚠️ No audio_bytes in result — audio_b64 will be empty")

        action_ctx = _normalize_action_context(result.get("action_context"))
        response = {
            "answer_text": result.get("answer_text", ""),
            "spoken_text": result.get("spoken_text", result.get("answer_text", "")),
            "audio_b64": audio_b64_out,
            "audio_format": audio_format_out,
            "intent": result.get("intent", "UNKNOWN"),
            "intent_confidence": result.get("intent_confidence", action_ctx.get("intent_confidence", 0.95)),
            "avatar_state": "SPEAKING" if audio_b64_out else result.get("avatar_state", "IDLE"),
            "action_context": action_ctx,
            "target_panel": action_ctx.get("target_panel") or "",
            "session_id": session_id,
            "operator_id": operator_user,
            "operator_role": operator_role,
            "query_text": result.get("query_text", question),
            "latency_ms": result.get("latency_ms", int((time.time() - t_start) * 1000)),
            "source": "JARVIS_RUNTIME_V2.1",
        }
        logger.info(
            f"[JarvisVoiceServer] ✅ Query processed | session={session_id} | intent={response['intent']} | latency={response['latency_ms']}ms"
        )
        self._send_json(200, response)
