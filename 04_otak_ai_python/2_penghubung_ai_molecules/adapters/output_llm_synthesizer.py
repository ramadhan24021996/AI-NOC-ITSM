"""Circuit breaker, abstract synthesizer interface, and LLMRouter synthesizer implementation."""

import abc
import asyncio
import json
import logging
import time
from typing import Any, Dict, List, Optional, Tuple

from adapters.prompt_registry import PromptRegistry
from shared.circuit_breaker import CircuitBreaker

from .output_guards import (
    EvidenceGuard,
    PromptInjectionGuard,
    TelemetryAnomalyExtractor,
)
from .output_models import (
    ADAPTER_VERSION,
    PROMPT_VERSION,
    TASK_TEMPERATURE_MAP,
    SynthesizerConfig,
)

logger = logging.getLogger("OutputSynthesizerAdapter")


# ============================================================================
# SYNTHESIZER ABSTRACTION & LLM ROUTER IMPLEMENTATION
# ============================================================================

class OutputSynthesizerInterface(abc.ABC):
    """Abstract Base Class for LLM Output Synthesizers."""

    @abc.abstractmethod
    async def synthesize_async(
        self,
        raw_input: Optional[str] = "",
        evidence: str = "",
        metadata: Optional[Dict[str, Any]] = None
    ) -> Tuple[str, float]:
        """Returns (synthesized_text, llm_network_ms)."""
        pass

    def synthesize(
        self,
        raw_input: Optional[str] = "",
        evidence: str = "",
        metadata: Optional[Dict[str, Any]] = None
    ) -> Tuple[str, float]:
        raw_input = raw_input or ""
        try:
            try:
                loop = asyncio.get_running_loop()
            except RuntimeError:
                loop = None

            if loop and loop.is_running():
                # We are inside an active running event loop
                import concurrent.futures
                with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                    future = pool.submit(lambda: asyncio.run(self.synthesize_async(raw_input, evidence, metadata)))
                    return future.result(timeout=10.0)
            else:
                return asyncio.run(self.synthesize_async(raw_input, evidence, metadata))
        except Exception as syn_err:
            logger.warning(f"[OutputSynthesizer] Async synthesize fallback used due to: {syn_err}")
            return raw_input, 0.0


