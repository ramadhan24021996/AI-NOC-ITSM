"""AI NOC review protocol, capability health, and top-level IncidentResponseContract schemas."""

from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional

from shared.enums import ExecutionTrack

from .schemas_core import (
    AIConfidenceGauge,
    CapabilityMatrix,
    ConfidenceScorecard,
    ConflictResolutionResult,
    DailyOperationalJournal,
    EvidenceCollection,
    EvidenceSummary,
    ExplanationTrail,
    GoalPayload,
    HypothesisPayload,
    JarvisThinkingState,
    LearningQueueDetail,
    RecommendationRankedList,
    RootCauseGraphPayload,
    SelfReflectionReport,
    SystemSelfHealthBreakdown,
    WeightedEvidencePayload,
)
from .schemas_governance import (
    AICapabilityVersionInfo,
    AIExperienceRecord,
    AIGovernanceDashboardPayload,
    ArbitrationResult,
    CalibratedConfidenceScorecard,
    ContinuousImprovementPlan,
    CrossValidationMatrix,
    DecisionCriticReport,
    DecisionDriftReport,
    DigitalTwinState,
    ExplainabilityDecisionTimeline,
    KnowledgeLineageChain,
    MissionPriorityQueue,
    MultiAgentSessionPayload,
    MultiLLMConsensusResult,
    OperationalKnowledgeGraphPayload,
    OperationalWorkflowPlan,
    RecoveryTreePlan,
    RuntimePolicyConfig,
    SOPComplianceReport,
)


@dataclass
class AINOCReviewContract:
    incident_id: str
    hypothesis: List[str] = field(default_factory=list)
    evidence: List[str] = field(default_factory=list)
    missing_evidence: List[str] = field(default_factory=list)
    policy_result: Dict[str, Any] = field(default_factory=dict)
    sandbox_result: Dict[str, Any] = field(default_factory=dict)
    recommended_actions: List[str] = field(default_factory=list)
    ai_noc_confidence: float = 0.96
    review_required: bool = False


@dataclass
class AIReviewProtocolReport:
    evidence_review_pass: bool = True
    policy_review_pass: bool = True
    sop_freshness_review_pass: bool = True
    historical_memory_review_pass: bool = True
    sandbox_review_pass: bool = True
    llm_peer_review_pass: bool = True
    overall_protocol_verdict: str = "APPROVED"


@dataclass
class ReviewConfidenceDivergence:
    ai_noc_confidence_pct: int = 96
    jarvis_review_confidence_pct: int = 91
    divergence_delta_pct: int = 5
    audit_status: str = "ACCEPT"  # ACCEPT, REVIEW_REQUIRED


@dataclass
class AuditRejectionFeedback:
    is_rejected: bool = False
    rejection_reason: str = ""
    required_remediation: List[str] = field(default_factory=list)


# ── Closed-Loop AI Review & Quality Gate Schemas (Tahap 2.18) ────────────────

@dataclass
class IterativeReviewIteration:
    round_number: int
    status: str  # PASS, FAIL
    failed_dimensions: List[str] = field(default_factory=list)
    technical_questions: List[str] = field(default_factory=list)
    remediation_recommendation: str = ""


@dataclass
class ReviewAuditTrailRecord:
    session_id: str
    total_rounds: int
    iterations: List[IterativeReviewIteration] = field(default_factory=list)
    final_verdict: str = "APPROVED"


@dataclass
class JarvisTechnicalQuestionPayload:
    technical_questions: List[str] = field(default_factory=list)
    context_explanation: str = ""


@dataclass
class AINOCPerformanceScorecard:
    evidence_score: int = 98
    policy_score: int = 100
    historical_score: int = 72
    sandbox_score: int = 100
    knowledge_score: int = 94
    peer_consensus_score: int = 95
    final_overall_score: int = 92


@dataclass
class RecommendationDiffRow:
    dimension: str
    ai_noc_proposal: str
    jarvis_recommendation: str


@dataclass
class RecommendationDiffTable:
    rows: List[RecommendationDiffRow] = field(default_factory=list)
    selected_winner: str = "Jarvis Recommendation (Throttle Backup)"


@dataclass
class OperatorFeedbackLearningCandidate:
    session_id: str
    chosen_option: str
    operator_reason_category: str
    staging_file_created: str


# ── Ultimate Production Operational Intelligence Schemas (Tahap 2.20) ─────────

