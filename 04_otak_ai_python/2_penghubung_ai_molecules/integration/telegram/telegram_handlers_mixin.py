"""Authorization, replay/rate-limit enforcement, update parsing, and routing mixin."""

import logging
import re
import time
from collections import deque
from typing import Any, Dict, Optional

from contracts.schemas import IncidentQueryContract

from .telegram_models import (
    WAKE_WORDS_TG,
    _APPROVE_PREFIX,
    _ESCALATE_PREFIX,
    _REJECT_PREFIX,
    TelegramMessage,
)

logger = logging.getLogger("jarvis.integration.telegram")


class TelegramHandlersMixin:
    """Handles update parsing, replay protection, RBAC checks, and callback routing."""

    @staticmethod
    def _is_strict_int(val: Any) -> bool:
        return isinstance(val, int) and not isinstance(val, bool)

    def _is_authorized_sender(self, msg: TelegramMessage) -> bool:
        """Fail-closed ACL: requires strict positive integer msg.user_id in allowed_ids."""
        if not self.allowed_ids:
            return False
        if not self._is_strict_int(msg.user_id) or msg.user_id <= 0:
            return False
        return msg.user_id in self.allowed_ids

    def _is_admin_sender(self, msg: TelegramMessage) -> bool:
        """Fail-closed Admin ACL: privileged HITL APPROVE/REJECT require msg.user_id in admin_ids."""
        if not self.admin_ids:
            return False
        if not self._is_strict_int(msg.user_id) or msg.user_id <= 0:
            return False
        return msg.user_id in self.admin_ids

    def _check_replay_and_rate_limit(self, msg: TelegramMessage) -> Optional[str]:
        if not self._is_strict_int(msg.update_id) or msg.update_id <= 0:
            return "INVALID_UPDATE_ID"

        if self.redis_client is not None:
            try:
                claimed = self.redis_client.set(
                    f"tg:seen_update:{msg.update_id}", "1", nx=True, ex=86400
                )
                if not claimed:
                    return "DUPLICATE_UPDATE"
            except Exception as e:
                logger.error(f"[TelegramGateway] Redis replay store failed (fail-closed): {e}")
                return "REPLAY_STORE_UNAVAILABLE"

        now = time.monotonic()
        with self._state_lock:
            if msg.update_id in self._seen_update_ids:
                return "DUPLICATE_UPDATE"
            self._seen_update_ids[msg.update_id] = now
            while len(self._seen_update_ids) > self._MAX_SEEN_UPDATES:
                self._seen_update_ids.popitem(last=False)

            uid = msg.user_id
            window = self._user_rate_windows.setdefault(uid, deque())
            cutoff = now - 60.0
            while window and window[0] < cutoff:
                window.popleft()
            if len(window) >= self.max_requests_per_min:
                return "RATE_LIMITED"
            window.append(now)
        return None

    # ── Update Parser ─────────────────────────────────────────────────────────

    def parse_update(self, update_dict: Dict[str, Any]) -> Optional[TelegramMessage]:
        """Parse Telegram update dict → TelegramMessage with strict non-bool integer validation."""
        try:
            if not isinstance(update_dict, dict):
                return None
            update_id = update_dict.get("update_id")
            if not self._is_strict_int(update_id) or update_id <= 0:
                return None

            # Callback query (inline keyboard button click)
            if "callback_query" in update_dict:
                cq = update_dict["callback_query"]
                if not isinstance(cq, dict):
                    return None
                chat = cq.get("message", {}).get("chat", {})
                from_user = cq.get("from", {})
                chat_id = chat.get("id")
                user_id = from_user.get("id")
                if not self._is_strict_int(chat_id) or not self._is_strict_int(user_id) or user_id <= 0:
                    return None
                return TelegramMessage(
                    update_id=update_id,
                    chat_id=chat_id,
                    user_id=user_id,
                    username=str(from_user.get("username", "unknown")),
                    text=str(cq.get("data", "")),
                    is_callback=True,
                    callback_data=str(cq.get("data", "")),
                    callback_query_id=str(cq.get("id", "")),
                    message_id=int(cq.get("message", {}).get("message_id", 0) or 0),
                )

            # Regular message
            msg = update_dict.get("message", {})
            if not isinstance(msg, dict) or not msg:
                return None
            chat = msg.get("chat", {})
            from_user = msg.get("from", {})
            chat_id = chat.get("id")
            user_id = from_user.get("id")
            if not self._is_strict_int(chat_id) or not self._is_strict_int(user_id) or user_id <= 0:
                return None
            text = str(msg.get("text", "")).strip()
            if not text:
                return None
            return TelegramMessage(
                update_id=update_id,
                chat_id=chat_id,
                user_id=user_id,
                username=str(from_user.get("username", "unknown")),
                text=text,
                message_id=int(msg.get("message_id", 0) or 0),
            )
        except Exception as e:
            logger.warning(f"[TelegramGateway] Parse update failed: {e}")
            return None

    def parse_telegram_update(self, update_dict: Dict[str, Any]) -> IncidentQueryContract:
        """
        Implementasi abstract dari TelegramBotAdapter.
        Convert Telegram update → IncidentQueryContract.
        """
        msg = self.parse_update(update_dict)
        if not msg:
            return IncidentQueryContract(
                query_id="TG-INVALID",
                user_id="unknown",
                user_role="noc_operator",
                query_text="",
            )
        # Strip wake word
        query_text = msg.text
        for wake in WAKE_WORDS_TG:
            lower = query_text.lower()
            if lower.startswith(wake):
                query_text = query_text[len(wake):].lstrip(",: ").strip()
                break

        return IncidentQueryContract(
            query_id=f"TG-{msg.update_id}",
            user_id=f"TG-UID-{msg.user_id}",
            user_role="noc_operator" if self._is_authorized_sender(msg) else "viewer",
            query_text=query_text,
            session_id=f"TG-CHAT-{msg.chat_id}",
        )

    # ── Message Handler ───────────────────────────────────────────────────────

    def handle_update(self, update_dict: Dict[str, Any]) -> str:
        """
        Main handler untuk setiap update dari Telegram.
        Dipanggil dari webhook atau long-poll loop.

        Returns:
            Teks respons yang sudah dikirim ke Telegram.
        """
        msg = self.parse_update(update_dict)
        if not msg:
            return ""

        self._last_update_id = msg.update_id

        # Fail-closed Access Control: TELEGRAM_ALLOWED_IDS MUST be configured and authorize sender
        if not self._is_authorized_sender(msg):
            logger.warning(f"[TelegramGateway] Unauthorized Telegram access denied: chat_id={msg.chat_id}, user_id={msg.user_id}")
            self._send_message(msg.chat_id, "⛔ Akses tidak diizinkan (fail-closed ACL).")
            return "UNAUTHORIZED"

        # Bounded replay protection & per-user rate limit
        guard_err = self._check_replay_and_rate_limit(msg)
        if guard_err:
            logger.warning(f"[TelegramGateway] Update rejected ({guard_err}): update_id={msg.update_id}, user_id={msg.user_id}")
            return guard_err

        # Handle callback query (HITL decision buttons)
        if msg.is_callback:
            return self._handle_callback(msg)

        # Check wake word
        text_lower = msg.text.lower()
        has_wake = any(text_lower.startswith(w) for w in WAKE_WORDS_TG)
        if not has_wake:
            # Tidak ada wake word — tidak diproses (silent ignore)
            return "NO_WAKE_WORD"

        # Strip wake word
        query_text = msg.text
        for wake in WAKE_WORDS_TG:
            if text_lower.startswith(wake):
                query_text = query_text[len(wake):].lstrip(",: ").strip()
                break

        # Intent routing
        intent_result = self.intent_router.classify(query_text)
        logger.info(
            f"[TelegramGateway] TG-UID-{msg.user_id} ({msg.chat_id}): "
            f"'{query_text[:50]}' → {intent_result.intent.value}"
        )

        # Send typing indicator
        self._send_chat_action(msg.chat_id, "typing")

        # Route ke JARVIS Runtime atau handle langsung
        if self.jarvis_runtime:
            response = self._route_to_runtime(msg, query_text, intent_result)
        else:
            response = self._build_static_response(query_text, intent_result)

        # Format dan kirim respons
        formatted = self._format_for_telegram(response, intent_result)
        self._send_message(msg.chat_id, formatted)
        return formatted

    def _handle_callback(self, msg: TelegramMessage) -> str:
        """Handle inline keyboard callback (HITL approve/reject/escalate)."""
        data = msg.callback_data

        if not self.hitl_feedback:
            self._answer_callback(msg.callback_query_id, "⚠️ HITL tidak tersedia.")
            return "NO_HITL"

        from jarvis.hitl.hitl_feedback import HITLDecision
        decision_map = {
            _APPROVE_PREFIX: HITLDecision.APPROVE,
            _REJECT_PREFIX: HITLDecision.REJECT,
            _ESCALATE_PREFIX: HITLDecision.ESCALATE,
        }

        for prefix, decision in decision_map.items():
            if data.startswith(prefix):
                if decision in (HITLDecision.APPROVE, HITLDecision.REJECT) and not self._is_admin_sender(msg):
                    self._answer_callback(
                        msg.callback_query_id,
                        "AKSES DITOLAK: Keputusan HITL APPROVE/REJECT memerlukan wewenang Admin.",
                    )
                    return "FORBIDDEN_ADMIN_REQUIRED"
                incident_id = data[len(prefix):].strip()
                if not self._VALID_INCIDENT_ID_RE.match(incident_id):
                    self._answer_callback(msg.callback_query_id, "ID insiden tidak valid.")
                    return "INVALID_CALLBACK_DATA"
                result = self.hitl_feedback.process_decision(
                    incident_id=incident_id,
                    decision=decision,
                    operator_id=f"TG-UID-{msg.user_id}",
                )
                self._answer_callback(msg.callback_query_id, f"{decision.value}: {incident_id}")
                self._send_message(msg.chat_id, result.message)
                return result.message

        self._answer_callback(msg.callback_query_id, "Tidak dikenali.")
        return "UNKNOWN_CALLBACK"

    def _route_to_runtime(self, msg, query_text, intent_result) -> str:
        """Route perintah ke JarvisPresentationRuntime."""
        if not self.jarvis_runtime:
            return self._build_static_response(query_text, intent_result)
        try:
            from jarvis.interfaces.presentation_dtos import VoiceAudioPayloadDTO
            audio = VoiceAudioPayloadDTO(
                session_id=f"TG-CHAT-{msg.chat_id}",
                audio_format="text",
                text_caption=query_text,
            )
            result = self.jarvis_runtime.process_voice_query(
                session_id=f"TG-CHAT-{msg.chat_id}",
                audio_payload=audio,
            )
            return result.get("answer_text", "Tidak ada respons.")
        except Exception as e:
            logger.error(f"[TelegramGateway] Runtime error: {e}")
            return f"❌ Error memproses perintah: {e}"

    def _build_static_response(self, query_text: str, intent_result) -> str:
        """Respons statis saat runtime tidak tersedia."""
        from jarvis.command.noc_keywords_id import NOCKeywordsID
        noc_action = NOCKeywordsID.lookup_action(query_text)
        return (
            f"✅ Perintah diterima.\n"
            f"Intent: `{intent_result.intent.value}` ({intent_result.confidence:.0%})\n"
            f"Action: `{noc_action}`\n"
            f"Device: `{intent_result.target_device or '-'}`\n"
            f"Site: `{intent_result.target_site or '-'}`"
        )
