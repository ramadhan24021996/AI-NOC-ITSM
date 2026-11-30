"""Evidence weighting constants and explanation dataclasses for XAI Engine."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional


EVIDENCE_WEIGHT = {
    "CPU_SPIKE":          0.25,
    "MEMORY_LEAK":        0.25,
    "DISK_FULL":          0.20,
    "NETWORK_LOSS":       0.20,
    "PRINTER_OFFLINE":    0.15,
    "SERVICE_DOWN":       0.25,
    "ERROR_LOG_SPIKE":    0.15,
    "HISTORICAL_PATTERN": 0.20,
    "SLA_BREACH":         0.30,
    "CASCADE_DETECTED":   0.15,
}


# ─── Data Classes ─────────────────────────────────────────────────────────────

@dataclass
class EvidenceItem:
    """Satu bukti yang mendukung keputusan AI."""
    code: str           # CPU_SPIKE, MEMORY_LEAK, dst
    description: str    # "CPU usage 98% (threshold: 85%)"
    value: Any          # Nilai aktual
    threshold: Any      # Threshold yang dilanggar
    weight: float       # Kontribusi terhadap skor
    source: str         # "live_telemetry" | "historical_db" | "log_analysis"


@dataclass
class CounterEvidence:
    """Bukti yang bertentangan (transparansi)."""
    description: str
    impact: str         # "Minor" | "Moderate" | "Significant"


@dataclass
class DecisionExplanation:
    """Penjelasan lengkap satu keputusan AI."""
    decision_id: str
    subject: str            # "INC-1895000" atau "PC-KASIR-3"
    decision: str           # "CRITICAL priority" | "RESTART_SPOOLER"
    rationale_summary: str  # 1-2 kalimat untuk TTS
    evidence_items: List[EvidenceItem] = field(default_factory=list)
    counter_evidence: List[CounterEvidence] = field(default_factory=list)
    historical_context: str = ""
    confidence_score: float = 0.0
    confidence_breakdown: Dict[str, float] = field(default_factory=dict)
    severity: str = "MEDIUM"
    criteria_met: int = 0
    criteria_total: int = 0
    explained_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())

    def to_dict(self) -> Dict:
        return {
            "decision_id": self.decision_id,
            "subject": self.subject,
            "decision": self.decision,
            "severity": self.severity,
            "confidence_score": round(self.confidence_score, 3),
            "confidence_breakdown": {k: round(v, 3) for k, v in self.confidence_breakdown.items()},
            "criteria_met": f"{self.criteria_met}/{self.criteria_total}",
            "rationale_summary": self.rationale_summary,
            "evidence": [
                {
                    "code": e.code,
                    "description": e.description,
                    "value": e.value,
                    "threshold": e.threshold,
                    "weight": round(e.weight, 2),
                    "source": e.source,
                }
                for e in self.evidence_items
            ],
            "counter_evidence": [
                {"description": ce.description, "impact": ce.impact}
                for ce in self.counter_evidence
            ],
            "historical_context": self.historical_context,
            "explained_at": self.explained_at,
        }

    def to_tts_text(self) -> str:
        """Ringkasan singkat untuk JARVIS TTS — max 4 kalimat."""
        lines = [
            f"Keputusan untuk {self.subject}: {self.decision}.",
            f"Alasan: {self.rationale_summary}",
        ]
        if self.evidence_items:
            ev = self.evidence_items[0]
            lines.append(f"Bukti utama: {ev.description}")
        if self.historical_context:
            lines.append(self.historical_context)
        lines.append(f"Keyakinan AI: {self.confidence_score * 100:.0f}%.")
        return " ".join(lines)
