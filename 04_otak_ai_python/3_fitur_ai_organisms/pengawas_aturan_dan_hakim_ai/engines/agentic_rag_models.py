"""Actionable RAG Plan DTO and Corrective RAG (CRAG) adaptive evaluator."""

from dataclasses import dataclass, field
from typing import Any, Dict, List, Tuple


@dataclass
class AgenticRAGPlanDTO:
    """
    Output DTO terstruktur hasil eksekusi Agentic RAG.
    Dapat langsung dieksekusi oleh ExecutionOrchestrator dan disuarakan JARVIS.
    """
    query: str
    target_device: str
    root_cause_hypothesis: str
    relevance_score: float
    is_crag_triggered: bool
    evidence_sources: List[Dict[str, Any]] = field(default_factory=list)
    executable_actions: List[Dict[str, Any]] = field(default_factory=list)
    risk_level: str = "LOW"             # LOW | MEDIUM | HIGH | CRITICAL
    confidence_score: float = 0.85
    narrative_for_voice: str = ""
    latency_ms: int = 0
    reasoning_steps: List[str] = field(default_factory=list)
    observability_metrics: Dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> Dict[str, Any]:
        return {
            "query": self.query,
            "target_device": self.target_device,
            "root_cause_hypothesis": self.root_cause_hypothesis,
            "relevance_score": round(self.relevance_score, 3),
            "is_crag_triggered": self.is_crag_triggered,
            "evidence_sources": self.evidence_sources,
            "executable_actions": self.executable_actions,
            "risk_level": self.risk_level,
            "confidence_score": round(self.confidence_score, 3),
            "narrative_for_voice": self.narrative_for_voice,
            "latency_ms": self.latency_ms,
            "reasoning_steps": self.reasoning_steps,
            "observability_metrics": self.observability_metrics,
        }


# ─────────────────────────────────────────────────────────────────────────────
# CORRECTIVE RAG (CRAG) EVALUATOR & REFORMULATOR
# ─────────────────────────────────────────────────────────────────────────────

class CorrectiveRAGEvaluator:
    """
    Mengevaluasi hasil pencarian RAG dengan Adaptive Thresholding berdasarkan Severity.
    
    Tingkat Relevansi Minimum (Adaptive Threshold):
      - CRITICAL: 0.85 (Presisi tinggi untuk insiden kritis, cepat memicu CRAG jika belum yakin)
      - HIGH    : 0.75
      - MEDIUM  : 0.65
      - LOW     : 0.55
      - INFO    : 0.50 (Default permisif untuk query informasi umum)
    
    Jika skor relevansi < threshold untuk severity tersebut:
      - Reformulasi sub-query dengan memperluas terminologi domain NOC
      - Memicu pencarian GraphRAG (KnowledgeGraph) sebagai suplemen topologi
    """

    DEFAULT_THRESHOLD = 0.70

    SEVERITY_THRESHOLDS = {
        "CRITICAL": 0.85,
        "HIGH":     0.75,
        "MEDIUM":   0.65,
        "LOW":      0.55,
        "INFO":     0.50,
    }

    TECHNICAL_SYNONYMS = {
        "printer": ["spooler", "print jobs", "printer driver", "paper jam", "thermal printer"],
        "kasir": ["pos terminal", "checkout pc", "kasir store", "pos db lock"],
        "server": ["database host", "backend node", "primary server", "app server"],
        "offline": ["unreachable", "ping drop", "network disconnect", "timeout"],
        "lambat": ["high latency", "cpu bottleneck", "memory leak", "disk queue length"],
        "cpu": ["processor overload", "high utilization", "wmiprvse", "thread exhaustion"],
        "ram": ["memory leak", "oomkilled", "swap usage", "high memory allocation"],
        "memory": ["memory leak", "oomkilled", "swap usage", "high memory allocation"],
        "disk": ["storage full", "disk space running out", "high iops", "disk queue stall"],
        "bgp": ["flapping", "neighbor down", "peering drop", "route flap"],
        "vpn": ["tunnel down", "disconnect", "session expired", "rasdial"],
        "nats": ["deserialization error", "connection refused", "jetstream timeout", "deadletter"],
        "database": ["db lock", "query timeout", "connection pool exhausted", "deadlock"],
        "sql": ["query timeout", "connection pool exhausted", "db lock", "deadlock"],
    }

    @classmethod
    def get_threshold(cls, severity: str = "INFO") -> float:
        """Mendapatkan threshold relevansi RAG adaptif sesuai severity insiden."""
        if not severity:
            return cls.DEFAULT_THRESHOLD
        sev_upper = severity.upper().strip()
        return cls.SEVERITY_THRESHOLDS.get(sev_upper, cls.DEFAULT_THRESHOLD)

    @classmethod
    def evaluate(cls, results: List[Dict[str, Any]], severity: str = "INFO") -> Tuple[float, bool]:
        """
        Returns (max_relevance_score, is_low_relevance).
        is_low_relevance is True jika max_relevance_score < threshold (adaptive per severity).
        """
        threshold = cls.get_threshold(severity)
        if not results:
            return 0.0, True

        scores = []
        for r in results:
            raw_val = (
                r.get("similarity_score") or
                r.get("score") or
                r.get("similarity") or
                r.get("rrf_score") or
                r.get("rerank_score") or
                0.0
            )
            try:
                score = float(raw_val)
            except (ValueError, TypeError):
                score = 0.0
            scores.append(score)

        max_score = max(scores) if scores else 0.0
        is_low = max_score < threshold
        return max_score, is_low

    @classmethod
    def reformulate_query(cls, query: str, device: str = "") -> List[str]:
        """
        Menghasilkan sub-queries tambahan untuk perbaikan pencarian RAG.
        """
        sub_queries = [query]
        q_lower = query.lower()

        if device and device.lower() not in q_lower:
            sub_queries.append(f"{query} pada perangkat {device}")

        for term, synonyms in cls.TECHNICAL_SYNONYMS.items():
            if term in q_lower:
                for syn in synonyms[:2]:
                    sub_q = f"{query} {syn}"
                    if sub_q not in sub_queries:
                        sub_queries.append(sub_q)

        return sub_queries[:4]
