"""
SERVER.integration.gateway — NOC Integration Gateway
======================================================
Tahap 2.5, 2.9, 2.10, 2.12, 2.13.5, 2.13.6, 2.14, 2.16, 2.17, 2.18, & 2.20 — Enterprise AI Operations Platform Gateway

Implementasi konkret UnifiedGateway untuk AI NOC Platform dengan Ultimate Operational Intelligence, Business Impact & System Health Engine.
"""
import logging
import time
import uuid
from typing import Any, Dict, List, Optional

from contracts.schemas import IncidentQueryContract, IncidentResponseContract
from shared.enums import ExecutionTrack
from health.health_engine import OperationalHealthEngine
from integration.gateway.providers.deepseek_provider import DeepSeekProvider
from integration.gateway.providers.gemini_provider import GeminiProvider
from integration.gateway.providers.groq_provider import GroqProvider
from integration.gateway.providers.ollama_provider import OllamaProvider
from integration.gateway.unified_gateway import UnifiedGateway
from memory.reviewer.memory_review_engine import MemoryReviewEngine
from memory.staging_manager import MemoryStagingManager
from orchestrator.autonomous.continuous_improvement import ContinuousImprovementEngine
from orchestrator.autonomous.digital_twin_builder import DigitalTwinBuilder
from orchestrator.autonomous.experience_engine import AIExperienceEngine
from orchestrator.autonomous.memory_graph import MemoryGraphIndex
from orchestrator.autonomous.mission_manager import MissionManager
from orchestrator.autonomous.multi_agent_collaboration import MultiAgentCollaborationEngine
from orchestrator.autonomous.operational_knowledge_graph import OperationalKnowledgeGraphBuilder
from orchestrator.autonomous.resource_manager import ResourceManager
from orchestrator.autonomous.task_scheduler import TaskSchedulerManager
from orchestrator.autonomous.workflow_planner import WorkflowPlanner
from orchestrator.closed_loop.ai_noc_scorecard import AINOCScorecardEngine
from orchestrator.closed_loop.closed_loop_review import ClosedLoopReviewEngine
from orchestrator.closed_loop.human_learning_feedback import HumanLearningFeedbackEngine
from orchestrator.closed_loop.jarvis_technical_questions import JarvisTechnicalQuestionGenerator
from orchestrator.closed_loop.recommendation_diff_engine import RecommendationDiffEngine
from orchestrator.closed_loop.review_audit_trail import ReviewAuditTrailTracker
from orchestrator.cognitive.capability_registry import CapabilityRegistry
from orchestrator.cognitive.decision_engine import CognitiveDecisionEngine
from orchestrator.cognitive.evidence_collector import EvidenceCollector
from orchestrator.cognitive.explanation_engine import ExplanationEngine
from orchestrator.cognitive.operational_journal import AIOperationalJournalManager
from orchestrator.cognitive.response_strategy import ResponseStrategyManager
from orchestrator.cognitive.response_validator import ResponseValidator
from orchestrator.cognitive.root_cause_graph import RootCauseGraphBuilder
from orchestrator.cognitive.self_reflection import SelfReflectionEngine
from orchestrator.decision_intelligence.continuous_investigation import ContinuousInvestigationEngine
from orchestrator.decision_intelligence.decision_memory import DecisionMemoryManager
from orchestrator.decision_intelligence.evidence_weighter import EvidenceWeightEngine
from orchestrator.decision_intelligence.failure_knowledge import FailureKnowledgeTracker
from orchestrator.decision_intelligence.hypothesis_engine import HypothesisEngine
from orchestrator.decision_intelligence.outcome_tracker import OutcomeTracker
from orchestrator.decision_intelligence.recommendation_ranker import RecommendationRanker
from orchestrator.decision_intelligence.solution_comparator import SolutionComparator
from orchestrator.decision_intelligence.solution_validator import SolutionValidator
from orchestrator.enterprise_governance.ai_governance_dashboard import AIGovernanceDashboardBuilder
from orchestrator.enterprise_governance.capability_versioning import AICapabilityVersioning
from orchestrator.enterprise_governance.cost_optimizer import CostOptimizerRouter
from orchestrator.enterprise_governance.digital_twin_replay import DigitalTwinReplayEngine
from orchestrator.enterprise_governance.explainability_timeline import ExplainabilityTimelineBuilder
from orchestrator.enterprise_governance.knowledge_lineage import KnowledgeLineageTracker
from orchestrator.enterprise_governance.multi_agent_arbitration import MultiAgentArbitrationEngine
from orchestrator.enterprise_governance.operational_metrics import OperationalMetricsCollector
from orchestrator.enterprise_governance.recovery_tree_planner import RecoveryTreePlanner
from orchestrator.enterprise_governance.runtime_policy_engine import RuntimePolicyEngine
from orchestrator.governance.confidence_calibrator import ConfidenceCalibrationEngine
from orchestrator.governance.cross_validator import CrossValidationEngine
from orchestrator.governance.decision_critic import DecisionCriticEngine
from orchestrator.governance.decision_drift import DecisionDriftDetector
from orchestrator.governance.human_override_learning import HumanOverrideLearningEngine
from orchestrator.governance.multi_llm_consensus import MultiLLMConsensusEngine
from orchestrator.governance.recommendation_reviewer import RecommendationReviewer
from orchestrator.governance.sop_compliance import SOPComplianceEngine
from orchestrator.operational_intelligence.autonomous_rollback_advisor import AutonomousRollbackAdvisor
from orchestrator.operational_intelligence.granular_confidence_explainer import GranularConfidenceExplainer
from orchestrator.operational_intelligence.incident_similarity_graph import IncidentSimilarityGraphBuilder
from orchestrator.operational_intelligence.multi_agent_health import MultiAgentHealthMonitor
from orchestrator.operational_intelligence.resource_aware_decision import ResourceAwareDecisionEngine
from orchestrator.operational_intelligence.runtime_capability_health import RuntimeCapabilityHealthRegistry
from orchestrator.operational_intelligence.sla_business_impact import SLABusinessImpactEngine
from orchestrator.operational_intelligence.tool_sequence_optimizer import ToolSequenceOptimizer
from orchestrator.protocol.ai_review_protocol import AIReviewProtocolEngine
from orchestrator.protocol.audit_rejection_loop import AuditRejectionLoopManager
from orchestrator.protocol.confidence_divergence import ReviewConfidenceDivergenceEvaluator
from orchestrator.protocol.review_contract import AINOCReviewContractValidator

