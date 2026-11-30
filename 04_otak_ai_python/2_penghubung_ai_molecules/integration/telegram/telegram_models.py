"""Abstract Telegram adapter contract, config constants, and message dataclass."""

import os
from abc import ABC, abstractmethod
from dataclasses import dataclass
from typing import Any, Dict, List

from contracts.schemas import IncidentQueryContract


class TelegramBotAdapter(ABC):
    """Abstract Telegram Bot message adapter."""
    @abstractmethod
    def parse_telegram_update(self, update_dict: Dict[str, Any]) -> IncidentQueryContract:
        pass

# ── Config ────────────────────────────────────────────────────────────────────
BOT_TOKEN = os.getenv("TELEGRAM_BOT_TOKEN", "")
ALLOWED_IDS_RAW = os.getenv("TELEGRAM_ALLOWED_IDS", "")
ALLOWED_IDS: List[int] = [int(x.strip()) for x in ALLOWED_IDS_RAW.split(",") if x.strip().isdigit()]
ADMIN_IDS_RAW = os.getenv("TELEGRAM_ADMIN_IDS", "")
ADMIN_IDS: List[int] = [int(x.strip()) for x in ADMIN_IDS_RAW.split(",") if x.strip().isdigit()]

# Keyword yang mengaktifkan JARVIS via Telegram
WAKE_WORDS_TG = ["jarvis", "jv", "ai noc", "ainoc"]

# HITL callback data prefix
_APPROVE_PREFIX = "hitl_approve:"
_REJECT_PREFIX  = "hitl_reject:"
_ESCALATE_PREFIX = "hitl_escalate:"


@dataclass
class TelegramMessage:
    """Representasi pesan Telegram yang sudah diparsing."""
    update_id: int
    chat_id: int
    user_id: int
    username: str
    text: str
    is_callback: bool = False
    callback_data: str = ""
    callback_query_id: str = ""
    message_id: int = 0
