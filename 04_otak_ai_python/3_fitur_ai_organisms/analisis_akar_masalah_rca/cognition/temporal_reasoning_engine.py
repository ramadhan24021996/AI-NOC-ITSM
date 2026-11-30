"""Temporal Reasoning Engine timeline builder and singleton accessor."""

import logging
import os
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

try:
    from shared.db_pool import PGConnection
except ImportError:
    try:
        from shared.db_pool import PGConnection
    except ImportError:
        PGConnection = None

from .temporal_models import (
    DOMAIN_METRIC_THRESHOLDS,
    VOLUME_METRICS,
    TemporalEvent,
    evaluate_metric_severity,
    evaluate_multivariate_anomaly,
    get_diurnal_multiplier,
)

logger = logging.getLogger("TEMPORAL_REASONING")


class TemporalReasoningEngine:
    """
    Membangun kronologi kausal dari telemetri nyata dalam window waktu.
    Digunakan sebelum Consensus Engine untuk memperkaya konteks hipotesis.
    """

    WINDOW_MINUTES = 10  # Window waktu analisis (menit)

    def __init__(self, db_conn=None):
        self.conn = db_conn

    def _get_conn(self):
        if self.conn and not getattr(self.conn, "closed", 0):
            return self.conn
        if PGConnection is not None:
            return PGConnection().__enter__()
        import psycopg2
        return psycopg2.connect(
            host=os.getenv("DB_HOST", "postgres"),
            port=int(os.getenv("DB_PORT", "5432")),
            database=os.getenv("DB_NAME", "osi_system"),
            user=os.getenv("DB_USER", "postgres"),
            password=os.getenv("DB_PASSWORD", "")
        )

    def correlate_recent_changes(self, conn, hostname: str, anchor_time: datetime, change_window_minutes: int = 30) -> List[Dict[str, Any]]:
        """
        Change-Event Correlation Engine:
        Detects any recent configuration changes, remediation executions, or policy updates
        on or affecting `hostname` within `change_window_minutes` before `anchor_time`.
        """
        recent_changes: List[Dict[str, Any]] = []
        try:
            with conn.cursor() as cur:
                cur.execute("""
                    SELECT ie.created_at, ie.event_type, ie.payload
                    FROM incident_events ie
                    LEFT JOIN fleet_incidents fi ON ie.incident_id = fi.incident_id::text
                    WHERE (fi.pc_name = %s OR ie.payload::text ILIKE %s)
                      AND ie.event_type IN ('APPROVED', 'EXECUTING', 'MITIGATION_APPLIED', 'CONFIG_CHANGE', 'DEPLOY', 'POLICY_UPDATE', 'MANUAL_EXECUTION')
                      AND ie.created_at BETWEEN (%s - INTERVAL '%s minutes') AND %s
                    ORDER BY ie.created_at DESC
                    LIMIT 5
                """, (hostname, f"%{hostname}%", anchor_time, change_window_minutes, anchor_time))
                for ts, ev_type, payload in cur.fetchall():
                    recent_changes.append({
                        "timestamp": ts.isoformat() if hasattr(ts, "isoformat") else str(ts),
                        "change_type": ev_type,
                        "summary": str(payload)[:160] if payload else "",
                    })
        except Exception as chg_err:
            try:
                conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            logger.debug(f"[TEMPORAL] Change correlation query note for '{hostname}': {chg_err}")
        return recent_changes

    def build_timeline(self, hostname: str, anchor_time: Optional[datetime] = None) -> Dict[str, Any]:
        """
        Ambil semua event dalam window WINDOW_MINUTES dari anchor_time.
        Jika anchor_time None, gunakan NOW().

        Returns:
            {
                "host": hostname,
                "window_minutes": N,
                "anchor_time": ISO string,
                "events": [sorted list of TemporalEvent dicts],
                "causal_chain": narrative string,
                "first_event": dict,
                "root_signal": str — metrik pertama yang melonjak,
                "recent_changes": list of correlated change events,
                "change_correlation_hypothesis": optional str
            }
        """
        if anchor_time is None:
            anchor_time = datetime.now(timezone.utc)

        events: List[TemporalEvent] = []
        recent_changes: List[Dict[str, Any]] = []
        conn = None
        owns_conn = False
        try:
            if self.conn and not getattr(self.conn, "closed", 0):
                conn = self.conn
            else:
                conn = self._get_conn()
                owns_conn = True

            with conn.cursor() as cur:
                # 1. Ambil telemetry log di window waktu
                cur.execute("""
                    SELECT "timestamp", device_name, metric_type, metric_value
                    FROM telemetry_logs
                    WHERE device_name = %s
                      AND "timestamp" BETWEEN (%s - INTERVAL '%s minutes') AND %s
                    ORDER BY "timestamp" ASC
                """, (hostname, anchor_time, self.WINDOW_MINUTES, anchor_time))
                t_logs = cur.fetchall()

                # Group numeric series per metric for statistical Z-score / MAD evaluation
                series_by_metric: Dict[str, List[float]] = {}
                for _, _, m_type, m_val in t_logs:
                    m_key = (m_type or "unknown_metric").lower()
                    try:
                        series_by_metric.setdefault(m_key, []).append(
                            float(str(m_val).replace("%", "").replace("ms", "").strip())
                        )
                    except (ValueError, TypeError):
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

                for r in t_logs:
                    ts, agent, metric, value = r
                    m_name = metric or "unknown_metric"
                    sev = evaluate_metric_severity(
                        m_name,
                        value,
                        series_by_metric.get(m_name.lower()),
                    )
                    events.append(TemporalEvent(
                        ts=ts,
                        host=agent,
                        metric=m_name,
                        value=value,
                        severity=sev
                    ))

                # 2. Ambil event dari incident (state transitions, dll) yang terkait dengan hostname yang sama
                cur.execute("""
                    SELECT ie.created_at, fi.pc_name, ie.event_type, ie.payload
                    FROM incident_events ie
                    JOIN fleet_incidents fi ON ie.incident_id = fi.incident_id::text
                    WHERE fi.pc_name = %s
                      AND ie.created_at BETWEEN (%s - INTERVAL '%s minutes') AND %s
                    ORDER BY ie.created_at ASC
                """, (hostname, anchor_time, self.WINDOW_MINUTES, anchor_time))
                i_logs = cur.fetchall()
                for r in i_logs:
                    ts, pc, event_type, payload = r
                    events.append(TemporalEvent(
                        ts=ts,
                        host=pc or hostname,
                        metric=event_type or "INCIDENT_EVENT",
                        value=str(payload)[:80] if payload else "",
                        severity="HIGH"
                    ))

            # 3. Correlate recent changes within 30 minutes before anchor_time
            recent_changes = self.correlate_recent_changes(conn, hostname, anchor_time, change_window_minutes=30)

        except Exception as e:
            if conn:
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            logger.error(f"[TEMPORAL] Query gagal untuk host '{hostname}': {e}")
        finally:
            if owns_conn and conn is not None:
                try:
                    conn.close()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

        # Sort semua events berdasarkan timestamp
        events.sort(key=lambda x: x.timestamp if x.timestamp else datetime.min.replace(tzinfo=timezone.utc))

        change_hypothesis = None
        if recent_changes:
            latest_chg = recent_changes[0]
            change_hypothesis = (
                f"Terdeteksi aktivitas perubahan/eksekusi ({latest_chg['change_type']}) pada {hostname} "
                f"sebelum/dekat waktu insiden ({latest_chg['timestamp']}): {latest_chg['summary']}"
            )

        if not events:
            return {
                "host": hostname,
                "window_minutes": self.WINDOW_MINUTES,
                "anchor_time": anchor_time.isoformat(),
                "events": [],
                "causal_chain": f"Tidak ada event historis ditemukan untuk {hostname} dalam {self.WINDOW_MINUTES} menit terakhir.",
                "first_event": None,
                "root_signal": "UNKNOWN",
                "recent_changes": recent_changes,
                "change_correlation_hypothesis": change_hypothesis,
            }

        # Bangun narasi kausal
        causal_lines = []
        for ev in events:
            ts_str = ev.timestamp.strftime("%H:%M:%S") if ev.timestamp else "??"
            causal_lines.append(
                f"  {ts_str} | {ev.host} | {ev.metric} = {ev.value} [{ev.severity}]"
            )

        # Identifikasi sinyal pertama yang melonjak sebagai root signal kandidat menggunakan Domain-Aware Severity
        root_signal = "UNKNOWN"
        for target_sev in ("CRITICAL", "HIGH", "MEDIUM"):
            for ev in events:
                if ev.severity == target_sev:
                    root_signal = ev.metric
                    break
            if root_signal != "UNKNOWN":
                break

        causal_chain = (
            f"KRONOLOGI EVENT ({hostname}, window {self.WINDOW_MINUTES} menit):\n"
            + "\n".join(causal_lines)
            + f"\n\nSINYAL PERTAMA TERDETEKSI: {root_signal}"
        )
        if change_hypothesis:
            causal_chain += f"\n[KORELASI PERUBAHAN TERBARU]: {change_hypothesis}"

        return {
            "host": hostname,
            "window_minutes": self.WINDOW_MINUTES,
            "anchor_time": anchor_time.isoformat(),
            "events": [e.to_dict() for e in events],
            "causal_chain": causal_chain,
            "first_event": events[0].to_dict() if events else None,
            "root_signal": root_signal,
            "recent_changes": recent_changes,
            "change_correlation_hypothesis": change_hypothesis,
        }

    def multi_host_timeline(self, hostnames: List[str], anchor_time: Optional[datetime] = None) -> Dict[str, Any]:
        """
        Bangun timeline gabungan dari beberapa host.
        Digunakan oleh Multi-host Correlation untuk mencari common parent.
        """
        all_events: List[TemporalEvent] = []
        if anchor_time is None:
            anchor_time = datetime.now(timezone.utc)

        for host in hostnames:
            result = self.build_timeline(host, anchor_time)
            for ev_dict in result.get("events", []):
                ts = ev_dict.get("timestamp")
                if ts:
                    try:
                        ts_parsed = datetime.fromisoformat(ts)
                    except Exception:
                        ts_parsed = anchor_time
                else:
                    ts_parsed = anchor_time
                all_events.append(TemporalEvent(
                    ts=ts_parsed,
                    host=ev_dict["host"],
                    metric=ev_dict["metric"],
                    value=ev_dict["value"],
                    severity=ev_dict["severity"]
                ))

        all_events.sort(key=lambda x: x.timestamp if x.timestamp else datetime.min.replace(tzinfo=timezone.utc))

        lines = []
        for ev in all_events:
            ts_str = ev.timestamp.strftime("%H:%M:%S") if ev.timestamp else "??"
            lines.append(f"  {ts_str} | {ev.host} | {ev.metric} = {ev.value}")

        return {
            "hosts": hostnames,
            "total_events": len(all_events),
            "combined_timeline": "\n".join(lines),
            "events": [e.to_dict() for e in all_events]
        }

    def build_prompt_snippet(self, timeline_result: Dict[str, Any]) -> str:
        """Kembalikan string yang siap disuntikkan ke prompt LLM."""
        chain = timeline_result.get("causal_chain", "Tidak ada data timeline.")
        root = timeline_result.get("root_signal", "UNKNOWN")
        chg = timeline_result.get("change_correlation_hypothesis")
        chg_block = f"\nKORELASI PERUBAHAN (CHANGE EVENT): {chg}\n" if chg else ""
        return (
            f"ANALISIS TEMPORAL (Urutan Waktu Kejadian):\n"
            f"{chain}\n"
            f"{chg_block}\n"
            f"Berdasarkan kronologi di atas, sinyal pertama yang teramati adalah: {root}.\n"
            f"Gunakan urutan ini untuk menetapkan ROOT CAUSE yang paling awal dalam rantai kausal, "
            f"bukan gejala yang muncul belakangan."
        )


_instance: Optional[TemporalReasoningEngine] = None


def get_temporal_engine(db_conn=None) -> TemporalReasoningEngine:
    global _instance
    if _instance is None:
        _instance = TemporalReasoningEngine(db_conn=db_conn)
    elif db_conn and _instance.conn != db_conn:
        _instance.conn = db_conn
    return _instance
