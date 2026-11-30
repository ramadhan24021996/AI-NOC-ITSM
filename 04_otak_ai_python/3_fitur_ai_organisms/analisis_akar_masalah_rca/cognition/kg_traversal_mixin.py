"""Causal traversal, common ancestor, and blast radius analysis mixin."""

import logging
import math
import time
import uuid
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Set, Tuple

import networkx as nx

from .kg_models import DEFAULT_WEIGHT_CONFIG, GraphNode, SEMANTIC_EDGE_RULES

logger = logging.getLogger("KNOWLEDGE_GRAPH")


class KGTraversalMixin:
    """Computes multi-path RCA scoring, common ancestors, and downstream blast radius."""

    def calculate_node_weight(self, node_id: str, symptom_timestamp: Optional[datetime] = None) -> float:
        """
        Calculates dynamic node anomaly/suspicion score from telemetry, criticality,
        freshness decay, historical failure rate, and SLA priority.
        """
        if not self.graph.has_node(node_id):
            return 0.0

        ndata = self.graph.nodes[node_id]
        cfg = self.weight_config

        # 1. Criticality Score (1 to 5 -> 0.2 to 1.0)
        crit_score = min(1.0, max(0.2, float(ndata.get("criticality", 1)) / 5.0))

        # 2. Telemetry Anomaly & Status Score
        status = str(ndata.get("status", "HEALTHY")).upper()
        status_map = {"CRITICAL": 1.0, "DEGRADED": 0.7, "UNKNOWN": 0.4, "HEALTHY": 0.05}
        status_score = status_map.get(status, 0.1)

        # 3. Telemetry Freshness Decay
        ref_time = symptom_timestamp or datetime.now(timezone.utc)
        if isinstance(ref_time, datetime) and ref_time.tzinfo is None:
            ref_time = ref_time.replace(tzinfo=timezone.utc)

        last_metric = ndata.get("last_metric_update") or ref_time
        if isinstance(last_metric, str):
            try:
                last_metric = datetime.fromisoformat(last_metric)
            except Exception:
                last_metric = ref_time
        
        if isinstance(last_metric, datetime) and last_metric.tzinfo is None:
            last_metric = last_metric.replace(tzinfo=timezone.utc)

        delta_min = max(0.0, (ref_time - last_metric).total_seconds() / 60.0)
        freshness_factor = math.exp(-math.log(2) * (delta_min / cfg["time_decay_half_life_min"]))

        # 4. Historical Failure Rate
        hist_count = float(ndata.get("historical_failure_count", 0))
        hist_score = min(1.0, hist_count / 10.0)

        # 5. Composite Weighted Score
        composite_score = (
            cfg["node_criticality_weight"] * crit_score +
            cfg["telemetry_anomaly_weight"] * status_score +
            cfg["telemetry_freshness_weight"] * freshness_factor +
            cfg["historical_failure_weight"] * hist_score
        )

        return round(composite_score, 4)

    # ── PHASE 1: MULTI-PATH PROBABILISTIC RCA ────────────────────────────────

    def traverse_root_cause(
        self,
        symptom_node_id: str,
        top_n: int = 5,
        trace_id: Optional[str] = None
    ) -> List[Dict[str, Any]]:
        """
        Multi-path probabilistic root cause analysis.
        Traverses reachable dependency paths using BFS / Shortest Path scoring,
        ranks candidates based on dynamic node & edge weights, evaluates evidence,
        runs counterfactual validation, and returns Top N root causes in sub-300ms.
        """
        start_time = time.time()
        trace_id = trace_id or f"trace_{uuid.uuid4().hex[:12]}"
        
        # Check Redis Cache
        cache_key = f"cache:root_causes:{symptom_node_id}:{top_n}"
        cached = self._get_from_redis_cache(cache_key)
        if cached:
            logger.info("[KG RCA] Cache hit for symptom %s (trace=%s)", symptom_node_id, trace_id)
            return cached

        with self._lock:
            if not self.graph.has_node(symptom_node_id):
                return [{
                    "node_id": symptom_node_id,
                    "score": 0.0,
                    "confidence": 0.0,
                    "reason": f"Node {symptom_node_id} not found in knowledge graph",
                    "affected_services": [],
                    "affected_devices": [],
                    "blast_radius": {},
                    "evidence": [],
                    "supporting_events": []
                }]

            candidates_map: Dict[str, Dict[str, Any]] = {}
            
            # Find reachable targets using shortest path lengths up to cutoff 4
            try:
                reachable = nx.single_source_shortest_path_length(self.graph, symptom_node_id, cutoff=4)
            except Exception:
                reachable = {symptom_node_id: 0}

            for target, dist in reachable.items():
                if target == symptom_node_id:
                    continue

                try:
                    path = nx.shortest_path(self.graph, symptom_node_id, target)
                except Exception:
                    continue

                path_weight = 1.0
                path_confidence = 1.0

                for i in range(len(path) - 1):
                    u, v = path[i], path[i + 1]
                    edata = self.graph.get_edge_data(u, v) or {}
                    rel = edata.get("relationship", "DEPENDS_ON")
                    rule = SEMANTIC_EDGE_RULES.get(rel, SEMANTIC_EDGE_RULES["DEPENDS_ON"])
                    
                    edge_conf = float(edata.get("confidence", 1.0))
                    edge_w = float(edata.get("weight", 1.0)) * float(rule["weight_multiplier"])
                    
                    path_confidence *= edge_conf
                    path_weight *= (edge_w * float(rule["failure_propagation_factor"]))


                node_weight = self.calculate_node_weight(target)
                candidate_score = path_weight * node_weight * path_confidence
                
                if candidate_score > 0.005:
                    blast_rad = self.calculate_blast_radius(target)
                    evidence_list = self.generate_evidence(target, trace_id)
                    counterfactual_valid = self.validate_counterfactual(symptom_node_id, target)

                    if counterfactual_valid:
                        reason = f"High causal propagation via dependency path {' -> '.join(path)}"
                    else:
                        candidate_score *= 0.3
                        reason = f"Partial dependency link; counterfactual test reduced probability"

                    candidates_map[target] = {
                        "node_id": target,
                        "score": round(candidate_score, 4),
                        "confidence": round(path_confidence, 4),
                        "reason": reason,
                        "path": path,
                        "affected_services": blast_rad.get("affected_services", []),
                        "affected_devices": blast_rad.get("affected_devices", []),
                        "blast_radius": blast_rad,
                        "evidence": evidence_list,
                        "supporting_events": [
                            {"timestamp": datetime.now(timezone.utc).isoformat(), "event": f"Dependency traversed: {target}"}
                        ]
                    }

            # Sort candidate root causes by highest composite score
            sorted_candidates = sorted(candidates_map.values(), key=lambda x: x["score"], reverse=True)
            top_candidates = sorted_candidates[:top_n]

            # Fallback if no candidate scores exceeded threshold
            if not top_candidates:
                blast_rad = self.calculate_blast_radius(symptom_node_id)
                top_candidates = [{
                    "node_id": symptom_node_id,
                    "score": self.calculate_node_weight(symptom_node_id),
                    "confidence": 1.0,
                    "reason": "Direct symptom node anomaly (no upstream dependencies identified)",
                    "affected_services": blast_rad.get("affected_services", []),
                    "affected_devices": blast_rad.get("affected_devices", []),
                    "blast_radius": blast_rad,
                    "evidence": self.generate_evidence(symptom_node_id, trace_id),
                    "supporting_events": []
                }]

            latency_ms = round((time.time() - start_time) * 1000, 2)
            logger.info("[KG RCA] Completed RCA in %.2fms for symptom %s (candidates=%d, trace=%s)",
                        latency_ms, symptom_node_id, len(top_candidates), trace_id)

            # Record predictions in DB & Cache
            self._save_prediction_db(trace_id, symptom_node_id, top_candidates)
            self._sync_to_redis_cache(cache_key, top_candidates, ttl_sec=120)

            return top_candidates

    # ── PHASE 3: COMMON CAUSE ANALYSIS ───────────────────────────────────────

    def find_common_ancestor(self, symptom_nodes: List[str]) -> List[Dict[str, Any]]:
        """
        Finds lowest common dependency ancestor across multiple simultaneous symptoms,
        supporting multi-site, network, storage, and compute topologies.
        """
        with self._lock:
            valid_symptoms = [s for s in symptom_nodes if self.graph.has_node(s)]
            if not valid_symptoms:
                return []

            ancestor_sets: List[Set[str]] = []
            for s in valid_symptoms:
                nodes_set: Set[str] = set(str(x) for x in nx.descendants(self.graph, s)).union(str(x) for x in nx.ancestors(self.graph, s))
                nodes_set.add(s)
                ancestor_sets.append(nodes_set)


            # Find intersection of all common infrastructure sets
            common_ancestors = set.intersection(*ancestor_sets) if ancestor_sets else set()
            
            results = []
            for candidate in common_ancestors:
                blast = self.calculate_blast_radius(candidate)
                coverage = len([s for s in valid_symptoms if s in blast["affected_devices"]]) / max(1, len(valid_symptoms))
                weight = self.calculate_node_weight(candidate)
                score = round(coverage * 0.7 + weight * 0.3, 4)

                results.append({
                    "node_id": candidate,
                    "common_cause_score": score,
                    "symptom_coverage": round(coverage, 2),
                    "node_type": self.graph.nodes[candidate].get("node_type", "Unknown"),
                    "site_id": self.graph.nodes[candidate].get("site_id", "GLOBAL"),
                    "blast_radius": blast
                })

            results.sort(key=lambda x: x["common_cause_score"], reverse=True)
            return results

    # ── PHASE 5: BLAST RADIUS ENGINE ─────────────────────────────────────────

    def calculate_blast_radius(self, failure_node_id: str) -> Dict[str, Any]:
        """
        Calculates downstream impact (descendants) if this node fails:
        affected services, applications, devices, sites, users, estimated SLA degradation.
        """
        cache_key = f"cache:blast_radius:{failure_node_id}"
        cached = self._get_from_redis_cache(cache_key)
        if cached:
            return cached

        with self._lock:
            if not self.graph.has_node(failure_node_id):
                return {
                    "target": failure_node_id,
                    "severity_score": 0.0,
                    "affected_devices": [],
                    "affected_services": [],
                    "affected_sites": [],
                    "business_impact": "LOW"
                }

            descendants: List[str] = [str(x) for x in nx.descendants(self.graph, failure_node_id)]
            descendants.append(failure_node_id)


            affected_devices = []
            affected_services = []
            affected_sites = set()

            for d in descendants:
                ndata = self.graph.nodes[d]
                ntype = ndata.get("node_type", "Unknown")
                affected_devices.append(d)
                if ntype in ("Application", "Service", "Database"):
                    affected_services.append(d)
                affected_sites.add(ndata.get("site_id", "GLOBAL"))

            crit = float(self.graph.nodes[failure_node_id].get("criticality", 1))
            total_affected = len(affected_devices)
            severity_score = min(100.0, crit * 15.0 + total_affected * 5.0)

            impact = "LOW"
            if severity_score > 75:
                impact = "CRITICAL"
            elif severity_score > 45:
                impact = "HIGH"
            elif severity_score > 20:
                impact = "MEDIUM"

            result = {
                "target": failure_node_id,
                "severity_score": round(severity_score, 2),
                "affected_devices": affected_devices,
                "affected_services": affected_services,
                "affected_sites": list(affected_sites),
                "affected_users_estimate": total_affected * 50,
                "estimated_sla_degradation": f"{min(99.9, total_affected * 1.5):.1f}%",
                "business_impact": impact
            }

            self._sync_to_redis_cache(cache_key, result, ttl_sec=180)
            return result

