"""Capacity metrics, forecast models, thresholds, cleanup tips, and linear regression helpers."""

from __future__ import annotations

import math
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple


THRESHOLDS = {
    "disk":      {"warning": 75.0, "critical": 88.0, "emergency": 95.0},
    "cpu":       {"warning": 70.0, "critical": 85.0, "emergency": 95.0},
    "ram":       {"warning": 75.0, "critical": 88.0, "emergency": 95.0},
    "bandwidth": {"warning": 60.0, "critical": 80.0, "emergency": 90.0},
}

_CLEANUP_ACTIONS = {
    "disk": [
        "Hapus log lebih dari 30 hari: find /var/log -mtime +30 -delete",
        "Compress backup lama: tar -czf backup_archive.tar.gz /backup/old/",
        "Bersihkan package cache: apt-get clean && apt-get autoremove",
        "Hapus core dump: find / -name 'core.*' -delete",
    ],
    "cpu": [
        "Identifikasi proses berat: top -bn1 | head -20",
        "Kill proses zombie: kill -9 $(ps -A -o pid,ppid,cmd | awk '$1==\"Z\"')",
        "Cek cron job overlapping: crontab -l && systemctl list-timers",
    ],
    "ram": [
        "Drop page cache: echo 3 > /proc/sys/vm/drop_caches",
        "Restart service memory-hungry (identifikasi dulu): ps aux --sort=-%mem",
        "Cek memory leak via valgrind atau application profiler",
    ],
}


# ─── Data Classes ─────────────────────────────────────────────────────────────

@dataclass
class CapacityMetricSample:
    timestamp: float
    value: float        # Persentase (0-100)


@dataclass
class CapacityForecast:
    metric_type: str            # disk | cpu | ram | bandwidth
    device: str
    current_value: float        # % saat ini
    trend_per_day: float        # Kenaikan % per hari
    days_to_warning: Optional[int]
    days_to_critical: Optional[int]
    days_to_full: Optional[int]
    severity: str               # OK | WARNING | CRITICAL | EMERGENCY
    confidence: float           # 0.0 - 1.0
    recommendations: List[str] = field(default_factory=list)
    forecast_at: str = field(default_factory=lambda: datetime.now(timezone.utc).isoformat())

    def to_dict(self) -> Dict:
        return {
            "metric_type": self.metric_type,
            "device": self.device,
            "current_value_pct": round(self.current_value, 1),
            "trend_per_day_pct": round(self.trend_per_day, 3),
            "days_to_warning": self.days_to_warning,
            "days_to_critical": self.days_to_critical,
            "days_to_full": self.days_to_full,
            "severity": self.severity,
            "confidence": round(self.confidence, 3),
            "recommendations": self.recommendations,
            "forecast_at": self.forecast_at,
        }

    def to_text(self) -> str:
        """Human-readable summary untuk JARVIS TTS."""
        if self.trend_per_day <= 0:
            trend_str = "stabil atau menurun"
        else:
            trend_str = f"naik {self.trend_per_day:.2f}% per hari"

        lines = [
            f"📊 {self.metric_type.upper()} {self.device}: {self.current_value:.1f}% ({trend_str})",
        ]
        if self.days_to_full and self.days_to_full < 60:
            lines.append(f"  ⚠️ Perkiraan penuh dalam {self.days_to_full} hari")
        elif self.days_to_critical and self.days_to_critical < 30:
            lines.append(f"  ⚠️ Kritis dalam ~{self.days_to_critical} hari")
        elif self.severity == "OK":
            lines.append(f"  ✅ Kapasitas aman")

        if self.recommendations:
            lines.append(f"  💡 Rekomendasi: {self.recommendations[0]}")

        return "\n".join(lines)


# ─── Linear Regression ────────────────────────────────────────────────────────

def _linear_regression(samples: List[CapacityMetricSample]) -> Tuple[float, float, float]:
    """
    Hitung slope (trend per detik), intercept, dan R² dari time-series.
    Returns: (slope_per_second, intercept, r_squared)
    """
    n = len(samples)
    if n < 2:
        return 0.0, samples[0].value if samples else 0.0, 0.0

    # Normalize timestamps
    t0 = samples[0].timestamp
    xs = [(s.timestamp - t0) for s in samples]
    ys = [s.value for s in samples]

    x_mean = sum(xs) / n
    y_mean = sum(ys) / n

    ss_xy = sum((x - x_mean) * (y - y_mean) for x, y in zip(xs, ys))
    ss_xx = sum((x - x_mean) ** 2 for x in xs)
    ss_yy = sum((y - y_mean) ** 2 for y in ys)

    if ss_xx == 0:
        return 0.0, y_mean, 0.0

    slope = ss_xy / ss_xx
    intercept = y_mean - slope * x_mean
    r_squared = (ss_xy ** 2) / (ss_xx * ss_yy) if ss_yy > 0 else 0.0

    return slope, intercept, min(1.0, max(0.0, r_squared))


def _days_until_threshold(current: float, slope_per_day: float, threshold: float) -> Optional[int]:
    """Hitung berapa hari sampai threshold tercapai."""
    if slope_per_day <= 0:
        return None
    remaining = threshold - current
    if remaining <= 0:
        return 0
    return int(math.ceil(remaining / slope_per_day))
