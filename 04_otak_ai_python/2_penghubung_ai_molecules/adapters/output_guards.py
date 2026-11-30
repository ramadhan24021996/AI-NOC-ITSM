"""Confidence, injection, anomaly, evidence, idempotency, and quality guards for LLM outputs."""

import json
import logging
import re
from typing import Any, Dict, List, Optional, Tuple

from .output_models import (
    QualityScoreMetrics,
    SynthesizerConfig,
    ValidationResult,
    ValidationTriggerReason,
)

logger = logging.getLogger("OutputSynthesizerAdapter")


class CompositeConfidenceEngine:
    """
    Calculates an explainable composite confidence score:
    Confidence = 0.4 * EvidenceScore + 0.3 * ConsensusScore + 0.3 * ValidationQualityScore
    """

    @classmethod
    def calculate_confidence(cls, evidence_score: float, consensus_confidence: float, validation_quality_score: float) -> float:
        ev = min(100.0, max(0.0, evidence_score))
        cs = min(100.0, max(0.0, consensus_confidence if consensus_confidence <= 1.0 else consensus_confidence))
        vq = min(100.0, max(0.0, validation_quality_score))

        composite = (ev * 0.40) + (cs * 0.30) + (vq * 0.30)
        return round(composite, 2)


# ============================================================================
# PROMPT INJECTION GUARD
# ============================================================================

class PromptInjectionGuard:
    """Sanitizes evidence and raw strings to prevent prompt injection attacks."""

    INJECTION_PATTERNS = [
        r"(?i)ignore\s+(all\s+)?previous\s+instruction",
        r"(?i)system\s+prompt\s+override",
        r"(?i)output\s+json\s+only",
        r"(?i)disregard\s+above",
        r"(?i)you\s+are\s+now\s+a",
    ]

    @classmethod
    def sanitize(cls, input_text: str) -> str:
        if not input_text:
            return ""
        clean = input_text
        for pattern in cls.INJECTION_PATTERNS:
            clean = re.sub(pattern, "[REDACTED_INJECTION_ATTEMPT]", clean)
        return clean.strip()


# ============================================================================
# TELEMETRY ANOMALY EXTRACTOR
# ============================================================================

class TelemetryAnomalyExtractor:
    """Extracts top anomaly signals from raw Netdata dumps while keeping original telemetry for audit."""

    @classmethod
    def extract_top_anomalies(cls, raw_telemetry: str) -> Tuple[str, str]:
        """Returns (summary_evidence, original_evidence)."""
        original_evidence = raw_telemetry.strip() if raw_telemetry else "No telemetry data provided."
        
        if not raw_telemetry:
            return "No specific telemetry anomaly payload attached.", original_evidence

        anomalies = []
        text_lower = raw_telemetry.lower()

        if "cpu" in text_lower or "system.cpu" in text_lower:
            cpu_matches = re.findall(r'(\d+(?:\.\d+)?)\s*%', raw_telemetry)
            val = cpu_matches[0] if cpu_matches else "High"
            anomalies.append(f"- CPU Utilization Anomaly: {val}% workload detected")

        if "ram" in text_lower or "memory" in text_lower or "system.ram" in text_lower:
            anomalies.append("- Memory Consumption Anomaly: Elevated RAM allocation/leak pattern detected")

        if "disk" in text_lower or "disk_space" in text_lower or "disk_io" in text_lower:
            anomalies.append("- Disk I/O Anomaly: High storage usage or queue stall detected")

        if "network" in text_lower or "netdata" in text_lower or "socket" in text_lower:
            anomalies.append("- Network Connectivity Anomaly: Intermittent packet latency/loss observed")

        if "process" in text_lower or "wmiprvse" in text_lower or "service" in text_lower:
            anomalies.append("- Process State Anomaly: Service response degradation or deadlock state")

        if not anomalies:
            clean_str = re.sub(r'[\{\}\[\]"\'\n]', ' ', raw_telemetry)[:150]
            anomalies.append(f"- Telemetry Anomaly Summary: {clean_str.strip()}")

        summary_evidence = "\n".join(anomalies)
        return summary_evidence, original_evidence


