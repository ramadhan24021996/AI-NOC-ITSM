"""TTS Providers facade exposing Kokoro, Edge, base interface, and SSML helper."""

from .tts_base import TTSProvider, _strip_ssml
from .tts_edge import EdgeTTSProvider
from .tts_kokoro import KokoroTTSProvider

__all__ = [
    "_strip_ssml",
    "TTSProvider",
    "KokoroTTSProvider",
    "EdgeTTSProvider",
]
