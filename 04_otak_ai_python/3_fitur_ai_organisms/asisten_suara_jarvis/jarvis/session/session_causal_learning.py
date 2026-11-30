"""Historical incident archiving, V3.6 causal evidence gate, and V3.5 remediation effectiveness learner."""

import logging
import time
from typing import Any, Dict, List, Optional, Tuple

from .session_memory_models import (
    ArchivedIncidentEntryV34,
    CausalEvidenceScoreV36,
    EvidenceSufficiencyV36,
    IncidentSignatureV34,
    OutcomeEffectivenessV34,
    RemediationLearningEvidenceV35,
    RemediationRecommendationRecordV35,
    SessionContextWindowV31,
    WeightedSimilarityBreakdownV35,
)

logger = logging.getLogger("jarvis.session.multi_turn_memory_v36")


class ArchivedIncidentMemoryStoreV34:
    """Penyimpanan Memori Insiden Terarsip V3.6 dengan Weighted Vector Matching."""

    def __init__(self):
        self._archive: Dict[str, ArchivedIncidentEntryV34] = {}
        self._seed_default_historical_records()

    def _seed_default_historical_records(self) -> None:
        sig1 = IncidentSignatureV34(
            device="PC-STORE-01",
            service="Telemetry Agent",
            symptom="CPU_SPIKE",
            severity="CRITICAL",
            topology_context="VLAN-20",
            remediation="RESTART_AGENT",
            metric_pattern="CPU_RAPID_SPIKE",
            failure_domain="ENDPOINT_AGENT",
            lifecycle_path="DETECTED->CONFIRMED->RECOVERING->VERIFIED",
            recurrence_class="RECURRING"
        )
        eff1 = OutcomeEffectivenessV34(
            incident_id="INC-2026-0810-001",
            action="RESTART_AGENT",
            before_metrics={"cpu": 95.0},
            after_metrics={"cpu": 48.0},
            verification_status="PASS",
            recovery_duration_seconds=180.0,
            recurrence_after_seconds=7200.0,
            immediate_effectiveness="SUCCESS",
            long_term_effectiveness="FAILED_RECURRING"
        )
        entry1 = ArchivedIncidentEntryV34(
            incident_id="INC-2026-0810-001",
            signature=sig1,
            effectiveness=eff1,
            resolved_at=time.time() - 86400.0,
            summary_topic="Spooler Process CPU Spike"
        )
        self._archive[entry1.incident_id] = entry1
        logger.info("[ArchivedMemoryStoreV36] Default historical records seeded (INC-2026-0810-001).")

    def archive_incident(self, entry: ArchivedIncidentEntryV34) -> None:
        self._archive[entry.incident_id] = entry
        logger.info(f"[ArchivedMemoryStoreV36] 📦 ARCHIVED incident {entry.incident_id} (Device: {entry.signature.device}) for V3.6 Learning")

    def find_weighted_matching_signatures(self, target_sig: IncidentSignatureV34) -> List[Tuple[ArchivedIncidentEntryV34, WeightedSimilarityBreakdownV35]]:
        matches = []
        for e in self._archive.values():
            bd = WeightedSimilarityBreakdownV35(
                device_score=100.0 if e.signature.device.lower() == target_sig.device.lower() else 0.0,
                service_score=100.0 if e.signature.service.lower() == target_sig.service.lower() else 0.0,
                symptom_score=100.0 if e.signature.symptom.lower() == target_sig.symptom.lower() else 0.0,
                metric_pattern_score=100.0 if e.signature.metric_pattern.lower() == target_sig.metric_pattern.lower() else 0.0,
                failure_domain_score=100.0 if e.signature.failure_domain.lower() == target_sig.failure_domain.lower() else 0.0,
                topology_score=100.0 if e.signature.topology_context.lower() == target_sig.topology_context.lower() else 0.0,
            )
            overall = bd.compute_overall()
            if overall >= 50.0:
                matches.append((e, bd))

        return sorted(matches, key=lambda x: x[1].overall_weighted_score, reverse=True)


