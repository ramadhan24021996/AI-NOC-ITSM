import base64
import hashlib
import hmac
import json
import os
import sys
import time
from io import BytesIO

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

from SERVER.jarvis.api.jarvis_voice_server import JarvisVoiceHTTPHandler
from SERVER.python_ai_core.routers.api_router import ApiRouter
from SERVER.integration.telegram.telegram_bot_adapter import JarvisTelegramGateway


class _FakeVoiceHandler(JarvisVoiceHTTPHandler):
    def __init__(self, path="/jarvis/voice/query", headers=None):
        self.path = path
        self.headers = headers or {}
        self.sent_status = None
        self.sent_body = None

    def _send_json(self, status_code, data):
        self.sent_status = status_code
        self.sent_body = data


def _make_hs256_jwt(payload: dict, secret: str) -> str:
    def b64(data: bytes) -> str:
        return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")

    h = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode("utf-8"))
    p = b64(json.dumps(payload).encode("utf-8"))
    sig = hmac.new(secret.encode("utf-8"), f"{h}.{p}".encode("ascii"), hashlib.sha256).digest()
    return f"{h}.{p}.{b64(sig)}"


def test_p04_jarvis_voice_server_verify_auth_rejects_arbitrary_bearer(monkeypatch):
    monkeypatch.setenv("JARVIS_INTERNAL_TOKEN", "strong-internal-secret-2026")
    monkeypatch.setenv("JWT_SECRET", "strong-jwt-secret-2026")
    monkeypatch.delenv("OSI_SECURITY_KEY", raising=False)
    monkeypatch.delenv("JWT_SECRET_KEY", raising=False)

    # Arbitrary non-empty Authorization header must be rejected
    fake_bad = _FakeVoiceHandler(headers={"Authorization": "Bearer anything-at-all"})
    assert fake_bad._verify_auth() is False
    assert fake_bad.sent_status == 401

    # Missing Authorization header must be rejected
    fake_missing = _FakeVoiceHandler(headers={})
    assert fake_missing._verify_auth() is False
    assert fake_missing.sent_status == 401

    # Valid internal token succeeds and marks trusted proxy
    fake_internal = _FakeVoiceHandler(headers={"Authorization": "Bearer strong-internal-secret-2026"})
    assert fake_internal._verify_auth() is True
    assert fake_internal._auth_trusted_proxy is True

    # Valid HS256 JWT succeeds with verified claims
    tok = _make_hs256_jwt(
        {"user_id": "noc-admin", "role": "admin", "exp": time.time() + 120},
        "strong-jwt-secret-2026",
    )
    fake_jwt = _FakeVoiceHandler(headers={"Authorization": f"Bearer {tok}"})
    assert fake_jwt._verify_auth() is True
    assert fake_jwt._verified_claims["user_id"] == "noc-admin"
    assert fake_jwt._verified_claims["role"] == "admin"

    # Unconfigured secrets must fail closed
    monkeypatch.delenv("JARVIS_INTERNAL_TOKEN", raising=False)
    monkeypatch.delenv("JWT_SECRET", raising=False)
    fake_unconf = _FakeVoiceHandler(headers={"Authorization": "Bearer anything"})
    assert fake_unconf._verify_auth() is False
    assert fake_unconf.sent_status == 401


def test_p04_api_router_execute_remediation_enforces_rule6():
    router = ApiRouter()
    code, resp = router._handle_execute_remediation(
        {
            "incident_id": 9001,
            "device_name": "POS-01",
            "action": "RESTART_SERVICE",
        }
    )
    assert code == 200
    assert resp["status"] == "PENDING_VERIFICATION"
    assert resp["result"] == "PENDING_VERIFICATION"
    assert resp["health_verified"] is False


