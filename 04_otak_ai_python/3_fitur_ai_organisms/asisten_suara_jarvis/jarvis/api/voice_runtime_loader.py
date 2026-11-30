"""
Runtime Loader, Server Socket & Proactive Announcer Singletons for JARVIS Voice API Server.
"""
import logging
import os
import threading
import traceback
from http.server import ThreadingHTTPServer
from typing import Optional

logger = logging.getLogger("jarvis.api.voice_server")


class ThreadedJarvisHTTPServer(ThreadingHTTPServer):
    """Multi-threaded HTTPServer so full-duplex WebSocket & slow LLM queries never block other endpoints."""
    daemon_threads = True
    allow_reuse_address = True


_proactive_announcer = None
_runtime_lock = threading.Lock()
_runtime_instance = None
_runtime_init_error: Optional[str] = None
_runtime_ready = False


def get_proactive_announcer():
    """Lazy singleton untuk JarvisProactiveAnnouncer."""
    global _proactive_announcer
    if _proactive_announcer is None:
        try:
            from jarvis.proactive.jarvis_proactive_announcer import get_announcer
            _proactive_announcer = get_announcer()
            logger.info("[JarvisVoiceServer] JarvisProactiveAnnouncer ready.")
        except Exception as e:
            logger.warning(f"[JarvisVoiceServer] ProactiveAnnouncer init failed: {e}")
    return _proactive_announcer


def build_runtime():
    """
    Lazily initializes the full JarvisPresentationRuntime.
    Called once on first request — not at import time to avoid startup delays.
    """
    global _runtime_instance, _runtime_init_error, _runtime_ready
    try:
        logger.info("[JarvisVoiceServer] Initializing JarvisPresentationRuntime...")
        from integration.gateway.noc_integration_gateway import NOCIntegrationGateway
        gateway = NOCIntegrationGateway()
        logger.info("[JarvisVoiceServer] NOCIntegrationGateway initialized.")

        from jarvis.voice.stt_service import STTService
        from jarvis.voice.tts_service import TTSService
        from jarvis.voice.stt_provider import FasterWhisperSTTProvider
        from jarvis.voice.tts_provider import EdgeTTSProvider

        tts_provider = EdgeTTSProvider(voice_name=os.getenv("JARVIS_TTS_VOICE", "id-ID-GadisNeural"))
        stt_provider = FasterWhisperSTTProvider(
            model_size=os.getenv("JARVIS_STT_MODEL", "base"),
            device=os.getenv("JARVIS_STT_DEVICE", "cpu"),
            language=os.getenv("JARVIS_STT_LANG", "id"),
        )
        stt_service = STTService(provider=stt_provider)
        tts_service = TTSService(provider=tts_provider)
        logger.info("[JarvisVoiceServer] STT/TTS services configured.")

        from jarvis.noc.noc_bridge import JarvisNOCBridge
        noc_bridge = JarvisNOCBridge()

        from jarvis.runtime.jarvis_presentation_runtime import JarvisPresentationRuntime
        runtime = JarvisPresentationRuntime(
            gateway=gateway,
            stt_service=stt_service,
            tts_service=tts_service,
            noc_bridge=noc_bridge,
        )
        _runtime_instance = runtime
        _runtime_ready = True
        logger.info("[JarvisVoiceServer] ✅ JarvisPresentationRuntime READY — All P1-P19 components active.")
    except Exception as e:
        _runtime_init_error = str(e)
        _runtime_ready = False
        logger.error(f"[JarvisVoiceServer] ❌ Runtime init failed: {e}\n{traceback.format_exc()}")


def get_runtime():
    """Thread-safe singleton accessor with lazy initialization."""
    global _runtime_instance
    if _runtime_instance is None:
        with _runtime_lock:
            if _runtime_instance is None:
                build_runtime()
    return _runtime_instance


def get_runtime_status() -> tuple:
    """Returns (is_ready, init_error)."""
    return _runtime_ready, _runtime_init_error
