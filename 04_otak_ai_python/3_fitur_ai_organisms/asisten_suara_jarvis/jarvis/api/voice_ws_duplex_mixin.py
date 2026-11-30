"""
RFC 6455 WebSocket Full-Duplex Voice Handler Mixin for JARVIS Voice API Server.
"""
import base64
import hashlib
import json
import logging
import threading
import time
from typing import Any, Dict, Tuple

from jarvis.api.voice_runtime_loader import get_runtime

logger = logging.getLogger("jarvis.api.voice_server")


class JarvisVoiceDuplexMixin:
    """RFC 6455 WebSocket handshake, framing and full-duplex audio/text stream loop."""

    def _handle_ws_handshake(self) -> bool:
        key = self.headers.get("Sec-WebSocket-Key")
        if not key:
            self._send_json(400, {"error": "Missing Sec-WebSocket-Key header"})
            return False

        guid = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        accept_key = base64.b64encode(hashlib.sha1((key + guid).encode("utf-8"), usedforsecurity=False).digest()).decode("utf-8")
        response = (
            "HTTP/1.1 101 Switching Protocols\r\n"
            "Upgrade: websocket\r\n"
            "Connection: Upgrade\r\n"
            f"Sec-WebSocket-Accept: {accept_key}\r\n\r\n"
        )
        self.wfile.write(response.encode("utf-8"))
        self.wfile.flush()
        return True

    def _send_ws_frame(self, payload: bytes, opcode: int = 0x1):
        length = len(payload)
        if length <= 125:
            header = bytes([0x80 | opcode, length])
        elif length <= 65535:
            header = bytes([0x80 | opcode, 126]) + length.to_bytes(2, "big")
        else:
            header = bytes([0x80 | opcode, 127]) + length.to_bytes(8, "big")
        self.wfile.write(header + payload)
        self.wfile.flush()

    def _read_ws_frame(self) -> Tuple[int, bytes]:
        try:
            header = self.rfile.read(2)
            if not header or len(header) < 2:
                return 0x8, b""
            opcode = header[0] & 0x0F
            mask_len = header[1]
            masked = bool(mask_len & 0x80)
            length = mask_len & 0x7F
            if length == 126:
                length = int.from_bytes(self.rfile.read(2), "big")
            elif length == 127:
                length = int.from_bytes(self.rfile.read(8), "big")
            mask_key = self.rfile.read(4) if masked else None
            payload = self.rfile.read(length)
            if masked and mask_key:
                payload = bytes(b ^ mask_key[i % 4] for i, b in enumerate(payload))
            return opcode, payload
        except Exception:
            return 0x8, b""

    def _handle_voice_duplex_ws(self):
        """Full-Duplex Voice WebSocket Handler (/jarvis/voice/duplex)."""
        if not self._handle_ws_handshake():
            return

        from jarvis.voice.duplex_session import JarvisVoiceDuplexSession
        op_user, op_role = self._resolve_operator_identity()
        session = JarvisVoiceDuplexSession(
            session_id=f"ws_session_{int(time.time())}",
            operator_user=op_user,
            operator_role=op_role,
        )
        runtime = get_runtime()

        def emit_func(data_dict: Dict[str, Any]):
            try:
                self._send_ws_frame(json.dumps(data_dict, ensure_ascii=False).encode("utf-8"), opcode=0x1)
            except Exception as e:
                logger.debug(f"[JarvisVoiceServer] Frame emit error: {e}")

        logger.info(f"[JarvisVoiceServer] Duplex WebSocket connected (session={session.session_id})")
        emit_func({"event": "connected", "avatar_state": "LISTENING", "session_id": session.session_id, "timestamp": time.time()})

        try:
            while True:
                opcode, payload = self._read_ws_frame()
                if opcode == 0x8:
                    break
                if opcode == 0x1:
                    try:
                        msg = json.loads(payload.decode("utf-8"))
                        if msg.get("action") == "barge_in":
                            session.trigger_barge_in(emit_func)
                        elif "question" in msg or "text_query" in msg:
                            question = msg.get("question") or msg.get("text_query", "")
                            threading.Thread(
                                target=session.process_text_query_stream, args=(question, runtime, emit_func), daemon=True
                            ).start()
                    except Exception as me:
                        logger.warning(f"[JarvisVoiceServer] Text WS frame error: {me}")
                elif opcode == 0x2:
                    stt_provider = getattr(runtime, "stt_provider", None) or getattr(getattr(runtime, "stt_service", None), "provider", None)
                    if stt_provider and hasattr(stt_provider, "transcribe_stream_chunk"):
                        text, is_final = stt_provider.transcribe_stream_chunk(payload, session.session_id)
                        if text and is_final:
                            emit_func({
                                "event": "stt_transcript", "transcript": text, "is_final": True,
                                "session_id": session.session_id, "timestamp": time.time(),
                            })
                            threading.Thread(
                                target=session.process_text_query_stream, args=(text, runtime, emit_func), daemon=True
                            ).start()
        except Exception as e:
            logger.info(f"[JarvisVoiceServer] Duplex WS connection closed: {e}")
        finally:
            logger.info(f"[JarvisVoiceServer] Duplex WS disconnected (session={session.session_id})")
