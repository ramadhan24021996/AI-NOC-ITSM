"""SERVER.integration.telegram.jarvis_telegram_gateway — JARVIS Telegram Full Gateway facade."""

import logging
import os
import re
import threading
from collections import OrderedDict
from typing import Any, Deque, Dict, List, Optional

from .telegram_handlers_mixin import TelegramHandlersMixin
from .telegram_models import (
    ADMIN_IDS,
    ADMIN_IDS_RAW,
    ALLOWED_IDS,
    ALLOWED_IDS_RAW,
    BOT_TOKEN,
    WAKE_WORDS_TG,
    _APPROVE_PREFIX,
    _ESCALATE_PREFIX,
    _REJECT_PREFIX,
    TelegramBotAdapter,
    TelegramMessage,
)
from .telegram_transport_mixin import TelegramTransportMixin

logger = logging.getLogger("jarvis.integration.telegram")


class JarvisTelegramGateway(TelegramHandlersMixin, TelegramTransportMixin, TelegramBotAdapter):
    """
    P10 — JARVIS Telegram Full Gateway.
    Jembatan antara Telegram Bot API dengan JARVIS Runtime.

    Menggunakan httpx (jika tersedia) atau urllib untuk HTTP calls ke Telegram API.
    """

    _VALID_INCIDENT_ID_RE = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
    _MAX_WEBHOOK_BODY_BYTES = 256 * 1024
    _MAX_SEEN_UPDATES = 4096

    def __init__(
        self,
        jarvis_runtime=None,
        hitl_feedback=None,
        allowed_ids: Optional[List[int]] = None,
        admin_ids: Optional[List[int]] = None,
        webhook_secret: Optional[str] = None,
        max_requests_per_min: int = 30,
        redis_client=None,
    ):
        """
        Args:
            jarvis_runtime: Optional JarvisPresentationRuntime instance.
                            Jika None, hanya parse dan log (useful untuk testing).
            hitl_feedback: Optional JarvisHITLFeedback instance.
            allowed_ids: Optional explicit Telegram user_id allowlist. Defaults to TELEGRAM_ALLOWED_IDS env.
            admin_ids: Optional explicit Telegram user_id allowlist for privileged HITL APPROVE/REJECT callbacks.
                       Defaults to TELEGRAM_ADMIN_IDS env (fail-closed if empty).
            webhook_secret: Optional Telegram secret token for webhook header validation.
            max_requests_per_min: Per-user sliding-window rate limit (default 30/min).
            redis_client: Optional Redis client supporting `set(key, val, nx=True, ex=86400)` for durable
                          cross-restart/cross-replica update_id anti-replay persistence.
        """
        self.bot_token = BOT_TOKEN
        self.allowed_ids = [
            uid for uid in (list(allowed_ids) if allowed_ids is not None else list(ALLOWED_IDS))
            if isinstance(uid, int) and not isinstance(uid, bool) and uid > 0
        ]
        self.admin_ids = [
            uid for uid in (list(admin_ids) if admin_ids is not None else list(ADMIN_IDS))
            if isinstance(uid, int) and not isinstance(uid, bool) and uid > 0
        ]
        self.webhook_secret = (webhook_secret if webhook_secret is not None else os.getenv("TELEGRAM_WEBHOOK_SECRET", "")).strip()
        self.max_requests_per_min = max(1, int(max_requests_per_min))
        self.redis_client = redis_client
        self.jarvis_runtime = jarvis_runtime
        self.hitl_feedback = hitl_feedback
        from jarvis.command.intent_router import JarvisCommandIntentRouter
        self.intent_router = JarvisCommandIntentRouter()
        self._api_base = f"https://api.telegram.org/bot{self.bot_token}"
        self._last_update_id = 0
        self._running = False
        self._state_lock = threading.Lock()
        self._seen_update_ids: "OrderedDict[int, float]" = OrderedDict()
        self._user_rate_windows: Dict[int, Deque[float]] = {}
        logger.info(
            f"[TelegramGateway] Initialized. "
            f"Allowed IDs: {len(self.allowed_ids)}, Admin IDs: {len(self.admin_ids)} "
            f"(fail-closed={len(self.allowed_ids) == 0}, redis_replay={self.redis_client is not None})"
        )
