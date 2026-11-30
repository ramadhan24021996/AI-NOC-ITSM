"""Configuration constants and data models for OutputSynthesizerAdapter."""

from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional

PROMPT_VERSION = "v1.2"
ADAPTER_VERSION = "2.0"

TASK_TEMPERATURE_MAP: Dict[str, float] = {
    "rca_analysis":       0.10,
    "sop_recommendation": 0.15,
    "incident_summary":   0.20,
    "anomaly_explain":    0.30,
    "voice_narrative":    0.50,
}


@dataclass
class SynthesizerConfig:
    """Configuration data model for OutputSynthesizerAdapter Phase 2B."""
    enabled: bool = True
    quality_threshold: float = 75.0
    timeout_seconds: float = 8.0
    max_retries: int = 2
    retry_backoff_ms: int = 200
    circuit_breaker_threshold: int = 3
    min_length_chars: int = 150
    model_version: str = "gemini-1.5-flash"
    temperature: float = 0.3
    max_output_tokens: int = 1024
    prompt_version: str = PROMPT_VERSION
    adapter_version: str = ADAPTER_VERSION
    strict_evidence_mode: bool = True


class ValidationTriggerReason(str, Enum):
    IDEMPOTENT = "ALREADY_SYNTHESIZED"
    RAW_JSON_DETECTED = "RAW_JSON_DETECTED"
    RAW_YAML_DETECTED = "RAW_YAML_DETECTED"
    STACK_TRACE_DETECTED = "STACK_TRACE_DETECTED"
    NETDATA_DUMP_DETECTED = "NETDATA_DUMP_DETECTED"
    EXTREMELY_SHORT = "EXTREMELY_SHORT"
    LOW_QUALITY_SCORE = "LOW_QUALITY_SCORE"
    MISSING_RCA = "MISSING_RCA"
    MISSING_RECOMMENDATION = "MISSING_RECOMMENDATION"
    DUPLICATE_SENTENCES = "DUPLICATE_SENTENCES"
    PASSED = "PASSED_HIGH_QUALITY"


@dataclass
class QualityScoreMetrics:
    """Detailed breakdown of the 8 reasoning quality metrics (0.0 to 1.0 each)."""
    readability: float = 1.0
    completeness: float = 1.0
    evidence_coverage: float = 1.0
    rca_presence: float = 1.0
    recommendation_presence: float = 1.0
    training_feedback_presence: float = 1.0
    consistency: float = 1.0
    confidence: float = 1.0

    def calculate_overall_score(self) -> float:
        weights = {
            "readability": 0.10,
            "completeness": 0.15,
            "evidence_coverage": 0.15,
            "rca_presence": 0.20,
            "recommendation_presence": 0.15,
            "training_feedback_presence": 0.05,
            "consistency": 0.10,
            "confidence": 0.10,
        }
        score = (
            self.readability * weights["readability"] +
            self.completeness * weights["completeness"] +
            self.evidence_coverage * weights["evidence_coverage"] +
            self.rca_presence * weights["rca_presence"] +
            self.recommendation_presence * weights["recommendation_presence"] +
            self.training_feedback_presence * weights["training_feedback_presence"] +
            self.consistency * weights["consistency"] +
            self.confidence * weights["confidence"]
        ) * 100.0
        return round(score, 2)


@dataclass
class ValidationResult:
    """Result of the OutputValidator evaluation."""
    is_valid: bool
    is_idempotent: bool
    quality_score: float
    metrics: QualityScoreMetrics
    trigger_reasons: List[ValidationTriggerReason]
    should_bypass_synthesizer: bool


@dataclass
class AdapterResponse:
    """Final output response returned by the OutputAdapterFacade."""
    raw_final_decision: Optional[str] = ""
    clean_final_decision: Optional[str] = ""
    is_synthesized: bool = False
    is_idempotent: bool = False
    quality_score: float = 0.0
    composite_confidence: float = 0.0
    trigger_reasons: List[str] = field(default_factory=list)
    execution_time_ms: float = 0.0
    validator_latency_ms: float = 0.0
    adapter_overhead_ms: float = 0.0
    llm_network_ms: float = 0.0
    fallback_used: bool = False
    model_version: str = ""
    telemetry_metadata: Dict[str, Any] = field(default_factory=dict)

    def __post_init__(self):
        if self.raw_final_decision is None:
            self.raw_final_decision = ""
        if self.clean_final_decision is None:
            self.clean_final_decision = ""
