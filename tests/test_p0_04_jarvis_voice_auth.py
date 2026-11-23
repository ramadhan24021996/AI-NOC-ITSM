import base64
import hashlib
import hmac
import json
import os
import sys
import time

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

from SERVER.jarvis.api.jarvis_voice_server import JarvisVoiceHTTPHandler


class _FakeVoiceHandler(JarvisVoiceHTTPHandler):
    def __init__(self, path="/jarvis/voice/query", headers=None):
        self.path = path
        self.headers = headers or {}
        self.sent_status = None
        self.sent_body = None

    def _send_json(self, status_code, data):
        self.sent_status = status_code
        self.sent_body = data


def _make_hs256_jwt(payload: dict, secret: str, alg: str = "HS256") -> str:
    def b64(data: bytes) -> str:
        return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")

    h = b64(json.dumps({"alg": alg, "typ": "JWT"}).encode("utf-8"))
    p = b64(json.dumps(payload).encode("utf-8"))
    sig = hmac.new(secret.encode("utf-8"), f"{h}.{p}".encode("ascii"), hashlib.sha256).digest()
    return f"{h}.{p}.{b64(sig)}"


def test_p04_jarvis_voice_server_strict_auth_and_identity(monkeypatch):
    monkeypatch.setenv("JARVIS_INTERNAL_TOKEN", "strong-internal-secret-2026")
    monkeypatch.setenv("JWT_SECRET", "strong-jwt-secret-2026")
    monkeypatch.delenv("OSI_SECURITY_KEY", raising=False)
    monkeypatch.delenv("JWT_SECRET_KEY", raising=False)

    # 1. Missing or arbitrary Bearer token -> 401
    for hdrs in ({}, {"Authorization": "Bearer anything-at-all"}, {"Authorization": "Basic dXNlcjpwYXNz"}):
        h = _FakeVoiceHandler(headers=hdrs)
        assert h._verify_auth() is False
        assert h.sent_status == 401

    # 2. Expired JWT -> 401
    expired_tok = _make_hs256_jwt(
        {"user_id": "noc-admin", "role": "admin", "exp": time.time() - 60},
        "strong-jwt-secret-2026",
    )
    h_exp = _FakeVoiceHandler(headers={"Authorization": f"Bearer {expired_tok}"})
    assert h_exp._verify_auth() is False
    assert h_exp.sent_status == 401

    # 3. JWT without exp claim -> 401 (no eternal tokens)
    no_exp_tok = _make_hs256_jwt({"user_id": "noc-admin", "role": "admin"}, "strong-jwt-secret-2026")
    h_no_exp = _FakeVoiceHandler(headers={"Authorization": f"Bearer {no_exp_tok}"})
    assert h_no_exp._verify_auth() is False
    assert h_no_exp.sent_status == 401

    # 4. alg:none JWT -> 401
    none_tok = _make_hs256_jwt(
        {"user_id": "noc-admin", "role": "admin", "exp": time.time() + 120},
        "strong-jwt-secret-2026",
        alg="none",
    )
    h_none = _FakeVoiceHandler(headers={"Authorization": f"Bearer {none_tok}"})
    assert h_none._verify_auth() is False
    assert h_none.sent_status == 401

    # 5. Valid HS256 JWT succeeds AND ignores spoofed X-Operator-Role header
    valid_tok = _make_hs256_jwt(
        {"user_id": "viewer-01", "role": "viewer", "exp": time.time() + 120},
        "strong-jwt-secret-2026",
    )
    h_jwt = _FakeVoiceHandler(
        headers={
            "Authorization": f"Bearer {valid_tok}",
            "X-Operator-User": "spoofed_superadmin",
            "X-Operator-Role": "superadmin",
        }
    )
    assert h_jwt._verify_auth() is True
    assert h_jwt._auth_trusted_proxy is False
    assert h_jwt._resolve_operator_identity() == ("viewer-01", "viewer")

    # 6. Valid internal proxy token succeeds and trusts forwarded proxy headers
    h_int = _FakeVoiceHandler(
        headers={
            "Authorization": "Bearer strong-internal-secret-2026",
            "X-Operator-User": "ops-l2",
            "X-Operator-Role": "noc_operator",
        }
    )
    assert h_int._verify_auth() is True
    assert h_int._auth_trusted_proxy is True
    assert h_int._resolve_operator_identity() == ("ops-l2", "noc_operator")

    # 7. Unconfigured secrets fail closed -> 401
    monkeypatch.delenv("JARVIS_INTERNAL_TOKEN", raising=False)
    monkeypatch.delenv("JWT_SECRET", raising=False)
    h_unconf = _FakeVoiceHandler(headers={"Authorization": f"Bearer {valid_tok}"})
    assert h_unconf._verify_auth() is False
    assert h_unconf.sent_status == 401
