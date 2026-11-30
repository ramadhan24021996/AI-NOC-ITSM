"""
Enterprise AI OS — Temporal Reasoning Engine
Sprint: Gap Closure 1B

Tujuan:
Membangun urutan kausal berdasarkan timestamp event NYATA dari database.
AI tidak boleh melihat snapshot sesaat — harus memahami KRONOLOGI kejadian.

Contoh output:
  08:00 CPU naik (PC-01)
  08:02 Disk latency naik (PC-01)
  08:03 Database timeout (DB-Server)
  08:04 API timeout (App-Server)
  08:05 NOC Alert dipicu

ZERO-MOCK: Semua data dari telemetry_logs, incident_events, fleet_incidents.
"""

import logging
import math
import os
import statistics
from typing import Dict, List, Any, Optional
from datetime import datetime, timezone

try:
    from shared.db_pool import PGConnection
except ImportError:
    try:
        from shared.db_pool import PGConnection
    except ImportError:
        PGConnection = None

logger = logging.getLogger("TEMPORAL_REASONING")


# Domain-aware thresholds: (medium_threshold, high_threshold, critical_threshold)
DOMAIN_METRIC_THRESHOLDS = {
    "packet_loss": (0.2, 1.0, 5.0),
    "loss": (0.2, 1.0, 5.0),
    "error_rate": (0.5, 1.0, 5.0),
    "http_5xx": (0.5, 1.0, 5.0),
    "crc_error": (1.0, 5.0, 20.0),
    "drop": (1.0, 5.0, 25.0),
    "latency": (50.0, 100.0, 300.0),
    "rtt": (50.0, 100.0, 300.0),
    "ping": (50.0, 100.0, 300.0),
    "response_time": (200.0, 500.0, 1500.0),
    "temp": (65.0, 75.0, 85.0),
    "temperature": (65.0, 75.0, 85.0),
    "cpu": (70.0, 80.0, 92.0),
    "ram": (75.0, 85.0, 94.0),
    "mem": (75.0, 85.0, 94.0),
    "disk": (75.0, 85.0, 95.0),
    "queue": (10.0, 25.0, 100.0),
    "backlog": (10.0, 25.0, 100.0),
}

# Metrics where large numbers are normal (throughput/IOPS/bytes) and should only trigger via statistical Z-score
VOLUME_METRICS = ("throughput", "iops", "bps", "kbps", "mbps", "bytes", "packets_sec", "uptime")


def get_diurnal_multiplier(metric_name: str, hour: int, is_weekend: bool = False) -> float:
    """
    Calculates seasonal diurnal threshold calibration multiplier based on hour of day (0-23)
    and business days vs weekend.
    Peak business hours (08:00 - 20:00 on weekdays):
      Threshold relaxes slightly (1.05 - 1.10x) to accommodate expected transactional load.
    Off-peak / Night hours (22:00 - 06:00):
      Threshold tightens (0.80 - 0.88x) to catch stealth anomalies (e.g. runaway backup,
      cryptomining, slow thread leak) that should NOT be occurring at night.
    """
    m_lower = (metric_name or "").lower()
    is_work_hour = (8 <= hour <= 20) and not is_weekend

    # Volume/Utilization metrics fluctuate heavily with business hours
    if any(k in m_lower for k in ("cpu", "ram", "mem", "throughput", "iops", "queue", "backlog")):
        if is_work_hour:
            return 1.08  # Relax threshold during normal business rush
        elif 22 <= hour or hour <= 6:
            return 0.82  # Tighten threshold during quiet hours
    return 1.0


def evaluate_multivariate_anomaly(
    metrics_snapshot: Dict[str, Any],
    historical_window: Optional[List[Dict[str, float]]] = None
) -> Dict[str, Any]:
    """
    Multi-Variate Composite Anomaly Scorer.
    Detects composite systemic failures across correlated metric vectors:
      1. SILENT_DEADLOCK: Low/normal CPU (< 35%) with rising queue depth (>= 15) or stalled I/O.
      2. MEMORY_THRASHING: High RAM (>= 85%) correlated with high disk utilization or swap latency.
      3. NETWORK_BLACKHOLE: High packet loss (>= 5%) paired with severe latency (>= 150ms).
      4. RESOURCE_STARVATION: Concurrently high CPU (>= 88%) and high Memory (>= 88%).
    """
    if not metrics_snapshot or not isinstance(metrics_snapshot, dict):
        return {
            "is_multivariate_anomaly": False,
            "pattern_detected": "NONE",
            "composite_severity": "INFO",
            "confidence": 0.0,
            "correlated_metrics": [],
            "explanation": "No metrics available for composite evaluation"
        }

    # Normalize metrics to float
    def _get_val(*keys) -> Optional[float]:
        for k in keys:
            for mk, mv in metrics_snapshot.items():
                if k in mk.lower():
                    try:
                        return float(str(mv).replace("%", "").replace("ms", "").strip())
                    except (ValueError, TypeError):
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        return None

    cpu = _get_val("cpu")
    ram = _get_val("ram", "mem")
    disk = _get_val("disk", "iops")
    queue = _get_val("queue", "backlog")
    loss = _get_val("packet_loss", "loss", "drop")
    latency = _get_val("latency", "rtt", "ping")

    # Pattern 1: SILENT DEADLOCK (Thread lock / app hang while CPU looks idle)
    if cpu is not None and queue is not None:
        if cpu < 35.0 and queue >= 15.0:
            return {
                "is_multivariate_anomaly": True,
                "pattern_detected": "SILENT_DEADLOCK",
                "composite_severity": "CRITICAL",
                "confidence": 0.94,
                "correlated_metrics": ["cpu", "queue_depth"],
                "explanation": f"Silent Deadlock: CPU is idle ({cpu:.1f}%) but Queue Depth is high ({queue:.1f}), indicating process hang or lock contention."
            }

    # Pattern 2: MEMORY THRASHING & SWAPPING
    if ram is not None and (disk is not None or queue is not None):
        if ram >= 85.0 and ((disk and disk >= 85.0) or (queue and queue >= 15.0)):
            return {
                "is_multivariate_anomaly": True,
                "pattern_detected": "MEMORY_THRASHING",
                "composite_severity": "CRITICAL",
                "confidence": 0.92,
                "correlated_metrics": ["ram", "disk"],
                "explanation": f"Memory Thrashing: High RAM usage ({ram:.1f}%) with severe I/O pressure ({disk or queue:.1f}), causing swap thrashing."
            }

    # Pattern 3: NETWORK BLACKHOLE
    if loss is not None and latency is not None:
        if loss >= 5.0 and latency >= 150.0:
            return {
                "is_multivariate_anomaly": True,
                "pattern_detected": "NETWORK_BLACKHOLE",
                "composite_severity": "CRITICAL",
                "confidence": 0.95,
                "correlated_metrics": ["packet_loss", "latency"],
                "explanation": f"Network Blackhole: High packet loss ({loss:.1f}%) combined with high RTT latency ({latency:.1f}ms)."
            }

    # Pattern 4: FULL RESOURCE STARVATION
    if cpu is not None and ram is not None:
        if cpu >= 88.0 and ram >= 88.0:
            return {
                "is_multivariate_anomaly": True,
                "pattern_detected": "RESOURCE_STARVATION",
                "composite_severity": "CRITICAL",
                "confidence": 0.96,
                "correlated_metrics": ["cpu", "ram"],
                "explanation": f"Resource Starvation: Dual CPU ({cpu:.1f}%) and RAM ({ram:.1f}%) exhaustion."
            }

    return {
        "is_multivariate_anomaly": False,
        "pattern_detected": "NORMAL",
        "composite_severity": "INFO",
        "confidence": 0.0,
        "correlated_metrics": [],
        "explanation": "No multi-variate anomaly detected"
    }


