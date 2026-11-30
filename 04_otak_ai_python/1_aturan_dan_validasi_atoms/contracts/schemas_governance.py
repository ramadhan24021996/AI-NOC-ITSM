"""Governance, consensus, digital twin, and operational metrics schemas."""

from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional


@dataclass
class DecisionCriticReport:
    evidence_quality_pct: int = 94
    reasoning_quality_pct: int = 89
    safety_score_pct: int = 100
    risk_level: str = "LOW"
    need_more_evidence: bool = False
    critic_verdict: str = "APPROVED"


@dataclass
class CrossValidationMatrix:
    sources_checked: List[str] = field(default_factory=list)
    consensus_pct: int = 97
    has_conflict: bool = False
    validation_status: str = "VERIFIED"


@dataclass
class SOPComplianceReport:
    recovery_sop_compliance_pct: int = 95
    security_sop_compliance_pct: int = 100
    backup_sop_compliance_pct: int = 65
    has_deviation: bool = False
    deviation_reason: str = ""


@dataclass
class MultiLLMConsensusResult:
    gemini_vote: str = "Stop Backup Job"
    deepseek_vote: str = "Stop Backup Job"
    grok_vote: str = "Memory Leak Recovery"
    winning_consensus: str = "Stop Backup Job"
    consensus_confidence_pct: int = 92


@dataclass
class DecisionDriftReport:
    action_name: str = "Restart PostgreSQL Container"
    historical_success_pct: int = 93
    current_success_pct: int = 48
    drift_detected: bool = True
    action_recommendation: str = "Downgraded recommendation ranking due to drift"


@dataclass
class HumanOverrideLearningEntry:
    incident_id: str
    chosen_option: str
    default_ai_option: str
    override_reason: str
    staging_file_created: str


@dataclass
class CalibratedConfidenceScorecard:
    netdata_signal_score: int = 100
    sandbox_signal_score: int = 100
    history_signal_score: int = 95
    knowledge_signal_score: int = 90
    llm_signal_score: int = 70
    calibrated_final_score: int = 91


# ── Autonomous Platform & Multi-Agent Schemas (Tahap 2.14) ────────────────────

@dataclass
class MissionPriorityQueue:
    p1_active_incidents: List[str] = field(default_factory=list)
    p2_deferred_tasks: List[str] = field(default_factory=list)
    active_mission: str = "Investigate P1 Core Outage"


@dataclass
class LLMResourceStatus:
    active_provider: str = "Gemini 1.5 Pro"
    backup_provider: str = "DeepSeek V3"
    provider_health: Dict[str, str] = field(default_factory=dict)


@dataclass
class OperationalWorkflowPlan:
    plan_title: str
    target_component: str
    steps: List[Dict[str, Any]] = field(default_factory=list)
    rollback_plan: str = ""


@dataclass
class MultiAgentDialogueTurn:
    speaker: str  # AI NOC, Jarvis
    message: str
    evidence_tag: str = ""


@dataclass
class MultiAgentSessionPayload:
    dialogue_turns: List[MultiAgentDialogueTurn] = field(default_factory=list)
    peer_agreement_pct: int = 96
    peer_verdict: str = "VERIFIED"


@dataclass
class OperationalKnowledgeGraphPayload:
    nodes: List[Dict[str, Any]] = field(default_factory=list)
    relations: List[Dict[str, str]] = field(default_factory=list)


@dataclass
class MemoryGraphIndexPayload:
    indexed_links_count: int = 14
    top_connected_sop: str = "Oracle RAC Recovery SOP v3.2"


@dataclass
class AIExperienceRecord:
    matched_incidents_count: int = 5
    successful_outcomes_count: int = 4
    key_experience_lesson: str = "Throttle backup succeeded 4x; restart PG succeeded 1x"


@dataclass
class ContinuousImprovementPlan:
    weekly_accuracy_pct: int = 82
    target_learning_area: str = "Oracle RAC Maintenance"
    generated_learning_plan: List[str] = field(default_factory=list)


@dataclass
class DigitalTwinState:
    current_goal: str = "Recovery Execution"
    current_hypothesis: str = "Backup Job Contention"
    evidence_gauge_pct: int = 95
    confidence_pct: int = 92
    running_tasks_count: int = 4
    active_loop: bool = True
    sandbox_status: str = "COMPLETED"
    primary_recommendation: str = "Stop Backup Job"


# ── Enterprise Operational Governance Schemas (Tahap 2.16) ───────────────────

@dataclass
class RuntimePolicyConfig:
    autonomous_execution_low: bool = True
    autonomous_execution_med: bool = False
    autonomous_execution_high: bool = False
    maintenance_window_start: str = "22:00"
    maintenance_window_end: str = "04:00"
    approval_restart_db_required: bool = True
    max_parallel_investigation: int = 5


@dataclass
class ExplainabilityDecisionTimeline:
    steps: List[Dict[str, Any]] = field(default_factory=list)
    total_timeline_ms: int = 420


@dataclass
class AICapabilityVersionInfo:
    jarvis_version: str = "3.2.1"
    knowledge_date: str = "2026-08-05"
    sop_count: int = 2153
    active_llm: str = "Gemini 2.x"
    reasoning_engine_ver: str = "v14"
    decision_engine_ver: str = "v8"


@dataclass
class OperationalMetricsReport:
    avg_rag_time_ms: int = 45
    avg_llm_time_ms: int = 380
    sandbox_exec_time_ms: int = 120
    fallback_count: int = 0
    timeout_count: int = 0
    hallucination_count: int = 0
    human_override_count: int = 1
    recommendation_success_rate_pct: int = 97


@dataclass
class ArbitrationResult:
    has_disagreement: bool = True
    ai_noc_claim: str = "Backup Job"
    jarvis_claim: str = "Memory Leak"
    evidence_requested: List[str] = field(default_factory=list)
    arbitrated_decision: str = "Requesting PostgreSQL Log, Lock Table, and Disk Queue before final decision"


@dataclass
class KnowledgeLineageChain:
    sop_id: str
    original_author: str = "Oracle Vendor Doc v4"
    modified_by: str = "Rama (Operator)"
    reviewed_by: str = "Supervisor ITSM"
    approved_status: str = "APPROVED"
    incidents_applied_count: int = 24
    historical_accuracy_pct: int = 96


@dataclass
class RecoveryTreePlan:
    primary_branch: str = "Throttle Backup Job"
    fallback_branch_1: str = "Kill Long-running Query"
    fallback_branch_2: str = "Restart Container Service"
    emergency_branch: str = "Rollback Container Deployment"


@dataclass
class AIGovernanceDashboardPayload:
    ai_health_pct: int = 98
    knowledge_health_pct: int = 97
    memory_health_pct: int = 99
    hallucination_count: int = 0
    pending_review_count: int = 12
    learning_queue_count: int = 4
    trust_score_pct: int = 96
    runtime_policy_status: str = "ACTIVE"
    decision_drift_level: str = "LOW"
    active_llm_model: str = "Gemini 2.x"
    average_latency_ms: int = 420