logger = logging.getLogger("integration.gateway.noc")



class GatewayInitMixin:
    """Initializes gateway providers, cognitive, protocol, and governance sub-engines."""

    def __init__(
        self,
        coordinator=None,
        cognitive_engine: Optional[CognitiveDecisionEngine] = None,
        response_validator: Optional[ResponseValidator] = None,
        strategy_manager: Optional[ResponseStrategyManager] = None,
        staging_manager: Optional[MemoryStagingManager] = None,
        review_engine: Optional[MemoryReviewEngine] = None,
    ):
        self._coordinator = coordinator
        self._cognitive_engine = cognitive_engine or CognitiveDecisionEngine()
        self._response_validator = response_validator or ResponseValidator()
        self._strategy_manager = strategy_manager or ResponseStrategyManager()
        self._staging_manager = staging_manager or MemoryStagingManager()
        self._review_engine = review_engine or MemoryReviewEngine(staging_manager=self._staging_manager)

        # Multi-LLM Providers (Sprint P)
        self.deepseek_provider = DeepSeekProvider()
        self.groq_provider = GroqProvider()
        self.gemini_provider = GeminiProvider()
        self.ollama_provider = OllamaProvider()

        # Operational Intelligence Suite (Tahap 2.12)
        self._evidence_collector = EvidenceCollector()
        self._rca_graph_builder = RootCauseGraphBuilder()
        self._self_reflection_engine = SelfReflectionEngine()
        self._explanation_engine = ExplanationEngine()
        self._capability_registry = CapabilityRegistry()
        self._journal_manager = AIOperationalJournalManager()
        self._health_engine = OperationalHealthEngine()

        # AI Decision Intelligence Suite (Tahap 2.13.5)
        self._hypothesis_engine = HypothesisEngine()
        self._evidence_weighter = EvidenceWeightEngine()
        self._solution_comparator = SolutionComparator()
        self._solution_validator = SolutionValidator()
        self._recommendation_ranker = RecommendationRanker()
        self._decision_memory = DecisionMemoryManager()
        self._failure_tracker = FailureKnowledgeTracker()
        self._outcome_tracker = OutcomeTracker(
            decision_memory=self._decision_memory,
            failure_tracker=self._failure_tracker,
        )
        self._continuous_investigation = ContinuousInvestigationEngine()

        # AI Decision Governance Suite (Tahap 2.13.6)
        self._decision_critic = DecisionCriticEngine()
        self._cross_validator = CrossValidationEngine()
        self._sop_compliance = SOPComplianceEngine()
        self._multi_llm_consensus = MultiLLMConsensusEngine()
        self._recommendation_reviewer = RecommendationReviewer()
        self._decision_drift = DecisionDriftDetector()
        self._human_override_engine = HumanOverrideLearningEngine(staging_manager=self._staging_manager)
        self._confidence_calibrator = ConfidenceCalibrationEngine()

        # Autonomous AI Operations Platform Suite (Tahap 2.14)
        self._mission_manager = MissionManager()
        self._resource_manager = ResourceManager()
        self._workflow_planner = WorkflowPlanner()
        self._multi_agent_engine = MultiAgentCollaborationEngine()
        self._op_kg_builder = OperationalKnowledgeGraphBuilder()
        self._memory_graph = MemoryGraphIndex()
        self._experience_engine = AIExperienceEngine()
        self._improvement_engine = ContinuousImprovementEngine()
        self._digital_twin_builder = DigitalTwinBuilder()
        self._task_scheduler = TaskSchedulerManager()

        # Enterprise Operational Governance Suite (Tahap 2.16)
        self._runtime_policy_engine = RuntimePolicyEngine()
        self._explainability_timeline_builder = ExplainabilityTimelineBuilder()
        self._capability_versioning = AICapabilityVersioning()
        self._operational_metrics_collector = OperationalMetricsCollector()
        self._multi_agent_arbitration = MultiAgentArbitrationEngine()
        self._knowledge_lineage = KnowledgeLineageTracker()
        self._cost_optimizer = CostOptimizerRouter()
        self._recovery_tree_planner = RecoveryTreePlanner()
        self._digital_twin_replay = DigitalTwinReplayEngine()
        self._ai_governance_dashboard_builder = AIGovernanceDashboardBuilder()

        # AI NOC ↔ Jarvis Review Protocol & Audit Engine (Tahap 2.17)
        self._contract_validator = AINOCReviewContractValidator()
        self._review_protocol_engine = AIReviewProtocolEngine()
        self._confidence_divergence_evaluator = ReviewConfidenceDivergenceEvaluator()
        self._audit_rejection_manager = AuditRejectionLoopManager()

        # Closed-Loop AI Review & Operational Quality Gate Suite (Tahap 2.18)
        self._closed_loop_review_engine = ClosedLoopReviewEngine(
            contract_validator=self._contract_validator,
            protocol_engine=self._review_protocol_engine,
            divergence_evaluator=self._confidence_divergence_evaluator,
            rejection_manager=self._audit_rejection_manager,
        )
        self._audit_trail_tracker = ReviewAuditTrailTracker()
        self._technical_question_generator = JarvisTechnicalQuestionGenerator()
        self._ai_noc_scorecard_engine = AINOCScorecardEngine()
        self._recommendation_diff_engine = RecommendationDiffEngine()
        self._human_feedback_engine = HumanLearningFeedbackEngine(staging_manager=self._staging_manager)

        # Ultimate Production Operational Intelligence Suite (Tahap 2.20)
        self._runtime_cap_health_registry = RuntimeCapabilityHealthRegistry()
        self._granular_confidence_explainer = GranularConfidenceExplainer()
        self._resource_aware_engine = ResourceAwareDecisionEngine()
        self._sla_business_impact_engine = SLABusinessImpactEngine()
        self._tool_sequence_optimizer = ToolSequenceOptimizer()
        self._similarity_graph_builder = IncidentSimilarityGraphBuilder()
        self._rollback_advisor = AutonomousRollbackAdvisor()
        self._multi_agent_health_monitor = MultiAgentHealthMonitor()

    @classmethod
    def from_container(cls, container) -> "NOCIntegrationGateway":
        from orchestrator.coordinator.noc_execution_coordinator import NOCExecutionCoordinator
        try:
            coordinator = container.resolve(NOCExecutionCoordinator)
        except (KeyError, Exception):
            coordinator = NOCExecutionCoordinator.from_container(container)

        cognitive_engine = None
        try:
            cognitive_engine = container.resolve(CognitiveDecisionEngine)
        except (KeyError, Exception):
            cognitive_engine = CognitiveDecisionEngine()

        return cls(coordinator=coordinator, cognitive_engine=cognitive_engine)
