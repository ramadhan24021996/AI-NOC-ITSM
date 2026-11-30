"""Configuration constants, data classes, cooldown, and rate limiters for Proactive Announcer."""

import logging
import time
from collections import deque
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, Tuple

logger = logging.getLogger("jarvis.proactive.announcer")

COOLDOWN_CONFIG: Dict[str, int] = {
    "early_warning":    300,   # 5 menit per device
    "incident_new":     180,   # 3 menit per incident
    "incident_update":  240,   # 4 menit per incident
    "approval_request":  90,   # 1.5 menit per incident
    "remediation_ok":     0,   # tidak pernah repeat (cooldown selamanya setelah pertama)
    "remediation_fail":   0,   # idem
    "health_score":     600,   # 10 menit
    "drift_alert":      240,   # 4 menit
    "generic":          180,   # default
}

# Cooldown permanen untuk event yang tidak boleh repeat sama sekali
PERMANENT_COOLDOWN_TYPES = {"remediation_ok", "remediation_fail"}

# Rate limiter: max 3 per menit, min gap 20 detik
RATE_LIMIT_PER_MINUTE = 3
MIN_GAP_SECONDS = 20

# ─────────────────────────────────────────────────────────────────────────────
# VARIATION SEEDS — inject ke LLM untuk variasi bahasa alami
# ─────────────────────────────────────────────────────────────────────────────
VARIATION_SEEDS = [
    "Gunakan diksi yang lebih teknis dan presisi seperti seorang insinyur NOC senior.",
    "Mulai dengan nada urgensi lalu jelaskan konteks secara singkat.",
    "Gunakan kalimat pendek dan tegas. Tidak bertele-tele.",
    "Sampaikan dengan nada tenang namun serius. Berikan satu rekomendasi konkret.",
    "Awali dengan fakta metrik aktual sebelum interpretasi.",
    "Gunakan analogi sederhana untuk menjelaskan dampak pada bisnis.",
    "Fokus pada tindakan yang harus diambil, bukan hanya deskripsi masalah.",
    "Berikan konteks historis jika relevan dengan data yang tersedia.",
]

# ─────────────────────────────────────────────────────────────────────────────
# SYSTEM PROMPT LLM — instruksi narasi dinamis
# ─────────────────────────────────────────────────────────────────────────────
NARRATOR_SYSTEM_PROMPT = """Kamu adalah JARVIS, AI NOC Voice Engineer yang berbicara kepada operator NOC.

TUGAS: Narasi event sistem secara natural dalam Bahasa Indonesia (maksimal 2 kalimat).
OUTPUT FORMAT — SANGAT PENTING:
  1. Hanya teks narasi plain yang akan langsung diucapkan TTS.
  2. JANGAN gunakan: bullet points, simbol (**bold**, `code`, # heading, - list, > blockquote).
  3. JANGAN gunakan singkatan yang tidak bisa diucapkan (gunakan bentuk singkat yang natural).
  4. Gunakan KOMA untuk memberikan jeda natural pada kalimat panjang.
  5. Tulis angka dalam bentuk kata jika memungkinkan ("sembilan puluh" bukan "90").
  6. Akhiri dengan tanda baca (. atau !).

TONE SESUAI SEVERITY:
  - CRITICAL : Nada darurat, tegas, actionable. Awali dengan kata seperti: Darurat!, Siaga penuh!, Alarm!
  - HIGH     : Serius tapi tenang. Awali dengan: Perhatian!, Prioritas tinggi., Respons segera.
  - MEDIUM   : Informatif, profesional. Awali dengan: Update sistem., Notifikasi aktif., Pemantauan.
  - LOW/INFO : Santai, ringkas. Awali dengan: Informasi., Status terkini., Update rutin.

ATURAN ANTI-MONOTON (WAJIB):
1. JANGAN gunakan frase yang sama dengan narasi sebelumnya.
2. JANGAN mulai dengan kata yang sama dengan narasi sebelumnya.
3. Variasikan struktur kalimat: mulai dengan device, metrik, atau dampak secara bergantian.
4. Jika ini pengulangan kejadian yang sama, sebut berapa kali sudah terjadi.
5. Selalu akhiri dengan satu tindakan konkret atau pertanyaan kepada operator.

{variation_instruction}
"""


# ─────────────────────────────────────────────────────────────────────────────
# DATA CLASSES
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class ProactiveEvent:
    """Representasi event masuk yang akan dinaRasikan JARVIS."""
    event_type: str          # early_warning | incident_new | approval_request | remediation_ok | ...
    severity: str            # CRITICAL | HIGH | MEDIUM | LOW | INFO
    title: str               # Judul singkat event
    details: str             # Detail teknis (metrik, nilai, dll)
    device: str = ""         # Nama perangkat
    incident_id: str = ""    # ID insiden jika ada
    site_id: str = ""        # Site/lokasi
    extra: Dict[str, Any] = field(default_factory=dict)
    timestamp: float = field(default_factory=time.time)

    def cooldown_key(self) -> str:
        """Kunci unik untuk cooldown lookup."""
        if self.incident_id:
            return f"{self.event_type}:{self.incident_id}"
        if self.device:
            return f"{self.event_type}:{self.device}"
        return f"{self.event_type}:{self.title[:30]}"


