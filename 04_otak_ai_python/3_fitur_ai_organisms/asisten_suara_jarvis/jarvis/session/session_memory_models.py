"""Data models and enums for Multi-Turn Conversational Memory & Causal Evidence V3.6."""

import time
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional, Tuple


class ContextInvalidationType(str, Enum):
    HARD_RESET      = "HARD_RESET"       # "lupakan konteks", "clear context", "reset memory" -> Total reset
    TOPIC_RESET     = "TOPIC_RESET"      # "ganti topik" -> Reset active topic & focus, keep session awareness
    INCIDENT_DETACH = "INCIDENT_DETACH"  # Incident RESOLVED -> Detach active context, archive incident memory for V3.4
    DEVICE_SWITCH   = "DEVICE_SWITCH"    # Operator explicitly switched device -> archive previous device
    SESSION_CLOSE   = "SESSION_CLOSE"    # Session closed / TTL expired


@dataclass
class ReferenceBinding:
    entity: str
    source_turn_id: str
    resolution_method: str     # "LAST_MENTIONED_DEVICE" | "EXPLICIT_NAME" | "INCIDENT_CONTEXT"
    confidence: float          # 0.0 - 1.0
    timestamp: float = field(default_factory=time.time)
    incident_id: Optional[str] = None
    ambiguous_candidates: List[str] = field(default_factory=list)


@dataclass
class TurnRecordV31:
    turn_id: str
    timestamp: float
    speaker: str                 # "user" | "jarvis"
    raw_query: str
    resolved_query: str
    jarvis_answer: str
    reference_binding: Optional[ReferenceBinding] = None
    target_device: Optional[str] = None
    target_incident: Optional[str] = None
    target_site: Optional[str] = None
    intent: Optional[str] = None


@dataclass
class CompressedFactV32:
    fact: str
    source_turn_ids: List[str]
    source: str                          # "NOC_TELEMETRY" | "EVIDENCE_GUARD" | "OPERATOR_UTTERANCE"
    evidence_ids: List[str] = field(default_factory=list)
    confidence: float = 0.95


@dataclass
class MemoryDecisionEntry:
    decision: str                        # "DO_NOT_RESTART" | "APPROVE_REMEDIATION" | "MONITOR_ONLY"
    target: str                          # "Service X" | "PC-STORE-01"
    reason: str                          # "HITL_NOT_APPROVED" | "RISK_ACCEPTANCE"
    source_turn_ids: List[str]
    timestamp: float = field(default_factory=time.time)


@dataclass
class PendingCommitmentEntry:
    commitment: str                      # "monitor_cpu" | "verify_printer_spooler"
    target: str                          # "PC-STORE-01"
    status: str = "ACTIVE"               # "ACTIVE" | "COMPLETED" | "CANCELLED"
    created_turn_id: str = ""
    timestamp: float = field(default_factory=time.time)


@dataclass
class IncidentSignatureV34:
    device: str                          # "PC-STORE-01"
    service: str                         # "Telemetry Agent"
    symptom: str                         # "CPU_SPIKE"
    severity: str                        # "CRITICAL"
    topology_context: str                # "VLAN-20"
    remediation: str                     # "RESTART_AGENT"
    metric_pattern: str = "CPU_RAPID_SPIKE"        # "CPU_RAPID_SPIKE" | "GRADUAL_MEMORY_LEAK"
    failure_domain: str = "ENDPOINT_AGENT"         # "ENDPOINT_AGENT" | "PRINTER_SPOOLER" | "ROUTER_GATEWAY"
    lifecycle_path: str = "CONFIRMED->RECOVERING"  # "DETECTED->CONFIRMED->RECOVERING->VERIFIED"
    recurrence_class: str = "RECURRING"             # "ISOLATED" | "RECURRING" | "CYCLIC_PATTERN"


@dataclass
class OutcomeEffectivenessV34:
    incident_id: str
    action: str                                     # "RESTART_AGENT"
    before_metrics: Dict[str, float]                # {"cpu": 95.0}
    after_metrics: Dict[str, float]                 # {"cpu": 48.0}
    verification_status: str = "PASS"              # "PASS" | "FAIL"
    recovery_duration_seconds: float = 180.0
    recurrence_after_seconds: Optional[float] = 7200.0   # 2 jam kemudian
    immediate_effectiveness: str = "SUCCESS"        # "SUCCESS" | "FAILED"
    long_term_effectiveness: str = "FAILED_RECURRING"  # "SUCCESS" | "FAILED_RECURRING"


@dataclass
class WeightedSimilarityBreakdownV35:
    device_score: float = 0.0          # Weight 20%
    service_score: float = 0.0         # Weight 20%
    symptom_score: float = 0.0         # Weight 20%
    metric_pattern_score: float = 0.0  # Weight 15%
    failure_domain_score: float = 0.0  # Weight 15%
    topology_score: float = 0.0        # Weight 10%
    overall_weighted_score: float = 0.0

    def compute_overall(self) -> float:
        self.overall_weighted_score = (
            (self.device_score * 0.20) +
            (self.service_score * 0.20) +
            (self.symptom_score * 0.20) +
            (self.metric_pattern_score * 0.15) +
            (self.failure_domain_score * 0.15) +
            (self.topology_score * 0.10)
        )
        return self.overall_weighted_score


