"""Core query, evidence, cognitive state, and decision intelligence schemas."""

from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional


@dataclass
class IncidentQueryContract:
    query_id: str
    user_id: str
    user_role: str
    query_text: str
    site_location: Optional[str] = None
    telemetry_context: Dict[str, Any] = field(default_factory=dict)
    request_id: str = ""
    conversation_id: str = ""
    trace_id: str = ""
    session_id: str = ""


@dataclass
class EvidenceSummary:
    primary_evidence: str = "Telemetry"
    secondary_evidence: str = "Memory"
    ignored_sources: List[str] = field(default_factory=list)
    weight_map: Dict[str, float] = field(default_factory=dict)


@dataclass
class ConfidenceScorecard:
    overall_confidence: float = 0.95
    intent_confidence: float = 0.98
    tool_confidence: float = 0.95
    knowledge_confidence: float = 0.85
    level_label: str = "GREEN"  # GREEN, YELLOW, RED


@dataclass
class ConflictResolutionResult:
    has_conflict: bool = False
    resolved_value: Any = None
    authority_source: str = ""
    explanation: str = ""


@dataclass
class GoalPayload:
    active_goal: str = "Find RCA"
    previous_goal: str = ""
    goal_status: str = "IN_PROGRESS"


@dataclass
class DecisionTimelineEntry:
    timestamp: str
    step_name: str
    status: str
    details_ms: int = 0


@dataclass
class JarvisThinkingState:
    intent_stage: str = "COMPLETED"
    entity_stage: str = "COMPLETED"
    telemetry_stage: str = "COMPLETED"
    rag_stage: str = "COMPLETED"
    llm_stage: str = "COMPLETED"
    response_stage: str = "COMPLETED"


@dataclass
class AIConfidenceGauge:
    score_pct: int = 95
    color_indicator: str = "GREEN"


@dataclass
class LearningQueueDetail:
    pending_knowledge_count: int = 0
    pending_sop_count: int = 0
    memory_candidate_count: int = 0


# ── Senior Systems Engineer Intelligence Schemas (Tahap 2.12) ─────────────────

@dataclass
class RootCauseNode:
    node_id: str
    label: str
    target_component: str
    parent_node_id: Optional[str] = None


@dataclass
class RootCauseGraphPayload:
    root_cause_node_id: str
    explanation_chain: str
    nodes: List[Dict[str, Any]] = field(default_factory=list)
    edges: List[Dict[str, str]] = field(default_factory=list)


@dataclass
class EvidenceItem:
    source_name: str
    is_available: bool
    details: str


@dataclass
class EvidenceCollection:
    items: List[Dict[str, Any]] = field(default_factory=list)
    verified_sources_count: int = 0


@dataclass
class SystemSelfHealthBreakdown:
    ai_health: int = 98
    knowledge: int = 95
    telemetry: int = 99
    llm: int = 92
    memory: int = 96
    sandbox: int = 100
    overall_system_health: int = 97


@dataclass
class SelfReflectionReport:
    is_sufficient: bool = True
    sop_checked: bool = True
    telemetry_checked: bool = True
    confidence_adequate: bool = True
    needs_clarification: bool = False
    reflection_notes: str = ""


@dataclass
class ExplanationTrail:
    reasoning_steps: List[str] = field(default_factory=list)
    audit_summary: str = ""


@dataclass
class CapabilityMatrix:
    supported_capabilities: List[str] = field(default_factory=list)
    forbidden_actions: List[str] = field(default_factory=list)


@dataclass
class DailyOperationalJournal:
    date_str: str
    total_incidents: int = 0
    critical_incidents: int = 0
    new_sops_added: int = 0
    sandbox_simulations_run: int = 0
    ai_accuracy_pct: int = 97
    key_findings: List[str] = field(default_factory=list)
    recommendations: List[str] = field(default_factory=list)
    health_delta_pct: int = 8


# ── AI Decision Intelligence Schemas (Tahap 2.13.5) ───────────────────────────

@dataclass
class HypothesisItem:
    label: str
    probability_pct: int
    evidence_support: str


@dataclass
class HypothesisPayload:
    hypotheses: List[Dict[str, Any]] = field(default_factory=list)
    top_hypothesis: str = "Backup Job Contention"


@dataclass
class WeightedEvidencePayload:
    sandbox_weight_pct: int = 40
    netdata_weight_pct: int = 30
    agent_weight_pct: int = 15
    historical_weight_pct: int = 10
    llm_weight_pct: int = 5
    calculated_confidence_pct: int = 95


@dataclass
class SolutionCandidate:
    rank: int
    action_name: str
    confidence_pct: int
    risk_level: str  # LOW, MEDIUM, HIGH
    has_rollback: bool = True
    eta_seconds: int = 30


@dataclass
class RecommendationRankedList:
    candidates: List[Dict[str, Any]] = field(default_factory=list)
    primary_recommendation: str = ""


@dataclass
class DecisionMemoryEntry:
    incident_id: str
    decision_action: str
    reasoning: str
    sandbox_result: str
    confidence_pct: int
    outcome: str  # SUCCESS, FAILED, PENDING


@dataclass
class FailureKnowledgeEntry:
    action_name: str
    result: str  # FAILED
    reason: str
    confidence_impact_pct: int


@dataclass
class OutcomeTrackingResult:
    incident_id: str
    action_name: str
    outcome: str
    recorded_at: str