class LLMRouterSynthesizer(OutputSynthesizerInterface):
    """
    Production Synthesizer implementation using system LLMRouter.
    Fully vendor-decoupled: delegating model execution to LLMRouter.
    """

    def __init__(self, config: SynthesizerConfig):
        self.config = config
        self.circuit_breaker = CircuitBreaker(failure_threshold=config.circuit_breaker_threshold)

    async def synthesize_async(
        self,
        raw_input: Optional[str] = "",
        evidence: str = "",
        metadata: Optional[Dict[str, Any]] = None
    ) -> Tuple[str, float]:
        raw_input = raw_input or ""
        if not self.circuit_breaker.allow_execution():
            logger.warning("[LLMRouterSynthesizer] Circuit breaker is OPEN.")
            raise RuntimeError("Circuit Breaker OPEN - Instant Fallback")

        if not EvidenceGuard.is_evidence_sufficient(evidence):
            logger.info("[LLMRouterSynthesizer] Evidence Guard: Telemetry insufficient. Bypassing LLM.")
            return self._build_insufficient_evidence_report(evidence), 0.0

        sanitized_raw = PromptInjectionGuard.sanitize(raw_input)
        sanitized_evidence = PromptInjectionGuard.sanitize(evidence)
        summary_anomalies, original_ev = TelemetryAnomalyExtractor.extract_top_anomalies(sanitized_evidence)

        # Build structured CMDB device context
        device_name = str((metadata or {}).get("device_name") or (metadata or {}).get("target_device") or "SYSTEM")
        device_context_str = f"Device Name: {device_name}"
        try:
            from services.cmdb_baseline_service import CMDBBaselineService
            cmdb_svc = CMDBBaselineService()
            asset = cmdb_svc.get_asset(device_name)
            if asset:
                device_context_str = (
                    f"Device Name: {device_name} (Asset ID: {asset.get('asset_id', 'N/A')})\n"
                    f"Type: {asset.get('device_type', 'Unknown')} | Vendor: {asset.get('vendor', 'Unknown')}\n"
                    f"Site: {asset.get('site', 'N/A')} | Environment: {asset.get('environment', 'N/A')} | VLAN: {asset.get('vlan', 'N/A')}"
                )
                current_config = (metadata or {}).get("current_config", {})
                if isinstance(current_config, dict) and current_config:
                    drifts = cmdb_svc.detect_configuration_drift(device_name, current_config)
                    if drifts:
                        device_context_str += f"\nConfiguration Baseline Drift: {drifts}"
            else:
                device_context_str = f"Device Name: {device_name} (CMDB Status: Unregistered / Dynamic Target)"
        except Exception as cmdb_err:
            logger.debug("[LLMRouterSynthesizer] CMDB context lookup warning: %s", cmdb_err)

        # Retrieve prompt version from PromptRegistry
        prompt = PromptRegistry.get_prompt(
            version=self.config.prompt_version,
            anomalies=summary_anomalies,
            raw_reasoning=sanitized_raw[:1000],
            device_context=device_context_str,
        )

        # Task-aware temperature routing (P2-7)
        task_type = str((metadata or {}).get("task_type", "incident_summary")).lower().strip()
        target_temp = TASK_TEMPERATURE_MAP.get(task_type, self.config.temperature)

        # Self-consistency voting for CRITICAL incidents (P3-10)
        severity = str((metadata or {}).get("severity") or (metadata or {}).get("event_severity") or "INFO").upper().strip()

        t0 = time.perf_counter()
        if severity == "CRITICAL" and self.config.enabled:
            logger.info("[LLMRouterSynthesizer] CRITICAL severity detected. Executing 3-candidate self-consistency voting...")
            try:
                from engines.llm_router import get_router
                router = get_router()
                
                voting_tasks = [
                    router.execute_with_retry(
                        severity_score=95,
                        prompt=prompt,
                        max_retries=self.config.max_retries,
                        incident_id=str(metadata.get("incident_id", "")) if metadata else "",
                        temperature=min(0.3, target_temp + (i * 0.05)),
                    )
                    for i in range(3)
                ]
                responses = await asyncio.gather(*voting_tasks, return_exceptions=True)
                valid_candidates = []
                for r in responses:
                    if isinstance(r, dict) and r.get("status") == "SUCCESS" and r.get("response"):
                        valid_candidates.append(r["response"].strip())
                
                if valid_candidates:
                    consensus_choice = self._pick_consensus_candidate(valid_candidates)
                    llm_network_ms = (time.perf_counter() - t0) * 1000.0
                    self.circuit_breaker.record_success()
                    logger.info("[LLMRouterSynthesizer] Self-consistency voting selected candidate (%d chars)", len(consensus_choice))
                    return consensus_choice, llm_network_ms
            except Exception as vote_err:
                logger.warning("[LLMRouterSynthesizer] Self-consistency voting failed (%s). Falling back to single execution.", vote_err)

        try:
            from engines.llm_router import get_router
            router = get_router()
            
            res = await router.execute_with_retry(
                severity_score=75,
                prompt=prompt,
                max_retries=self.config.max_retries,
                incident_id=str(metadata.get("incident_id", "")) if metadata else "",
                temperature=target_temp,
            )
            llm_network_ms = (time.perf_counter() - t0) * 1000.0

            if res and isinstance(res, dict) and res.get("status") == "SUCCESS" and res.get("response"):
                self.circuit_breaker.record_success()
                return res["response"].strip(), llm_network_ms
            else:
                self.circuit_breaker.record_failure()
                err_msg = res.get('error') if (res and isinstance(res, dict)) else 'null response from router'
                raise RuntimeError(f"LLMRouter returned failure: {err_msg}")

        except Exception as err:
            llm_network_ms = (time.perf_counter() - t0) * 1000.0
            logger.error(f"[LLMRouterSynthesizer] Synthesis failed: {err}")
            self.circuit_breaker.record_failure()
            raise err

    @staticmethod
    def _pick_consensus_candidate(candidates: List[str]) -> str:
        """Pilih kandidat sintesis terbaik berdasarkan skor kesamaan jaccard sub-word tertinggi (P3-10)."""
        if not candidates:
            return ""
        if len(candidates) == 1:
            return candidates[0]
        
        def _get_token_set(text: str) -> set:
            import re
            return set(re.findall(r'\w+', text.lower()))

        token_sets = [_get_token_set(c) for c in candidates]
        avg_scores = []

        for i, set_i in enumerate(token_sets):
            scores = []
            for j, set_j in enumerate(token_sets):
                if i == j:
                    continue
                intersection = len(set_i & set_j)
                union = len(set_i | set_j) or 1
                scores.append(intersection / union)
            avg_scores.append(sum(scores) / float(len(scores) or 1))

        best_idx = avg_scores.index(max(avg_scores))
        return candidates[best_idx]

    def _build_insufficient_evidence_report(self, evidence: str) -> str:
        return f"""### Executive Summary
Sistem terdeteksi mengalami sinyal anomali ringan. Diperlukan bukti telemetri tambahan untuk analisis penuh.

### Issue Analysis
{evidence or 'Telemetry payload contains insufficient anomalous signals.'}

### Root Cause Analysis
{EvidenceGuard.FALLBACK_INSUFFICIENT_EVIDENCE}

### Recommendation
1. Lakukan pemantauan berlanjut pada agen Netdata host.
2. Verifikasi keterhubungan layanan pendukung.

### Action Plan
- Pantau status insiden di dashboard NOC."""
