"""Facade and session memory manager for Multi-Turn Conversational Memory V3.6."""

import logging
import time
from typing import Any, Dict, List, Optional, Tuple

from .session_causal_learning import (
    ArchivedIncidentMemoryStoreV34,
    CausalEvidenceCounterfactualEngineV36,
    HistoricalOutcomeEngineV34,
    RemediationEffectivenessLearnerV35,
)
from .session_context_graph import (
    AnaphoraResolverV31,
    ConversationMemoryCompactorV32,
    CrossContextOperationalMemoryGraph,
)
from .session_memory_models import (
    ArchivedIncidentEntryV34,
    CausalEvidenceScoreV36,
    CompressedFactV32,
    ContextInvalidationType,
    EvidenceSufficiencyV36,
    IncidentSignatureV34,
    MemoryDecisionEntry,
    MemorySnapshotV32,
    OutcomeEffectivenessV34,
    PendingCommitmentEntry,
    ReferenceBinding,
    RemediationLearningEvidenceV35,
    RemediationRecommendationRecordV35,
    SessionContextWindowV31,
    TurnRecordV31,
    WeightedSimilarityBreakdownV35,
)

logger = logging.getLogger("jarvis.session.multi_turn_memory_v36")


class MultiTurnSessionMemoryManagerV31:
    """Manajer Sesi Percakapan Multi-Turn V3.6 dengan Causal Evidence Engine."""

    def __init__(self, max_turns_per_session: int = 10, default_ttl_seconds: float = 600.0):
        self.max_turns = max_turns_per_session
        self.default_ttl = default_ttl_seconds
        self._sessions: Dict[str, SessionContextWindowV31] = {}
        self.resolver = AnaphoraResolverV31()
        self.compactor = ConversationMemoryCompactorV32()
        self.context_graph = CrossContextOperationalMemoryGraph()
        self.archive_store = ArchivedIncidentMemoryStoreV34()
        self.outcome_engine = HistoricalOutcomeEngineV34(self.archive_store)
        self.learner_v35 = RemediationEffectivenessLearnerV35(self.archive_store)
        self.causal_engine_v36 = CausalEvidenceCounterfactualEngineV36()
        logger.info("[MultiTurnSessionMemory V3.6] Causal Evidence & Counterfactual Engine Ready.")

    def get_or_create_session(self, session_id: str) -> SessionContextWindowV31:
        now = time.time()
        expired = [sid for sid, s in self._sessions.items() if now - s.last_active_time > s.ttl_seconds]
        for sid in expired:
            del self._sessions[sid]

        if session_id not in self._sessions:
            self._sessions[session_id] = SessionContextWindowV31(
                session_id=session_id,
                ttl_seconds=self.default_ttl,
                last_active_time=now
            )
        else:
            self._sessions[session_id].last_active_time = now

        return self._sessions[session_id]

    def resolve_query_context_v31(
        self,
        session_id: str,
        raw_query: str
    ) -> Tuple[str, SessionContextWindowV31, bool, Optional[ReferenceBinding], Optional[str], Optional[ContextInvalidationType]]:
        session = self.get_or_create_session(session_id)

        graph_ans, graph_target = self.context_graph.query_graph_context(raw_query, session)
        if graph_ans:
            logger.info(f"[MultiTurnMemory V3.6] Graph query resolved for '{raw_query}': '{graph_ans}'")
            return graph_ans, session, True, None, graph_ans, None

        resolved_query, was_resolved, binding, clarification, inv_type = self.resolver.resolve_references_v31(raw_query, session)

        if binding:
            session.last_binding = binding

        return resolved_query, session, was_resolved, binding, clarification, inv_type

    def record_turn(
        self,
        session_id: str,
        speaker: str,
        raw_query: str,
        resolved_query: str,
        jarvis_answer: str,
        target_device: Optional[str] = None,
        target_incident: Optional[str] = None,
        target_site: Optional[str] = None,
        intent: Optional[str] = None,
        binding: Optional[ReferenceBinding] = None
    ) -> None:
        session = self.get_or_create_session(session_id)
        now = time.time()

        if target_device and target_device != session.last_mentioned_device:
            session.last_mentioned_device = target_device
        if target_incident:
            session.last_mentioned_incident = target_incident
        if target_site:
            session.last_mentioned_site = target_site
        if intent:
            session.last_intent = intent

        turn_id = f"turn_{len(session.turns)+1}_{int(now)}"
        turn_record = TurnRecordV31(
            turn_id=turn_id,
            timestamp=now,
            speaker=speaker,
            raw_query=raw_query,
            resolved_query=resolved_query,
            jarvis_answer=jarvis_answer,
            reference_binding=binding or session.last_binding,
            target_device=target_device or session.last_mentioned_device,
            target_incident=target_incident or session.last_mentioned_incident,
            target_site=target_site or session.last_mentioned_site,
            intent=intent or session.last_intent
        )

        session.turns.append(turn_record)
        self.context_graph.index_turn(turn_record, session.snapshot)

        if len(session.turns) >= 5:
            self.compactor.compact_session_turns(session)

        if len(session.turns) > self.max_turns:
            session.turns.pop(0)

    def evaluate_causal_evidence_v36(
        self,
        action: str,
        incident_id: str = "INC-2026-0813-001",
        before_cpu: float = 95.0,
        after_cpu: float = 48.0
    ) -> CausalEvidenceScoreV36:
        return self.causal_engine_v36.evaluate_causal_evidence(
            incident_id=incident_id,
            action=action,
            before_cpu=before_cpu,
            after_cpu=after_cpu
        )

    def evaluate_remediation_learning_v35(
        self,
        candidate_action: str,
        device: str,
        symptom: str = "CPU_SPIKE",
        service: str = "Telemetry Agent"
    ) -> RemediationRecommendationRecordV35:
        sig = IncidentSignatureV34(
            device=device,
            service=service,
            symptom=symptom,
            severity="CRITICAL",
            topology_context="VLAN-20",
            remediation=candidate_action,
            metric_pattern="CPU_RAPID_SPIKE",
            failure_domain="ENDPOINT_AGENT"
        )
        return self.learner_v35.evaluate_remediation_recommendation(
            candidate_action=candidate_action,
            current_sig=sig,
            incident_id=f"INC-{int(time.time())}"
        )

    def analyze_incident_historical_outcome(
        self,
        device: str,
        symptom: str = "CPU_SPIKE",
        service: str = "Telemetry Agent"
    ) -> Dict[str, Any]:
        sig = IncidentSignatureV34(
            device=device,
            service=service,
            symptom=symptom,
            severity="CRITICAL",
            topology_context="VLAN-20",
            remediation="RESTART_AGENT",
            metric_pattern="CPU_RAPID_SPIKE",
            failure_domain="ENDPOINT_AGENT"
        )
        return self.outcome_engine.analyze_historical_outcome(sig, f"INC-{int(time.time())}")

    def get_snapshot(self, session_id: str) -> Optional[MemorySnapshotV32]:
        session = self.get_or_create_session(session_id)
        if not session.snapshot and session.turns:
            return self.compactor.compact_session_turns(session)
        return session.snapshot


# Singleton Accessor V3.6
_session_memory_v36_instance: Optional[MultiTurnSessionMemoryManagerV31] = None

def get_multi_turn_memory_manager_v31() -> MultiTurnSessionMemoryManagerV31:
    global _session_memory_v36_instance
    if _session_memory_v36_instance is None:
        _session_memory_v36_instance = MultiTurnSessionMemoryManagerV31()
    return _session_memory_v36_instance
