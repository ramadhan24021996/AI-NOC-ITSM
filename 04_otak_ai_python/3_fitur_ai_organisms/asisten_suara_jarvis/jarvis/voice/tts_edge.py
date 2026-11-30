"""Microsoft Edge TTS Cloud Speech Synthesis Provider (v3.0 Natural Voice)."""

import asyncio
import importlib
import logging
import os
import time
from typing import Any, Generator, Optional, Tuple

from jarvis.interfaces.presentation_dtos import VoiceAudioPayloadDTO

from .tts_base import TTSProvider, _strip_ssml
from .tts_edge_cloud import EdgeTTSCloudMixin
from .tts_kokoro import KokoroTTSProvider

logger = logging.getLogger("jarvis.voice.tts_provider")


class EdgeTTSProvider(EdgeTTSCloudMixin, TTSProvider):
    """Microsoft Edge TTS Cloud Speech Synthesis Provider — v3.0 Natural Voice.

    Production behavior:
     1. Uses the `edge-tts` async library for real cloud neural voice synthesis.
     2. SSML-aware: menerima SSML document penuh untuk kontrol prosody.
     3. Persona-aware: memilih voice (GadisNeural) sesuai persona (v4.0: semua wanita).
     4. Severity-aware: rate/pitch disesuaikan otomatis via SSMLBuilder.
     5. Falls back to KokoroTTSProvider parametric synthesis if edge-tts is unavailable.

    Default voice (v4.0 policy): id-ID-GadisNeural (wanita Bahasa Indonesia Neural).
    """

    def __init__(self, voice_name: str = "id-ID-GadisNeural"):
        self._default_voice_name = voice_name
        self._edge_tts_available: Optional[bool] = None
        self._fallback = KokoroTTSProvider()
        # [WS-J7] Fast Circuit Breakers (cooldown when cloud providers fail/time out)
        self._circuit_open_until: float = 0.0
        self._circuit_cooldown_sec: float = 60.0
        self._gemini_tts_circuit_until: float = 0.0
        self._ms_edge_circuit_until: float = 0.0
        # Lazy-init persona voice config dan SSML builder
        self._persona_config = None
        self._ssml_builder = None

    def _get_persona_config(self):
        if self._persona_config is None:
            try:
                from jarvis.voice.persona_voice_config import get_voice_name
                self._persona_config = get_voice_name
            except ImportError:
                self._persona_config = lambda p: self._default_voice_name
        return self._persona_config

    def _get_ssml_builder(self):
        if self._ssml_builder is None:
            try:
                from jarvis.voice.ssml_builder import SSMLBuilder
                self._ssml_builder = SSMLBuilder()
            except ImportError:
                self._ssml_builder = None
        return self._ssml_builder

    def _check_edge_tts(self) -> bool:
        """Check if edge-tts package is available."""
        if self._edge_tts_available is None:
            try:
                importlib.import_module("edge_tts")
                self._edge_tts_available = True
                logger.info(f"[EdgeTTSProvider] edge-tts package available. Default voice: {self._default_voice_name}")
            except ImportError:
                self._edge_tts_available = False
                logger.warning(
                    "[EdgeTTSProvider] 'edge-tts' package not installed. "
                    "Install via: pip install edge-tts. Falling back to KokoroTTS."
                )
        return self._edge_tts_available

    @property
    def provider_name(self) -> str:
        return f"EdgeTTS({self._default_voice_name})"

    def synthesize_text(
        self,
        text: str,
        persona_id: str = "noc_engineer",
        locale: str = "id-ID",
        severity: str = "INFO",
    ) -> VoiceAudioPayloadDTO:
        """Synthesize text atau SSML menggunakan Microsoft Edge TTS cloud service.

        v3.0: Mendukung SSML langsung, persona-aware voice, dan severity-aware prosody.

        Args:
            text:       Plain text atau SSML document (jika dimulai dengan '<speak')
            persona_id: ID persona aktif untuk memilih voice yang tepat
            locale:     Locale target (default: id-ID)
            severity:   Tingkat keparahan untuk prosody adjustment (CRITICAL/HIGH/MEDIUM/LOW/INFO)

        Returns:
            VoiceAudioPayloadDTO berisi audio bytes MP3 dari EdgeTTS, atau WAV fallback.
        """
        clean_text = _strip_ssml(text)
        if not clean_text:
            return self._fallback.synthesize_text(text, persona_id, locale)

        logger.info(
            "[%s] Synthesizing %d chars | persona='%s' | severity='%s'",
            self.provider_name, len(clean_text), persona_id, severity
        )

        # Check runtime VoiceConfigStore for offline mode / engine override
        runtime_voice_override = None
        try:
            from jarvis.voice.voice_config_store import get_voice_config_store
            cfg_store = get_voice_config_store()
            if cfg_store.is_offline_mode() or cfg_store.get_tts_engine() == "kokoro":
                return self._fallback.synthesize_text(clean_text, persona_id, locale)
            if persona_id == cfg_store.get_active_persona():
                runtime_voice_override = cfg_store.get_active_voice_name()
        except Exception:
            pass

        if not self._check_edge_tts():
            return self._fallback.synthesize_text(clean_text, persona_id, locale)

        # [WS-J7] Fast Circuit Breaker check — skip cloud wait if circuit is open
        now = time.time()
        if now < self._circuit_open_until:
            logger.info(
                "[%s] Circuit breaker OPEN (%.0fs remaining) — instant fallback to KokoroTTS.",
                self.provider_name, self._circuit_open_until - now
            )
            return self._fallback.synthesize_text(clean_text, persona_id, locale)

        try:
            # Pilih voice sesuai persona (atau runtime override dari VoiceConfigStore)
            get_voice_name_fn = self._get_persona_config()
            voice_name = runtime_voice_override or get_voice_name_fn(persona_id)

            # Ambil prosody rate, pitch, volume dari persona voice config (dict atau objek)
            try:
                from jarvis.voice.persona_voice_config import get_prosody_for_severity
                prosody = get_prosody_for_severity(persona_id, severity)
                if isinstance(prosody, dict):
                    rate = prosody.get("rate") or "+0%"
                    pitch = prosody.get("pitch") or "+0Hz"
                    vol_raw = (prosody.get("volume") or "default").lower()
                else:
                    rate = getattr(prosody, "rate", None) or "+0%"
                    pitch = getattr(prosody, "pitch", None) or "+0Hz"
                    vol_raw = (getattr(prosody, "volume", None) or "default").lower()
                vol_map = {"loud": "+20%", "x-loud": "+40%", "soft": "-20%", "x-soft": "-40%", "default": "+0%"}
                volume = vol_map.get(vol_raw, "+0%" if not (vol_raw.startswith("+") or vol_raw.startswith("-")) else vol_raw)
            except Exception:
                rate = "+0%"
                pitch = "+0Hz"
                volume = "+0%"

            audio_bytes = self._run_edge_tts_sync(
                clean_text,
                voice_name=voice_name,
                rate=rate,
                pitch=pitch,
                volume=volume,
            )

            if audio_bytes and len(audio_bytes) > 0:
                detected_fmt = "wav" if audio_bytes[:4] == b"RIFF" else "mp3"
                logger.info(
                    "[%s] Neural TTS synthesized %d bytes (%s) | voice='%s' | rate=%s pitch=%s volume=%s",
                    self.provider_name, len(audio_bytes), detected_fmt, voice_name, rate, pitch, volume
                )
                return VoiceAudioPayloadDTO(
                    session_id="edge-tts",
                    audio_format=detected_fmt,
                    sample_rate=24000,
                    audio_bytes=audio_bytes,
                    text_caption=clean_text,
                )
        except Exception as e:
            self._circuit_open_until = time.time() + self._circuit_cooldown_sec
            logger.error(
                "[%s] Edge TTS synthesis failed (%s) — opening circuit breaker for %.0fs and falling back to KokoroTTS.",
                self.provider_name, e, self._circuit_cooldown_sec
            )

        return self._fallback.synthesize_text(clean_text, persona_id, locale)

    def synthesize_stream_generator(
        self,
        text: str,
        persona_id: str = "noc_engineer",
        locale: str = "id-ID",
        severity: str = "INFO",
    ) -> Generator[VoiceAudioPayloadDTO, None, None]:
        """Yields audio chunks per klausa untuk ultra-low latency streaming.

        v3.0: Break pada koma, titik dua, titik koma, DAN akhir kalimat
        untuk first-audio latency yang lebih rendah.
        """
        clean_text = _strip_ssml(text)
        if not clean_text or not clean_text.strip():
            return

        import re
        clauses = [
            s.strip()
            for s in re.split(r'(?<=[.!?,;:])\s+', clean_text)
            if s.strip() and len(s.strip()) > 3
        ]
        if not clauses:
            clauses = [clean_text]

        for chunk_text in clauses:
            yield self.synthesize_text(
                chunk_text,
                persona_id=persona_id,
                locale=locale,
                severity=severity,
            )
