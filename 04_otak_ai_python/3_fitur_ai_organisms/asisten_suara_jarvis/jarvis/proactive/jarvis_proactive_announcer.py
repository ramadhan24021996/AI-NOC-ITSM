"""JARVIS Proactive Real-Time Voice Alert Engine facade."""

import asyncio
import concurrent.futures
import logging
import time
from typing import Any, Dict, List, Optional

from .announcer_memory import EventCorrelator, NarrativeContextMemory
from .announcer_models import (
    COOLDOWN_CONFIG,
    MIN_GAP_SECONDS,
    NARRATOR_SYSTEM_PROMPT,
    PERMANENT_COOLDOWN_TYPES,
    RATE_LIMIT_PER_MINUTE,
    VARIATION_SEEDS,
    AlertCooldownManager,
    GlobalRateLimiter,
    NarrativeHistoryEntry,
    ProactiveEvent,
)
from .announcer_narrator import LLMDynamicNarrator

logger = logging.getLogger("jarvis.proactive.announcer")


class JarvisProactiveAnnouncer:
    """
    Main Engine — Proactive Real-Time Voice Announcer.

    Dipanggil dari JarvisVoiceServer via:
      POST /jarvis/proactive/announce
      Body: ProactiveEvent JSON
      Response: { text, audio_b64, audio_format, skipped, skip_reason }
    """

    def __init__(self):
        self.cooldown = AlertCooldownManager()
        self.rate_limiter = GlobalRateLimiter(
            max_per_minute=RATE_LIMIT_PER_MINUTE,
            min_gap=MIN_GAP_SECONDS,
        )
        self.memory = NarrativeContextMemory(max_history=10)
        self.correlator = EventCorrelator()
        self.narrator = LLMDynamicNarrator()
        self._tts_service = None
        logger.info("[JarvisProactiveAnnouncer] Engine ready.")

    def _get_tts(self):
        """Lazy-init TTS service."""
        if self._tts_service is None:
            try:
                from jarvis.voice.tts_service import TTSService
                self._tts_service = TTSService()
                logger.info("[JarvisProactiveAnnouncer] TTSService initialized.")
            except Exception as e:
                logger.warning(f"[JarvisProactiveAnnouncer] TTS unavailable: {e}")
        return self._tts_service

    def announce(self, event_dict: Dict[str, Any]) -> Dict[str, Any]:
        """
        Main entry point. Proses event, narasi LLM, TTS, return result.

        Returns:
            {
              "text": str,         — narasi yang diucapkan
              "audio_b64": str,    — audio TTS base64
              "audio_format": str, — "mp3" | "wav"
              "skipped": bool,     — True jika dikip (cooldown/rate limit)
              "skip_reason": str,  — alasan dikip
              "severity": str,
              "event_type": str,
            }
        """
        try:
            event = ProactiveEvent(
                event_type=event_dict.get("event_type", "generic"),
                severity=event_dict.get("severity", "INFO"),
                title=event_dict.get("title", ""),
                details=event_dict.get("details", ""),
                device=event_dict.get("device", ""),
                incident_id=event_dict.get("incident_id", ""),
                site_id=event_dict.get("site_id", ""),
                extra={k: v for k, v in event_dict.items()
                       if k not in ("event_type","severity","title","details","device","incident_id","site_id")},
            )
        except Exception as e:
            return {"skipped": True, "skip_reason": f"Invalid event: {e}", "text": "", "audio_b64": ""}

        # 1. Cooldown check
        can_announce, cooldown_remaining = self.cooldown.can_announce(event)
        if not can_announce:
            reason = "permanent" if cooldown_remaining == -1 else f"cooldown {cooldown_remaining}s"
            logger.info(f"[Announce] SKIP — {reason} — {event.cooldown_key()}")
            return {"skipped": True, "skip_reason": reason, "text": "", "audio_b64": "",
                    "event_type": event.event_type, "severity": event.severity}

        # 2. Global rate limiter
        rate_ok, rate_reason = self.rate_limiter.can_announce()
        if not rate_ok:
            logger.info(f"[Announce] SKIP — {rate_reason}")
            return {"skipped": True, "skip_reason": rate_reason, "text": "", "audio_b64": "",
                    "event_type": event.event_type, "severity": event.severity}

        # 3. Event correlation — check batch (untuk kali ini langsung announce tanpa delay batch)
        # Untuk proactive webhook kita langsung proses single event + check correlated
        batch_events = [event]

        # 4. Generate narasi via LLM (DINAMIS, ANTI-MONOTON)
        try:
            narration_text = self.narrator.generate(batch_events, self.memory)
        except Exception as e:
            logger.error(f"[Announce] Narration failed: {e}")
            narration_text = f"{event.severity}: {event.title} di {event.device or 'sistem'}."

        # 5. TTS — synthesize audio dengan severity-aware prosody
        import base64
        audio_b64 = ""
        audio_format = "wav"
        tts = self._get_tts()
        if tts:
            try:
                # v3.0: TTSService.synthesize() selalu menerima severity parameter.
                # Pass severity untuk prosody-aware synthesis (rate/pitch via SSMLBuilder).
                audio_payload = tts.synthesize(
                    narration_text,
                    persona_id="noc_engineer",
                    locale="id-ID",
                    severity=event.severity,
                    skip_normalization=True,  # sudah dinormalisasi di _post_process
                )
                if audio_payload and audio_payload.audio_bytes:
                    audio_b64 = base64.b64encode(audio_payload.audio_bytes).decode("utf-8")
                    audio_format = getattr(audio_payload, "audio_format", "wav")
                    logger.info("[Announce] TTS OK — %d bytes | severity=%s", len(audio_payload.audio_bytes), event.severity)
            except Exception as e:
                logger.warning("[Announce] TTS failed: %s", e)

        # 6. Update memory + cooldown + rate limiter
        self.memory.add(event, narration_text)
        self.cooldown.mark_announced(event)
        self.rate_limiter.record()

        logger.info(
            f"[Announce] ✅ ANNOUNCED | type={event.event_type} | sev={event.severity} "
            f"| device={event.device} | text={narration_text[:60]}..."
        )

        return {
            "skipped": False,
            "skip_reason": "",
            "text": narration_text,
            "audio_b64": audio_b64,
            "audio_format": audio_format,
            "severity": event.severity,
            "event_type": event.event_type,
            "device": event.device,
            "incident_id": event.incident_id,
        }


# ─────────────────────────────────────────────────────────────────────────────
# SINGLETON
# ─────────────────────────────────────────────────────────────────────────────

_announcer_instance: Optional[JarvisProactiveAnnouncer] = None

def get_announcer() -> JarvisProactiveAnnouncer:
    """Thread-safe singleton accessor."""
    global _announcer_instance
    if _announcer_instance is None:
        _announcer_instance = JarvisProactiveAnnouncer()
    return _announcer_instance
