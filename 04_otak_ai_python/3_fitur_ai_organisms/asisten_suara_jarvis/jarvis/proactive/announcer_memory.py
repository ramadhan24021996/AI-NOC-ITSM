"""Narrative context memory and temporal event correlator."""

import time
from collections import deque
from typing import Dict, List, Optional, Tuple

from .announcer_models import NarrativeHistoryEntry, ProactiveEvent


class NarrativeContextMemory:
    """
    Ingat 10 narasi terakhir untuk mencegah JARVIS mengulang kalimat yang sama.
    Diinject ke LLM prompt agar LLM sadar apa yang sudah diucapkan sebelumnya.
    """

    def __init__(self, max_history: int = 10):
        self._global_history: deque = deque(maxlen=max_history)
        self._per_device: Dict[str, deque] = {}  # device → deque of recent texts
        self._occurrence_count: Dict[str, int] = {}  # cooldown_key → count

    def add(self, event: ProactiveEvent, narration_text: str):
        """Simpan narasi yang baru saja diucapkan."""
        entry = NarrativeHistoryEntry(
            text=narration_text,
            event_type=event.event_type,
            device=event.device,
        )
        self._global_history.append(entry)

        # Per-device history
        dev = event.device or "global"
        if dev not in self._per_device:
            self._per_device[dev] = deque(maxlen=5)
        self._per_device[dev].append(narration_text)

        # Occurrence count
        key = event.cooldown_key()
        self._occurrence_count[key] = self._occurrence_count.get(key, 0) + 1

    def get_context_for_llm(self, event: ProactiveEvent) -> str:
        """Buat string konteks untuk diinjeksi ke LLM prompt."""
        parts = []

        # Global recent narrations (last 5)
        recent_texts = [e.text for e in list(self._global_history)[-5:]]
        if recent_texts:
            parts.append("NARASI YANG SUDAH DIUCAPKAN (JANGAN DIULANG):")
            for i, t in enumerate(recent_texts, 1):
                parts.append(f"  {i}. \"{t}\"")

        # Occurrence count for this device/event
        key = event.cooldown_key()
        count = self._occurrence_count.get(key, 0)
        if count > 0:
            parts.append(f"\nKEJADIAN INI SUDAH TERJADI {count} KALI SEBELUMNYA.")
            if count >= 3:
                parts.append("TINGKATKAN URGENSI — ini sudah berulang kali terjadi!")

        # Opening words already used
        used_openings = set()
        for entry in self._global_history:
            w = entry.first_3_words()
            if w:
                used_openings.add(w)
        if used_openings:
            parts.append(f"\nJANGAN mulai narasi dengan kata-kata ini: {', '.join(list(used_openings)[:5])}")

        return "\n".join(parts) if parts else ""

    def get_occurrence_count(self, event: ProactiveEvent) -> int:
        return self._occurrence_count.get(event.cooldown_key(), 0)


# ─────────────────────────────────────────────────────────────────────────────
# EVENT CORRELATOR
# ─────────────────────────────────────────────────────────────────────────────

class EventCorrelator:
    """
    Batch event sejenis yang datang dalam 15 detik menjadi satu narasi terpadu.
    Mencegah JARVIS bicara 5 kali berturut-turut untuk 5 device yang sama.

    Contoh:
      CPU kasir 1 tinggi + CPU kasir 2 tinggi + CPU kasir 3 tinggi
      → "CPU critical di 3 kasir sekaligus. Kemungkinan traffic surge..."
    """

    BATCH_WINDOW_SEC = 15

    def __init__(self):
        self._pending: Dict[str, List[ProactiveEvent]] = {}
        self._batch_start: Dict[str, float] = {}

    def add(self, event: ProactiveEvent) -> Optional[List[ProactiveEvent]]:
        """
        Tambah event ke correlator.
        Returns None jika event masih dalam batch window.
        Returns list[ProactiveEvent] jika window closed atau event sudah cukup untuk diflush.
        """
        batch_key = event.event_type  # group by type

        now = time.time()
        if batch_key not in self._pending:
            self._pending[batch_key] = []
            self._batch_start[batch_key] = now

        self._pending[batch_key].append(event)

        # Auto-flush jika lebih dari 5 event atau window > 15s
        elapsed = now - self._batch_start.get(batch_key, now)
        count = len(self._pending[batch_key])

        if count >= 5 or elapsed >= self.BATCH_WINDOW_SEC:
            return self._flush(batch_key)

        # Tidak flush dulu — tunggu window
        return None

    def flush_expired(self) -> List[Tuple[str, List[ProactiveEvent]]]:
        """Flush semua batch yang windownya sudah expired. Dipanggil periodik."""
        now = time.time()
        results = []
        expired_keys = [
            k for k, t in self._batch_start.items()
            if now - t >= self.BATCH_WINDOW_SEC and self._pending.get(k)
        ]
        for key in expired_keys:
            batch = self._flush(key)
            if batch:
                results.append((key, batch))
        return results

    def _flush(self, batch_key: str) -> List[ProactiveEvent]:
        batch = self._pending.pop(batch_key, [])
        self._batch_start.pop(batch_key, None)
        return batch
