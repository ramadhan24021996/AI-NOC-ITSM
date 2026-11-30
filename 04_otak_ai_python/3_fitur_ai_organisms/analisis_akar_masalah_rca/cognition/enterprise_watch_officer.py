"""
Enterprise AI OS — Sprint N: Enterprise Watch Officer
OSI AI Ops

GEMINI.MD Directive:
"Tambahkan satu daemon lagi bernama Enterprise Watch Officer.
Daemon ini berjalan setiap 30–60 detik untuk:
- Memindai seluruh telemetry, log, dan topology.
- Mencari perubahan dibanding baseline historis.
- Membuat Health Score (0–100) untuk setiap host, aplikasi, database, dan layanan.
- Menghasilkan Early Warning meskipun belum ada insiden.
- Menghasilkan Daily Cognitive Report dan Infrastructure Health Report secara otomatis."

AI TIDAK BOLEH melakukan eksekusi otomatis.
Human In The Loop tetap mutlak. Status output: ADVISORY only.
"""

import asyncio
import json
import logging
import os
from datetime import datetime, timezone
from typing import Dict, Any, List

logger = logging.getLogger("ENTERPRISE_WATCH_OFFICER")

DB_HOST = os.getenv("DB_HOST", "postgres")
DB_PORT = os.getenv("DB_PORT", "5432")
DB_NAME = os.getenv("DB_NAME", "osi_system")
DB_USER = os.getenv("DB_USER", "postgres")
DB_PASS = os.getenv("DB_PASSWORD", "")
NATS_URL = os.getenv("NATS_URL", "nats://nats:4222")


def _get_db():
    try:
        from shared.db_pool import get_db_connection
        conn = get_db_connection()
        conn.autocommit = True
        return conn
    except Exception:
        import psycopg2
        try:
            conn = psycopg2.connect(
                host=DB_HOST, port=DB_PORT, database=DB_NAME,
                user=DB_USER, password=DB_PASS
            )
            conn.autocommit = True
            return conn
        except Exception as e:
            logger.debug(f"[WATCH_OFFICER] Local DB connection note: {e}")
            return None

from .watch_officer_analytics_mixin import WatchOfficerAnalyticsMixin