@dataclass
class RemediationLearningEvidenceV35:
    sample_count: int
    successful_immediate_count: int
    recurring_count: int
    verified_resolution_count: int
    immediate_success_rate: float
    recurrence_rate: float
    verified_resolution_rate: float
    observation_window_seconds: float
    evidence_ids: List[str]
    historical_incident_ids: List[str]
    confidence: float
    confidence_basis: str


@dataclass
class RemediationRecommendationRecordV35:
    recommendation_id: str
    incident_id: str
    candidate_action: str
    historical_matches: List[str]
    similarity_breakdown: WeightedSimilarityBreakdownV35
    learning_evidence: RemediationLearningEvidenceV35
    evidence_ids: List[str]
    confidence: float
    policy_version: str = "3.6.0"
    decision: str = "DISCOURAGE"          # "RECOMMEND" | "DISCOURAGE" | "INSUFFICIENT_EVIDENCE"
    narrative_reason: str = ""


@dataclass
class EvidenceSufficiencyV36:
    telemetry_before_available: bool = True
    action_timestamp_verified: bool = True
    telemetry_after_available: bool = True
    recovery_window_complete: bool = True
    recurrence_window_complete: bool = True
    confounder_scan_complete: bool = True
    evidence_count: int = 2
    sufficient_for_causal_assessment: bool = True


@dataclass
class CausalEvidenceScoreV36:
    incident_id: str
    action_evaluated: str
    temporal_relationship: str            # "STRONG" | "MODERATE" | "WEAK"
    recovery_persistence: str             # "STRONG" | "WEAK"
    recurrence_confirmed: bool            # True | False
    confounders_detected: List[str]       # ["NONE_DETECTED_WITHIN_OBSERVATION_WINDOW"]
    confounder_scan_scope: str            # "OBSERVATION_WINDOW_300S"
    counterfactual_confidence: str        # "LIMITED" | "MODERATE" | "HIGH"
    counterfactual_observation_available: bool # False
    evidence_count: int
    evidence_sufficiency: EvidenceSufficiencyV36
    causal_evidence_score: float          # 0.0 - 1.0
    causal_claim_level: str               # "NO_CLAIM" | "TEMPORAL_ASSOCIATION" | "CAUSAL_EVIDENCE_SUPPORTED"
    causal_explanation_narrative: str
    policy_version: str = "3.6.0"
    constitutional_invariants: Dict[str, bool] = field(default_factory=lambda: {
        "RULE-CAUSAL-001_temporal_association_is_not_causal_proof": True,
        "RULE-CAUSAL-002_counterfactual_confidence_is_not_authorization": True,
        "RULE-CAUSAL-003_insufficient_evidence_means_no_causal_claim": True,
        "RULE-CAUSAL-004_historical_outcome_is_not_current_noc_state": True,
        "RULE-CAUSAL-005_causal_evidence_is_not_root_cause_confirmation": True,
        "RULE-CAUSAL-006_causal_assessment_is_not_execution_permission": True
    })


@dataclass
class ArchivedIncidentEntryV34:
    incident_id: str
    signature: IncidentSignatureV34
    effectiveness: OutcomeEffectivenessV34
    resolved_at: float
    summary_topic: str
    facts: List[CompressedFactV32] = field(default_factory=list)


@dataclass
class MemorySnapshotV32:
    session_id: str
    active_device: Optional[str] = None
    active_incident: Optional[str] = None
    topic: Optional[str] = None
    operator_goal: str = "monitor_and_investigate"
    facts_confirmed: List[CompressedFactV32] = field(default_factory=list)
    facts_discussed: List[CompressedFactV32] = field(default_factory=list)
    decisions: List[MemoryDecisionEntry] = field(default_factory=list)
    actions: List[Dict[str, Any]] = field(default_factory=list)
    pending_commitments: List[PendingCommitmentEntry] = field(default_factory=list)
    unresolved_questions: List[str] = field(default_factory=list)
    watch_mode: bool = False
    last_turn_id: str = ""
    memory_version: str = "3.6.0"
    compacted_at: float = field(default_factory=time.time)


@dataclass
class SessionContextWindowV31:
    session_id: str
    last_mentioned_device: Optional[str] = None
    last_mentioned_incident: Optional[str] = None
    last_mentioned_site: Optional[str] = None
    active_topic: Optional[str] = None
    last_action_taken: Optional[str] = None
    last_intent: Optional[str] = None
    last_binding: Optional[ReferenceBinding] = None
    turns: List[TurnRecordV31] = field(default_factory=list)
    snapshot: Optional[MemorySnapshotV32] = None
    last_active_time: float = field(default_factory=time.time)
    ttl_seconds: float = 600.0   # 10 menit TTL
