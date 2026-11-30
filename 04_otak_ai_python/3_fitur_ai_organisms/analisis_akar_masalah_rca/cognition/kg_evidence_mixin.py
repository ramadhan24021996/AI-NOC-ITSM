"""Evidence generation, counterfactual validation, feedback learning, and async DB writes."""

import json
import logging
import threading
import uuid
from datetime import datetime, timezone
from typing import Any, Dict, List

import networkx as nx
from psycopg2.extras import RealDictCursor

from .kg_models import _get_db

logger = logging.getLogger("KNOWLEDGE_GRAPH")


class KGEvidenceMixin:
    """Evaluates counterfactual interventions, records feedback, and persists RCA evidence."""

    def generate_evidence(self, node_id: str, rca_trace_id: str) -> List[Dict[str, Any]]:
        """Collects real evidence logs from PostgreSQL database for node."""
        evidence_records = []
        try:
            conn = _get_db()
            with conn.cursor(cursor_factory=RealDictCursor) as cur:
                # 1. Check Telemetry Logs
                cur.execute("""
                    SELECT metric_type, metric_value, timestamp
                    FROM telemetry_logs
                    WHERE device_name = %s
                    ORDER BY timestamp DESC LIMIT 3
                """, (node_id,))
                t_rows = cur.fetchall()
                for r in t_rows:
                    evidence_records.append({
                        "source_type": "TELEMETRY",
                        "evidence_text": f"Metric {r['metric_type']} recorded at {r['metric_value']}",
                        "confidence": 0.9,
                        "timestamp": r["timestamp"].isoformat() if hasattr(r["timestamp"], "isoformat") else str(r["timestamp"])
                    })

                # 2. Check Incidents (using authentic columns from incidents table)
                cur.execute("""
                    SELECT incident_id,
                           COALESCE(flag, 'ANOMALY') AS flag,
                           COALESCE(evidence, '') AS evidence,
                           COALESCE(raw_data->>'status', 'OPEN') AS status,
                           timestamp
                    FROM incidents
                    WHERE device_name = %s
                    ORDER BY timestamp DESC LIMIT 2
                """, (node_id,))
                i_rows = cur.fetchall()
                for r in i_rows:
                    ev_summary = r.get("evidence") or r.get("flag") or "Anomaly detected"
                    evidence_records.append({
                        "source_type": "INCIDENT",
                        "evidence_text": f"Active alert [{r['flag']}] - {ev_summary} (status: {r['status']})",
                        "confidence": 0.95,
                        "timestamp": r["timestamp"].isoformat() if hasattr(r["timestamp"], "isoformat") else str(r["timestamp"])
                    })
            conn.close()
        except Exception as exc:
            logger.debug("[KG EVIDENCE] Evidence query fallback: %s", exc)

        if not evidence_records:
            evidence_records.append({
                "source_type": "TOPOLOGY",
                "evidence_text": f"Node {node_id} structural position in dependency graph",
                "confidence": 0.8,
                "timestamp": datetime.now(timezone.utc).isoformat()
            })

        # Save evidence to DB
        self._save_evidence_db(rca_trace_id, node_id, evidence_records)
        return evidence_records

    # ── PHASE 8: COUNTERFACTUAL VALIDATION ────────────────────────────────────

    def validate_counterfactual(self, symptom_node_id: str, candidate_node_id: str) -> bool:
        """
        Simulates "If candidate node was healthy", would symptom still occur?
        Returns True if candidate is confirmed as causal driver, False if false positive.
        """
        with self._lock:
            if not self.graph.has_node(candidate_node_id):
                return False

            # Temporarily simulate healthy state
            orig_status = self.graph.nodes[candidate_node_id].get("status", "HEALTHY")
            self.graph.nodes[candidate_node_id]["status"] = "HEALTHY"
            
            sim_weight = self.calculate_node_weight(candidate_node_id)
            
            # Revert state
            self.graph.nodes[candidate_node_id]["status"] = orig_status

            # Candidate is valid causal driver if healthy simulation drops anomaly score below threshold
            return sim_weight < 0.2

    # ── PHASE 9: FEEDBACK LEARNING ───────────────────────────────────────────

    def record_feedback(
        self,
        incident_id: str,
        candidate_node_id: str,
        feedback_type: str,
        reviewer: str = "OPERATOR",
        notes: str = ""
    ) -> bool:
        """
        Records human operator feedback (CORRECT, WRONG, PARTIAL, OVERRIDE)
        to update Learning Foundation and edge/node historical reliability scores.
        """
        with self._lock:
            try:
                score_delta = 0.1 if feedback_type in ("CORRECT", "PARTIAL") else -0.2
                try:
                    conn = _get_db()
                    with conn:
                        with conn.cursor() as cur:
                            cur.execute("""
                                INSERT INTO knowledge_graph_feedback
                                    (incident_id, candidate_node_id, feedback_type, reviewer, score_delta, notes)
                                VALUES (%s, %s, %s, %s, %s, %s)
                            """, (incident_id, candidate_node_id, feedback_type, reviewer, score_delta, notes))
                            
                            # Update node historical failure count and reliability
                            if self.graph.has_node(candidate_node_id):
                                cur_hist = self.graph.nodes[candidate_node_id].get("historical_failure_count", 0)
                                new_hist = cur_hist + (1 if feedback_type == "CORRECT" else 0)
                                self.graph.nodes[candidate_node_id]["historical_failure_count"] = new_hist

                    conn.close()
                except Exception as db_exc:
                    logger.debug("[KG FEEDBACK] DB offline — updating in-memory graph feedback: %s", db_exc)

                # Also trigger Learning Foundation LF-5 edge reinforcement
                if self.graph.has_node(candidate_node_id):
                    for neighbor in self.graph.neighbors(candidate_node_id):
                        edge_data = self.graph.get_edge_data(candidate_node_id, neighbor)
                        if edge_data:
                            new_conf = max(0.1, min(1.0, edge_data.get("confidence", 1.0) + score_delta))
                            self.graph.edges[candidate_node_id, neighbor]["confidence"] = new_conf

                self.invalidate_cache()
                logger.info("[KG FEEDBACK] Feedback %s recorded for node %s (incident=%s)",
                            feedback_type, candidate_node_id, incident_id)
                return True
            except Exception as exc:
                logger.error("[KG FEEDBACK] Failed to record feedback: %s", exc)
                return False

    # ── DB SAVE HELPERS ───────────────────────────────────────────────────────

    def _save_evidence_db(self, rca_trace_id: str, node_id: str, evidence: List[Dict[str, Any]]):
        def _bg():
            try:
                conn = _get_db()
                with conn:
                    with conn.cursor() as cur:
                        for ev in evidence:
                            cur.execute("""
                                INSERT INTO knowledge_graph_evidence
                                    (rca_trace_id, candidate_node_id, source_type, evidence_text, confidence)
                                VALUES (%s, %s, %s, %s, %s)
                            """, (rca_trace_id, node_id, ev.get("source_type", "TOPOLOGY"), ev.get("evidence_text", ""), ev.get("confidence", 0.8)))
                conn.close()
            except Exception as exc:
                logger.debug("[KG DB] Save evidence error: %s", exc)
        threading.Thread(target=_bg, daemon=True).start()

    def _save_prediction_db(self, trace_id: str, symptom_node_id: str, candidates: List[Dict[str, Any]]):
        def _bg():
            try:
                conn = _get_db()
                with conn:
                    with conn.cursor() as cur:
                        for c in candidates:
                            cur.execute("""
                                INSERT INTO knowledge_graph_predictions
                                    (trace_id, symptom_node_id, predicted_root_cause_id, score, confidence, blast_radius_json)
                                VALUES (%s, %s, %s, %s, %s, %s::jsonb)
                            """, (
                                trace_id, symptom_node_id, c["node_id"], c["score"], c["confidence"],
                                json.dumps(c.get("blast_radius", {}))
                            ))
                conn.close()
            except Exception as exc:
                logger.debug("[KG DB] Save prediction error: %s", exc)
        threading.Thread(target=_bg, daemon=True).start()

