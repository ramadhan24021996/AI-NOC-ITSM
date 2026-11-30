"""File hash tracking and vault change detection for Obsidian Hot-Reload Daemon."""

import hashlib
import logging
import os
import threading
from typing import Dict, Optional

logger = logging.getLogger("OBSIDIAN_SYNC_DAEMON")


class VaultFileTracker:
    """
    Tracks file modification times & hashes to detect real changes.
    Prevents false positives from OS timestamp changes without content change.
    """

    def __init__(self):
        self._file_hashes: Dict[str, str] = {}
        self._lock = threading.RLock()

    def compute_hash(self, file_path: str) -> Optional[str]:
        """Compute MD5 hash of file content. Return None if file unreadable."""
        try:
            with open(file_path, "rb") as f:
                return hashlib.md5(f.read(), usedforsecurity=False).hexdigest()
        except Exception:
            return None

    def has_changed(self, file_path: str) -> bool:
        """Return True jika file content benar-benar berubah sejak tracking terakhir."""
        new_hash = self.compute_hash(file_path)
        if new_hash is None:
            return False
        with self._lock:
            old_hash = self._file_hashes.get(file_path)
            if old_hash != new_hash:
                self._file_hashes[file_path] = new_hash
                return True
        return False

    def mark_deleted(self, file_path: str):
        with self._lock:
            self._file_hashes.pop(file_path, None)

    def get_tracked_count(self) -> int:
        with self._lock:
            return len(self._file_hashes)