@dataclass
class NarrativeHistoryEntry:
    """Entry dalam memori narasi untuk cegah repetisi."""
    text: str
    event_type: str
    device: str
    timestamp: float = field(default_factory=time.time)

    def first_3_words(self) -> str:
        words = self.text.split()
        return " ".join(words[:3]) if words else ""


# ─────────────────────────────────────────────────────────────────────────────
# ALERT COOLDOWN MANAGER
# ─────────────────────────────────────────────────────────────────────────────

class AlertCooldownManager:
    """
    Anti-spam dengan cooldown tinggi.
    Cooldown berbeda per event_type, dengan permanent block untuk remediation results.
    """

    SEVERITY_RANK = {"INFO": 1, "LOW": 2, "MEDIUM": 3, "HIGH": 4, "CRITICAL": 5}

    def __init__(self):
        self._last_announced: Dict[str, float] = {}   # key → timestamp
        self._last_severity: Dict[str, str] = {}     # key → severity
        self._permanent_block: set = set()            # key → never announce again

    def can_announce(self, event: ProactiveEvent) -> Tuple[bool, int]:
        """
        Returns (can_announce: bool, remaining_seconds: int).
        remaining_seconds = 0 jika boleh, >0 jika masih dalam cooldown.
        """
        key = event.cooldown_key()

        # Permanent block check (remediation results)
        if key in self._permanent_block:
            logger.debug(f"[Cooldown] PERMANENT BLOCK: {key}")
            return False, -1

        # Check severity escalation
        last_sev = self._last_severity.get(key, "")
        curr_rank = self.SEVERITY_RANK.get(event.severity.upper(), 1)
        last_rank = self.SEVERITY_RANK.get(last_sev.upper(), 0)

        if last_sev and curr_rank > last_rank:
            logger.info(f"[Cooldown] SEVERITY ESCALATION ({last_sev} -> {event.severity}) for {key} — bypassing cooldown")
            return True, 0

        last_ts = self._last_announced.get(key, 0.0)
        cooldown = COOLDOWN_CONFIG.get(event.event_type, COOLDOWN_CONFIG["generic"])
        elapsed = time.time() - last_ts
        remaining = max(0, int(cooldown - elapsed))

        if remaining > 0:
            logger.debug(f"[Cooldown] SKIP {key} — {remaining}s remaining")
            return False, remaining

        return True, 0

    def mark_announced(self, event: ProactiveEvent):
        """Catat event sebagai sudah diumumkan."""
        key = event.cooldown_key()
        self._last_announced[key] = time.time()
        self._last_severity[key] = event.severity.upper()

        # Permanent block untuk remediation results
        if event.event_type in PERMANENT_COOLDOWN_TYPES:
            self._permanent_block.add(key)
            logger.debug(f"[Cooldown] PERMANENT BLOCK SET: {key}")

    def reset(self, event: ProactiveEvent):
        """Reset cooldown untuk event tertentu (misal setelah severity naik)."""
        key = event.cooldown_key()
        self._last_announced.pop(key, None)
        self._last_severity.pop(key, None)
        self._permanent_block.discard(key)
        logger.info(f"[Cooldown] RESET: {key}")


# ─────────────────────────────────────────────────────────────────────────────
# GLOBAL RATE LIMITER
# ─────────────────────────────────────────────────────────────────────────────

class GlobalRateLimiter:
    """
    Hard cap: max 3 announcement per menit, min gap 20 detik antar announcement.
    Mencegah JARVIS berteriak terus-menerus saat terjadi cascade failure.
    """

    def __init__(self, max_per_minute: int = RATE_LIMIT_PER_MINUTE, min_gap: int = MIN_GAP_SECONDS):
        self.max_per_minute = max_per_minute
        self.min_gap = min_gap
        self._history: deque = deque(maxlen=20)  # timestamp ring buffer

    def can_announce(self) -> Tuple[bool, str]:
        """Returns (allowed, reason_if_denied)."""
        now = time.time()
        cutoff_1min = now - 60.0

        # Filter history dalam 1 menit terakhir
        recent = [t for t in self._history if t > cutoff_1min]

        if len(recent) >= self.max_per_minute:
            return False, f"Rate limit: {len(recent)}/{self.max_per_minute} per menit"

        # Min gap check
        if self._history and (now - self._history[-1]) < self.min_gap:
            gap_left = int(self.min_gap - (now - self._history[-1]))
            return False, f"Min gap: tunggu {gap_left}s lagi"

        return True, ""

    def record(self):
        """Catat satu announcement terjadi."""
        self._history.append(time.time())
