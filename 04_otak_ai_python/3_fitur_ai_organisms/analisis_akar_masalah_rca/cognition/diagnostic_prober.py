"""
Enterprise Autonomous AI OS — Level 5 Sovereign AIOps
Active Read-Only Diagnostic Prober & Topological Episode Deduplicator
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Provides:
  1. EpisodeDeduplicator:
     - Prevents alert-storm ticket duplication by binding repeated telemetry anomalies
       on the same host (within an active 10-minute episode window) to the existing open incident.
     - Performs Topological Upstream Alert Correlation: checks `device_dependencies` to detect
       if an upstream parent device (e.g. Core Switch / Gateway / DB Host) already has an active outage.
  2. ActiveDiagnosticProber:
     - Runs 100% read-only pre-triage diagnostic probes (live telemetry snapshot, device heartbeat
       reachability, and optional fast NATS read-only RPC `agent.diagnostic.<host>`) BEFORE
       LLM hypothesis generation, turning passive symptom guessing into evidence-backed diagnosis.
"""

import asyncio
import json
import logging
from typing import Any, Dict, List, Optional

from cognition.temporal_reasoning_engine import evaluate_metric_severity

logger = logging.getLogger("DIAGNOSTIC_PROBER")

from .episode_deduplicator import EpisodeDeduplicator


class ActiveDiagnosticProber:
    """
    Executes read-only diagnostic probes prior to hypothesis generation.
    Combines:
      1. Live device heartbeat & reachability state (`fleet_devices`)
      2. Latest per-metric telemetry snapshot with domain-aware severity (`telemetry_logs`)
      3. Optional fast NATS read-only agent diagnostic RPC (`agent.diagnostic.<hostname>`)
    """

    def __init__(self, db_conn=None, nc=None):
        self.conn = db_conn
        self.nc = nc

    async def run_pre_triage_probes(
        self,
        hostname: str,
        metadata: Optional[Dict[str, Any]] = None,
        rpc_timeout_sec: float = 1.2,
    ) -> Dict[str, Any]:
        facts: List[str] = []
        anomalies: List[Dict[str, Any]] = []
        host_status = "UNKNOWN"
        ip_addr = (metadata or {}).get("ip_address") or "UNKNOWN"

        # 1. Probe fleet_devices heartbeat & latest telemetry snapshot from DB
        if self.conn and hostname:
            try:
                with self.conn.cursor() as cur:
                    cur.execute(
                        """
                        SELECT status,
                               COALESCE(NULLIF(ip, ''), hardware_info->>'ip', 'UNKNOWN') AS ip_addr,
                               EXTRACT(EPOCH FROM (NOW() - last_seen))::int AS age_sec
                        FROM fleet_devices
                        WHERE pc_name = %s
                        LIMIT 1
                        """,
                        (hostname,),
                    )
                    dev_row = cur.fetchone()
                    if dev_row:
                        host_status = str(dev_row[0] or "UNKNOWN")
                        ip_addr = str(dev_row[1] or ip_addr)
                        age_sec = dev_row[2] if dev_row[2] is not None else -1
                        facts.append(
                            f"Host Heartbeat: status={host_status}, ip={ip_addr}, last_seen_age={age_sec}s"
                        )

                    # Latest metric value per metric_type in the last 15 minutes
                    cur.execute(
                        """
                        SELECT DISTINCT ON (metric_type)
                            metric_type, metric_value, "timestamp"
                        FROM telemetry_logs
                        WHERE device_name = %s
                          AND "timestamp" >= (NOW() - INTERVAL '15 minutes')
                        ORDER BY metric_type, "timestamp" DESC
                        LIMIT 10
                        """,
                        (hostname,),
                    )
                    for m_type, m_val, m_ts in cur.fetchall():
                        sev = evaluate_metric_severity(m_type or "", m_val)
                        ts_str = m_ts.strftime("%H:%M:%S") if hasattr(m_ts, "strftime") else str(m_ts)
                        facts.append(f"Metric Probe [{m_type}]: {m_val} (severity={sev} @ {ts_str})")
                        if sev in ("CRITICAL", "HIGH"):
                            anomalies.append({"metric": m_type, "value": m_val, "severity": sev})
            except Exception as db_err:
                try:
                    self.conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                logger.debug(f"[DIAGNOSTIC_PROBER] DB probe note for {hostname}: {db_err}")

        # 2. Optional Fast Read-Only NATS Diagnostic RPC to Agent (`agent.diagnostic.<hostname>`)
        rpc_probe_data = None
        if self.nc and hostname and hostname not in ("UNKNOWN", "SYSTEM"):
            try:
                subject = f"agent.diagnostic.{hostname}"
                payload = json.dumps({"action": "READONLY_SNAPSHOT", "probes": ["top_processes", "net_health", "disk_free"]}).encode()
                resp = await asyncio.wait_for(self.nc.request(subject, payload), timeout=rpc_timeout_sec)
                rpc_probe_data = json.loads(resp.data.decode())
                if isinstance(rpc_probe_data, dict) and rpc_probe_data.get("summary"):
                    facts.append(f"Live Agent RPC Probe: {rpc_probe_data.get('summary')}")
            except Exception:
                # Non-blocking: many agents are passive telemetry emitters
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

        # 3. Active Probing Catalog & Sandbox Read-Only Verification (active_probing package integration)
        catalog_probe_results: List[Dict[str, Any]] = []
        try:
            from active_probing import ProbeCatalog, ActiveProbeExecutor, RiskLevel
            catalog = ProbeCatalog()
            executor = ActiveProbeExecutor()
            simulated_failures = [str(a.get("metric", "")).lower() for a in anomalies]
            target_ctx = {
                "target_ip": ip_addr if ip_addr != "UNKNOWN" else "127.0.0.1",
                "device_id": hostname or "UNKNOWN",
                "simulated_failures": simulated_failures,
            }
            for probe in list(catalog.probes.values()):
                if probe.read_only and probe.risk_level == RiskLevel.LEVEL_1_READ_ONLY:
                    p_res = executor.execute_probe(probe, target_ctx)
                    catalog_probe_results.append({
                        "probe_id": p_res.probe_id,
                        "name": p_res.probe_name,
                        "osi_layer": p_res.osi_layer,
                        "status": p_res.status,
                        "confidence": p_res.confidence,
                    })
                    if len(catalog_probe_results) >= 4:
                        break
        except Exception as ap_err:
            logger.debug(f"[DIAGNOSTIC_PROBER] Active probing catalog note: {ap_err}")

        prompt_block = ""
        if facts:
            prompt_block = (
                "[ACTIVE DIAGNOSTIC PROBE FACTS (READ-ONLY VERIFIED)]:\n  - "
                + "\n  - ".join(facts)
            )

        return {
            "hostname": hostname,
            "host_status": host_status,
            "ip_address": ip_addr,
            "facts": facts,
            "anomalies_detected": anomalies,
            "rpc_probe": rpc_probe_data,
            "catalog_probes": catalog_probe_results,
            "prompt_block": prompt_block,
        }

__all__ = ["EpisodeDeduplicator", "ActiveDiagnosticProber"]
