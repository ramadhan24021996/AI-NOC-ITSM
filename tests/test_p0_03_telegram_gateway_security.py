import json
import os
import sys
import threading

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

from SERVER.integration.telegram.telegram_bot_adapter import JarvisTelegramGateway


class _FakeHITLResult:
    def __init__(self, msg):
        self.message = msg


class _FakeHITL:
    def __init__(self):
        self.calls = []
        self._lock = threading.Lock()

    def process_decision(self, incident_id, decision, operator_id):
        with self._lock:
            self.calls.append((incident_id, decision.value, operator_id))
        return _FakeHITLResult(f"OK:{decision.value}:{incident_id}")


class _FakeRedis:
    def __init__(self, fail=False):
        self.store = {}
        self.fail = fail
        self._lock = threading.Lock()

    def set(self, key, val, nx=False, ex=None):
        if self.fail:
            raise RuntimeError("redis unreachable")
        with self._lock:
            if nx and key in self.store:
                return False
            self.store[key] = val
            return True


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
    gw_open = JarvisTelegramGateway(allowed_ids=[], admin_ids=[], webhook_secret="wh-sec-123")
    gw_open._send_message = lambda *_args, **_kwargs: None
    assert gw_open.handle_update(sample_update) == "UNAUTHORIZED"

    # Webhook without or with mismatched secret_token must return UNAUTHORIZED
    gw_auth = JarvisTelegramGateway(allowed_ids=[555111222], admin_ids=[555111222], webhook_secret="wh-sec-123")
    gw_auth._send_message = lambda *_args, **_kwargs: None
    gw_auth._send_chat_action = lambda *_args, **_kwargs: None
    assert gw_auth.handle_webhook_request(json.dumps(sample_update).encode("utf-8")) == "UNAUTHORIZED"
    assert gw_auth.handle_webhook_request(json.dumps(sample_update).encode("utf-8"), secret_token="wrong") == "UNAUTHORIZED"

    # Webhook with missing TELEGRAM_WEBHOOK_SECRET must fail closed
    gw_no_secret = JarvisTelegramGateway(allowed_ids=[555111222], admin_ids=[555111222], webhook_secret="")
    assert gw_no_secret.handle_webhook_request(json.dumps(sample_update).encode("utf-8"), secret_token="any") == "UNAUTHORIZED"

    # Operator ID must bind to numeric user_id, never mutable username
    contract = gw_auth.parse_telegram_update(sample_update)
    assert contract.user_id == "TG-UID-555111222"
    assert "attacker_spoof" not in contract.user_id


