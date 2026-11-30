"""Cross-context operational memory graph, anaphora resolver, and memory compactor."""

import logging
import re
import time
from typing import Any, Dict, List, Optional, Set, Tuple

from .session_memory_models import (
    CompressedFactV32,
    ContextInvalidationType,
    MemoryDecisionEntry,
    MemorySnapshotV32,
    PendingCommitmentEntry,
    ReferenceBinding,
    SessionContextWindowV31,
    TurnRecordV31,
)

logger = logging.getLogger("jarvis.session.multi_turn_memory_v36")


class CrossContextOperationalMemoryGraph:
    def __init__(self):
        self._nodes: Dict[str, Dict[str, Any]] = {}
        self._edges: List[Dict[str, Any]] = []

    def index_turn(self, turn: TurnRecordV31, snapshot: Optional[MemorySnapshotV32] = None) -> None:
        turn_node_id = f"node_turn_{turn.turn_id}"
        self._nodes[turn_node_id] = {
            "type": "CONVERSATION_TURN",
            "turn_id": turn.turn_id,
            "raw_query": turn.raw_query,
            "resolved_query": turn.resolved_query,
            "jarvis_answer": turn.jarvis_answer,
            "intent": turn.intent,
            "timestamp": turn.timestamp
        }

        if turn.target_device:
            dev_node_id = f"node_dev_{turn.target_device}"
            if dev_node_id not in self._nodes:
                self._nodes[dev_node_id] = {"type": "DEVICE", "name": turn.target_device}
            self._edges.append({"source": turn_node_id, "target": dev_node_id, "relation": "TARGETS_DEVICE"})

    def query_graph_context(self, question: str, session: SessionContextWindowV31) -> Tuple[Optional[str], Optional[str]]:
        q_lower = question.lower().strip()
        last_dev = session.last_mentioned_device
        snapshot = session.snapshot

        if any(kw in q_lower for kw in ["diputuskan", "keputusan", "waktu itu", "kita putuskan"]):
            if snapshot and snapshot.decisions:
                last_dec = snapshot.decisions[-1]
                ans = f"Senior, keputusan terakhir pada {last_dec.target} adalah {last_dec.decision} dengan alasan {last_dec.reason}."
                return ans, last_dec.target

        if q_lower in ["kenapa?", "kenapa", "mengapa?", "mengapa"]:
            if snapshot and snapshot.facts_discussed:
                fact = snapshot.facts_discussed[-1]
                ans = f"Senior, hal tersebut didasarkan pada temuan: {fact.fact}."
                return ans, last_dev

        if "yang tadi" in q_lower:
            if last_dev:
                ans = f"Senior, konteks yang tadi dibahas adalah perangkat {last_dev}."
                return ans, last_dev

        return None, None


# ─────────────────────────────────────────────────────────────────────────────
# 7. ANAPHORA RESOLVER V3.6
# ─────────────────────────────────────────────────────────────────────────────

class AnaphoraResolverV31:
    CONFIDENCE_THRESHOLD = 0.80

    def resolve_references_v31(
        self,
        text: str,
        context: SessionContextWindowV31
    ) -> Tuple[str, bool, Optional[ReferenceBinding], Optional[str], Optional[ContextInvalidationType]]:
        if not text:
            return text, False, None, None, None

        lower_text = text.lower().strip()
        last_dev = context.last_mentioned_device
        last_turn_id = context.turns[-1].turn_id if context.turns else "turn_00"

        # 1. HARD RESET
        if any(kw in lower_text for kw in ["lupakan konteks", "clear context", "reset memory", "batal konteks"]):
            context.last_mentioned_device = None
            context.last_mentioned_incident = None
            context.active_topic = None
            context.last_binding = None
            logger.info(f"[AnaphoraResolverV36] HARD_RESET triggered for session {context.session_id}")
            return text, False, None, "Sip Senior, seluruh konteks percakapan sebelumnya telah dibersihkan secara total. Ada yang bisa saya bantu?", ContextInvalidationType.HARD_RESET

        # 2. TOPIC RESET
        if "ganti topik" in lower_text:
            context.active_topic = None
            new_topic_match = re.search(r'ganti topik[,\s]+(.*)', lower_text)
            clean_query = new_topic_match.group(1).strip() if new_topic_match else ""
            logger.info(f"[AnaphoraResolverV36] TOPIC_RESET triggered for session {context.session_id}")

            if clean_query:
                return clean_query, False, None, None, ContextInvalidationType.TOPIC_RESET
            else:
                return text, False, None, "Siap Senior, topik percakapan sebelumnya telah di-reset. Topik apa yang ingin kita bahas sekarang?", ContextInvalidationType.TOPIC_RESET

        # 3. Detect ambiguous multiple device mentions in query history
        recent_devices = set()
        for turn in context.turns[-3:]:
            if turn.target_device:
                recent_devices.add(turn.target_device)

        if len(recent_devices) > 1 and any(kw in lower_text for kw in ["nya", "itu", "tersebut"]) and not any(d.lower() in lower_text for d in recent_devices):
            candidates = sorted(list(recent_devices))
            binding = ReferenceBinding(
                entity=candidates[0],
                source_turn_id=last_turn_id,
                resolution_method="AMBIGUOUS_MULTIPLE_CANDIDATES",
                confidence=0.55,
                ambiguous_candidates=candidates
            )
            clarification = f"Senior, yang dimaksud {' atau '.join(candidates)}?"
            logger.info(f"[AnaphoraResolverV36] Ambiguous reference detected ({candidates}). Asking clarification.")
            return text, False, binding, clarification, None

        # 4. Single Device Anaphora Resolution
        if last_dev:
            if re.search(r'\b(?:buka|akses|launch)?\s*(?:remote-nya|remot-nya|remote ke node ini|remote ke pc ini|remote-nya)\b', lower_text):
                binding = ReferenceBinding(
                    entity=last_dev, source_turn_id=last_turn_id,
                    resolution_method="LAST_MENTIONED_DEVICE", confidence=0.97
                )
                return f"remote ke {last_dev}", True, binding, None, None

            m_act = re.search(r'\b(restart|flush|clear)\b', lower_text)
            m_itm = re.search(r'\b(agent|spooler|service|proses)\b', lower_text)
            if m_act and m_itm:
                action = m_act.group(1)
                item = m_itm.group(1)
                binding = ReferenceBinding(
                    entity=last_dev, source_turn_id=last_turn_id,
                    resolution_method="LAST_MENTIONED_DEVICE", confidence=0.95
                )
                return f"{action} {item} di {last_dev}", True, binding, None, None

            if re.search(r'\b(?:berapa|cek|status|kondisi|lihat)?\s*(?:cpu-nya|ram-nya|status-nya|kondisinya|statusnya)\b', lower_text):
                metric = "cpu" if "cpu" in lower_text else ("ram" if "ram" in lower_text else "status")
                binding = ReferenceBinding(
                    entity=last_dev, source_turn_id=last_turn_id,
                    resolution_method="LAST_MENTIONED_DEVICE", confidence=0.92
                )
                resolved = f"cek {metric} di {last_dev}" if metric != "status" else f"cek status {last_dev}"
                return resolved, True, binding, None, None

            if re.search(r'\b(?:analisa|analisis|rca|diagnosa)\s*(?:incident-nya|insiden-nya|masalah-nya|nya)?\b', lower_text):
                binding = ReferenceBinding(
                    entity=last_dev, source_turn_id=last_turn_id,
                    resolution_method="LAST_MENTIONED_DEVICE", confidence=0.90
                )
                resolved = f"jalankan diagnosa mendalam di {last_dev}" if "diagnosa" in lower_text else f"analisa incident di pc {last_dev}"
                return resolved, True, binding, None, None

        return text, False, None, None, None


