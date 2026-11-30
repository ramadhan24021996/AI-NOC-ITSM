"""Voice event journal and forensic voice timeline replay engine V2.2."""

import logging
import time
from typing import Any, Dict, List, Optional

logger = logging.getLogger("jarvis.proactive.voice_intelligence_v22")

from .voice_intel_models import (
    DeliveryStatus,
    OperatorAwarenessStateV22,
    VoiceEventJournalEntryV22,
)


class VoiceEventJournalV22:
    """Jurnal Forensik Audit Trail terperinci dengan Decision Trace dan Delivery Verification Strict Invariant."""

    def __init__(self):
        self._journal: Dict[str, VoiceEventJournalEntryV22] = {}

    def record(self, entry: VoiceEventJournalEntryV22) -> None:
        self._journal[entry.voice_event_id] = entry
        logger.info(f"[VoiceJournal V2.2] 📝 RECORDED {entry.voice_event_id} | Policy: {entry.policy_version} | Status: {entry.delivery_status.value}")

    def update_delivery(self, event_id: str, status: DeliveryStatus, awareness: OperatorAwarenessStateV22) -> bool:
        if event_id in self._journal:
            entry = self._journal[event_id]
            entry.delivery_status = status
            
            if status == DeliveryStatus.DELIVERED:
                entry.client_received = True
                awareness.delivered_event_ids.add(event_id)
            elif status == DeliveryStatus.PLAYED:
                entry.audio_playback_success = True
                # STRICT INVARIANT: PLAYED != ACKNOWLEDGED
                entry.operator_acknowledged = False
                awareness.played_event_ids.add(event_id)
                awareness.awareness_status = "DELIVERY_CONFIRMED"
            elif status in [DeliveryStatus.ACKNOWLEDGED, DeliveryStatus.ACTIONED]:
                entry.operator_acknowledged = True
                awareness.acknowledged_event_ids.add(event_id)
                awareness.awareness_status = "OPERATOR_ACKNOWLEDGED"

            logger.info(f"[VoiceJournal V2.2] 🚚 DELIVERY UPDATE {event_id} -> {status.value} (Operator Ack: {entry.operator_acknowledged})")
            return True
        return False

    def get_entry(self, event_id: str) -> Optional[VoiceEventJournalEntryV22]:
        return self._journal.get(event_id)

    def get_all_entries(self) -> List[VoiceEventJournalEntryV22]:
        return list(self._journal.values())


# ─────────────────────────────────────────────────────────────────────────────
# 7. FORENSIC VOICE REPLAY ENGINE (RECONSTRUCT INCIDENT TIMELINE)
# ─────────────────────────────────────────────────────────────────────────────

class ForensicVoiceReplayEngine:
    """
    Engine Rekonstruksi Timeline Forensik Ucapan JARVIS.
    Merekonstruksi secara persis WHY SPOKE, WHY SILENT, WHAT FACTS WERE NEW,
    WHAT OPERATOR KNEW, WHAT EVIDENCE WAS USED, & WHAT WAS DELIVERED per insiden.
    """

    def __init__(self, journal: VoiceEventJournalV22):
        self.journal = journal

    def reconstruct_voice_timeline(self, incident_id: str,
                                   start_time: float = 0.0, end_time: float = 0.0) -> Dict[str, Any]:
        if end_time == 0.0:
            end_time = time.time()

        entries = [
            e for e in self.journal.get_all_entries()
            if e.incident_id == incident_id and (start_time <= e.timestamp <= end_time)
        ]
        sorted_entries = sorted(entries, key=lambda x: x.timestamp)

        timeline = []
        for e in sorted_entries:
            dt_str = time.strftime("%H:%M:%S WIB", time.localtime(e.timestamp))
            timeline.append({
                "voice_event_id": e.voice_event_id,
                "timestamp": dt_str,
                "lifecycle_state": e.lifecycle_state,
                "decision": e.decision,
                "why_spoke_or_silent": {
                    "priority_score": e.priority_score,
                    "lifecycle": e.decision_trace.lifecycle_state,
                    "delta": f"{e.decision_trace.delta:+.1f}%",
                    "materiality": e.decision_trace.materiality,
                    "novelty": e.decision_trace.novelty,
                    "policy_version": e.decision_trace.policy_version,
                },
                "facts_used": e.facts_used,
                "evidence": {
                    "evidence_ids": e.evidence_ids,
                    "evidence_count": e.decision_trace.evidence_count,
                },
                "narrative_contract": {
                    "contract_version": e.contract_version,
                    "narrative_intent": e.narrative_intent,
                },
                "narration_text": e.narrative_text,
                "delivery_lifecycle": {
                    "status": e.delivery_status.value,
                    "client_received": e.client_received,
                    "audio_playback_success": e.audio_playback_success,
                    "operator_acknowledged": e.operator_acknowledged,
                    "strict_invariant_valid": (e.delivery_status != DeliveryStatus.PLAYED or not e.operator_acknowledged)
                }
            })

        return {
            "incident_id": incident_id,
            "total_voice_events": len(sorted_entries),
            "timeline": timeline,
            "forensic_status": "PROVEN_AUDITABLE"
        }