def test_p03_admin_operator_separation_and_strict_types():
    hitl = _FakeHITL()
    gw = JarvisTelegramGateway(
        hitl_feedback=hitl,
        allowed_ids=[777001, 777999],
        admin_ids=[777999],  # Only 777999 is Admin; 777001 is regular operator
        webhook_secret="wh-sec-strong",
        max_requests_per_min=20,
    )
    gw._send_message = lambda *_a, **_kw: None
    gw._answer_callback = lambda *_a, **_kw: None
    gw._send_chat_action = lambda *_a, **_kw: None

    # 1. Non-admin verified operator denied on APPROVE and REJECT (P03-F02 / P03-F04)
    for idx, action in enumerate(("hitl_approve:INC-42", "hitl_reject:INC-42"), start=3001):
        op_cb = {
            "update_id": idx,
            "callback_query": {
                "id": f"cb-op-{idx}",
                "from": {"id": 777001, "username": "noc_l1"},
                "message": {"chat": {"id": -100999888}},
                "data": action,
            },
        }
        assert gw.handle_update(op_cb) == "FORBIDDEN_ADMIN_REQUIRED"
    assert len(hitl.calls) == 0

    # 2. Non-admin verified operator IS allowed to ESCALATE
    esc_cb = {
        "update_id": 3003,
        "callback_query": {
            "id": "cb-op-esc",
            "from": {"id": 777001, "username": "noc_l1"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_escalate:INC-42",
        },
    }
    assert gw.handle_update(esc_cb) == "OK:ESCALATE:INC-42"
    assert len(hitl.calls) == 1

    # 3. Admin in admin_ids succeeds on APPROVE; invalid incident_id still rejected
    bad_inc_cb = {
        "update_id": 3004,
        "callback_query": {
            "id": "cb-admin-bad",
            "from": {"id": 777999, "username": "noc_admin"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:../../etc/passwd",
        },
    }
    assert gw.handle_update(bad_inc_cb) == "INVALID_CALLBACK_DATA"

    admin_cb = {
        "update_id": 3005,
        "callback_query": {
            "id": "cb-admin-ok",
            "from": {"id": 777999, "username": "noc_admin"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:INC-42",
        },
    }
    assert gw.handle_update(admin_cb) == "OK:APPROVE:INC-42"
    assert hitl.calls[-1] == ("INC-42", "APPROVE", "TG-UID-777999")

    # 4. P03-F02: update_id <= 0, missing, or boolean types rejected
    for bad_upd in (
        {"update_id": 0, "message": {"chat": {"id": 777999}, "from": {"id": 777999}, "text": "jarvis status"}},
        {"update_id": -5, "message": {"chat": {"id": 777999}, "from": {"id": 777999}, "text": "jarvis status"}},
        {"message": {"chat": {"id": 777999}, "from": {"id": 777999}, "text": "jarvis status"}},
        {"update_id": True, "message": {"chat": {"id": 777999}, "from": {"id": 777999}, "text": "jarvis status"}},
        {"update_id": 3010, "message": {"chat": {"id": 777999}, "from": {"id": True}, "text": "jarvis status"}},
        {"update_id": 3011, "message": {"chat": {"id": 777999}, "from": {"id": "777999"}, "text": "jarvis status"}},
    ):
        assert gw.parse_update(bad_upd) is None
        assert gw.handle_update(bad_upd) == ""


def test_p03_concurrent_replay_race_rate_limit_and_redis_persistence():
    hitl = _FakeHITL()
    redis_fake = _FakeRedis()
    gw = JarvisTelegramGateway(
        hitl_feedback=hitl,
        allowed_ids=[777999],
        admin_ids=[777999],
        webhook_secret="wh-sec-strong",
        max_requests_per_min=2,
        redis_client=redis_fake,
    )
    gw._send_message = lambda *_a, **_kw: None
    gw._answer_callback = lambda *_a, **_kw: None
    gw._send_chat_action = lambda *_a, **_kw: None

    # 1. Concurrent replay race: 8 threads send same update_id -> exactly 1 executes, 7 DUPLICATE_UPDATE
    race_cb = {
        "update_id": 4001,
        "callback_query": {
            "id": "cb-race-1",
            "from": {"id": 777999, "username": "noc_admin"},
            "message": {"chat": {"id": -100999888}},
            "data": "hitl_approve:INC-99",
        },
    }
    results = []
    res_lock = threading.Lock()
    barrier = threading.Barrier(8)

    def worker():
        barrier.wait()
        r = gw.handle_update(race_cb)
        with res_lock:
            results.append(r)

    threads = [threading.Thread(target=worker) for _ in range(8)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()

    assert results.count("OK:APPROVE:INC-99") == 1
    assert results.count("DUPLICATE_UPDATE") == 7
    assert len(hitl.calls) == 1

    # 2. Cross-restart persistence via Redis: new gateway instance sharing redis_fake still rejects 4001
    gw_restarted = JarvisTelegramGateway(
        hitl_feedback=hitl,
        allowed_ids=[777999],
        admin_ids=[777999],
        webhook_secret="wh-sec-strong",
        redis_client=redis_fake,
    )
    gw_restarted._send_message = lambda *_a, **_kw: None
    gw_restarted._answer_callback = lambda *_a, **_kw: None
    assert gw_restarted.handle_update(race_cb) == "DUPLICATE_UPDATE"
    assert len(hitl.calls) == 1

    # 3. Redis failure fails closed
    gw_broken_redis = JarvisTelegramGateway(
        hitl_feedback=hitl,
        allowed_ids=[777999],
        admin_ids=[777999],
        webhook_secret="wh-sec-strong",
        redis_client=_FakeRedis(fail=True),
    )
    gw_broken_redis._send_message = lambda *_a, **_kw: None
    gw_broken_redis._answer_callback = lambda *_a, **_kw: None
    new_cb = dict(race_cb, update_id=4002)
    assert gw_broken_redis.handle_update(new_cb) == "REPLAY_STORE_UNAVAILABLE"

    # 4. Rate limit kicks in after max_requests_per_min=2 (4001 used slot 1, 4003 uses slot 2, 4004 limited)
    msg_ok = {"update_id": 4003, "message": {"message_id": 10, "chat": {"id": 777999}, "from": {"id": 777999}, "text": "hello"}}
    msg_lim = {"update_id": 4004, "message": {"message_id": 11, "chat": {"id": 777999}, "from": {"id": 777999}, "text": "hello"}}
    assert gw.handle_update(msg_ok) == "NO_WAKE_WORD"
    assert gw.handle_update(msg_lim) == "RATE_LIMITED"

    # 5. Oversized webhook body (> 256 KiB) rejected with BAD_REQUEST
    oversized = b"{" + b"A" * (260 * 1024) + b"}"
    assert gw.handle_webhook_request(oversized, secret_token="wh-sec-strong") == "BAD_REQUEST"
