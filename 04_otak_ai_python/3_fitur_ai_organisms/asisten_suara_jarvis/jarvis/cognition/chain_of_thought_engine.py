"""SERVER.jarvis.cognition.chain_of_thought_engine — JARVIS Chain-of-Thought facade."""

from __future__ import annotations

import logging
import time
from typing import Any, Dict, Optional

from .cot_layers_mixin import CoTLayersMixin
from .cot_models import (
    _CLOSER_OK,
    _CLOSER_RECOMMEND,
    _CONFIDENCE_PHRASES,
    _OPENER_CRITICAL,
    _OPENER_OK,
    _OPENER_UNKNOWN,
    _OPENER_WARNING,
    AnalysisLayer,
    ChainOfThoughtResult,
    HypothesisLayer,
    ObservationLayer,
    ValidateLayer,
    _confidence_phrase,
    _pick,
)

logger = logging.getLogger("jarvis.cognition.chain_of_thought")


class ChainOfThoughtEngine(CoTLayersMixin):
    """
    Senior AI reasoning engine untuk JARVIS.
    
    Setiap respons JARVIS melewati pipeline:
    OBSERVE → ANALYZE → HYPOTHESIZE → VALIDATE → RESPOND
    """

    def __init__(self, noc_bridge: Optional[Any] = None):
        self._noc = noc_bridge
        self._incident_cache: List[Dict] = []
        self._cache_age: float = 0.0
        self._cache_ttl: float = 30.0  # 30 detik cache

    def enhance_response(
        self,
        raw_response: str,
        query: str,
        live_data: Optional[Dict[str, Any]] = None,
        show_reasoning: bool = False,
    ) -> ChainOfThoughtResult:
        """
        Entry point utama: enhance respons yang sudah ada dengan CoT reasoning.
        
        Args:
            raw_response: Respons dasar dari handler (sudah berisi data real)
            query: Query text operator
            live_data: Data live yang sudah diambil handler (opsional)
            show_reasoning: Tampilkan chain-of-thought ke user (untuk debug/verbose mode)
        
        Returns:
            ChainOfThoughtResult dengan final_response yang enhanced
        """
        t0 = time.time()
        result = ChainOfThoughtResult()

        try:
            # Pipeline: OBSERVE → ANALYZE → HYPOTHESIZE → VALIDATE
            result.observe = self._observe(query, live_data or {})
            result.analyze = self._analyze(result.observe)
            result.hypothesize = self._hypothesize(result.observe, result.analyze)
            result.validate = self._validate(result.analyze, result.hypothesize, result.observe)

            # Compose final response
            result.final_response = self._compose_response(
                base_response=raw_response,
                obs=result.observe,
                analysis=result.analyze,
                hypo=result.hypothesize,
                validate=result.validate,
                show_reasoning=show_reasoning,
            )
            result.showed_reasoning = show_reasoning

        except Exception as e:
            logger.warning("[CoT] Error in chain-of-thought (returning base response): %s", e)
            result.final_response = raw_response  # Graceful fallback

        result.reasoning_ms = int((time.time() - t0) * 1000)
        logger.debug("[CoT] Reasoning complete: severity=%s confidence=%.2f time=%dms",
                     result.analyze.severity, result.hypothesize.confidence, result.reasoning_ms)
        return result

    def generate_proactive_insight(self, context: Optional[Dict[str, Any]] = None) -> Optional[str]:
        """
        Hasilkan insight proaktif berdasarkan data terkini.
        Dipanggil periodik oleh proactive alert engine.
        """
        incidents = self._get_live_incidents()
        if not incidents:
            return None

        open_inc = [i for i in incidents if str(i.get("status","")).upper() in ["OPEN","ACTIVE","NEW"]]
        crit_inc = [i for i in open_inc if str(i.get("severity","")).upper() in ["CRITICAL","HIGH"]]

        # Hanya generate insight jika ada kondisi menarik
        if not crit_inc and len(open_inc) <= 1:
            return None

        # Pattern analysis
        device_counts: Dict[str, int] = {}
        for inc in incidents[-20:]:  # Cek 20 insiden terbaru
            dev = str(inc.get("device_name") or inc.get("agent", ""))
            if dev and dev != "Global":
                device_counts[dev] = device_counts.get(dev, 0) + 1

        repeat = [(dev, cnt) for dev, cnt in device_counts.items() if cnt >= 3]

        if repeat:
            dev, cnt = repeat[0]
            insights = [
                f"Pak, saya perhatikan {dev} sudah {cnt}x incident dalam periode terakhir. Ini bisa indikasi masalah hardware atau driver. Perlu saya analisa lebih dalam?",
                f"Ada pola menarik: {dev} tercatat {cnt} insiden berulang. Kemungkinan ada root cause yang belum tuntas. Mau saya cek?",
                f"Perhatian: {dev} masuk radar {cnt}x. Ini perlu investigasi lebih mendalam daripada hanya restart berulang.",
            ]
            return _pick(insights)

        if crit_inc:
            inc = crit_inc[0]
            dev = inc.get("device_name") or inc.get("agent", "sistem")
            sev = inc.get("severity", "HIGH")
            return _pick([
                f"🔴 Pak, ada insiden {sev} aktif di {dev} yang belum ditangani. Perlu saya bantu analisa atau eksekusi SOP?",
                f"Masih ada insiden {sev} yang open di {dev}. Butuh tindakan segera?",
                f"Reminder: {dev} masih punya insiden {sev} yang belum resolved. Mau saya bantu?",
            ])

        return None
