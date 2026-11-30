"""Lifecycle states, delivery enums, fact ledger, idempotency gate, and evidence guards V2.2."""

import hashlib
import logging
import time
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional, Set, Tuple

logger = logging.getLogger("jarvis.proactive.voice_intelligence_v22")


class IncidentLifecycleState(str, Enum):
    DETECTED             = "DETECTED"              # Anomali terdeteksi via 1st tick
    CONFIRMED            = "CONFIRMED"             # Terkonfirmasi via 2nd tick deterministik
    INVESTIGATING        = "INVESTIGATING"         # Sedang diperiksa sistem/operator
    CORRELATED           = "CORRELATED"            # Terkorelasi dengan node lain (Evidence >= 2)
    ROOT_CAUSE_SUSPECTED = "ROOT_CAUSE_SUSPECTED"  # Hipotesis RCA (Confidence >= 0.85)
    REMEDIATION_PROPOSED = "REMEDIATION_PROPOSED"  # Aksi remediasi disiapkan
    HITL_APPROVAL        = "HITL_APPROVAL"         # Menunggu persetujuan suara operator
    EXECUTING            = "EXECUTING"             # Sedang mengeksekusi remediasi
    RECOVERING           = "RECOVERING"            # Metrik mereda (CPU/RAM turun)
    RECOVERED            = "RECOVERED"             # Metrik kembali ke ambang normal (< 60%)
    VERIFIED             = "VERIFIED"              # Lolos 4-layer verification contract
    RESOLVED             = "RESOLVED"              # Insiden resmi ditutup dan dikonfirmasi
    POST_LEARNING        = "POST_LEARNING"         # Pola disimpan ke Knowledge Graph


class DeliveryStatus(str, Enum):
    ANNOUNCED    = "ANNOUNCED"      # Payload audio dibuat oleh server
    DELIVERED    = "DELIVERED"      # Payload diterima oleh browser client
    PLAYED       = "PLAYED"         # Audio HTML5 sukses diputar (DELIVERY_CONFIRMED)
    BLOCKED      = "BLOCKED"        # Autoplay diblokir browser
    ACKNOWLEDGED = "ACKNOWLEDGED"   # Operator mengklik/menjawab suara (OPERATOR_ACKNOWLEDGED)
    SEEN         = "SEEN"           # Toast banner berada di viewport aktif
    ACTIONED     = "ACTIONED"       # Remediasi dipicu via respon suara alert


# ─────────────────────────────────────────────────────────────────────────────
# 2. ENHANCED FACT LEDGER & OPERATOR AWARENESS STATE V2.2
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class EnhancedFactEntryV22:
    fact_id: str
    incident_id: str
    source: str
    timestamp: float
    metric_name: str
    device: str
    value: float
    confidence: float
    evidence_id: str
    materiality: float            # 0.0 - 1.0 (Dampak pada pemahaman operasional)
    novelty: float                # 0.0 - 1.0 (Kebaruan fakta)
    fact_summary: str
    delivery_status: DeliveryStatus = DeliveryStatus.ANNOUNCED
    acknowledged: bool = False
    supersedes_fact_id: Optional[str] = None
    expiration: float = field(default_factory=lambda: time.time() + 1800)  # Expire 30 min


@dataclass
class OperatorAwarenessStateV22:
    known_fact_ids: Set[str] = field(default_factory=set)
    acknowledged_incidents: Set[str] = field(default_factory=set)
    delivered_event_ids: Set[str] = field(default_factory=set)
    played_event_ids: Set[str] = field(default_factory=set)
    acknowledged_event_ids: Set[str] = field(default_factory=set)
    awareness_status: str = "DELIVERY_PENDING"  # "DELIVERY_PENDING" | "DELIVERY_CONFIRMED" | "OPERATOR_ACKNOWLEDGED"
    active_mode: str = "NORMAL"                 # "NORMAL" | "WATCH_MODE"
    watch_target_incident: Optional[str] = None
    last_operator_query_time: float = 0.0


class NarrativeFactLedgerV22:
    """Fact Ledger V2.2 dengan Delivery & Awareness Tracking Granular."""

    def __init__(self, max_ledger_size: int = 150):
        self._ledger: Dict[str, EnhancedFactEntryV22] = {}
        self.max_size = max_ledger_size

    def record_fact(self, fact: EnhancedFactEntryV22) -> EnhancedFactEntryV22:
        if fact.supersedes_fact_id and fact.supersedes_fact_id in self._ledger:
            self._ledger[fact.supersedes_fact_id].delivery_status = DeliveryStatus.ACKNOWLEDGED
            self._ledger[fact.supersedes_fact_id].acknowledged = True

        self._ledger[fact.fact_id] = fact
        if len(self._ledger) > self.max_size:
            oldest_key = min(self._ledger.keys(), key=lambda k: self._ledger[k].timestamp)
            del self._ledger[oldest_key]
        return fact

    def get_material_unannounced_facts(self, awareness: OperatorAwarenessStateV22) -> List[EnhancedFactEntryV22]:
        now = time.time()
        result = []
        for f in self._ledger.values():
            if f.timestamp > f.expiration:
                continue
            if f.fact_id in awareness.known_fact_ids and f.delivery_status in [DeliveryStatus.PLAYED, DeliveryStatus.ACKNOWLEDGED]:
                continue
            if f.delivery_status == DeliveryStatus.ANNOUNCED and f.materiality >= 0.5:
                result.append(f)
        return sorted(result, key=lambda x: x.materiality * x.novelty, reverse=True)

    def mark_delivery_status(self, fact_ids: List[str], status: DeliveryStatus, awareness: OperatorAwarenessStateV22) -> None:
        for fid in fact_ids:
            if fid in self._ledger:
                self._ledger[fid].delivery_status = status
                if status == DeliveryStatus.ACKNOWLEDGED:
                    self._ledger[fid].acknowledged = True
                    awareness.known_fact_ids.add(fid)
                elif status == DeliveryStatus.PLAYED:
                    awareness.known_fact_ids.add(fid)