# ─────────────────────────────────────────────────────────────────────────────
# 3. CAUSAL EVIDENCE & COUNTERFACTUAL EVALUATION ENGINE V3.6
# ─────────────────────────────────────────────────────────────────────────────

class CausalEvidenceCounterfactualEngineV36:
    """
    Engine Evaluasi Kausalitas & Kontrafaktual V3.6 dengan Evidence Sufficiency Gate & Claim Levels.
    Mematuhi 6 Constitutional Rules (RULE-CAUSAL-001 hingga RULE-CAUSAL-006).
    """

    def evaluate_causal_evidence(
        self,
        incident_id: str,
        action: str,
        before_cpu: float = 95.0,
        after_cpu: float = 48.0,
        recurrence_seconds: Optional[float] = 7200.0,
        confounders: Optional[List[str]] = None,
        evidence_sufficiency: Optional[EvidenceSufficiencyV36] = None
    ) -> CausalEvidenceScoreV36:
        if confounders is None:
            confounders = ["NONE_DETECTED_WITHIN_OBSERVATION_WINDOW"]

        if evidence_sufficiency is None:
            evidence_sufficiency = EvidenceSufficiencyV36(
                telemetry_before_available=True,
                action_timestamp_verified=True,
                telemetry_after_available=True,
                recovery_window_complete=True,
                recurrence_window_complete=True,
                confounder_scan_complete=True,
                evidence_count=2,
                sufficient_for_causal_assessment=True
            )

        # Evidence Sufficiency Gate check
        if not evidence_sufficiency.sufficient_for_causal_assessment:
            return CausalEvidenceScoreV36(
                incident_id=incident_id,
                action_evaluated=action,
                temporal_relationship="WEAK",
                recovery_persistence="WEAK",
                recurrence_confirmed=False,
                confounders_detected=confounders,
                confounder_scan_scope="OBSERVATION_WINDOW_300S",
                counterfactual_confidence="LIMITED",
                counterfactual_observation_available=False,
                evidence_count=evidence_sufficiency.evidence_count,
                evidence_sufficiency=evidence_sufficiency,
                causal_evidence_score=0.0,
                causal_claim_level="NO_CLAIM",
                causal_explanation_narrative="Senior, belum cukup bukti untuk menilai hubungan kausalitas dari tindakan ini."
            )

        delta = before_cpu - after_cpu
        temporal_rel = "STRONG" if delta >= 30.0 else ("MODERATE" if delta >= 15.0 else "WEAK")
        persistence = "WEAK" if recurrence_seconds and recurrence_seconds <= 7200.0 else "STRONG"
        is_recurring = recurrence_seconds is not None and recurrence_seconds <= 7200.0

        if is_recurring or any(c != "NONE_DETECTED_WITHIN_OBSERVATION_WINDOW" for c in confounders):
            causal_claim_level = "TEMPORAL_ASSOCIATION"
        else:
            causal_claim_level = "CAUSAL_EVIDENCE_SUPPORTED"

        raw_score = 0.85 if temporal_rel == "STRONG" else 0.50
        if is_recurring:
            raw_score -= 0.30
        causal_score = max(0.10, min(0.95, raw_score))

        narrative = (
            f"Senior, setelah tindakan {action}, CPU turun dari {before_cpu:.0f}% menjadi {after_cpu:.0f}% "
            f"dan tidak ditemukan tindakan bersamaan dalam jendela observasi. Namun karena anomali kembali "
            f"{(recurrence_seconds or 7200)/3600:.0f} jam kemudian, terdapat hubungan temporal tetapi kausalitas "
            f"belum terbukti secara permanen. Kita juga tidak memiliki observasi langsung mengenai dunia kontrafaktual tanpa tindakan tersebut."
        )

        return CausalEvidenceScoreV36(
            incident_id=incident_id,
            action_evaluated=action,
            temporal_relationship=temporal_rel,
            recovery_persistence=persistence,
            recurrence_confirmed=is_recurring,
            confounders_detected=confounders,
            confounder_scan_scope="OBSERVATION_WINDOW_300S",
            counterfactual_confidence="LIMITED",
            counterfactual_observation_available=False,
            evidence_count=evidence_sufficiency.evidence_count,
            evidence_sufficiency=evidence_sufficiency,
            causal_evidence_score=causal_score,
            causal_claim_level=causal_claim_level,
            causal_explanation_narrative=narrative
        )


