"""
Enterprise AI OS — Hypothesis Engine
Sprint: Gap Closure 1C + 1D

Purpose:
    Generate N root-cause hypothesis candidates from evidence, then validate
    each hypothesis against Counter Evidence from the real database.

Pipeline:
    Evidence -> [Hypothesis A, B, C, D, E]
    -> Score per hypothesis
    -> Counter Evidence validation (reduce score if rebuttal evidence found)
    -> Ranking -> Best Root Cause

ZERO-MOCK: Scoring based on real data from telemetry_logs, osi_taxonomy,
and evidence_fabric. Counter evidence pulled from live telemetry.
"""

import logging
import os
from typing import Dict, List, Any, Optional
from dataclasses import dataclass, field

logger = logging.getLogger("HYPOTHESIS_ENGINE")

from .hypothesis_validation_mixin import Hypothesis, HypothesisValidationMixin


class HypothesisEngine(HypothesisValidationMixin):
    """
    Menghasilkan N hipotesis berdasarkan evidence dan OSI classification,
    kemudian memvalidasi setiap hipotesis dengan Counter Evidence.
    """

    # Peta layer OSI ke hipotesis umum
    LAYER_HYPOTHESIS_MAP = {
        1: [
            ("Hardware failure atau power issue", 1, "Physical Layer"),
            ("Cable atau fiber disconnect", 1, "Physical Layer"),
            ("Temperature overload perangkat", 1, "Physical Layer"),
        ],
        2: [
            ("VLAN misconfiguration atau STP loop", 2, "Data Link Layer"),
            ("MAC table overflow atau broadcast storm", 2, "Data Link Layer"),
            ("Duplex mismatch pada interface", 2, "Data Link Layer"),
        ],
        3: [
            ("IP conflict atau routing failure", 3, "Network Layer"),
            ("Gateway unreachable atau ARP failure", 3, "Network Layer"),
            ("BGP/OSPF route flap", 3, "Network Layer"),
        ],
        4: [
            ("TCP connection timeout atau SYN flood", 4, "Transport Layer"),
            ("Port unreachable atau firewall drop", 4, "Transport Layer"),
            ("Retransmission storm karena packet loss", 4, "Transport Layer"),
        ],
        5: [
            ("Session expired atau authentication failure", 5, "Session Layer"),
            ("SMB session disconnect", 5, "Session Layer"),
        ],
        6: [
            ("TLS/SSL certificate expired atau invalid", 6, "Presentation Layer"),
            ("Encryption handshake failure", 6, "Presentation Layer"),
        ],
        7: [
            ("Application crash atau OOM (Out of Memory)", 7, "Application Layer"),
            ("Database connection pool exhausted", 7, "Application Layer"),
            ("DNS resolution failure", 7, "Application Layer"),
            ("API endpoint down atau rate limited", 7, "Application Layer"),
        ],
    }

    def __init__(self, db_conn=None):
        self.conn = db_conn

    def _get_conn(self):
        if self.conn and not getattr(self.conn, "closed", 1):
            return self.conn
        try:
            from shared.db_pool import get_db_connection
            return get_db_connection()
        except ImportError:
            try:
                from shared.db_pool import get_db_connection
                return get_db_connection()
            except ImportError:
                import psycopg2
                db_host = os.getenv("DB_HOST", "postgres")
                db_port = int(os.getenv("DB_PORT", "5433" if db_host in ("127.0.0.1", "localhost") else "5432"))
                return psycopg2.connect(
                    host=db_host,
                    port=db_port,
                    database=os.getenv("DB_NAME", "osi_system"),
                    user=os.getenv("DB_USER", "postgres"),
                    password=os.getenv("DB_PASSWORD", "")
                )

    def generate(
        self,
        osi_layer: int,
        symptoms_text: str,
        evidence_pkg: Optional[Dict] = None,
        hostname: str = "UNKNOWN",
        max_hypotheses: int = 5
    ) -> List[Hypothesis]:
        """
        Hasilkan N hipotesis kandidat berdasarkan OSI layer + symptoms.
        Returns sorted list (highest score first).
        """
        candidates = []

        # Ambil template dari peta layer yang terdeteksi + layer ±1 (cascading)
        layers_to_check = {osi_layer}
        if osi_layer > 1:
            layers_to_check.add(osi_layer - 1)
        if osi_layer < 7:
            layers_to_check.add(osi_layer + 1)

        idx = 0
        for layer in sorted(layers_to_check):
            templates = self.LAYER_HYPOTHESIS_MAP.get(layer, [])
            for text, lnum, llabel in templates:
                h = Hypothesis(
                    id=f"H{idx+1:02d}",
                    text=text,
                    osi_layer=lnum,
                    osi_label=llabel,
                    base_score=60.0 if lnum == osi_layer else 35.0  # Layer utama lebih tinggi
                )

                # Score berdasarkan keyword match di symptoms
                keywords = text.lower().split()
                symptoms_lower = symptoms_text.lower()
                keyword_hits = sum(1 for kw in keywords if len(kw) > 3 and kw in symptoms_lower)
                h.evidence_score = min(30.0, keyword_hits * 10.0)
                if keyword_hits > 0:
                    h.supporting_evidence.append(f"Keyword match ({keyword_hits} hits): '{text}'")

                candidates.append(h)
                idx += 1

        # Score dari evidence fabric quality
        if evidence_pkg:
            quality = evidence_pkg.get("quality", {})
            completeness = float(quality.get("completeness_score", 0.5))
            for h in candidates:
                h.evidence_score += completeness * 10.0

        # Historical score dari database
        self._enrich_historical_score(candidates, hostname)

        # Counter Evidence validation
        self._validate_counter_evidence(candidates, hostname)

        # Hitung final score
        for h in candidates:
            h.calculate_final()

        # Sort dan ambil top N
        candidates.sort(key=lambda x: x.final_score, reverse=True)
        top = candidates[:max_hypotheses]

        logger.info(
            f"[HYPOTHESIS] Generated {len(top)} hypotheses for layer {osi_layer} "
            f"on host '{hostname}'. Best: '{top[0].text}' (score={top[0].final_score:.1f})"
            if top else f"[HYPOTHESIS] No hypotheses generated for layer {osi_layer}"
        )
        return top


_instance: Optional[HypothesisEngine] = None


def get_hypothesis_engine(db_conn=None) -> HypothesisEngine:
    global _instance
    if _instance is None:
        _instance = HypothesisEngine(db_conn=db_conn)
    elif db_conn and _instance.conn != db_conn:
        _instance.conn = db_conn
    return _instance