class EnterpriseWatchOfficer(WatchOfficerAnalyticsMixin):
    """
    Berperan sebagai Senior NOC Engineer yang berjaga 24/7.
    Mengawasi, menghubungkan gejala, memprediksi risiko,
    dan memberikan rekomendasi sebelum operator menyadari masalah.
    Menggunakan Dynamic Bayesian Network (DBN) untuk time-series leak detection.
    """

    def __init__(self, nc=None, db_conn=None):
        self.nc = nc
        self.db = db_conn
        self._last_db_ok = True
        self.dbn: Any = None
        try:
            from probabilistic.dynamic_bayesian_network import DynamicBayesianNetwork
            self.dbn = DynamicBayesianNetwork()
            logger.info("[WATCH_OFFICER] Dynamic Bayesian Network (DBN) Engine loaded.")
        except Exception as e:
            logger.warning("[WATCH_OFFICER] DBN Module fallback: %s", e)
            self.dbn = None

    def _borrow_db(self):
        """Returns (conn, should_close), verifying liveness and avoiding stale pooled connections."""
        if self.db is not None:
            closed_attr = getattr(self.db, "closed", 0)
            is_closed = isinstance(closed_attr, int) and closed_attr != 0
            if not is_closed:
                try:
                    with self.db.cursor() as cur:
                        cur.execute("SELECT 1")
                    return self.db, False
                except Exception:
                    try:
                        self.db.close()
                    except Exception:
                        pass
            self.db = None

        conn = _get_db()
        if conn is None:
            self._last_db_ok = False
        return conn, True

    @staticmethod
    def _release_db(conn, should_close: bool):
        if should_close and conn is not None:
            try:
                conn.close()
            except Exception:
                pass

    def _build_report(self, health: Dict, repeated: List, capacity: List) -> Dict[str, Any]:
        """
        ACTIVE REPORT – Generates structured advisory report per GEMINI.MD spec.
        Status: ADVISORY only. No execution.
        """
        all_warnings = repeated + capacity
        cog_health = self._get_live_cognitive_health()

        report = {
            "status": "DEGRADED_OBSERVABILITY" if not self._last_db_ok else "ADVISORY",
            "observability_healthy": self._last_db_ok,
            "generated_at": datetime.now(timezone.utc).isoformat(),
            "type": "INFRASTRUCTURE_HEALTH_REPORT",

            # Enterprise Health
            "enterprise_health_score": health.get("enterprise_score", 100.0),
            "risk_level": health.get("risk", "LOW"),
            "trend": health.get("trend", "Stable"),

            # ACTIVE COGNITIVE HEALTH self-monitoring fields (live DB)
            "cognitive_health": cog_health,

            # Core Report Fields per GEMINI.MD
            "executive_summary": (
                f"Enterprise health is at {health.get('enterprise_score', 100)}%. "
                f"{len(all_warnings)} active risk signals detected. "
                f"Risk level: {health.get('risk', 'LOW')}."
                + ("" if self._last_db_ok else " WARNING: Database observability experienced errors during this cycle.")
            ),
            "business_impact": "Potential degradation of user-facing services." if all_warnings else ("Observability degraded." if not self._last_db_ok else "No immediate business impact detected."),
            "technical_impact": f"{len(repeated)} repeated failure patterns, {len(capacity)} capacity warnings.",
            "affected_components": list({w.get("host", "Unknown") for w in all_warnings}),
            "detection_time": datetime.now(timezone.utc).isoformat(),
            "evidence": all_warnings,
            "root_cause": "Pending further correlation analysis." if all_warnings else "No root cause identified.",
            "probability": f"{min(95, len(all_warnings) * 15)}%",
            "osi_layer": "Multiple Layers",
            "recommendation": "Review affected hosts immediately. Approve remediation actions via operator dashboard.",
            "detailed_handling_steps": [
                "1. Review host health scores in the dashboard.",
                "2. Correlate repeated failure patterns with recent changes.",
                "3. Inspect capacity growth trends for proactive mitigation.",
                "4. Approve any recommended remediation action through HITL workflow."
            ],
            "verification_steps": [
                "□ Confirm health score improvement after action.",
                "□ Validate no new incidents from affected hosts in 15 min.",
                "□ Check repeated failure count returns to zero."
            ],
            "prevention": "Establish capacity alerting thresholds. Review infrastructure sizing quarterly.",
            "estimated_blast_radius": f"{len(health.get('critical_hosts', []))} critical hosts",
            "lessons_learned": "Continuous monitoring reduces MTTR significantly.",

            # Critical host drill-down
            "critical_hosts": health.get("critical_hosts", []),
            "host_health_scores": health.get("host_scores", {})
        }
        return report

    def _validate_before_report(self, health: Dict, warnings: List) -> bool:
        """
        ACTIVE VALIDATION – Validate before generating recommendation.
        Never suppress advisory if DB observability failed during the cycle.
        """
        if not self._last_db_ok:
            logger.warning("[WATCH_OFFICER] Observability degraded (DB error occurred); emitting advisory instead of silent healthy state.")
            return True
        if health.get("enterprise_score", 100.0) >= 95.0 and not warnings:
            logger.info("[WATCH_OFFICER] Validation: System healthy, no advisory needed this cycle.")
            return False
        return True

    async def _publish_report(self, report: Dict[str, Any]):
        """
        ACTIVE NOTIFICATION – Dispatch advisory report to all channels.
        """
        if not self.nc:
            return

        payload = json.dumps(report).encode()

        try:
            await self.nc.publish("dashboard.watch_officer.report", payload)
            logger.info("[WATCH_OFFICER] Advisory report dispatched to dashboard.")
        except Exception as e:
            logger.error("[WATCH_OFFICER] Failed to publish to dashboard: %s", e)

        try:
            await self.nc.publish("notifications.advisory", payload)
            logger.info("[WATCH_OFFICER] Advisory report dispatched to notification channels.")
        except Exception as e:
            logger.error("[WATCH_OFFICER] Failed to publish to notifications: %s", e)

    async def _continuous_improvement(self, report: Dict[str, Any]):
        """
        After cycle, AI evaluates itself numerically (fixing lexicographical percent comparison).
        """
        proposal = None
        score = float(report.get("enterprise_health_score", 100.0) or 100.0)
        cog = report.get("cognitive_health", {}) or {}
        try:
            hall_pct = float(cog.get("hallucination_rate_pct", str(cog.get("hallucination_rate", "0%")).rstrip("%") or 0.0))
        except (TypeError, ValueError):
            hall_pct = 0.0

        if score < 70.0:
            proposal = {
                "type": "IMPROVEMENT_PROPOSAL",
                "trigger": "Low Enterprise Health Score",
                "suggestion": "Review telemetry ingestion pipeline for gaps. Increase monitoring frequency.",
                "priority": "P1"
            }
        elif hall_pct > 5.0:
            proposal = {
                "type": "IMPROVEMENT_PROPOSAL",
                "trigger": "High Hallucination / Rejection Rate",
                "suggestion": "Re-validate knowledge base. Update stale knowledge vectors.",
                "priority": "P2"
            }

        if proposal and self.nc:
            try:
                await self.nc.publish("ai.improvement_proposals", json.dumps(proposal).encode())
                logger.info("[WATCH_OFFICER] Improvement Proposal generated: %s", proposal["trigger"])
            except Exception as e:
                logger.error("[WATCH_OFFICER] Failed to publish improvement proposal: %s", e)

    def _run_cycle_sync(self) -> Dict[str, Any]:
        """Executes blocking DB observation checks off the asyncio event loop."""
        self._last_db_ok = True
        repeated_failures = self._detect_repeated_failures()
        capacity_warnings = self._detect_capacity_growth()
        all_warnings = repeated_failures + capacity_warnings
        host_scores = self._calculate_host_health_scores()
        enterprise_health = self._calculate_enterprise_health_score(host_scores)
        should_report = self._validate_before_report(enterprise_health, all_warnings)
        report = self._build_report(enterprise_health, repeated_failures, capacity_warnings) if should_report else None
        return {"should_report": should_report, "report": report}

    async def run(self, interval_seconds: int = 30):
        """
        Main Watch Officer loop. Runs every 30-60 seconds.
        Collect -> Validate -> Detect -> Score -> Report -> Notify -> Improve -> Repeat
        """
        logger.info("[WATCH_OFFICER] Enterprise Watch Officer daemon started (interval=%ds)", interval_seconds)
        while True:
            try:
                logger.info("[WATCH_OFFICER] Starting observation cycle...")
                cycle_res = await asyncio.to_thread(self._run_cycle_sync)
                if cycle_res["should_report"] and cycle_res["report"]:
                    await self._publish_report(cycle_res["report"])
                    await self._continuous_improvement(cycle_res["report"])
                else:
                    logger.info("[WATCH_OFFICER] System healthy. No advisory needed this cycle.")
            except Exception as e:
                logger.error("[WATCH_OFFICER] Cycle error: %s", e)

            await asyncio.sleep(interval_seconds)


async def daemon_main(interval_seconds: int = 30):
    from shared.nats_helper import connect_nats_with_retry

    logging.basicConfig(level=logging.INFO, format="%(asctime)s - %(name)s - %(levelname)s - %(message)s")
    logger.info("[WATCH_OFFICER] Connecting to NATS...")
    try:
        nc = await connect_nats_with_retry(
            NATS_URL,
            logger,
            service_name="ENTERPRISE_WATCH_OFFICER",
        )
        # Borrow per cycle instead of holding a persistent single connection
        officer = EnterpriseWatchOfficer(nc=nc, db_conn=None)
        await officer.run(interval_seconds=interval_seconds)
    except Exception as e:
        logger.error("[WATCH_OFFICER] Fatal startup error: %s", e)