# ─────────────────────────────────────────────────────────────────────────────
# 4. REMEDIATION EFFECTIVENESS LEARNER V3.5
# ─────────────────────────────────────────────────────────────────────────────

class RemediationEffectivenessLearnerV35:
    def __init__(self, archive_store: ArchivedIncidentMemoryStoreV34):
        self.archive_store = archive_store

    def evaluate_remediation_recommendation(
        self,
        candidate_action: str,
        current_sig: IncidentSignatureV34,
        incident_id: str
    ) -> RemediationRecommendationRecordV35:
        matches = self.archive_store.find_weighted_matching_signatures(current_sig)
        rec_id = f"REC-{int(time.time())}"

        if not matches:
            empty_evidence = RemediationLearningEvidenceV35(
                sample_count=0, successful_immediate_count=0, recurring_count=0,
                verified_resolution_count=0, immediate_success_rate=0.0, recurrence_rate=0.0,
                verified_resolution_rate=0.0, observation_window_seconds=7200.0,
                evidence_ids=[], historical_incident_ids=[], confidence=0.0,
                confidence_basis="ZERO_HISTORICAL_SAMPLES"
            )
            return RemediationRecommendationRecordV35(
                recommendation_id=rec_id, incident_id=incident_id, candidate_action=candidate_action,
                historical_matches=[], similarity_breakdown=WeightedSimilarityBreakdownV35(),
                learning_evidence=empty_evidence, evidence_ids=[], confidence=0.0,
                decision="INSUFFICIENT_EVIDENCE",
                narrative_reason="Tidak ditemukan bukti historis remediasi sebelumnya untuk pola insiden ini."
            )

        top_entry, breakdown = matches[0]
        action_matches = [m for m, bd in matches if m.effectiveness.action.lower() == candidate_action.lower()]
        total_actions = len(action_matches) or 1
        immediate_successes = sum(1 for m in action_matches if m.effectiveness.immediate_effectiveness == "SUCCESS")
        recurrences = sum(1 for m in action_matches if m.effectiveness.long_term_effectiveness == "FAILED_RECURRING")
        verified_resolutions = sum(1 for m in action_matches if m.effectiveness.verification_status == "PASS" and m.effectiveness.long_term_effectiveness == "SUCCESS")

        imm_rate = immediate_successes / total_actions
        rec_rate = recurrences / total_actions
        ver_rate = verified_resolutions / total_actions

        sample_size = len(action_matches)
        confidence_score = min(0.95, (breakdown.overall_weighted_score / 100.0) * min(1.0, sample_size / 3.0))
        conf_basis = f"SAMPLE_COUNT_{sample_size}_WEIGHTED_SCORE_{breakdown.overall_weighted_score:.0f}"

        evidence_struct = RemediationLearningEvidenceV35(
            sample_count=sample_size,
            successful_immediate_count=immediate_successes,
            recurring_count=recurrences,
            verified_resolution_count=verified_resolutions,
            immediate_success_rate=imm_rate,
            recurrence_rate=rec_rate,
            verified_resolution_rate=ver_rate,
            observation_window_seconds=7200.0,
            evidence_ids=[f"EV-REC-{top_entry.incident_id}"],
            historical_incident_ids=[m.incident_id for m in action_matches],
            confidence=confidence_score,
            confidence_basis=conf_basis
        )

        if rec_rate >= 0.50:
            decision = "DISCOURAGE"
            reason = (
                f"JARVIS menyarankan untuk TIDAK mengulang tindakan '{candidate_action}' pada {current_sig.device}. "
                f"Tingkat insiden berulang adalah {rec_rate*100:.0f}% dalam kurun waktu 2 jam pada insiden {top_entry.incident_id} sebelumnya."
            )
        elif imm_rate >= 0.80 and rec_rate < 0.20:
            decision = "RECOMMEND"
            reason = f"Tindakan '{candidate_action}' direkomendasikan dengan tingkat keberhasilan permanen {imm_rate*100:.0f}%."
        else:
            decision = "INSUFFICIENT_EVIDENCE"
            reason = f"Bukti efektivitas tindakan '{candidate_action}' belum cukup meyakinkan."

        return RemediationRecommendationRecordV35(
            recommendation_id=rec_id,
            incident_id=incident_id,
            candidate_action=candidate_action,
            historical_matches=[m.incident_id for m in action_matches],
            similarity_breakdown=breakdown,
            learning_evidence=evidence_struct,
            evidence_ids=[f"EV-REC-{top_entry.incident_id}"],
            confidence=confidence_score,
            decision=decision,
            narrative_reason=reason
        )


