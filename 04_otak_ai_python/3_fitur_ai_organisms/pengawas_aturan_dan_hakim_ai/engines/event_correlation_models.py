"""Correlation constants, DTO dataclasses, semantic/subnet extractors."""

from __future__ import annotations

from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional


TEMPORAL_WINDOW_SECONDS = 300   # 5 menit
TOPOLOGY_BOOST = 0.35           # Boost skor korelasi jika satu subnet
SEMANTIC_BOOST  = 0.25          # Boost skor jika kata kunci mirip
MIN_CORRELATION_SCORE = 0.55    # Threshold untuk dianggap berkorelasi


# ─── Data Classes ─────────────────────────────────────────────────────────────

@dataclass
class CorrelatedIncidentGroup:
    """Sekelompok insiden yang berkorelasi — satu root cause."""
    group_id: str
    root_cause_incident_id: str
    root_cause_device: str
    root_cause_confidence: float
    cascade_incidents: List[str] = field(default_factory=list)
    cascade_devices: List[str] = field(default_factory=list)
    correlation_method: str = "temporal+semantic"
    total_incidents: int = 1
    estimated_blast_radius: int = 1
    recommended_action: str = ""
    created_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())

    def to_dict(self) -> Dict:
        return {
            "group_id": self.group_id,
            "root_cause_incident_id": self.root_cause_incident_id,
            "root_cause_device": self.root_cause_device,
            "root_cause_confidence": round(self.root_cause_confidence, 3),
            "cascade_incidents": self.cascade_incidents,
            "cascade_devices": self.cascade_devices,
            "total_incidents": self.total_incidents,
            "estimated_blast_radius": self.estimated_blast_radius,
            "recommended_action": self.recommended_action,
            "correlation_method": self.correlation_method,
            "created_at": self.created_at,
        }


@dataclass
class CorrelationResult:
    """Hasil analisis korelasi untuk batch insiden."""
    groups: List[CorrelatedIncidentGroup] = field(default_factory=list)
    standalone_incidents: List[str] = field(default_factory=list)
    suppressed_count: int = 0          # Insiden yang seharusnya tidak jadi tiket baru
    processing_ms: int = 0
    summary: str = ""


# ─── Semantic Keyword Extractor ───────────────────────────────────────────────

_KEYWORD_GROUPS = {
    "printer":   {"printer", "spooler", "cetak", "print", "kasir", "struk", "antrian"},
    "network":   {"network", "jaringan", "switch", "gateway", "subnet", "vlan", "ping", "dns", "dhcp"},
    "server":    {"server", "cpu", "ram", "memory", "disk", "storage", "process", "load"},
    "database":  {"database", "db", "postgres", "sql", "query", "connection", "lock"},
    "auth":      {"login", "auth", "authentication", "ldap", "ad", "password", "session"},
}


def _extract_semantic_group(text: str) -> Optional[str]:
    """Tentukan kategori semantik dari teks insiden."""
    t = text.lower()
    for group, keywords in _KEYWORD_GROUPS.items():
        if any(kw in t for kw in keywords):
            return group
    return None


def _extract_subnet(ip_or_device: str) -> str:
    """Ekstrak prefix subnet dari IP atau nama device."""
    import re
    # IP address pattern
    m = re.search(r'(\d{1,3}\.\d{1,3}\.\d{1,3})\.\d{1,3}', ip_or_device)
    if m:
        return m.group(1)
    # Device naming convention: PC-KASIR-*, PC-TMS-*, PC-HQ-*
    m2 = re.match(r'^([A-Z]+-[A-Z]+)-', ip_or_device.upper())
    if m2:
        return m2.group(1)
    return ""
