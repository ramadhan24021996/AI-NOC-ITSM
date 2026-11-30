"""
SERVER.jarvis.command.noc_keywords_id — Bahasa Indonesia NOC Keyword Dictionary
================================================================================
P8 Implementation: 100+ keyword NOC dalam Bahasa Indonesia beserta mapping
ke aksi/entitas NOC standar.

Digunakan oleh JarvisCommandIntentRouter untuk Bahasa Indonesia support.
"""
from typing import Dict, List

from .noc_keywords_actions_id import NOC_ACTION_KEYWORDS_ID


SEVERITY_KEYWORDS_ID: Dict[str, str] = {
    "kritis":    "CRITICAL",
    "critical":  "CRITICAL",
    "parah":     "CRITICAL",
    "sangat urgent": "CRITICAL",
    "tinggi":    "HIGH",
    "high":      "HIGH",
    "serius":    "HIGH",
    "urgent":    "HIGH",
    "mendesak":  "HIGH",
    "sedang":    "MEDIUM",
    "medium":    "MEDIUM",
    "moderat":   "MEDIUM",
    "rendah":    "LOW",
    "low":       "LOW",
    "minor":     "LOW",
    "kecil":     "LOW",
}


# ──────────────────────────────────────────────────────────────────────────────
# TIME KEYWORDS (untuk scheduling/maintenance window)
# ──────────────────────────────────────────────────────────────────────────────

TIME_KEYWORDS_ID: Dict[str, str] = {
    "sekarang":           "NOW",
    "segera":             "IMMEDIATE",
    "nanti":              "DEFERRED",
    "malam ini":          "TONIGHT",
    "besok":              "TOMORROW",
    "maintenance window": "MAINTENANCE_WINDOW",
    "jam 02":             "MAINTENANCE_WINDOW",
    "jam 03":             "MAINTENANCE_WINDOW",
    "weekend":            "WEEKEND",
    "hari ini":           "TODAY",
    "minggu ini":         "THIS_WEEK",
    "bulan ini":          "THIS_MONTH",
}


# ──────────────────────────────────────────────────────────────────────────────
# NOCKeywordsID — Helper class
# ──────────────────────────────────────────────────────────────────────────────

class NOCKeywordsID:
    """Helper untuk lookup keyword NOC Bahasa Indonesia."""

    @staticmethod
    def lookup_action(text: str) -> str:
        """Cari action NOC yang paling cocok dari teks bebas."""
        text_lower = text.lower()
        # Try exact match first
        for kw, action in NOC_ACTION_KEYWORDS_ID.items():
            if kw in text_lower:
                return action
        return "UNKNOWN_ACTION"

    @staticmethod
    def extract_severity(text: str) -> str:
        """Ekstrak severity level dari teks."""
        text_lower = text.lower()
        for kw, severity in SEVERITY_KEYWORDS_ID.items():
            if kw in text_lower:
                return severity
        return "MEDIUM"  # Default

    @staticmethod
    def extract_time_context(text: str) -> str:
        """Ekstrak konteks waktu dari teks."""
        text_lower = text.lower()
        for kw, ctx in TIME_KEYWORDS_ID.items():
            if kw in text_lower:
                return ctx
        return "NOW"

    @staticmethod
    def all_actions() -> List[str]:
        """Daftar semua aksi NOC yang tersedia."""
        return sorted(set(NOC_ACTION_KEYWORDS_ID.values()))

    @staticmethod
    def all_keywords() -> List[str]:
        """Daftar semua keyword yang dikenali."""
        return sorted(NOC_ACTION_KEYWORDS_ID.keys())

    @staticmethod
    def keyword_count() -> int:
        return (
            len(NOC_ACTION_KEYWORDS_ID) +
            len(SEVERITY_KEYWORDS_ID) +
            len(TIME_KEYWORDS_ID)
        )