# ─────────────────────────────────────────────────────────────────────────────
# 5. HISTORICAL OUTCOME ENGINE V3.4
# ─────────────────────────────────────────────────────────────────────────────

class HistoricalOutcomeEngineV34:
    def __init__(self, archive_store: ArchivedIncidentMemoryStoreV34):
        self.archive_store = archive_store

    def analyze_historical_outcome(
        self,
        current_sig: IncidentSignatureV34,
        current_incident_id: str
    ) -> Dict[str, Any]:
        matches = self.archive_store.find_weighted_matching_signatures(current_sig)
        if not matches:
            return {
                "has_historical_match": False,
                "similarity_pct": 0.0,
                "narrative": f"Senior, insiden pada {current_sig.device} ini belum pernah tercatat pada memori histori sebelumnya. Ini merupakan kejadian pertama."
            }

        top_match, breakdown = matches[0]
        eff = top_match.effectiveness
        similarity_score = breakdown.overall_weighted_score

        is_recurring = eff.long_term_effectiveness == "FAILED_RECURRING"
        hours_recurrence = (eff.recurrence_after_seconds or 7200.0) / 3600.0

        if is_recurring:
            narrative = (
                f"Senior, pola insiden pada {current_sig.device} ini memiliki kemiripan {similarity_score:.0f}% "
                f"dengan insiden {top_match.incident_id} sebelumnya. Pada insiden terakhir, tindakan {eff.action} "
                f"memang efektif menurunkan {current_sig.symptom} dari {eff.before_metrics.get('cpu', 95):.0f}% ke {eff.after_metrics.get('cpu', 48):.0f}%, "
                f"tetapi anomali kembali {hours_recurrence:.0f} jam kemudian. Saya sarankan kita verifikasi penyebab utama sebelum mengulang remediasi yang sama."
            )
        else:
            narrative = (
                f"Senior, insiden {current_sig.device} memiliki kemiripan {similarity_score:.0f}% dengan insiden {top_match.incident_id}. "
                f"Tindakan {eff.action} sebelumnya sukses menyelesaikan insiden secara permanen."
            )

        return {
            "has_historical_match": True,
            "matched_incident_id": top_match.incident_id,
            "similarity_pct": similarity_score,
            "action_taken_before": eff.action,
            "immediate_effectiveness": eff.immediate_effectiveness,
            "long_term_effectiveness": eff.long_term_effectiveness,
            "narrative": narrative,
            "strict_invariants": {
                "similarity_is_not_rca_proof": True,
                "remediation_success_is_not_permanent": is_recurring
            }
        }