def test_p03_telegram_gateway_fail_closed_and_webhook_secret():
    sample_update = {
        "update_id": 1001,
        "message": {
            "message_id": 1,
            "chat": {"id": 555111222},
            "from": {"id": 555111222, "username": "attacker_spoof"},
            "text": "jarvis status server",
        },
    }

    # Empty allowlist must fail closed (UNAUTHORIZED)
    gw_open = JarvisTelegramGateway(allowed_ids=[], webhook_secret="wh-sec-123")
    gw_open._send_message = lambda *_args, **_kwargs: None
    assert gw_open.handle_update(sample_update) == "UNAUTHORIZED"

    # Webhook without or with mismatched secret_token must return UNAUTHORIZED
    gw_auth = JarvisTelegramGateway(allowed_ids=[555111222], webhook_secret="wh-sec-123")
    gw_auth._send_message = lambda *_args, **_kwargs: None
    gw_auth._send_chat_action = lambda *_args, **_kwargs: None
    assert gw_auth.handle_webhook_request(json.dumps(sample_update).encode("utf-8")) == "UNAUTHORIZED"
    assert gw_auth.handle_webhook_request(json.dumps(sample_update).encode("utf-8"), secret_token="wrong") == "UNAUTHORIZED"

    # Webhook with missing TELEGRAM_WEBHOOK_SECRET must fail closed
    gw_no_secret = JarvisTelegramGateway(allowed_ids=[555111222], webhook_secret="")
    assert gw_no_secret.handle_webhook_request(json.dumps(sample_update).encode("utf-8"), secret_token="any") == "UNAUTHORIZED"

    # Operator ID must bind to numeric user_id, never mutable username
    contract = gw_auth.parse_telegram_update(sample_update)
    assert contract.user_id == "TG-UID-555111222"
    assert "attacker_spoof" not in contract.user_id


def test_p03_telegram_gateway_replay_rate_limit_group_and_callback_validation():
    class FakeHITLResult:
        def __init__(self, msg):
            self.message = msg

    class FakeHITL:
        def __init__(self):
            self.calls = []

        def process_decision(self, incident_id, decision, operator_id):
            self.calls.append((incident_id, decision.value, operator_id))
            return FakeHITLResult(f"OK:{incident_id}")

    hitl = FakeHITL()
    gw = JarvisTelegramGateway(
        hitl_feedback=hitl,
        allowed_ids=[-100999888, 777001],
        webhook_secret="wh-sec-strong",
        max_requests_per_min=3,
    )
    gw._send_message = lambda *_a, **_kw: None
    gw._answer_callback = lambda *_a, **_kw: None
    gw._send_chat_action = lambda *_a, **_kw: None

    # 1. Unlisted user inside an allowlisted group chat MUST be denied on callback
    group_spoof_cb = {
        "update_id": 2001,
        "callback_query": {
            "id": "cb-1",
            "from": {"id": 999999, "username": "rogue_member"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:INC-42",
        },
    }
    assert gw.handle_update(group_spoof_cb) == "UNAUTHORIZED"
    assert len(hitl.calls) == 0

    # 2. Authorized user callback with invalid incident_id rejected
    bad_inc_cb = {
        "update_id": 2002,
        "callback_query": {
            "id": "cb-2",
            "from": {"id": 777001, "username": "ops"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:../../etc/passwd",
        },
    }
    assert gw.handle_update(bad_inc_cb) == "INVALID_CALLBACK_DATA"
    assert len(hitl.calls) == 0

    # 3. Valid callback succeeds once; replaying same update_id returns DUPLICATE_UPDATE
    valid_cb = {
        "update_id": 2003,
        "callback_query": {
            "id": "cb-3",
            "from": {"id": 777001, "username": "ops"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:INC-42",
        },
    }
    assert gw.handle_update(valid_cb) == "OK:INC-42"
    assert len(hitl.calls) == 1
    assert hitl.calls[0] == ("INC-42", "APPROVE", "TG-UID-777001")
    assert gw.handle_update(valid_cb) == "DUPLICATE_UPDATE"
    assert len(hitl.calls) == 1

    # 4. Rate limit kicks in after max_requests_per_min (3 requests used: 2002, 2003, next 2004 succeeds -> 2005 rate limited)
    msg_ok = {
        "update_id": 2004,
        "message": {"message_id": 10, "chat": {"id": 777001}, "from": {"id": 777001}, "text": "hello"},
    }
    msg_limited = {
        "update_id": 2005,
        "message": {"message_id": 11, "chat": {"id": 777001}, "from": {"id": 777001}, "text": "hello"},
    }
    assert gw.handle_update(msg_ok) == "NO_WAKE_WORD"
    assert gw.handle_update(msg_limited) == "RATE_LIMITED"

    # 5. Oversized webhook body (> 256 KiB) rejected with BAD_REQUEST
    oversized = b"{" + b"A" * (260 * 1024) + b"}"
    assert gw.handle_webhook_request(oversized, secret_token="wh-sec-strong") == "BAD_REQUEST"


