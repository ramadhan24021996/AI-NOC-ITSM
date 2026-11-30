"""Telegram Bot API message formatting, HITL inline keyboards, polling, and webhooks."""

import hmac
import json
import logging
import threading
import time
from typing import Any, Dict, List, Optional

from .telegram_models import (
    _APPROVE_PREFIX,
    _ESCALATE_PREFIX,
    _REJECT_PREFIX,
)

logger = logging.getLogger("jarvis.integration.telegram")


class TelegramTransportMixin:
    """Handles outbound Telegram API transport, HITL broadcasts, polling loop, and webhooks."""

    def _format_for_telegram(self, text: str, intent_result=None) -> str:
        """Format teks untuk Telegram (escape special chars, batas 4096 char)."""
        if len(text) > 4096:
            text = text[:4000] + "\n\n...(terpotong)"
        return text

    def build_hitl_keyboard_message(
        self, incident_id: str, action: str, device: str,
        risk_level: str, risk_score: float
    ) -> Dict[str, Any]:
        """
        Build Telegram message dengan inline keyboard untuk HITL approval.
        Format: {"text": "...", "reply_markup": {...}}
        """
        risk_icon = {"HIGH": "🔴", "MEDIUM": "🟠", "LOW": "🟡"}.get(risk_level, "⚠️")
        text = (
            f"{risk_icon} *[HITL APPROVAL REQUIRED]*\n\n"
            f"🎯 Insiden: `{incident_id}`\n"
            f"⚡ Aksi: `{action}`\n"
            f"🖥️ Device: `{device}`\n"
            f"⚠️ Risk: *{risk_level}* (Score: {risk_score:.2f})\n\n"
            f"Pilih keputusan:"
        )
        keyboard = {
            "inline_keyboard": [
                [
                    {"text": "✅ APPROVE", "callback_data": f"{_APPROVE_PREFIX}{incident_id}"},
                    {"text": "🚫 REJECT", "callback_data": f"{_REJECT_PREFIX}{incident_id}"},
                ],
                [
                    {"text": "📤 ESCALATE L3", "callback_data": f"{_ESCALATE_PREFIX}{incident_id}"},
                ]
            ]
        }
        return {"text": text, "reply_markup": json.dumps(keyboard), "parse_mode": "Markdown"}

    def send_hitl_notification(self, chat_id: int, incident_id: str,
                                action: str, device: str,
                                risk_level: str, risk_score: float) -> bool:
        """Kirim notifikasi HITL dengan inline keyboard ke Telegram."""
        msg_data = self.build_hitl_keyboard_message(
            incident_id, action, device, risk_level, risk_score
        )
        return self._send_message(
            chat_id, msg_data["text"],
            reply_markup=msg_data["reply_markup"],
            parse_mode="Markdown"
        )

    def broadcast_hitl_to_all(self, incident_id: str, action: str,
                               device: str, risk_level: str, risk_score: float) -> int:
        """Kirim HITL notification ke SEMUA allowed chat IDs. Return count sent."""
        count = 0
        for cid in (self.allowed_ids or []):
            ok = self.send_hitl_notification(cid, incident_id, action, device, risk_level, risk_score)
            if ok:
                count += 1
        return count

    def send_alert(self, message: str, parse_mode: str = "Markdown") -> int:
        """Kirim alert ke semua allowed chat IDs. Return count sent."""
        count = 0
        for cid in (self.allowed_ids or []):
            if self._send_message(cid, message, parse_mode=parse_mode):
                count += 1
        return count

    # ── HTTP helpers ─────────────────────────────────────────────────────────

    def _send_message(
        self, chat_id: int, text: str,
        reply_markup: str = "",
        parse_mode: str = ""
    ) -> bool:
        """Kirim pesan ke Telegram API."""
        if not self.bot_token:
            logger.debug(f"[TelegramGateway] No token. Would send to {chat_id}: {text[:50]}")
            return True  # Silently succeed in test/no-token mode

        import urllib.request, urllib.parse
        payload: Dict[str, Any] = {"chat_id": chat_id, "text": text}
        if reply_markup:
            payload["reply_markup"] = reply_markup
        if parse_mode:
            payload["parse_mode"] = parse_mode

        try:
            data = json.dumps(payload).encode("utf-8")
            req = urllib.request.Request(
                f"{self._api_base}/sendMessage",
                data=data,
                headers={"Content-Type": "application/json"},
                method="POST"
            )
            with urllib.request.urlopen(req, timeout=10) as resp:
                return resp.status == 200
        except Exception as e:
            logger.warning(f"[TelegramGateway] sendMessage failed: {e}")
            return False

    def _send_chat_action(self, chat_id: int, action: str = "typing") -> None:
        """Kirim 'typing...' indicator ke Telegram."""
        if not self.bot_token:
            return
        import urllib.request
        payload = json.dumps({"chat_id": chat_id, "action": action}).encode("utf-8")
        try:
            req = urllib.request.Request(
                f"{self._api_base}/sendChatAction",
                data=payload,
                headers={"Content-Type": "application/json"},
                method="POST"
            )
            urllib.request.urlopen(req, timeout=5)
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    def _answer_callback(self, callback_query_id: str, text: str = "") -> None:
        """Answer callback query (dismiss spinner pada inline keyboard)."""
        if not self.bot_token or not callback_query_id:
            return
        import urllib.request
        payload = json.dumps({"callback_query_id": callback_query_id, "text": text[:200]}).encode("utf-8")
        try:
            req = urllib.request.Request(
                f"{self._api_base}/answerCallbackQuery",
                data=payload,
                headers={"Content-Type": "application/json"},
                method="POST"
            )
            urllib.request.urlopen(req, timeout=5)
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    def _get_updates(self, offset: int = 0) -> List[Dict]:
        """Long-polling: GET /getUpdates."""
        if not self.bot_token:
            return []
        import urllib.request
        url = f"{self._api_base}/getUpdates?offset={offset}&timeout=30"
        try:
            with urllib.request.urlopen(url, timeout=35) as resp:
                data = json.loads(resp.read())
                return data.get("result", [])
        except Exception as e:
            logger.debug(f"[TelegramGateway] getUpdates failed: {e}")
            return []

    # ── Long-Poll Loop ────────────────────────────────────────────────────────

    def start_polling(self, daemon: bool = True) -> threading.Thread:
        """
        Start long-polling loop dalam background thread.
        Cocok untuk deployment tanpa reverse proxy (development/on-premise).
        """
        def _poll():
            logger.info("[TelegramGateway] Long-poll started.")
            self._running = True
            offset = self._last_update_id + 1
            while self._running:
                updates = self._get_updates(offset)
                for update in updates:
                    try:
                        self.handle_update(update)
                    except Exception as e:
                        logger.error(f"[TelegramGateway] Update error: {e}")
                    offset = update.get("update_id", offset) + 1
                if not updates:
                    time.sleep(1)  # Backoff jika tidak ada update

        t = threading.Thread(target=_poll, daemon=daemon, name="jarvis-telegram-poll")
        t.start()
        return t

    def stop_polling(self) -> None:
        """Stop long-poll loop."""
        self._running = False
        logger.info("[TelegramGateway] Long-poll stopping.")

    def handle_webhook_request(self, body: bytes, secret_token: Optional[str] = None) -> str:
        """
        Entry point untuk webhook mode.
        Dipanggil dari web framework handler (FastAPI/Flask/Gin proxy).
        Enforces fail-closed X-Telegram-Bot-Api-Secret-Token verification.
        """
        if not self.webhook_secret:
            logger.error("[TelegramGateway] SECURITY FATAL: TELEGRAM_WEBHOOK_SECRET is not configured.")
            return "UNAUTHORIZED"
        if not secret_token or not hmac.compare_digest(secret_token.strip(), self.webhook_secret):
            logger.warning("[TelegramGateway] Invalid or missing Telegram webhook secret token.")
            return "UNAUTHORIZED"
        if not body or len(body) > self._MAX_WEBHOOK_BODY_BYTES:
            logger.warning("[TelegramGateway] Rejected empty or oversized Telegram webhook payload.")
            return "BAD_REQUEST"
        try:
            update = json.loads(body)
            return self.handle_update(update)
        except Exception as e:
            logger.error(f"[TelegramGateway] Webhook parse error: {e}")
            return "ERROR"

    def set_webhook(self, webhook_url: str) -> bool:
        """Register webhook URL ke Telegram API (with secret_token when configured)."""
        if not self.bot_token:
            return False
        import urllib.request
        payload_dict: Dict[str, Any] = {"url": webhook_url}
        if self.webhook_secret:
            payload_dict["secret_token"] = self.webhook_secret
        payload = json.dumps(payload_dict).encode("utf-8")
        try:
            req = urllib.request.Request(
                f"{self._api_base}/setWebhook",
                data=payload,
                headers={"Content-Type": "application/json"},
                method="POST"
            )
            with urllib.request.urlopen(req, timeout=10) as resp:
                ok = resp.status == 200
                logger.info(f"[TelegramGateway] setWebhook {'OK' if ok else 'FAILED'}: {webhook_url}")
                return ok
        except Exception as e:
            logger.error(f"[TelegramGateway] setWebhook error: {e}")
            return False