@dataclass
class RuntimeCapabilityHealthStatus:
    capabilities_health: Dict[str, str] = field(default_factory=dict)
    all_critical_capabilities_ready: bool = True


@dataclass
class GranularConfidenceExplanation:
    overall_confidence_pct: int = 92
    signal_scores: Dict[str, int] = field(default_factory=dict)
    degradation_reason: str = "Confidence lowered because PostgreSQL Log is unavailable."


@dataclass
class SystemResourceAwareState:
    host_ram_usage_pct: int = 95
    host_cpu_usage_pct: int = 92
    queue_length: int = 37
    active_mode: str = "RESOURCE_CONSTRAINED_LIGHT_MODEL"
    use_cache: bool = True


@dataclass
class SLABusinessImpactReport:
    impacted_users_count: int = 120
    stopped_pos_terminals_count: int = 3
    estimated_revenue_loss_usd: float = 450.0
    sla_risk_level: str = "HIGH (99.9% At Risk)"


@dataclass
class ToolExecutionSequencePayload:
    execution_order: List[Dict[str, Any]] = field(default_factory=list)
    estimated_total_time_seconds: int = 31


@dataclass
class IncidentSimilarityGraphPayload:
    similar_incidents: List[str] = field(default_factory=list)
    key_differences_explanation: str = "INC-102 & INC-85: Backup lock contention. Difference: INC-12 was caused by disk storage full."


@dataclass
class AutonomousRollbackAdvice:
    rollback_recommended: bool = True
    rollback_target: str = "v14.2 Container Image Snapshot"
    estimated_success_pct: int = 97
    estimated_downtime_seconds: int = 30


@dataclass
class MultiAgentSystemHealthPayload:
    ai_noc_status: str = "HEALTHY (1.2s Latency | 96% Consensus)"
    jarvis_status: str = "HEALTHY (0.8s Latency | 94% Review Accuracy)"


# ── P3: Structured Action Context for JARVIS Execution Feedback ───────────────

@dataclass
class StructuredActionContext:
    """
    Konteks eksekusi terstruktur yang dikembalikan bersama setiap respons JARVIS.
    Memungkinkan JARVIS memberikan feedback akurat ke operator tentang apa yang terjadi.
    """
    # Intent hasil klasifikasi
    detected_intent: str = "query"            # QUERY | REMEDIATE | HITL | REMOTE | CHAT | ISSUE
    intent_confidence: float = 0.0

    # Action execution status
    action_taken: Optional[str] = None        # e.g. RESTART_PRINT_SPOOLER, LAUNCH_VNC
    execution_status: Optional[str] = None    # SUCCESS | FAILED | PENDING | CANCELLED | HITL_QUEUED

    # HITL fields
    hitl_queue_id: Optional[str] = None       # Populated jika aksi masuk HITL queue
    requires_hitl_approval: bool = False

    # Safety gate fields
    risk_level: Optional[str] = None          # LOW | MEDIUM | HIGH | CRITICAL
    risk_score: Optional[float] = None
    blast_radius: Optional[int] = None
    policy_effect: Optional[str] = None       # AUTO_EXECUTE | REQUIRE_APPROVAL | FORCE_HITL

    # Follow-up context
    requires_followup: bool = False
    followup_message: str = ""

    # NOC Bridge data (raw response dari dashboard API)
    noc_bridge_data: Optional[Dict[str, Any]] = None

    # Remote session (untuk intent REMOTE)
    remote_session_id: Optional[str] = None
    remote_tool: Optional[str] = None
    remote_host: Optional[str] = None

    # Panel navigation (untuk intent NAVIGATE_PANEL)
    target_panel: Optional[str] = None        # e.g. "incidents", "fleet", "ai-panel", "logs", "sla"




