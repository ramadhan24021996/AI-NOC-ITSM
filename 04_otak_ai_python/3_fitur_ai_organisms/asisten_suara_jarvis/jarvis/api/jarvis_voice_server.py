"""
SERVER.jarvis.api.jarvis_voice_server — JARVIS Voice API HTTP Server
=====================================================================
Production HTTP entrypoint assembling modular Voice Server mixins (<= 350L each).
"""
import logging
import os
import sys

from pathlib import Path as _Path
_MOL_DIR = next(
    (str(_p / '2_penghubung_ai_molecules') for _p in _Path(__file__).resolve().parents if (_p / '2_penghubung_ai_molecules').is_dir()),
    '/app/2_penghubung_ai_molecules',
)
if _MOL_DIR not in sys.path:
    sys.path.insert(0, _MOL_DIR)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer
from typing import Optional

from jarvis.api.voice_auth_mixin import JarvisVoiceAuthMixin
from jarvis.api.voice_query_handler_mixin import JarvisVoiceQueryMixin
from jarvis.api.voice_routes_mixin import JarvisVoiceRoutesMixin
from jarvis.api.voice_runtime_loader import (
    ThreadedJarvisHTTPServer,
    get_proactive_announcer as _get_proactive_announcer,
    get_runtime as _get_runtime,
)
from jarvis.api.voice_ws_duplex_mixin import JarvisVoiceDuplexMixin

logger = logging.getLogger("jarvis.api.voice_server")

__all__ = [
    "ThreadedJarvisHTTPServer",
    "JarvisVoiceHTTPHandler",
    "JarvisVoiceAPIServer",
    "main",
]


class JarvisVoiceHTTPHandler(
    JarvisVoiceAuthMixin,
    JarvisVoiceDuplexMixin,
    JarvisVoiceRoutesMixin,
    JarvisVoiceQueryMixin,
    BaseHTTPRequestHandler,
):
    """Production HTTP Handler for JARVIS Voice API."""
    pass


class JarvisVoiceAPIServer:
    """Runs JARVIS Voice HTTPServer in a background daemon thread."""

    def __init__(self, host: str = "127.0.0.1", port: int = 8089):
        self.host = host
        self.port = int(os.getenv("JARVIS_VOICE_API_PORT", str(port)))
        self._server: Optional[HTTPServer] = None
        self._thread: Optional[threading.Thread] = None

    def start_background(self) -> None:
        def _run():
            self._server = ThreadedJarvisHTTPServer((self.host, self.port), JarvisVoiceHTTPHandler)
            logger.info(
                f"[JarvisVoiceServer] 🚀 Threaded Server started on http://{self.host}:{self.port} | "
                "Endpoints: POST /jarvis/voice/query | GET /jarvis/health | WS /jarvis/voice/duplex"
            )
            self._server.serve_forever()

        self._thread = threading.Thread(target=_run, name="JarvisVoiceAPI", daemon=True)
        self._thread.start()
        threading.Thread(target=_get_runtime, name="JarvisRuntimeWarmup", daemon=True).start()
        logger.info("[JarvisVoiceServer] Runtime warmup started in background.")

    def stop(self) -> None:
        if self._server:
            self._server.shutdown()
            self._server.server_close()
            logger.info("[JarvisVoiceServer] Server stopped.")


def main():
    logging.basicConfig(level=logging.INFO, format="%(asctime)s [%(levelname)s] %(name)s: %(message)s")
    host = os.getenv("JARVIS_VOICE_API_HOST", "127.0.0.1")
    port = int(os.getenv("JARVIS_VOICE_API_PORT", "8089"))
    logger.info("[JarvisVoiceServer] Starting background JARVIS Runtime warmup...")
    threading.Thread(target=_get_runtime, name="JarvisRuntimeWarmup", daemon=True).start()
    httpd = ThreadedJarvisHTTPServer((host, port), JarvisVoiceHTTPHandler)
    logger.info(f"[JarvisVoiceServer] 🚀 Running ThreadedJarvisHTTPServer on http://{host}:{port} (Ctrl+C to stop)")
    try:
        httpd.serve_forever()
    except KeyboardInterrupt:
        logger.info("[JarvisVoiceServer] Shutting down...")
        httpd.shutdown()


if __name__ == "__main__":
    main()
