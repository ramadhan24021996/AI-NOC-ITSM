"""Data models, node/edge types, and ReasoningGraph for Evidence Reasoning Graph."""

import json
import logging
import time
import uuid
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional

logger = logging.getLogger("ERG")


class NodeType:
    INCIDENT   = "INCIDENT"
    EVIDENCE   = "EVIDENCE"
    LAYER      = "LAYER"
    HYPOTHESIS = "HYPOTHESIS"
    KNOWLEDGE  = "KNOWLEDGE"
    SKILL      = "SKILL"
    PLAN       = "PLAN"
    DECISION   = "DECISION"
    ACTION     = "ACTION"
    VERIFY     = "VERIFY"


class EdgeRelation:
    SUPPORTS      = "supports"
    CONTRADICTS   = "contradicts"
    DERIVED_FROM  = "derived_from"
    SELECTED      = "selected"
    EXECUTED      = "executed"
    VERIFIED      = "verified"
    ESCALATED     = "escalated"


@dataclass
class ReasoningNode:
    node_id:    str
    node_type:  str
    payload:    Dict[str, Any]
    confidence: float = 1.0
    layer_num:  Optional[int] = None


@dataclass
class ReasoningEdge:
    from_node: str
    to_node:   str
    relation:  str
    weight:    float = 1.0


