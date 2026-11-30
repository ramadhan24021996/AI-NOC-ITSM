"""Failure trend, capacity growth, DBN leak detection, and health score analytics mixin."""

import logging
from datetime import datetime, timezone
from typing import Any, Dict, List

logger = logging.getLogger("ENTERPRISE_WATCH_OFFICER")


class WatchOfficerAnalyticsMixin:
    """Detects systemic degradation patterns and computes host/enterprise health scores."""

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