def evaluate_metric_severity(
    metric_name: str,
    value: Any,
    series_values: Optional[List[float]] = None,
    hour: Optional[int] = None,
    is_weekend: bool = False,
) -> str:
    """
    Domain-Aware + Statistical Z-Score/MAD + Diurnal Seasonal Metric Severity Evaluator.
    Prevents false-negatives on low-numeric critical metrics (e.g. packet_loss=3%)
    and false-positives on high-numeric normal metrics (e.g. throughput=500).
    """
    if value is None:
        return "INFO"
    try:
        num_val = float(str(value).replace("%", "").replace("ms", "").strip())
    except (ValueError, TypeError):
        val_str = str(value).upper()
        if any(w in val_str for w in ("DOWN", "CRITICAL", "FAIL", "TIMEOUT", "ERR", "LOS", "UNREACHABLE")):
            return "CRITICAL"
        if any(w in val_str for w in ("WARN", "DEGRADED", "HIGH", "RETRY")):
            return "HIGH"
        return "INFO"

    m_lower = (metric_name or "").lower()

    # 1. Statistical Z-Score / MAD Spike Detection across the window series
    z_severity = "INFO"
    if series_values and len(series_values) >= 3:
        try:
            mean_val = statistics.mean(series_values)
            stdev_val = statistics.stdev(series_values) if len(series_values) > 1 else 0.0
            if stdev_val > 1e-6:
                z_score = (num_val - mean_val) / stdev_val
                if z_score >= 3.0 and num_val > 0:
                    z_severity = "CRITICAL"
                elif z_score >= 2.0 and num_val > 0:
                    z_severity = "HIGH"
            else:
                median_val = statistics.median(series_values)
                if median_val > 0 and num_val >= median_val * 2.5:
                    z_severity = "HIGH"
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    # If it is a pure volume metric (throughput/IOPS), rely on statistical spike detection
    if any(vm in m_lower for vm in VOLUME_METRICS):
        return z_severity

    # 2. Check Domain-Specific Thresholds with Diurnal Multiplier Calibration
    matched_thresholds = None
    for key, thresholds in DOMAIN_METRIC_THRESHOLDS.items():
        if key in m_lower:
            matched_thresholds = thresholds
            break

    if matched_thresholds is None:
        matched_thresholds = (70.0, 80.0, 92.0)

    med_th, high_th, crit_th = matched_thresholds

    # Apply seasonal diurnal multiplier if hour is provided
    if hour is not None:
        multiplier = get_diurnal_multiplier(m_lower, hour, is_weekend)
        med_th *= multiplier
        high_th *= multiplier
        crit_th *= multiplier

    domain_sev = "INFO"
    if num_val >= crit_th:
        domain_sev = "CRITICAL"
    elif num_val >= high_th:
        domain_sev = "HIGH"
    elif num_val >= med_th:
        domain_sev = "MEDIUM"

    rank = {"INFO": 0, "MEDIUM": 1, "HIGH": 2, "CRITICAL": 3}
    return domain_sev if rank[domain_sev] >= rank[z_severity] else z_severity


class TemporalEvent:
    """Representasi satu event dalam timeline."""
    def __init__(self, ts: datetime, host: str, metric: str, value: Any, severity: str = "INFO"):
        self.timestamp = ts
        self.host = host
        self.metric = metric
        self.value = value
        self.severity = severity

    def to_dict(self) -> Dict[str, Any]:
        return {
            "timestamp": self.timestamp.isoformat() if self.timestamp else None,
            "host": self.host,
            "metric": self.metric,
            "value": self.value,
            "severity": self.severity,
        }
