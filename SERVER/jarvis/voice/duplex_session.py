"""
SERVER.jarvis.voice.duplex_session — JARVIS Full-Duplex Voice Session Manager
=================================================================================
Provides real-time full-duplex audio chunk streaming (< 300ms latency) and
Barge-in (Interruption Handling) for JARVIS Voice AI Platform.

Features:
  - Low-latency WebSocket Audio Frame processing (Continuous PCM Audio)
  - Barge-in Interruption: Cancels active LLM/TTS generation instantly when user speaks
  - State machine: LISTENING -> THINKING -> SPEAKING -> INTERRUPTED -> LISTENING
"""

import json
import logging
import time
import base64
import threading
from typing import Callable, Optional, Dict, Any

logger = logging.getLogger("jarvis.voice.duplex_session")


class JarvisVoiceDuplexSession:
    """Manages state and thread safety for a full-duplex voice session."""

    def __init__(self, session_id: str, operator_user: str = "operator", operator_role: str = "operator"):
        self.session_id = session_id
        self.operator_user = operator_user or "operator"
        self.operator_role = operator_role or "operator"
        self.state = "LISTENING"
        self.interrupt_event = threading.Event()
        self._lock = threading.Lock()
        self._current_speech_task: Optional[threading.Thread] = None
        self._generation_id: int = 0

    def _is_cancelled(self, my_gen: int) -> bool:
        return self.interrupt_event.is_set() or self._generation_id != my_gen

    def trigger_barge_in(self, emit_func: Callable[[Dict[str, Any]], None]):
        """Triggers immediate barge-in interruption.

        Cancels active TTS/LLM streaming by advancing generation_id and setting interrupt_event,
        then resets state to LISTENING so a new utterance can proceed immediately without stale chunk leakage.
        """
        with self._lock:
            self._generation_id += 1
            cur_gen = self._generation_id
            self.interrupt_event.set()
            if self.state in ["SPEAKING", "THINKING"]:
                logger.info(f"[DuplexSession:{self.session_id}] ⚡ BARGE-IN TRIGGERED (gen={cur_gen})! Interrupting current response.")
                self.state = "INTERRUPTED"
                emit_func({
                    "avatar_state": "INTERRUPTED",
                    "event": "barge_in_ack",
                    "generation_id": cur_gen,
                    "session_id": self.session_id,
                    "timestamp": time.time(),
                })
                # [PILAR 2] Catat sinyal barge-in ke EpisodicMemory agar JARVIS otomatis menyesuaikan brevity -> SHORT
                try:
                    from SERVER.jarvis.memory.episodic_memory import get_episodic_memory
                    get_episodic_memory().infer_and_update_operator_preferences(
                        operator_id=self.operator_user,
                        query_text="",
                        barge_in=True,
                    )
                except Exception as _bi_err:
                    logger.debug(f"[DuplexSession:{self.session_id}] Barge-in profile update skipped: {_bi_err}")
                # Reset state back to LISTENING for next input
                self.state = "LISTENING"
            else:
                logger.debug(f"[DuplexSession:{self.session_id}] Barge-in received while in state '{self.state}' (gen={cur_gen}).")

    def process_text_query_stream(
        self,
        question: str,
        runtime: Any,
        emit_func: Callable[[Dict[str, Any]], None]
    ):
        """Executes full pipeline and streams TTS chunks back via emit_func with generation-guarded barge-in."""
        with self._lock:
            self._generation_id += 1
            my_gen = self._generation_id
            self.state = "THINKING"
            self.interrupt_event.clear()

        emit_func({
            "avatar_state": "THINKING",
            "generation_id": my_gen,
            "session_id": self.session_id,
            "timestamp": time.time(),
        })

        t0 = time.time()

        try:
            # Check interruption before calling LLM
            if self._is_cancelled(my_gen):
                logger.info(f"[DuplexSession:{self.session_id}] Aborted before LLM query due to barge-in (gen={my_gen}).")
                return

            # Build VoiceAudioPayloadDTO for the correct process_voice_query(session_id, dto) signature
            try:
                from SERVER.jarvis.interfaces.presentation_dtos import VoiceAudioPayloadDTO
                audio_payload = VoiceAudioPayloadDTO(
                    session_id=self.session_id,
                    audio_format="text",
                    sample_rate=16000,
                    audio_bytes=b"",
                    text_caption=question,
                )
            except Exception as dto_err:
                logger.error(f"[DuplexSession:{self.session_id}] Failed to build VoiceAudioPayloadDTO: {dto_err}")
                emit_func({
                    "avatar_state": "ERROR",
                    "error": f"DTO build error: {dto_err}",
                    "session_id": self.session_id,
                    "timestamp": time.time(),
                })
                return

            # [PILAR 5] True Clause-Level TTS Streaming:
            # Jika runtime memiliki tts_provider dengan synthesize_stream_generator, lewati sintesis batch (skip_tts=True)
            # agar kalimat pertama langsung mengalir per klausa (<250ms first-chunk latency).
            tts_provider = getattr(runtime, "tts_provider", None) or getattr(getattr(runtime, "tts_service", None), "provider", None)
            use_clause_stream = bool(tts_provider and hasattr(tts_provider, "synthesize_stream_generator"))

            try:
                result = runtime.process_voice_query(
                    self.session_id,
                    audio_payload,
                    operator_id=self.operator_user,
                    operator_user=self.operator_user,
                    operator_role=self.operator_role,
                    skip_tts=use_clause_stream,
                )
            except TypeError:
                result = runtime.process_voice_query(
                    self.session_id,
                    audio_payload,
                    operator_id=self.operator_user,
                    operator_user=self.operator_user,
                    operator_role=self.operator_role,
                )

            answer_text = result.get("answer_text", "")
            spoken_text = result.get("spoken_text") or answer_text
            intent = result.get("intent", "UNKNOWN")
            intent_confidence = result.get("intent_confidence", 0.0)

            if self._is_cancelled(my_gen):
                logger.info(f"[DuplexSession:{self.session_id}] Aborted after LLM query due to barge-in (gen={my_gen}).")
                return

            # Transition to SPEAKING
            with self._lock:
                if self._generation_id != my_gen:
                    return
                self.state = "SPEAKING"

            emit_func({
                "avatar_state": "SPEAKING",
                "answer_text": answer_text,
                "spoken_text": spoken_text,
                "intent": intent,
                "intent_confidence": intent_confidence,
                "generation_id": my_gen,
                "session_id": self.session_id,
                "timestamp": time.time(),
            })

            # Emit pre-synthesized concise TTS audio if already produced by process_voice_query,
            # otherwise stream clause-by-clause via tts_provider [WS-J2 / WS-J3]
            pre_audio_bytes = result.get("audio_bytes")
            tts_provider = getattr(runtime, "tts_provider", None) or getattr(getattr(runtime, "tts_service", None), "provider", None)
            if pre_audio_bytes and not self._is_cancelled(my_gen):
                audio_b64 = base64.b64encode(pre_audio_bytes).decode("utf-8")
                audio_fmt = result.get("audio_mime", "audio/mp3").replace("audio/", "")
                emit_func({
                    "avatar_state": "SPEAKING",
                    "audio_chunk_b64": audio_b64,
                    "audio_format": audio_fmt,
                    "text_chunk": spoken_text,
                    "generation_id": my_gen,
                    "session_id": self.session_id,
                    "timestamp": time.time(),
                })
            elif tts_provider and hasattr(tts_provider, "synthesize_stream_generator"):
                chunks = tts_provider.synthesize_stream_generator(spoken_text)
                for chunk in chunks:
                    if self._is_cancelled(my_gen):
                        logger.info(f"[DuplexSession:{self.session_id}] Barge-in mid-TTS stream (gen={my_gen}). Stopping audio emission.")
                        break

                    audio_b64 = base64.b64encode(chunk.audio_bytes).decode("utf-8") if chunk.audio_bytes else ""
                    emit_func({
                        "avatar_state": "SPEAKING",
                        "audio_chunk_b64": audio_b64,
                        "audio_format": chunk.audio_format,
                        "sample_rate": chunk.sample_rate,
                        "text_chunk": chunk.text_caption,
                        "generation_id": my_gen,
                        "session_id": self.session_id,
                        "timestamp": time.time(),
                    })
            else:
                # Fallback to single payload synthesis
                audio_b64 = result.get("audio_b64", "")
                if not self._is_cancelled(my_gen) and audio_b64:
                    emit_func({
                        "avatar_state": "SPEAKING",
                        "audio_chunk_b64": audio_b64,
                        "audio_format": result.get("audio_format", "mp3"),
                        "generation_id": my_gen,
                        "session_id": self.session_id,
                        "timestamp": time.time(),
                    })

        except Exception as e:
            logger.error(f"[DuplexSession:{self.session_id}] Pipeline error: {e}")
            emit_func({
                "avatar_state": "ERROR",
                "error": str(e),
                "generation_id": my_gen,
                "session_id": self.session_id,
                "timestamp": time.time(),
            })

        finally:
            should_emit_idle = False
            with self._lock:
                if self._generation_id == my_gen:
                    self.state = "LISTENING"
                    should_emit_idle = True
            if should_emit_idle:
                latency_ms = (time.time() - t0) * 1000
                emit_func({
                    "avatar_state": "IDLE",
                    "latency_ms": latency_ms,
                    "generation_id": my_gen,
                    "session_id": self.session_id,
                    "timestamp": time.time(),
                })
