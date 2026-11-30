"""Non-Invasive LLM Output Validation & Synthesizer Adapter facade (Phase 2B)."""

import json
import logging
import time
from typing import Any, Dict, Optional

from adapters.prompt_registry import PromptRegistry

from .output_guards import (
    CompositeConfidenceEngine,
    EvidenceGuard,
    IdempotencyDetector,
    OutputValidator,
    PromptInjectionGuard,
    QualityScoreEngine,
    TelemetryAnomalyExtractor,
)
from .output_llm_synthesizer import (
    CircuitBreaker,
    LLMRouterSynthesizer,
    OutputSynthesizerInterface,
)
from .output_models import (
    ADAPTER_VERSION,
    PROMPT_VERSION,
    TASK_TEMPERATURE_MAP,
    AdapterResponse,
    QualityScoreMetrics,
    SynthesizerConfig,
    ValidationResult,
    ValidationTriggerReason,
)

logger = logging.getLogger("OutputSynthesizerAdapter")


class OutputAdapterFacade:
    """Main thread-safe facade entry point for Output Validation & Synthesis."""

    def __init__(self, config: Optional[SynthesizerConfig] = None, synthesizer: Optional[OutputSynthesizerInterface] = None):
        self.config = config or SynthesizerConfig()
        self.validator = OutputValidator(self.config)
        self.synthesizer = synthesizer or LLMRouterSynthesizer(self.config)

    def process(
        self,
        raw_final_decision: Optional[str] = "",
        evidence: str = "",
        confidence: float = 0.8,
        incident_id: Optional[int] = None,
        device_name: str = "SYSTEM",
        task_type: str = "incident_summary"
    ) -> AdapterResponse:
        start_time = time.perf_counter()
        raw_final_decision = raw_final_decision or ""
        raw_decision_str = raw_final_decision

        if not self.config.enabled:
            exec_time = (time.perf_counter() - start_time) * 1000.0
            return AdapterResponse(
                raw_final_decision=raw_decision_str,
                clean_final_decision=raw_decision_str,
                is_synthesized=False,
                is_idempotent=False,
                quality_score=100.0,
                composite_confidence=confidence,
                trigger_reasons=["FEATURE_FLAG_DISABLED"],
                execution_time_ms=exec_time,
                validator_latency_ms=0.0,
                adapter_overhead_ms=exec_time,
                llm_network_ms=0.0,
                fallback_used=False,
                model_version=self.config.model_version,
                telemetry_metadata={
                    "provider": "llm-router",
                    "model": self.config.model_version,
                    "temperature": self.config.temperature,
                    "task_type": task_type,
                    "max_output_tokens": self.config.max_output_tokens,
                    "prompt_version": self.config.prompt_version,
                    "adapter_version": self.config.adapter_version,
                    "status": "DISABLED"
                }
            )

        clean_final_decision = raw_final_decision
        fallback_used = False
        is_synthesized = False
        reasons_str: List[str] = []
        llm_network_ms = 0.0

        t_val_0 = time.perf_counter()
        val_result = self.validator.validate(raw_final_decision, evidence, confidence)
        validator_latency_ms = (time.perf_counter() - t_val_0) * 1000.0

        composite_conf = CompositeConfidenceEngine.calculate_confidence(
            evidence_score=80.0 if evidence else 40.0,
            consensus_confidence=confidence * 100.0 if confidence <= 1.0 else confidence,
            validation_quality_score=val_result.quality_score
        )

        original_ev = evidence
        try:
            reasons_str = [r.value for r in val_result.trigger_reasons]

            if val_result.should_bypass_synthesizer:
                exec_time = (time.perf_counter() - start_time) * 1000.0
                adapter_overhead_ms = exec_time - validator_latency_ms
                return AdapterResponse(
                    raw_final_decision=raw_final_decision,
                    clean_final_decision=raw_final_decision,
                    is_synthesized=False,
                    is_idempotent=val_result.is_idempotent,
                    quality_score=val_result.quality_score,
                    composite_confidence=composite_conf,
                    trigger_reasons=reasons_str,
                    execution_time_ms=round(exec_time, 2),
                    validator_latency_ms=round(validator_latency_ms, 2),
                    adapter_overhead_ms=round(adapter_overhead_ms, 2),
                    llm_network_ms=0.0,
                    fallback_used=False,
                    model_version=self.config.model_version,
                    telemetry_metadata={
                        "provider": "llm-router",
                        "model": self.config.model_version,
                        "temperature": self.config.temperature,
                        "task_type": task_type,
                        "max_output_tokens": self.config.max_output_tokens,
                        "prompt_version": self.config.prompt_version,
                        "adapter_version": self.config.adapter_version,
                        "status": "BYPASSED"
                    }
                )

            summary_ev, original_ev = TelemetryAnomalyExtractor.extract_top_anomalies(evidence)

            synthesized_text, llm_net_ms = self.synthesizer.synthesize(
                raw_final_decision,
                evidence,
                {"incident_id": incident_id, "device_name": device_name, "task_type": task_type}
            )
            llm_network_ms = llm_net_ms

            if synthesized_text and len(synthesized_text.strip()) > 20:
                clean_final_decision = synthesized_text
                is_synthesized = True
            else:
                fallback_used = True
                clean_final_decision = raw_final_decision

        except Exception as err:
            logger.error(f"[OutputAdapterFacade] Exception in adapter process: {err}. Falling back to raw_final_decision.")
            fallback_used = True
            clean_final_decision = raw_final_decision
            reasons_str.append(f"ADAPTER_EXCEPTION: {str(err)}")

        total_exec_time = (time.perf_counter() - start_time) * 1000.0
        adapter_overhead_ms = total_exec_time - validator_latency_ms - llm_network_ms

        target_temp = TASK_TEMPERATURE_MAP.get(task_type.lower().strip(), self.config.temperature)

        telemetry_meta = {
            "provider": "llm-router",
            "model": self.config.model_version,
            "temperature": target_temp,
            "task_type": task_type,
            "max_output_tokens": self.config.max_output_tokens,
            "prompt_version": self.config.prompt_version,
            "adapter_version": self.config.adapter_version,
            "event": "OUTPUT_SYNTHESIZER_INVOKED",
            "incident_id": incident_id,
            "device_name": device_name,
            "is_synthesized": is_synthesized,
            "quality_score": val_result.quality_score if 'val_result' in locals() else 0.0,
            "composite_confidence": composite_conf,
            "trigger_reasons": reasons_str,
            "validator_latency_ms": round(validator_latency_ms, 2),
            "adapter_overhead_ms": round(max(0.0, adapter_overhead_ms), 2),
            "llm_network_ms": round(llm_network_ms, 2),
            "total_execution_ms": round(total_exec_time, 2),
            "fallback_used": fallback_used,
            "original_evidence": original_ev
        }

        logger.info(f"[OutputAdapterFacade] Audit Log: {json.dumps(telemetry_meta)}")

        return AdapterResponse(
            raw_final_decision=raw_final_decision,
            clean_final_decision=clean_final_decision,
            is_synthesized=is_synthesized,
            is_idempotent=False,
            quality_score=val_result.quality_score if 'val_result' in locals() else 0.0,
            composite_confidence=composite_conf,
            trigger_reasons=reasons_str,
            execution_time_ms=round(total_exec_time, 2),
            validator_latency_ms=round(validator_latency_ms, 2),
            adapter_overhead_ms=round(max(0.0, adapter_overhead_ms), 2),
            llm_network_ms=round(llm_network_ms, 2),
            fallback_used=fallback_used,
            model_version=self.config.model_version,
            telemetry_metadata=telemetry_meta
        )