# ─────────────────────────────────────────────────────────────────────────────
# 3. NARRATIVE IDEMPOTENCY GATE (EVENT FINGERPRINTING)
# ─────────────────────────────────────────────────────────────────────────────

class NarrativeIdempotencyGate:
    """Mencegah pengulangan duplikat event dari NATS/WebSocket/Polling dengan SHA256 Fingerprint."""

    def __init__(self, window_seconds: float = 300.0):
        self.window_seconds = window_seconds
        self._fingerprints: Dict[str, float] = {}

    def compute_fingerprint(self, incident_id: str, fact_ids: List[str],
                             lifecycle: IncidentLifecycleState, evidence_hash: str, intent: str) -> str:
        sorted_facts = ",".join(sorted(fact_ids))
        raw = f"{incident_id}:{sorted_facts}:{lifecycle.value}:{evidence_hash}:{intent}"
        return hashlib.sha256(raw.encode("utf-8")).hexdigest()

    def check_and_register(self, fingerprint: str) -> bool:
        """Returns True jika event BARU (Unik), False jika DUPLIKAT."""
        now = time.time()
        expired = [k for k, t in self._fingerprints.items() if now - t > self.window_seconds]
        for k in expired:
            del self._fingerprints[k]

        if fingerprint in self._fingerprints:
            logger.info(f"[IdempotencyGate] 🔕 DUPLICATE EVENT DETECTED (Fingerprint: {fingerprint[:12]}...)")
            return False

        self._fingerprints[fingerprint] = now
        return True


# ─────────────────────────────────────────────────────────────────────────────
# 4. EVIDENCE BOUNDARY GUARD FOR GRAPHRAG
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class EvidenceBundleV22:
    incident_id: str
    primary_root_cause: str
    confidence: float
    evidence_ids: List[str]
    topology_node: str
    correlation_validated: bool


class EvidenceBoundaryGuardV22:
    """Policy Guard: confidence >= 0.85 AND min_evidence >= 2 AND correlation_validated = True."""

    def validate_claim(self, bundle: EvidenceBundleV22) -> Tuple[bool, str]:
        if bundle.confidence >= 0.85 and len(bundle.evidence_ids) >= 2 and bundle.correlation_validated:
            return True, f"Korelasi topologi terkonfirmasi mengarah ke {bundle.primary_root_cause}."
        else:
            return False, f"Saya menemukan indikasi hubungan dengan {bundle.primary_root_cause}, tetapi bukti belum cukup untuk menyimpulkan."


# ─────────────────────────────────────────────────────────────────────────────
# 5. VERSIONED NARRATIVE CONTRACT & SCHEMA VALIDATOR
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class VersionedNarrativeContract:
    contract_id: str
    contract_version: str = "3.0.0"
    policy_version: str = "2.2.0"
    schema_version: str = "5.1.0"
    evidence_policy_version: str = "EP-002"
    intent: str = "LIFECYCLE_UPDATE"
    incident_id: str = ""
    facts: List[str] = field(default_factory=list)
    allowed_claims: List[str] = field(default_factory=list)
    forbidden_claims: List[str] = field(default_factory=list)


class NarrativeContractValidatorV22:
    """Memvalidasi narasi LLM agar tidak memuat klaim terlarang."""

    def validate(self, generated_text: str, contract: VersionedNarrativeContract) -> Tuple[bool, str]:
        text_lower = generated_text.lower()
        for forbidden in contract.forbidden_claims:
            if forbidden.lower() in text_lower:
                logger.warning(f"[ContractValidator] REJECTED claim '{forbidden}' in text '{generated_text}'")
                safe_text = f"Senior, ada perkembangan pada insiden {contract.incident_id}. " + " ".join(contract.facts[:2])
                return False, safe_text
        return True, generated_text


# ─────────────────────────────────────────────────────────────────────────────
# 6. VOICE EVENT JOURNAL & INVARIANT VERIFIER (PLAYED != ACKNOWLEDGED)
# ─────────────────────────────────────────────────────────────────────────────

@dataclass
class DecisionTrace:
    lifecycle_state: str
    delta: float
    materiality: float
    novelty: float
    priority_score: float
    policy_version: str
    evidence_count: int
    decision: str


@dataclass
class VoiceEventJournalEntryV22:
    voice_event_id: str
    incident_id: str
    timestamp: float
    severity: str
    lifecycle_state: str
    facts_used: List[str]
    evidence_ids: List[str]
    narrative_intent: str
    priority_score: float
    decision: str
    narrative_text: str
    tts_profile: str
    contract_version: str
    policy_version: str
    decision_trace: DecisionTrace
    delivery_status: DeliveryStatus = DeliveryStatus.ANNOUNCED
    client_received: bool = False
    audio_playback_success: bool = False
    operator_acknowledged: bool = False  # INVARIANT: MUST REMAIN FALSE ON 'PLAYED'