# ============================================================================
# EVIDENCE GUARD
# ============================================================================

class EvidenceGuard:
    """Validates evidence sufficiency before permitting LLM synthesis."""

    FALLBACK_INSUFFICIENT_EVIDENCE = "Evidence is currently insufficient to determine the exact root cause."

    @classmethod
    def is_evidence_sufficient(cls, evidence: str) -> bool:
        if not evidence or len(evidence.strip()) < 10:
            return False
        if "insufficient" in evidence.lower() or "unknown" in evidence.lower():
            return False
        return True


# ============================================================================
# IDEMPOTENCY DETECTOR
# ============================================================================

class IdempotencyDetector:
    """Detects if an output has already been synthesized using Exact + Semantic Header Groups."""

    SEMANTIC_HEADER_GROUPS = [
        [r"(?i)executive summary", r"(?i)summary", r"(?i)ringkasan", r"(?i)overview", r"(?i)deskripsi"],
        [r"(?i)issue analysis", r"(?i)problem", r"(?i)masalah", r"(?i)gejala", r"(?i)analisis"],
        [r"(?i)root cause", r"(?i)akar masalah", r"(?i)penyebab", r"(?i)cause", r"(?i)rca"]
    ]

    @classmethod
    def is_already_synthesized(cls, text: str) -> bool:
        if not text or len(text.strip()) < 50:
            return False

        group_matches = 0
        for group in cls.SEMANTIC_HEADER_GROUPS:
            if any(re.search(pattern, text) for pattern in group):
                group_matches += 1

        return group_matches >= 3


# ============================================================================
# QUALITY SCORE ENGINE
# ============================================================================

class QualityScoreEngine:
    """Evaluates 8 quality metrics of AI reasoning output (returns 0-100 overall score)."""

    @classmethod
    def evaluate(cls, text: str, evidence: str = "", confidence: float = 0.8) -> QualityScoreMetrics:
        if not text or not text.strip():
            return QualityScoreMetrics(
                readability=0.0, completeness=0.0, evidence_coverage=0.0,
                rca_presence=0.0, recommendation_presence=0.0,
                training_feedback_presence=0.0, consistency=0.0, confidence=0.0
            )

        text_lower = text.lower()
        length = len(text.strip())

        readability = 1.0
        if "{" in text and "}" in text and ":" in text:
            readability -= 0.4
        if "traceback" in text_lower or "exception" in text_lower:
            readability -= 0.4
        readability = max(0.0, readability)

        completeness = 1.0 if length >= 200 else max(0.2, length / 200.0)

        evidence_coverage = 0.8
        if evidence:
            ev_words = [w.lower() for w in re.findall(r'\w{4,}', evidence)]
            if ev_words:
                matches = sum(1 for w in set(ev_words) if w in text_lower)
                evidence_coverage = min(1.0, max(0.3, matches / min(len(set(ev_words)), 5)))

        rca_presence = 1.0 if any(kw in text_lower for kw in ["root cause", "akar masalah", "penyebab", "because", "due to", "cause"]) else 0.3

        recommendation_presence = 1.0 if any(kw in text_lower for kw in ["recommendation", "rekomendasi", "action", "tindakan", "step", "remedi"]) else 0.3

        training_feedback_presence = 1.0 if "training feedback" in text_lower or "feedback" in text_lower else 0.5

        consistency = 1.0
        if "unknown" in text_lower and "resolved" in text_lower:
            consistency = 0.5

        conf_metric = min(1.0, max(0.1, confidence if confidence <= 1.0 else confidence / 100.0))

        return QualityScoreMetrics(
            readability=round(readability, 2),
            completeness=round(completeness, 2),
            evidence_coverage=round(evidence_coverage, 2),
            rca_presence=round(rca_presence, 2),
            recommendation_presence=round(recommendation_presence, 2),
            training_feedback_presence=round(training_feedback_presence, 2),
            consistency=round(consistency, 2),
            confidence=round(conf_metric, 2),
        )


