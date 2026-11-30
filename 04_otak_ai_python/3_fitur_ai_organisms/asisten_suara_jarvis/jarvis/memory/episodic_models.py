"""Data models and key helpers for JARVIS Cross-Session Episodic Memory."""

from __future__ import annotations

import re
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Optional


def _safe_json_key(s: str) -> str:
    return re.sub(r"[^a-zA-Z0-9_\-]", "_", str(s))[:80]


@dataclass
class MemoryEntry:
    key: str
    value: str
    confidence: float = 0.8
    access_count: int = 0
    created_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())
    expires_at: Optional[str] = None


@dataclass
class DeviceHistory:
    device_id: str
    incident_count: int = 0
    last_incident: str = ""
    last_action: str = ""
    common_issue: str = ""
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())


@dataclass
class OperatorProfile:
    operator_id: str
    preferred_brevity: str = "NORMAL"  # SHORT | NORMAL | DETAILED
    preferred_language: str = "ID"     # ID | EN | MIXED
    last_device: str = ""
    last_incident: str = ""
    session_count: int = 0
    updated_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())
