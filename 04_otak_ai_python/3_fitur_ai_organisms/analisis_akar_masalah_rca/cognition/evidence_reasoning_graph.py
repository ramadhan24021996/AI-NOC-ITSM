"""Enterprise AI OS — Evidence Reasoning Graph recorder and facade."""

import json
import logging
import time
from contextlib import contextmanager
from typing import Any, Dict, List, Optional

from .erg_models import (
    EdgeRelation,
    NodeType,
    ReasoningEdge,
    ReasoningGraph,
    ReasoningNode,
)

logger = logging.getLogger("ERG")


class ReasoningRecorder:
    """
    Thin wrapper that records ERG without touching the main pipeline.

    Usage:
        recorder = ReasoningRecorder(db_conn, incident_id)
        recorder.begin(title, symptoms, severity)

        # ... existing pipeline runs as normal ...

        recorder.set_layer(layer_profile.to_dict())
        recorder.set_knowledge(knowledge_results)
        recorder.set_decision(decision, confidence, risk)
        recorder.flush()   # batch write to DB — called at end of pipeline
    """

    def __init__(self, db_conn=None, incident_id: str = "unknown"):
        self._conn = db_conn
        self._graph = ReasoningGraph(incident_id)
        self._active = db_conn is not None
        # Node ID tracking for edge connections
        self._layer_node_id:    Optional[str] = None
        self._knowledge_node_ids: List[str] = []
        self._skill_node_id:    Optional[str] = None
        self._plan_node_id:     Optional[str] = None
        self._decision_node_id: Optional[str] = None
        self._action_node_id:   Optional[str] = None

    # ── Recorder methods (all fail-silent) ────────────────────────────────────

    def begin(self, title: str, symptoms: str, severity: str, metadata: Optional[Dict] = None):
        if not self._active: return
        try:
            self._graph.record_incident(title, symptoms, severity, metadata)
        except Exception as e:
            logger.debug("[ERG] begin error (non-fatal): %s", e)

    def set_evidence(self, evidence_items: List[str]):
        if not self._active: return
        try:
            self._graph.record_evidence(evidence_items)
        except Exception as e:
            logger.debug("[ERG] set_evidence error (non-fatal): %s", e)

    def set_layer(self, layer_profile: Dict):
        if not self._active: return
        try:
            self._layer_node_id = self._graph.record_layer_classification(layer_profile)
        except Exception as e:
            logger.debug("[ERG] set_layer error (non-fatal): %s", e)

    def set_hypothesis(self, hypothesis: str, confidence: float):
        if not self._active: return
        try:
            self._graph.record_hypothesis(hypothesis, confidence, self._layer_node_id)
        except Exception as e:
            logger.debug("[ERG] set_hypothesis error (non-fatal): %s", e)

    def set_knowledge(self, knowledge_items: List[Dict]):
        if not self._active: return
        try:
            self._knowledge_node_ids = self._graph.record_knowledge_retrieval(
                knowledge_items, self._layer_node_id
            )
        except Exception as e:
            logger.debug("[ERG] set_knowledge error (non-fatal): %s", e)

    def set_skill(self, skill: Dict):
        if not self._active: return
        try:
            self._skill_node_id = self._graph.record_skill_selection(
                skill, self._knowledge_node_ids
            )
        except Exception as e:
            logger.debug("[ERG] set_skill error (non-fatal): %s", e)

    def set_plan(self, plan: Dict):
        if not self._active: return
        try:
            self._plan_node_id = self._graph.record_diagnosis_plan(plan, self._skill_node_id)
        except Exception as e:
            logger.debug("[ERG] set_plan error (non-fatal): %s", e)

    def set_decision(self, decision: str, confidence: float, risk_level: str):
        if not self._active: return
        try:
            self._decision_node_id = self._graph.record_decision(
                decision, confidence, risk_level, self._plan_node_id
            )
        except Exception as e:
            logger.debug("[ERG] set_decision error (non-fatal): %s", e)

    def set_action(self, action_type: str, action_detail: str):
        if not self._active: return
        try:
            self._action_node_id = self._graph.record_action(
                action_type, action_detail, self._decision_node_id
            )
        except Exception as e:
            logger.debug("[ERG] set_action error (non-fatal): %s", e)

    def set_verification(self, outcome: str, verified: bool):
        if not self._active: return
        try:
            self._graph.record_verification(outcome, verified, self._action_node_id)
        except Exception as e:
            logger.debug("[ERG] set_verification error (non-fatal): %s", e)

    def record_verification_step(self, incident_id: str = "", action_name: str = "", passed: bool = True, duration_ms: int = 0, details: Optional[Dict] = None, **kwargs):
        if not self._active: return
        try:
            outcome_str = f"{action_name} {'PASSED' if passed else 'FAILED'}"
            if details:
                outcome_str += f": {json.dumps(details)}"
            self._graph.record_verification_step(
                outcome=outcome_str,
                verified=passed,
                action_node_id=self._action_node_id,
                **kwargs
            )
        except Exception as e:
            logger.debug("[ERG] record_verification_step error (non-fatal): %s", e)

    # ── Flush: batch write to DB ──────────────────────────────────────────────

    def flush(self) -> Optional[Dict]:
        """
        Batch-insert all nodes and edges to DB.
        Called ONCE at the end of the pipeline.
        Non-blocking: if DB write fails, logs warning and returns None.
        Never raises an exception.
        """
        if not self._active or not self._conn:
            return None
        try:
            stats = self._graph.get_stats()

            with self._conn.cursor() as cur:
                # Insert nodes
                for n in self._graph.nodes:
                    cur.execute("""
                        INSERT INTO reasoning_nodes
                            (node_id, incident_id, node_type, payload, confidence, layer_num)
                        VALUES (%s, %s, %s, %s, %s, %s)
                        ON CONFLICT (node_id) DO NOTHING
                    """, (
                        n.node_id, self._graph.incident_id, n.node_type,
                        json.dumps(n.payload), n.confidence, n.layer_num
                    ))

                # Insert edges
                for e in self._graph.edges:
                    cur.execute("""
                        INSERT INTO reasoning_edges (from_node, to_node, relation, weight)
                        VALUES (%s, %s, %s, %s)
                        ON CONFLICT DO NOTHING
                    """, (e.from_node, e.to_node, e.relation, e.weight))

            self._conn.commit()

            logger.info(
                "[ERG] Graph flushed — incident=%s nodes=%d edges=%d "
                "evidence=%d layer=L%s confidence=%.0f%% elapsed=%.1fs",
                self._graph.incident_id, stats["total_nodes"], stats["total_edges"],
                stats["evidence_count"], stats.get("primary_layer"),
                (stats.get("layer_confidence") or 0) * 100, stats["elapsed_seconds"]
            )
            return stats

        except Exception as e:
            logger.warning("[ERG] flush error (non-fatal, graph discarded): %s", e)
            try:
                self._conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug('_ = None suppressed')
            return None

    def get_stats(self) -> Dict:
        """Return current graph stats without flushing."""
        return self._graph.get_stats()

    def to_mermaid_flowchart(self) -> str:
        """Converts current reasoning graph nodes & edges into Mermaid.js flowchart markdown string."""
        lines = ["flowchart TD"]
        for n in self._graph.nodes:
            label = n.payload.get("title") or n.payload.get("summary") or n.node_type
            safe_label = str(label).replace('"', "'")
            lines.append(f'    {n.node_id}["{n.node_type}: {safe_label}"]')

        for e in self._graph.edges:
            lines.append(f'    {e.from_node} -->|"{e.relation}"| {e.to_node}')

        return "\n".join(lines)

    def dispatch_graph_to_n8n(self) -> Dict[str, Any]:
        """Dispatches Mermaid flowchart & D3 graph DTO to n8n Webhook Node (Phase 3)."""
        try:
            from integration.n8n.n8n_dispatcher import get_dispatcher
            dispatcher = get_dispatcher()
            mermaid_str = self.to_mermaid_flowchart()
            stats = self.get_stats()
            return dispatcher.dispatch_action(
                action_id="N8N_GRAPH_EXPLAINER",
                payload={
                    "incident_id": self._graph.incident_id,
                    "mermaid_graph": mermaid_str,
                    "stats": stats,
                    "node_count": len(self._graph.nodes),
                    "edge_count": len(self._graph.edges),
                },
                target_device="GRAPH_EXPLAINER"
            )
        except Exception as e:
            logger.warning(f"[ERG] n8n graph dispatch failed: {e}")
            return {"status": "FALLBACK_LOCAL", "error": str(e)}