# ============================================================================
# OUTPUT VALIDATOR
# ============================================================================

class OutputValidator:
    """Hybrid Output Validator combining Regex, Rule Engine, Heuristics, and Quality Score."""

    REGEX_JSON = re.compile(r'^\s*[\{\[\"].*[\}\]\"]\s*$', re.DOTALL)
    REGEX_YAML = re.compile(r'^\s*\w+:\s*["\']?.*["\']?\s*\n\s*\w+:', re.MULTILINE)
    REGEX_STACKTRACE = re.compile(r'(Traceback \(most recent call last\)|Exception in thread|Error:.*at line|\.py:\d+|\.go:\d+)', re.IGNORECASE)
    REGEX_NETDATA_DUMP = re.compile(r'(netdata|/api/v1/data|chart_id|chart_type|dimensions|units)', re.IGNORECASE)

    def __init__(self, config: SynthesizerConfig):
        self.config = config

    def validate(self, text: Optional[str] = "", evidence: str = "", confidence: float = 0.8) -> ValidationResult:
        text = text or ""
        reasons: List[ValidationTriggerReason] = []

        if IdempotencyDetector.is_already_synthesized(text):
            reasons.append(ValidationTriggerReason.IDEMPOTENT)
            metrics = QualityScoreEngine.evaluate(text, evidence, confidence)
            return ValidationResult(
                is_valid=True,
                is_idempotent=True,
                quality_score=metrics.calculate_overall_score(),
                metrics=metrics,
                trigger_reasons=reasons,
                should_bypass_synthesizer=True
            )

        stripped = text.strip() if text else ""
        if not stripped or len(stripped) < self.config.min_length_chars:
            reasons.append(ValidationTriggerReason.EXTREMELY_SHORT)

        if self.REGEX_JSON.search(stripped) and (stripped.startswith("{") or stripped.startswith("[")):
            reasons.append(ValidationTriggerReason.RAW_JSON_DETECTED)

        if self.REGEX_YAML.search(stripped) and not stripped.startswith("#"):
            reasons.append(ValidationTriggerReason.RAW_YAML_DETECTED)

        if self.REGEX_STACKTRACE.search(stripped):
            reasons.append(ValidationTriggerReason.STACK_TRACE_DETECTED)

        if self.REGEX_NETDATA_DUMP.search(stripped) and ("{" in stripped or "chart" in stripped):
            reasons.append(ValidationTriggerReason.NETDATA_DUMP_DETECTED)

        text_lower = stripped.lower()
        if not any(kw in text_lower for kw in ["root cause", "akar masalah", "penyebab", "due to", "because", "cause"]):
            reasons.append(ValidationTriggerReason.MISSING_RCA)

        if not any(kw in text_lower for kw in ["recommendation", "rekomendasi", "action", "tindakan", "step", "remedi"]):
            reasons.append(ValidationTriggerReason.MISSING_RECOMMENDATION)

        sentences = [s.strip() for s in re.split(r'[.!?]', stripped) if len(s.strip()) > 15]
        if len(sentences) > 3 and len(set(sentences)) < len(sentences) * 0.7:
            reasons.append(ValidationTriggerReason.DUPLICATE_SENTENCES)

        metrics = QualityScoreEngine.evaluate(stripped, evidence, confidence)
        overall_score = metrics.calculate_overall_score()

        if overall_score < self.config.quality_threshold:
            reasons.append(ValidationTriggerReason.LOW_QUALITY_SCORE)

        should_bypass = len(reasons) == 0 and overall_score >= self.config.quality_threshold
        if should_bypass:
            reasons.append(ValidationTriggerReason.PASSED)

        return ValidationResult(
            is_valid=should_bypass,
            is_idempotent=False,
            quality_score=overall_score,
            metrics=metrics,
            trigger_reasons=reasons,
            should_bypass_synthesizer=should_bypass
        )
