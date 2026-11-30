"""Abstract base contract and SSML sanitization for TTS providers."""

import re
from abc import ABC, abstractmethod
from typing import Any, Generator, Optional

from jarvis.interfaces.presentation_dtos import VoiceAudioPayloadDTO


def _strip_ssml(text: str) -> str:
    """Strip XML/SSML tags so text is clean for TTS engines."""
    if not text:
        return ""
    # Remove XML / SSML tags
    clean = re.sub(r'<[^>]+>', ' ', text)
    # Normalize extra whitespaces
    clean = re.sub(r'\s+', ' ', clean).strip()
    return clean



class TTSProvider(ABC):
    """Abstract TTS Engine Provider Interface."""

    @property
    @abstractmethod
    def provider_name(self) -> str:
        pass

    @abstractmethod
    def synthesize_text(
        self,
        text: str,
        persona_id: str = "noc_engineer",
        locale: str = "id-ID",
        severity: str = "INFO",
    ) -> VoiceAudioPayloadDTO:
        """Synthesizes text into audio bytes payload.

        Args:
            text:       Teks yang akan disintesis.
            persona_id: ID persona aktif (noc_engineer / incident_manager / executive).
            locale:     Locale bahasa target (default: id-ID).
            severity:   Tingkat keparahan untuk prosody adjustment (CRITICAL/HIGH/MEDIUM/LOW/INFO).

        Returns:
            VoiceAudioPayloadDTO berisi audio bytes.
        """
        pass

    @abstractmethod
    def synthesize_stream_generator(
        self,
        text: str,
        persona_id: str = "noc_engineer",
        locale: str = "id-ID",
        severity: str = "INFO",
    ) -> Generator[VoiceAudioPayloadDTO, None, None]:
        """Yields low-latency audio chunk payloads for sentence/clause chunks.

        Args:
            text:       Teks yang akan disintesis secara streaming.
            persona_id: ID persona aktif.
            locale:     Locale bahasa target.
            severity:   Tingkat keparahan untuk prosody adjustment.

        Yields:
            VoiceAudioPayloadDTO per klausa/kalimat.
        """
        pass
