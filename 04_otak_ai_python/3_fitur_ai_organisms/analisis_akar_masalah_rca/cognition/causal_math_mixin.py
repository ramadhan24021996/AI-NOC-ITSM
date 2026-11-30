"""Timestamp parsing, symptom extraction, cycle detection, and confidence propagation."""

import logging
import re
import time
from datetime import datetime, timezone
from typing import Any, Dict, List

logger = logging.getLogger("CAUSAL_ENGINE")


def _parse_incident_time(inc: Dict[str, Any]) -> float:
    """Parses timestamp from incident dict, handling float, int, or ISO strings."""
    for field in ["timestamp", "created_at", "first_seen", "time"]:
        val = inc.get(field)
        if isinstance(val, (int, float)):
            return float(val)
        if isinstance(val, str) and val.strip():
            try:
                clean_str = val.replace("Z", "+00:00")
                return datetime.fromisoformat(clean_str).timestamp()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
    return time.time()


def _extract_symptom_text(inc: Dict[str, Any]) -> str:
    """Extracts all textual clues from an incident to diagnose failure typology."""
    parts = [
        str(inc.get("description", "")),
        str(inc.get("component", "")),
        str(inc.get("title", "")),
        str(inc.get("symptom", "")),
        str(inc.get("failure_type", ""))
    ]
    if "symptoms" in inc:
        s = inc["symptoms"]
        if isinstance(s, list):
            parts.extend([str(x) for x in s])
        else:
            parts.append(str(s))
    if "metadata" in inc and isinstance(inc["metadata"], dict):
        parts.append(str(inc["metadata"].get("type", "")))
        parts.append(str(inc["metadata"].get("description", "")))
    return " ".join(parts).lower()


class CausalMathMixin:
    """Provides causal graph chain construction, cycle breaking, and score propagation."""

    def _build_causal_chain(self, root_incident: Dict[str, Any]) -> str:
        # Build actual DAG causal chain via ServiceDependencyMap
        component = root_incident.get("component", "Unknown")
        involved_services = [component]
        if "affected_components" in root_incident:
            if isinstance(root_incident["affected_components"], list):
                involved_services.extend(root_incident["affected_components"])
            
        correlation = self.sdm.correlate_evidence_to_graph({
            "involved_services": involved_services
        })
        
        chain_list = correlation.get("dependency_chain", [])
        if not chain_list:
            chain_list = involved_services
            
        return " ➔ ".join(str(node) for node in chain_list)

    def _detect_and_break_cycles(self, edges: List[Dict]) -> List[Dict]:
        """
        Tahap Causal DAG v2: Cycle Detection.
        Mendeteksi siklus dalam Directed Graph (DAG) menggunakan DFS dan memutus
        siklus dengan menghapus edge berbobot (weight) terendah.
        """
        from collections import defaultdict
        
        adj = defaultdict(list)
        edge_map = {}
        for idx, e in enumerate(edges):
            u, v = e.get("from"), e.get("to")
            if u and v:
                adj[u].append(v)
                edge_map[(u, v)] = (idx, e.get("weight", 0.5))
                
        visited = set()
        rec_stack = set()
        edges_to_remove = set()
        
        def dfs(node):
            visited.add(node)
            rec_stack.add(node)
            for neighbor in adj[node]:
                if neighbor not in visited:
                    if dfs(neighbor):
                        return True
                elif neighbor in rec_stack:
                    # Cycle detected! (node -> neighbor is a back-edge)
                    logger.warning(f"[CAUSAL DAG v2] Cycle detected between {node} and {neighbor}! Breaking cycle.")
                    idx, _ = edge_map[(node, neighbor)]
                    edges_to_remove.add(idx)
                    return True
            rec_stack.remove(node)
            return False
            
        for n in list(adj.keys()):
            if n not in visited:
                dfs(n)
                
        # Return edges filtering out back-edges
        return [e for i, e in enumerate(edges) if i not in edges_to_remove]

    def _propagate_confidence(self, nodes: List[Dict], edges: List[Dict], root_id: str) -> None:
        """
        Tahap Causal DAG v2: Confidence Propagation & Edge Weighting.
        Menghitung propagated_confidence downstream berdasarkan:
        NodeConfidence = ParentConfidence * EdgeWeight
        """
        from collections import defaultdict, deque
        
        adj = defaultdict(list)
        for e in edges:
            adj[e.get("from")].append((e.get("to"), e.get("weight", 1.0)))
            
        node_map = {n["id"]: n for n in nodes}
        
        # Inisialisasi Root
        if root_id in node_map:
            node_map[root_id]["propagated_confidence"] = node_map[root_id].get("base_confidence", 1.0)
            
        queue = deque([root_id])
        visited = {root_id}
        
        # Tahap 2: Hitung Probabilitas dengan Bayesian Noisy-OR
        # P(Child) = 1 - Product_i(1 - P(Child | Parent_i) * P(Parent_i))
        
        # Track incoming probabilities for each node: list of (P(Child | Parent_i) * P(Parent_i))
        incoming_probs = defaultdict(list)
        
        while queue:
            curr = queue.popleft()
            curr_conf = node_map.get(curr, {}).get("propagated_confidence", 0.0)
            
            for neighbor, weight in adj[curr]:
                if not node_map.get(neighbor): continue
                
                # Independent causal contribution
                contribution = curr_conf * weight
                incoming_probs[neighbor].append(contribution)
                
                # Hitung Bayesian Noisy-OR
                # P = 1 - ( (1 - p1) * (1 - p2) * ... )
                product_not_happening = 1.0
                for p in incoming_probs[neighbor]:
                    product_not_happening *= (1.0 - p)
                
                new_bayes_conf = 1.0 - product_not_happening
                node_map[neighbor]["propagated_confidence"] = round(new_bayes_conf, 3)
                    
                if neighbor not in visited:
                    visited.add(neighbor)
                    queue.append(neighbor)
