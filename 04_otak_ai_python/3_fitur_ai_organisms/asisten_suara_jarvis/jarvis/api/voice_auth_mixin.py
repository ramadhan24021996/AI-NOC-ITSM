"""
Authentication, CORS, HTTP JSON Transport & Identity Resolution Mixin for JARVIS Voice API Server.
"""
import base64
import hashlib
import hmac
import json
import logging
import os
import time
from typing import Any, Dict, Optional, Tuple

logger = logging.getLogger("jarvis.api.voice_server")


class JarvisVoiceAuthMixin:
    """Fail-closed HS256 JWT + Internal Proxy Token verification and JSON transport helpers."""

    def log_message(self, format, *args):
        logger.debug(f"[HTTP] {self.address_string()} - {format % args}")

    def _cors_headers(self):
        self.send_header("Access-Control-Allow-Origin", "*")
        self.send_header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
        self.send_header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Session-ID")

    def _send_json(self, status_code: int, data: Dict[str, Any]):
        body = json.dumps(data, ensure_ascii=False).encode("utf-8")
        try:
            self.send_response(status_code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self._cors_headers()
            self.end_headers()
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            logger.debug("[JarvisVoiceServer] Client closed connection before response body completed")

    def _read_body(self) -> Dict[str, Any]:
        try:
            length = int(self.headers.get("Content-Length", 0))
            if length == 0:
                return {}
            raw = self.rfile.read(length)
            return json.loads(raw.decode("utf-8"))
        except Exception as e:
            logger.warning(f"[JarvisVoiceServer] Body parse error: {e}")
            return {}

    def do_OPTIONS(self):
        self.send_response(204)
        self._cors_headers()
        self.end_headers()

    @staticmethod
    def _decode_verified_hs256_jwt(token: str) -> Optional[Dict[str, Any]]:
        """Verify HS256 JWT using JWT_SECRET or JWT_SECRET_KEY (constant-time signature + expiry check)."""
        parts = token.split(".")
        if len(parts) != 3:
            return None
        header_b64, payload_b64, sig_b64 = parts

        def _b64url_decode(s: str) -> bytes:
            pad = "=" * ((4 - len(s) % 4) % 4)
            return base64.urlsafe_b64decode((s + pad).encode("ascii"))

        secrets = [
            s.encode("utf-8")
            for env_name in ("JWT_SECRET", "JWT_SECRET_KEY")
            if (s := os.getenv(env_name, "").strip())
        ]
        if not secrets:
            return None
        try:
            header = json.loads(_b64url_decode(header_b64).decode("utf-8"))
            if header.get("alg") != "HS256":
                return None
            claims = json.loads(_b64url_decode(payload_b64).decode("utf-8"))
            provided_sig = _b64url_decode(sig_b64)
        except Exception:
            return None

        signing_input = f"{header_b64}.{payload_b64}".encode("ascii")
        sig_valid = any(
            hmac.compare_digest(hmac.new(sec, signing_input, hashlib.sha256).digest(), provided_sig)
            for sec in secrets
        )
        if not sig_valid:
            return None
        exp = claims.get("exp")
        if exp is None or isinstance(exp, bool):
            return None
        try:
            now = time.time()
            if float(exp) < now:
                return None
            nbf = claims.get("nbf")
            if nbf is not None:
                if isinstance(nbf, bool) or float(nbf) > now + 30:
                    return None
        except (TypeError, ValueError):
            return None
        return claims

    def _verify_auth(self) -> bool:
        """[WS-1 / T-07] Cryptographically verify Bearer token (internal proxy token or HS256 JWT; fail-closed)."""
        self._auth_trusted_proxy = False
        self._verified_claims = None
        path = self.path.split("?")[0]
        if path in ("/jarvis/health", "/jarvis/voice/health", "/health"):
            return True

        auth_header = (self.headers.get("Authorization") or "").strip()
        if not auth_header.startswith("Bearer "):
            logger.warning(f"[JarvisVoiceServer] Unauthorized request to {path} (missing Bearer Authorization)")
            self._send_json(401, {"error": "Unauthorized", "message": "Valid Bearer Authorization header required"})
            return False
        token = auth_header[len("Bearer "):].strip()
        if not token:
            self._send_json(401, {"error": "Unauthorized", "message": "Empty Bearer token"})
            return False

        internal_tokens = [
            t for env_name in ("JARVIS_INTERNAL_TOKEN", "OSI_SECURITY_KEY")
            if (t := os.getenv(env_name, "").strip())
        ]
        jwt_secrets = [
            s for env_name in ("JWT_SECRET", "JWT_SECRET_KEY")
            if (s := os.getenv(env_name, "").strip())
        ]
        if not internal_tokens and not jwt_secrets:
            logger.error("[JarvisVoiceServer] SECURITY FATAL: no JARVIS_INTERNAL_TOKEN, OSI_SECURITY_KEY, or JWT_SECRET configured")
            self._send_json(401, {"error": "Unauthorized", "message": "Voice authentication secret is not configured"})
            return False

        if any(hmac.compare_digest(token, itok) for itok in internal_tokens):
            self._auth_trusted_proxy = True
            return True

        claims = self._decode_verified_hs256_jwt(token)
        if claims is not None:
            self._verified_claims = claims
            if claims.get("sub") == "go-portal-proxy" and claims.get("iss") == "osi-go-portal":
                self._auth_trusted_proxy = True
            return True

        logger.warning(f"[JarvisVoiceServer] Rejected invalid Bearer token on {path}")
        self._send_json(401, {"error": "Unauthorized", "message": "Invalid or expired Bearer token"})
        return False

    def _resolve_operator_identity(self) -> Tuple[str, str]:
        """Derive operator identity and role strictly from verified JWT claims or trusted proxy headers."""
        claims = getattr(self, "_verified_claims", None)
        if isinstance(claims, dict):
            user = str(claims.get("user_id") or claims.get("sub") or "jwt_operator").strip()
            role = str(claims.get("role") or "viewer").strip()
            if getattr(self, "_auth_trusted_proxy", False):
                hdr_user = (self.headers.get("X-Operator-User") or "").strip()
                hdr_role = (self.headers.get("X-Operator-Role") or "").strip()
                if hdr_user:
                    user = hdr_user
                if hdr_role:
                    role = hdr_role
            return user, role
        if getattr(self, "_auth_trusted_proxy", False):
            hdr_user = (self.headers.get("X-Operator-User") or "voice_user").strip()
            hdr_role = (self.headers.get("X-Operator-Role") or "viewer").strip()
            return hdr_user, hdr_role
        return "anonymous_viewer", "viewer"