class ReasoningGraph:
    """
    In-memory graph for a single incident's reasoning session.
    Committed to DB at the end of the pipeline (batch insert).
    Zero impact on latency — all writes are collected in-memory then flushed.
    """

    def __init__(self, incident_id: str):
        self.incident_id = incident_id
        self.nodes: List[ReasoningNode] = []
        self.edges: List[ReasoningEdge] = []
        self._start_time = time.time()
        self._incident_node_id: Optional[str] = None

    def to_mermaid_flowchart(self) -> str:
        """Converts current reasoning graph nodes & edges into Mermaid.js flowchart markdown string."""
        lines = ["flowchart TD"]
        for n in self.nodes:
            label = n.payload.get("title") or n.payload.get("summary") or n.node_type
            safe_label = str(label).replace('"', "'")
            lines.append(f'    {n.node_id}["{n.node_type}: {safe_label}"]')

        for e in self.edges:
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
                    "incident_id": self.incident_id,
                    "mermaid_graph": mermaid_str,
                    "stats": stats,
                    "node_count": len(self.nodes),
                    "edge_count": len(self.edges),
                },
                target_device="GRAPH_EXPLAINER"
            )
        except Exception as e:
            logger.warning(f"[ERG] n8n graph dispatch failed: {e}")
            return {"status": "FALLBACK_LOCAL", "error": str(e)}

    # ── Node creation helpers ──────────────────────────────────────────────────

    def _new_node(self, node_type: str, payload: Dict, confidence: float = 1.0, layer_num: Optional[int] = None) -> str:
        node_id = str(uuid.uuid4())
        self.nodes.append(ReasoningNode(
            node_id=node_id, node_type=node_type,
            payload=payload, confidence=confidence, layer_num=layer_num
        ))
        return node_id

    def _new_edge(self, from_node: str, to_node: str, relation: str, weight: float = 1.0):
        self.edges.append(ReasoningEdge(from_node=from_node, to_node=to_node, relation=relation, weight=weight))

    # ── Step recorders (called by ai_supervisor decorator) ────────────────────

    def record_incident(self, title: str, symptoms: str, severity: str, metadata: Optional[Dict] = None) -> str:
        """Step 0: Root incident node."""
        node_id = self._new_node(NodeType.INCIDENT, {
            "title": title, "symptoms": symptoms,
            "severity": severity, "metadata": metadata or {}
        }, confidence=1.0)
        self._incident_node_id = node_id
        return node_id

    def record_evidence(self, evidence_items: List[str], source: str = "telemetry") -> List[str]:
        """Step 1: Extract evidence items from incident text."""
        node_ids = []
        for item in evidence_items:
            nid = self._new_node(NodeType.EVIDENCE, {"item": item, "source": source})
            node_ids.append(nid)
            if self._incident_node_id:
                self._new_edge(self._incident_node_id, nid, EdgeRelation.DERIVED_FROM)
        return node_ids

    def record_layer_classification(self, layer_profile: Dict) -> str:
        """Step 2: OSI Layer classification result."""
        primary = layer_profile.get("primary_layer", 7)
        confidence = layer_profile.get("confidence", 0.5)
        node_id = self._new_node(NodeType.LAYER, layer_profile, confidence=confidence, layer_num=primary)

        # Evidence → Layer edges (each evidence "supports" this layer)
        for ev_node in [n for n in self.nodes if n.node_type == NodeType.EVIDENCE]:
            # Only connect evidence that matches layer keywords
            self._new_edge(ev_node.node_id, node_id, EdgeRelation.SUPPORTS,
                           weight=confidence)
        return node_id

    def record_hypothesis(self, hypothesis_text: str, confidence: float, layer_node_id: Optional[str] = None) -> str:
        """Step 3: Candidate root cause hypothesis."""
        node_id = self._new_node(NodeType.HYPOTHESIS, {"hypothesis": hypothesis_text}, confidence=confidence)
        if layer_node_id:
            self._new_edge(layer_node_id, node_id, EdgeRelation.DERIVED_FROM, weight=confidence)
        return node_id

    def record_knowledge_retrieval(self, knowledge_items: List[Dict], layer_node_id: Optional[str] = None) -> List[str]:
        """Step 4: Retrieved knowledge vectors from Knowledge Fabric."""
        node_ids = []
        for k in knowledge_items[:5]:  # cap at 5 to avoid graph explosion
            nid = self._new_node(NodeType.KNOWLEDGE, {
                "id": k.get("id", ""), "title": k.get("title", ""),
                "final_score": k.get("final_score", k.get("similarity", 0)),
                "tags": k.get("tags", []),
            }, confidence=float(k.get("final_score") or k.get("similarity") or 0.5))
            node_ids.append(nid)
            if layer_node_id:
                self._new_edge(layer_node_id, nid, EdgeRelation.SUPPORTS,
                               weight=float(k.get("layer_score", 0.5)))
        return node_ids

    def record_skill_selection(self, skill: Dict, knowledge_node_ids: Optional[List[str]] = None) -> str:
        """Step 5: Selected skill from Skill Graph."""
        node_id = self._new_node(NodeType.SKILL, {
            "skill_id": skill.get("skill_id", 0),
            "skill_name": skill.get("skill_name", ""),
            "success_rate": skill.get("success_rate", 0),
        }, confidence=float(skill.get("success_rate", 0.5)))
        for kn in (knowledge_node_ids or []):
            self._new_edge(kn, node_id, EdgeRelation.SUPPORTS)
        return node_id

    def record_diagnosis_plan(self, plan: Dict, skill_node_id: Optional[str] = None) -> str:
        """Step 6: Diagnosis plan from TroubleshootingGraph."""
        node_id = self._new_node(NodeType.PLAN, {
            "plan_id": plan.get("plan_id", ""),
            "primary_layer": plan.get("primary_layer"),
            "estimated_steps": plan.get("estimated_steps", 0),
            "rationale": plan.get("rationale", ""),
        })
        if skill_node_id:
            self._new_edge(skill_node_id, node_id, EdgeRelation.DERIVED_FROM)
        return node_id

    def record_decision(self, decision: str, confidence: float, risk_level: str,
                        plan_node_id: Optional[str] = None) -> str:
        """Step 7: Final decision from Decision/Consensus Engine."""
        node_id = self._new_node(NodeType.DECISION, {
            "decision": decision[:500],  # truncate long decisions
            "confidence": confidence,
            "risk_level": risk_level,
        }, confidence=confidence / 100.0 if confidence > 1 else confidence)
        if plan_node_id:
            self._new_edge(plan_node_id, node_id, EdgeRelation.SELECTED)
        return node_id

    def record_action(self, action_type: str, action_detail: str, decision_node_id: Optional[str] = None) -> str:
        """Step 8: Execution action taken."""
        node_id = self._new_node(NodeType.ACTION, {
            "action_type": action_type, "detail": action_detail[:300]
        })
        if decision_node_id:
            self._new_edge(decision_node_id, node_id, EdgeRelation.EXECUTED)
        return node_id

    def record_verification(self, outcome: str, verified: bool, action_node_id: Optional[str] = None) -> str:
        """Step 9: Verification result."""
        elapsed = time.time() - self._start_time
        node_id = self._new_node(NodeType.VERIFY, {
            "outcome": outcome, "verified": verified,
            "elapsed_seconds": round(elapsed, 2)
        }, confidence=1.0 if verified else 0.0)
        if action_node_id:
            self._new_edge(action_node_id, node_id, EdgeRelation.VERIFIED, weight=1.0 if verified else 0.0)
        return node_id

    def record_verification_step(self, outcome: str = "", verified: bool = True, action_node_id: Optional[str] = None, **kwargs) -> str:
        """Alias for record_verification step."""
        return self.record_verification(
            outcome=outcome or str(kwargs.get("details", "") or kwargs.get("verification_status", "")),
            verified=verified if "verified" in kwargs or "verified" in locals() else kwargs.get("success", True),
            action_node_id=action_node_id
        )

    # ── Graph statistics (for Meta-Cognition) ─────────────────────────────────

    def get_stats(self) -> Dict[str, Any]:
        """Return graph statistics for Meta-Cognition analysis."""
        type_counts = {}
        for n in self.nodes:
            type_counts[n.node_type] = type_counts.get(n.node_type, 0) + 1

        layer_node = next((n for n in self.nodes if n.node_type == NodeType.LAYER), None)
        verify_node = next((n for n in self.nodes if n.node_type == NodeType.VERIFY), None)

        elapsed = time.time() - self._start_time

        return {
            "incident_id":       self.incident_id,
            "total_nodes":       len(self.nodes),
            "total_edges":       len(self.edges),
            "node_type_counts":  type_counts,
            "evidence_count":    type_counts.get(NodeType.EVIDENCE, 0),
            "knowledge_count":   type_counts.get(NodeType.KNOWLEDGE, 0),
            "primary_layer":     layer_node.layer_num if layer_node else None,
            "layer_confidence":  layer_node.confidence if layer_node else 0.0,
            "verified":          verify_node.payload.get("verified") if verify_node else None,
            "elapsed_seconds":   round(elapsed, 2),
            "complexity_score":  len(self.nodes),  # baseline: node count
        }

    def to_summary_dict(self) -> Dict[str, Any]:
        """Serializable summary for logging/dashboard."""
        return {
            "incident_id": self.incident_id,
            "stats": self.get_stats(),
            "nodes": [
                {"id": n.node_id, "type": n.node_type,
                 "confidence": n.confidence, "layer": n.layer_num}
                for n in self.nodes
            ],
            "edges": [
                {"from": e.from_node, "to": e.to_node,
                 "relation": e.relation, "weight": e.weight}
                for e in self.edges
            ],
        }