@dataclass
class IncidentResponseContract:
    query_id: str
    execution_track: ExecutionTrack
    answer_text: str
    evidence_score: float
    citations: List[Dict[str, str]] = field(default_factory=list)
    requires_hitl: bool = False
    request_id: str = ""
    trace_id: str = ""
    processing_ms: int = 0
    # ── P3: Structured Execution Context (JARVIS Feedback Loop) ──────────────
    action_context: Optional[StructuredActionContext] = None
    # ── Cognitive Layer Payload Additions ────────────────────────────────────
    cognitive_state: Optional[Dict[str, Any]] = None
    evidence_summary: Optional[EvidenceSummary] = None
    confidence_scorecard: Optional[ConfidenceScorecard] = None
    conflict_resolution: Optional[ConflictResolutionResult] = None
    goal_payload: Optional[GoalPayload] = None
    jarvis_thinking: Optional[JarvisThinkingState] = None
    ai_confidence_gauge: Optional[AIConfidenceGauge] = None
    learning_queue: Optional[LearningQueueDetail] = None
    decision_timeline: List[Dict[str, Any]] = field(default_factory=list)
    # ── Senior Systems Engineer Operational Intelligence ─────────────────────
    root_cause_graph: Optional[RootCauseGraphPayload] = None
    evidence_collection: Optional[EvidenceCollection] = None
    self_health_breakdown: Optional[SystemSelfHealthBreakdown] = None
    self_reflection: Optional[SelfReflectionReport] = None
    explanation_trail: Optional[ExplanationTrail] = None
    capabilities: Optional[CapabilityMatrix] = None
    daily_journal: Optional[DailyOperationalJournal] = None
    # ── AI Decision Intelligence Payload Additions (Tahap 2.13.5) ─────────────
    hypothesis_payload: Optional[HypothesisPayload] = None
    weighted_evidence: Optional[WeightedEvidencePayload] = None
    ranked_recommendations: Optional[RecommendationRankedList] = None
    decision_memory: Optional[List[Dict[str, Any]]] = None
    failure_warnings: Optional[List[Dict[str, Any]]] = None
    # ── AI Decision Governance Payload Additions (Tahap 2.13.6) ───────────────
    decision_critic: Optional[DecisionCriticReport] = None
    cross_validation: Optional[CrossValidationMatrix] = None
    sop_compliance: Optional[SOPComplianceReport] = None
    multi_llm_consensus: Optional[MultiLLMConsensusResult] = None
    decision_drift: Optional[DecisionDriftReport] = None
    calibrated_confidence: Optional[CalibratedConfidenceScorecard] = None
    # ── Autonomous Platform Payload Additions (Tahap 2.14) ────────────────────
    digital_twin_state: Optional[DigitalTwinState] = None
    mission_queue: Optional[MissionPriorityQueue] = None
    multi_agent_dialogue: Optional[MultiAgentSessionPayload] = None
    workflow_plan: Optional[OperationalWorkflowPlan] = None
    knowledge_graph: Optional[OperationalKnowledgeGraphPayload] = None
    experience_record: Optional[AIExperienceRecord] = None
    improvement_plan: Optional[ContinuousImprovementPlan] = None
    # ── Enterprise Operational Governance Additions (Tahap 2.16) ──────────────
    ai_governance_dashboard: Optional[AIGovernanceDashboardPayload] = None
    runtime_policy: Optional[RuntimePolicyConfig] = None
    arbitration_result: Optional[ArbitrationResult] = None
    explainability_timeline: Optional[ExplainabilityDecisionTimeline] = None
    capability_version: Optional[AICapabilityVersionInfo] = None
    knowledge_lineage: Optional[KnowledgeLineageChain] = None
    recovery_tree: Optional[RecoveryTreePlan] = None
    # ── AI NOC ↔ Jarvis Review Protocol Additions (Tahap 2.17) ────────────────
    review_contract: Optional[AINOCReviewContract] = None
    review_protocol: Optional[AIReviewProtocolReport] = None
    confidence_divergence: Optional[ReviewConfidenceDivergence] = None
    rejection_feedback: Optional[AuditRejectionFeedback] = None
    # ── Closed-Loop Review Additions (Tahap 2.18) ─────────────────────────────
    closed_loop_audit_trail: Optional[ReviewAuditTrailRecord] = None
    technical_questions: Optional[JarvisTechnicalQuestionPayload] = None
    ai_noc_scorecard: Optional[AINOCPerformanceScorecard] = None
    recommendation_diff: Optional[RecommendationDiffTable] = None
    # ── Ultimate Operational Intelligence Additions (Tahap 2.20) ───────────────
    capability_health: Optional[RuntimeCapabilityHealthStatus] = None
    granular_confidence: Optional[GranularConfidenceExplanation] = None
    resource_state: Optional[SystemResourceAwareState] = None
    business_impact: Optional[SLABusinessImpactReport] = None
    tool_sequence: Optional[ToolExecutionSequencePayload] = None
    similarity_graph: Optional[IncidentSimilarityGraphPayload] = None
    rollback_advice: Optional[AutonomousRollbackAdvice] = None
    multi_agent_health: Optional[MultiAgentSystemHealthPayload] = None
