from __future__ import annotations

import hashlib
import json
import logging
import os
import re
import time
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

from shared.runtime_paths import get_sops_dir

logger = logging.getLogger("jarvis.memory.episodic")


# ─── File-based Episodic Memory (Production-safe tanpa DB dependency) ─────────
# Persistent ke JSON file di disk — sinkron dengan PostgreSQL jika tersedia

_MEMORY_DIR = os.path.join(get_sops_dir(), ".episodic_memory")


from .episodic_bridge_mixin import EpisodicBridgeMixin
from .episodic_models import DeviceHistory, MemoryEntry, OperatorProfile, _safe_json_key
from .episodic_store_mixin import EpisodicStoreMixin


class EpisodicMemory(EpisodicStoreMixin, EpisodicBridgeMixin):
    """
    JARVIS Cross-Session Episodic Memory.
    Persisten ke JSON file + optional PostgreSQL sync.
    """

    def __init__(self, db_conn: Optional[Any] = None):
        import os as _os
        import re as _re
        self._re = _re
        self._db = db_conn
        self._memory_dir = os.path.abspath(_MEMORY_DIR)
        os.makedirs(self._memory_dir, exist_ok=True)
        self._devices_file = os.path.join(self._memory_dir, "device_history.json")
        self._operators_file = os.path.join(self._memory_dir, "operator_profiles.json")
        self._facts_file = os.path.join(self._memory_dir, "facts.json")

        self._devices: Dict[str, Dict] = self._load(self._devices_file)
        self._operators: Dict[str, Dict] = self._load(self._operators_file)
        self._facts: Dict[str, Dict] = self._load(self._facts_file)

        logger.info("[EpisodicMemory] Loaded: %d devices, %d operators, %d facts",
                    len(self._devices), len(self._operators), len(self._facts))

    def _load(self, path: str) -> Dict:
        if not os.path.exists(path):
            return {}
        try:
            with open(path, "r", encoding="utf-8") as f:
                return json.load(f)
        except Exception:
            return {}

    def _save(self, path: str, data: Dict) -> None:
        try:
            with open(path, "w", encoding="utf-8") as f:
                json.dump(data, f, indent=2, ensure_ascii=False)
        except Exception as e:
            logger.warning("[EpisodicMemory] Save error: %s", e)

    def _sync_to_db(self, table: str, payload: Dict[str, Any]) -> bool:
        """
        Optional PostgreSQL/DB adapter sync (ADR-005 compliant: delegates to service layer).
        Gracefully degrades to JSON-only persistence when db_conn is None.
        """
        if self._db is None:
            return False
        try:
            from services.shift_forensic_db_helper import sync_episodic_record
            return sync_episodic_record(self._db, table, payload)
        except Exception as db_err:
            logger.debug("[EpisodicMemory] Optional DB sync skipped: %s", db_err)
        return False


# ─── Singleton ────────────────────────────────────────────────────────────────
_instance: Optional[EpisodicMemory] = None

def get_episodic_memory() -> EpisodicMemory:
    global _instance
    if _instance is None:
        _instance = EpisodicMemory()
    return _instance
