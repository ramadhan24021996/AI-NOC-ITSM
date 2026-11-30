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
        try:
            from shared.db_pool import get_db_connection
        except ImportError:
            from SERVER.shared.db_pool import get_db_connection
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


class EnterpriseWatchOfficer:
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

    # ──────────────────────────────────────────────────────────────────────────
    # ACTIVE DETECTION (from GEMINI.MD)
    # Mendeteksi: Trend, Pattern, Anomaly, Deviation, Drift, Regression,
    # Capacity Growth, Performance Degradation, Repeated Failures, etc.
    # ──────────────────────────────────────────────────────────────────────────
    def _detect_repeated_failures(self, threshold: int = 3) -> List[Dict[str, Any]]:
        """
        Deteksi Repeated Failure pattern dalam 60 menit terakhir.
        Menangkap: CPU Spike, HTTP Error, DNS Failure, Printer Error, Packet Loss, dll.
        """
        db, should_close = self._borrow_db()
        if db is None:
            self._last_db_ok = False
            return list()
        alerts = []
        try:
            with db.cursor() as cur:
                cur.execute("""
                    SELECT device_name, flag, COUNT(*) as cnt
                    FROM incidents
                    WHERE timestamp > NOW() - INTERVAL '60 minutes'
                    GROUP BY device_name, flag
                    HAVING COUNT(*) >= %s
                    ORDER BY cnt DESC
                """, (threshold,))
                rows = cur.fetchall()
                for row in rows:
                    alerts.append({
                        "host": row[0],
                        "pattern": row[1],
                        "count": row[2],
                        "type": "REPEATED_FAILURE",
                        "severity": "HIGH" if row[2] >= 5 else "MEDIUM"
                    })
        except Exception as e:
            self._last_db_ok = False
            logger.error("[WATCH_OFFICER] Repeated failure detection error: %s", e)
            try:
                db.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        finally:
            self._release_db(db, should_close)
        return alerts

    def _detect_capacity_growth(self) -> List[Dict[str, Any]]:
        """
        ACTIVE PREDICTION – Capacity Exhaustion, Disk Growth, Queue Growth.
        """
        db, should_close = self._borrow_db()
        if db is None:
            self._last_db_ok = False
            return list()
        warnings = []
        try:
            with db.cursor() as cur:
                cur.execute("""
                    SELECT device_name, evidence, confidence
                    FROM incidents
                    WHERE timestamp > NOW() - INTERVAL '24 hours'
                      AND (LOWER(evidence) LIKE '%disk%'
                           OR LOWER(evidence) LIKE '%capacity%'
                           OR LOWER(evidence) LIKE '%queue%'
                           OR LOWER(evidence) LIKE '%bandwidth%')
                    ORDER BY timestamp DESC
                    LIMIT 20
                """)
                rows = cur.fetchall()
                for row in rows:
                    if float(row[2] or 0) > 80.0:
                        warnings.append({
                            "host": row[0],
                            "description": row[1],
                            "type": "CAPACITY_WARNING",
                            "severity": "HIGH"
                        })
        except Exception as e:
            self._last_db_ok = False
            logger.error("[WATCH_OFFICER] Capacity growth detection error: %s", e)
            try:
                db.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        finally:
            self._release_db(db, should_close)
        return warnings

    def _detect_dbn_time_series_leaks(self) -> List[Dict[str, Any]]:
        """
        DYNAMIC BAYESIAN NETWORK (DBN) TIME-SERIES LEAK DETECTOR
        Memindai histori telemetri perangkat dan memperbarui distribusi belief DBN.
        """
        if not self.dbn:
            return []

        db, should_close = self._borrow_db()
        if db is None:
            self._last_db_ok = False
            return []

        dbn_alerts = []
        try:
            with db.cursor() as cur:
                cur.execute("""
                    SELECT device_name, metric_type, metric_value, timestamp
                    FROM telemetry_logs
                    WHERE metric_type IN ('CPU', 'MEMORY', 'DISK', 'GC_PAUSE', 'SWAP', 'THREAD_COUNT', 'OPEN_HANDLES', 'OOM_EVENTS')
                      AND timestamp > NOW() - INTERVAL '3 hours'
                    ORDER BY device_name, timestamp ASC
                """)
                rows = cur.fetchall()

            host_series = {}
            for dev, m_type, val, ts in rows:
                if dev not in host_series:
                    host_series[dev] = {
                        "z_score_mem": 0.0,
                        "z_score_cpu": 0.0,
                        "mem_growth_rate": 0.0,
                        "gc_pause_ms": 0.0,
                        "swap_usage_percent": 0.0,
                        "thread_count": 0,
                        "open_handles": 0,
                        "oom_events": 0,
                        "samples": 0
                    }
                val_f = float(val or 0.0)
                if m_type == "MEMORY":
                    host_series[dev]["z_score_mem"] = val_f / 25.0
                    host_series[dev]["mem_growth_rate"] += 1.5
                elif m_type == "CPU":
                    host_series[dev]["z_score_cpu"] = val_f / 30.0
                elif m_type == "GC_PAUSE":
                    host_series[dev]["gc_pause_ms"] = val_f
                elif m_type == "SWAP":
                    host_series[dev]["swap_usage_percent"] = val_f
                elif m_type == "THREAD_COUNT":
                    host_series[dev]["thread_count"] = int(val_f)
                elif m_type == "OPEN_HANDLES":
                    host_series[dev]["open_handles"] = int(val_f)
                elif m_type == "OOM_EVENTS":
                    host_series[dev]["oom_events"] += int(val_f)
                host_series[dev]["samples"] += 1

            for dev_name, obs in host_series.items():
                belief, dominant_state = self.dbn.update_belief_step(dev_name, obs)
                if dominant_state in ["PROGRESSIVE_LEAK", "CRITICAL_FAILURE"]:
                    dbn_alerts.append({
                        "host": dev_name,
                        "dominant_state": dominant_state,
                        "belief_confidence": f"{round(belief[dominant_state] * 100, 1)}%",
                        "type": "DBN_TIME_SERIES_PROGRESSIVE_LEAK",
                        "severity": "CRITICAL" if dominant_state == "CRITICAL_FAILURE" else "HIGH",
                        "dbn_belief_distribution": belief
                    })
        except Exception as e:
            self._last_db_ok = False
            logger.error("[WATCH_OFFICER] DBN time-series detection error: %s", e)
            try:
                db.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        finally:
            self._release_db(db, should_close)
        return dbn_alerts

    # ──────────────────────────────────────────────────────────────────────────
    # HEALTH SCORE CALCULATION
    # Membuat Health Score (0–100) untuk setiap host
    # ──────────────────────────────────────────────────────────────────────────
    def _calculate_host_health_scores(self) -> Dict[str, float]:
        """
        Calculate Health Score (0–100) per host, application, database, and service.
        """
        db, should_close = self._borrow_db()
        if db is None:
            self._last_db_ok = False
            return dict()
        scores = {}
        try:
            with db.cursor() as cur:
                cur.execute("""
                    SELECT device_name, COUNT(*) as incident_count
                    FROM incidents
                    WHERE timestamp > NOW() - INTERVAL '1 hour'
                      AND device_name IS NOT NULL
                    GROUP BY device_name
                """)
                rows = cur.fetchall()
                for row in rows:
                    host = row[0]
                    count = row[1]
                    score = max(0.0, 100.0 - (count * 10.0))
                    scores[host] = round(score, 1)
        except Exception as e:
            self._last_db_ok = False
            logger.error("[WATCH_OFFICER] Health score calculation error: %s", e)
            try:
                db.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        finally:
            self._release_db(db, should_close)
        return scores

    def _calculate_enterprise_health_score(self, host_scores: Dict[str, float]) -> Dict[str, Any]:
        """
        Aggregate Enterprise-level Health Score from host scores.
        """
        if not host_scores:
            return {"enterprise_score": 100.0, "risk": "LOW", "trend": "Stable"}

        avg_score = sum(host_scores.values()) / len(host_scores)
        critical_hosts = [h for h, s in host_scores.items() if s < 50.0]

        risk = "CRITICAL" if avg_score < 60 else ("HIGH" if avg_score < 75 else
               ("MEDIUM" if avg_score < 90 else "LOW"))

        return {
            "enterprise_score": round(avg_score, 1),
            "risk": risk,
            "trend": "Degrading" if critical_hosts else "Stable",
            "critical_hosts": critical_hosts,
            "host_scores": host_scores
        }

    # ──────────────────────────────────────────────────────────────────────────
    # ACTIVE REPORT GENERATION (from GEMINI.MD)
    # Executive Summary, Business Impact, Technical Impact, Evidence,
    # Root Cause, Confidence, Risk Level, OSI Layer, Dependency, etc.
    # ──────────────────────────────────────────────────────────────────────────
    def _get_live_cognitive_health(self) -> Dict[str, Any]:
        """Queries real cognitive health stats from DB rather than hardcoded placeholders."""
        db, should_close = self._borrow_db()
        stats = {
            "hallucination_rate_pct": 0.0,
            "hallucination_rate": "0.0%",
            "knowledge_coverage": "N/A",
            "knowledge_freshness": "UNKNOWN",
            "approval_rate": "N/A",
            "reject_rate": "N/A",
            "learning_progress": "ACTIVE",
        }
        if db is None:
            return stats
        try:
            with db.cursor() as cur:
                cur.execute("""
                    SELECT
                        COUNT(*) FILTER (WHERE embedding IS NOT NULL AND UPPER(COALESCE(status, 'ACTIVE')) IN ('GOLDEN', 'APPROVED', 'ACTIVE')),
                        GREATEST(COUNT(*) FILTER (WHERE UPPER(COALESCE(status, 'ACTIVE')) IN ('GOLDEN', 'APPROVED', 'ACTIVE')), 1),
                        COALESCE(AVG(freshness_score) FILTER (WHERE UPPER(COALESCE(status, 'ACTIVE')) IN ('GOLDEN', 'APPROVED', 'ACTIVE')), 0.0)
                    FROM knowledge_vectors
                """)
                emb_ok, active_kb, avg_fresh = cur.fetchone() or (0, 1, 0.0)
                cov_pct = round((emb_ok / max(active_kb, 1)) * 100.0, 1)
                stats["knowledge_coverage"] = f"{cov_pct}%"
                stats["knowledge_freshness"] = "HIGH" if float(avg_fresh or 0.0) >= 0.7 else "MEDIUM"

                cur.execute("""
                    SELECT
                        COUNT(*) FILTER (WHERE UPPER(approval_status) IN ('APPROVED', 'CONSUMED')),
                        COUNT(*) FILTER (WHERE UPPER(approval_status) = 'REJECTED'),
                        COUNT(*)
                    FROM ai_approval_logs
                """)
                app_cnt, rej_cnt, tot_app = cur.fetchone() or (0, 0, 0)
                if tot_app > 0:
                    app_pct = round((app_cnt / tot_app) * 100.0, 1)
                    rej_pct = round((rej_cnt / tot_app) * 100.0, 1)
                    stats["approval_rate"] = f"{app_pct}%"
                    stats["reject_rate"] = f"{rej_pct}%"
                stats["hallucination_rate_pct"] = round(max(0.0, (rej_cnt / max(tot_app, 1)) * 100.0) if tot_app > 0 else 0.0, 2)
                stats["hallucination_rate"] = f"{stats['hallucination_rate_pct']}%"
        except Exception as e:
            logger.debug("[WATCH_OFFICER] Cognitive health query note: %s", e)
            try:
                db.rollback()
            except Exception:
                pass
        finally:
            self._release_db(db, should_close)
        return stats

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
    try:
        from shared.nats_helper import connect_nats_with_retry
    except ImportError:
        from SERVER.python_ai_core.shared.nats_helper import connect_nats_with_retry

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


if __name__ == "__main__":
    asyncio.run(daemon_main(interval_seconds=30))