# ─────────────────────────────────────────────────────────────────────────────
# 8. CONVERSATION MEMORY COMPACTOR ENGINE V3.6
# ─────────────────────────────────────────────────────────────────────────────

class ConversationMemoryCompactorV32:
    def compact_session_turns(self, session: SessionContextWindowV31) -> MemorySnapshotV32:
        confirmed_facts: List[CompressedFactV32] = []
        discussed_facts: List[CompressedFactV32] = []
        decisions: List[MemoryDecisionEntry] = []
        actions: List[Dict[str, Any]] = []
        commitments: List[PendingCommitmentEntry] = []
        seen_turns: Set[str] = set()

        for turn in session.turns:
            if turn.turn_id in seen_turns:
                continue
            seen_turns.add(turn.turn_id)

            if "cpu" in turn.resolved_query.lower() or "ram" in turn.resolved_query.lower():
                fact_str = f"Metrik {turn.target_device or 'Node'} dikueri pada {time.strftime('%H:%M WIB', time.localtime(turn.timestamp))}"
                confirmed_facts.append(CompressedFactV32(
                    fact=fact_str,
                    source_turn_ids=[turn.turn_id],
                    source="NOC_TELEMETRY",
                    evidence_ids=[f"EV-{turn.turn_id}"]
                ))
            elif "incident" in turn.resolved_query.lower() or "diagnosa" in turn.resolved_query.lower():
                discussed_facts.append(CompressedFactV32(
                    fact=f"Analisa forensik dijalankan untuk {turn.target_device or 'Node'}",
                    source_turn_ids=[turn.turn_id],
                    source="EVIDENCE_GUARD",
                    evidence_ids=[f"EV-RCA-{turn.turn_id}"]
                ))

            if turn.intent in ["REMEDIATE", "REMOTE"]:
                actions.append({
                    "turn_id": turn.turn_id,
                    "action": turn.intent,
                    "target_device": turn.target_device,
                    "status": "HITL_REQUIRED" if turn.intent == "REMEDIATE" else "EXECUTED"
                })
                decisions.append(MemoryDecisionEntry(
                    decision="REQUIRE_HITL_APPROVAL" if turn.intent == "REMEDIATE" else "LAUNCH_REMOTE_SESSION",
                    target=turn.target_device or "Node",
                    reason="POLICY_GOVERNANCE",
                    source_turn_ids=[turn.turn_id]
                ))

            if "pantau" in turn.resolved_query.lower() or "monitoring" in turn.resolved_query.lower():
                commitments.append(PendingCommitmentEntry(
                    commitment="monitor_device_telemetry",
                    target=turn.target_device or "Node",
                    status="ACTIVE",
                    created_turn_id=turn.turn_id
                ))

        snapshot = MemorySnapshotV32(
            session_id=session.session_id,
            active_device=session.last_mentioned_device,
            active_incident=session.last_mentioned_incident,
            topic=session.active_topic or "NOC Telemetry Analysis",
            operator_goal="monitor_and_investigate",
            facts_confirmed=confirmed_facts,
            facts_discussed=discussed_facts,
            decisions=decisions,
            actions=actions,
            pending_commitments=commitments,
            unresolved_questions=[],
            watch_mode=(session.last_mentioned_incident is not None or len(commitments) > 0),
            last_turn_id=session.turns[-1].turn_id if session.turns else "",
            memory_version="3.6.0"
        )
        session.snapshot = snapshot
        logger.info(f"[MemoryCompactor V3.6] 🗜️ COMPACTED session {session.session_id} -> Snapshot V3.6")
        return snapshot
