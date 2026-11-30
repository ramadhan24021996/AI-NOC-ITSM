"""Response variation pools, phrase selectors, and CoT layer dataclasses."""

from __future__ import annotations

import random
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional


_OPENER_OK = [
    "Siap, saya sudah analisa datanya.",
    "Oke, ini yang saya temukan:",
    "Data sudah masuk, ini hasilnya:",
    "Berikut kondisi terkini:",
    "Sudah saya cek, ini situasinya:",
    "Real-time data sudah terbaca:",
    "Laporan masuk, Pak.",
    "Ini yang bisa saya sampaikan:",
]

_OPENER_WARNING = [
    "⚠️ Ada yang perlu diperhatikan:",
    "⚠️ Perhatian! Saya deteksi anomali:",
    "Hati-hati, ada indikator yang tidak normal:",
    "Perlu tindakan segera — ini temuannya:",
    "Ada hal yang mengkhawatirkan, Pak:",
    "Sistem mendeteksi kondisi tidak ideal:",
]

_OPENER_CRITICAL = [
    "🔴 ALERT! Situasi kritis terdeteksi:",
    "🚨 Butuh perhatian segera, Pak!",
    "🔴 Eskalasi diperlukan — ini kondisinya:",
    "Prioritas tinggi! Ini yang terjadi:",
    "Peringatan kritis! Saya temukan:",
]

_OPENER_UNKNOWN = [
    "Saya tidak punya cukup data untuk jawab ini dengan yakin.",
    "Hmm, untuk pertanyaan ini saya butuh informasi lebih:",
    "Data yang saya miliki belum cukup untuk jawab ini secara akurat.",
    "Jujur saja, saya tidak 100% yakin — ini yang saya tahu:",
    "Untuk jawaban pasti, saya perlu cek lebih lanjut. Tapi ini perkiraan saya:",
]

_CLOSER_OK = [
    "Ada yang perlu ditindaklanjuti lebih lanjut?",
    "Perlu saya bantu sesuatu lagi?",
    "Ada pertanyaan lebih lanjut?",
    "Kalau ada yang perlu saya cek lagi, silakan.",
    "",  # Kadang tidak perlu penutup
    "",
    "",
]

_CLOSER_RECOMMEND = [
    "\n💡 Rekomendasi: {}",
    "\n🔧 Saran tindakan: {}",
    "\n➡️  Yang perlu dilakukan: {}",
    "\n📋 Langkah selanjutnya: {}",
]

_CONFIDENCE_PHRASES = {
    "very_high": ["Keyakinan saya sangat tinggi ({:.0%}).", "Data sangat konsisten, confidence {:.0%}.", "Ini hampir pasti ({:.0%})."],
    "high":      ["Analisis menunjukkan confidence {:.0%}.", "Saya cukup yakin ({:.0%}).", "Ini kemungkinan besar benar ({:.0%})."],
    "medium":    ["Confidence {:.0%} — ada ketidakpastian kecil.", "Sekitar {:.0%} kemungkinan, tapi perlu validasi.", "Ini estimasi terbaik saya ({:.0%})."],
    "low":       ["Hanya {:.0%} confidence — perlu data lebih banyak.", "Saya kurang yakin ({:.0%}), ada gap data.", "Ini perlu dikonfirmasi manual ({:.0%} confidence)."],
}


def _pick(pool: List[str]) -> str:
    """Pilih acak dari pool respons."""
    return random.choice(pool)


def _confidence_phrase(score: float) -> str:
    if score >= 0.90:
        pool = _CONFIDENCE_PHRASES["very_high"]
    elif score >= 0.75:
        pool = _CONFIDENCE_PHRASES["high"]
    elif score >= 0.55:
        pool = _CONFIDENCE_PHRASES["medium"]
    else:
        pool = _CONFIDENCE_PHRASES["low"]
    return _pick(pool).format(score)


# ─── Data Classes ─────────────────────────────────────────────────────────────

@dataclass
class ObservationLayer:
    """OBSERVE: Apa yang JARVIS lihat dari data."""
    raw_query: str = ""
    real_data: Dict[str, Any] = field(default_factory=dict)
    data_sources: List[str] = field(default_factory=list)
    data_freshness_ms: int = 0
    observed_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())


@dataclass
class AnalysisLayer:
    """ANALYZE: Apa artinya data tersebut."""
    key_findings: List[str] = field(default_factory=list)
    anomalies: List[str] = field(default_factory=list)
    patterns: List[str] = field(default_factory=list)
    severity: str = "LOW"  # LOW | MEDIUM | HIGH | CRITICAL | UNKNOWN


@dataclass
class HypothesisLayer:
    """HYPOTHESIZE: Apa yang mungkin terjadi."""
    primary_hypothesis: str = ""
    alternative_hypothesis: str = ""
    confidence: float = 0.5
    supporting_evidence: List[str] = field(default_factory=list)
    knowledge_gaps: List[str] = field(default_factory=list)


@dataclass
class ValidateLayer:
    """VALIDATE: Apakah hipotesis konsisten."""
    is_validated: bool = False
    validation_notes: str = ""
    recommended_action: str = ""
    requires_human: bool = False


@dataclass
class ChainOfThoughtResult:
    """Hasil lengkap chain-of-thought reasoning."""
    observe: ObservationLayer = field(default_factory=ObservationLayer)
    analyze: AnalysisLayer = field(default_factory=AnalysisLayer)
    hypothesize: HypothesisLayer = field(default_factory=HypothesisLayer)
    validate: ValidateLayer = field(default_factory=ValidateLayer)
    final_response: str = ""
    reasoning_ms: int = 0
    showed_reasoning: bool = False  # Apakah reasoning ditampilkan ke user
