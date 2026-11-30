"""
Live Dashboard Health, Host Metrics, Site Ping, SLA, Queues & Incidents Mixin for JARVIS NOC Bridge.
"""
import concurrent.futures
import datetime
import logging
from typing import Any, Dict

from jarvis.noc.noc_bridge_models import NOCBridgeResponse

try:
    from integration.n8n.n8n_dispatcher import get_dispatcher as get_n8n_dispatcher
except Exception:
    get_n8n_dispatcher = None

logger = logging.getLogger("jarvis.noc.bridge")


class NOCBridgeDashboardMixin:
    """Live telemetry, dashboard overview, SLA, queues and health methods."""

    def get_system_health(self) -> NOCBridgeResponse:
        resp = self._get("/api/system/health")
        if resp.success:
            score = resp.data.get("health_score", 0)
            status = resp.data.get("status", "UNKNOWN")
            resp.summary = f"Health Score: {score}/100 [{status}]"
        return resp

    def get_host_metrics(self) -> NOCBridgeResponse:
        """GET /api/host_metrics — CPU, RAM, Disk % dengan live kernel psutil fallback."""
        resp = self._get("/api/host_metrics")
        if not resp.success or not isinstance(resp.data, dict) or "cpu_pct" not in resp.data:
            try:
                import psutil
                cpu = psutil.cpu_percent(interval=0.1)
                ram = psutil.virtual_memory().percent
                disk = psutil.disk_usage("/").percent
                now_str = datetime.datetime.now().strftime("%Y-%m-%dT%H:%M:%SZ")
                resp.success = True
                resp.data = {"cpu_pct": cpu, "ram_pct": ram, "disk_pct": disk, "last_update": now_str}
                resp.summary = f"CPU: {cpu:.1f}% | RAM: {ram:.1f}% | Disk: {disk:.1f}%"
            except Exception as e:
                resp.success = False
                resp.error = resp.error or str(e)
                resp.summary = "Metrik host tidak tersedia (NOC API & psutil tidak dapat diakses)."
        else:
            cpu = resp.data.get("cpu_pct", 0)
            ram = resp.data.get("ram_pct", 0)
            disk = resp.data.get("disk_pct", 0)
            resp.summary = f"CPU: {cpu}% | RAM: {ram}% | Disk: {disk}%"
        return resp

    def ping_sites(self) -> NOCBridgeResponse:
        """GET /api/ping_sites — Status ping semua site (fail-closed jika offline)."""
        resp = self._get("/api/ping_sites")
        if not resp.success or not resp.data:
            resp.success = False
            resp.data = []
            resp.summary = "Data ping site tidak tersedia saat ini (NOC Bridge offline)."
            return resp
        sites = resp.data if isinstance(resp.data, list) else []
        online = sum(1 for s in sites if s.get("online", False))
        offline = len(sites) - online
        resp.summary = f"Sites: {online} ONLINE, {offline} OFFLINE dari {len(sites)} total"
        return resp

    def get_sla_compliance(self) -> NOCBridgeResponse:
        resp = self._get("/api/governance/sla_compliance")
        if resp.success and isinstance(resp.data, dict):
            low_sla = [k for k, v in resp.data.items() if isinstance(v, (int, float)) and v < 99.0]
            resp.summary = (
                f"SLA Report: {len(resp.data)} sites. "
                f"{'⚠️ Di bawah 99%: ' + ', '.join(low_sla) if low_sla else '✅ Semua SLA ≥ 99%'}"
            )
        return resp

    def get_active_incidents_detail(self) -> NOCBridgeResponse:
        resp = self._get("/api/incidents")
        active_items = []
        if resp.success and isinstance(resp.data, list):
            active_items = [
                i for i in resp.data
                if str(i.get("status", "")).upper() in ["OPEN", "ACTIVE", "IN_PROGRESS", "ESCALATED"]
                and str(i.get("status", "")).upper() not in ["RESOLVED", "CLOSED", "SOLVED VERIFIED", "SOLVED", "COMPLETED", ""]
            ]

        count = len(active_items)
        if not resp.success:
            resp.summary = f"Gagal mengambil daftar insiden dari NOC API: {resp.error or 'koneksi terputus'}."
        elif count == 0:
            resp.summary = "Saat ini tidak ada isu atau insiden aktif pada sistem NOC. Seluruh node dan peranti beroperasi normal pada Dasbor PC Health."
        else:
            inc_summaries = []
            for idx, inc in enumerate(active_items[:3], 1):
                pc = inc.get("device_name") or inc.get("pc_name") or inc.get("site_id") or "PC Client"
                sev = (inc.get("severity") or "WARNING").upper()
                desc = inc.get("evidence") or inc.get("description") or inc.get("flag") or "Anomali terdeteksi"
                if len(desc) > 60:
                    desc = desc[:60] + "..."
                inc_summaries.append(f"{idx}. Insiden {sev} pada {pc}: {desc}")
            more_text = f" dan {count - 3} insiden lainnya." if count > 3 else "."
            resp.summary = f"Laporan status insiden: Ditemukan {count} isu aktif pada sistem NOC:\n{' | '.join(inc_summaries)}{more_text}"
        return resp

    def get_runtime_monitor(self) -> NOCBridgeResponse:
        return self._get("/api/system/runtime_monitor")

    def get_storage_stats(self) -> NOCBridgeResponse:
        return self._get("/api/storage/stats")

    def get_system_queues(self) -> NOCBridgeResponse:
        resp = self._get("/api/system/queues")
        if resp.success:
            hitl = resp.data.get("hitl_pending", 0)
            if hitl > 0:
                resp.summary = f"⚠️ {hitl} aksi menunggu HITL approval!"
                resp.requires_followup = True
        return resp

    def get_top_resolutions(self) -> NOCBridgeResponse:
        return self._get("/api/governance/top_resolutions")

    def get_n8n_health(self) -> NOCBridgeResponse:
        resp = self._get("/api/n8n/health")
        if resp.success:
            status = resp.data.get("status", "unknown")
            resp.summary = f"n8n: {status.upper()}"
            return resp
        if get_n8n_dispatcher:
            direct_health = get_n8n_dispatcher().check_health()
            status = direct_health.get("status", "OFFLINE")
            return NOCBridgeResponse(
                success=status in ("ONLINE", "DEGRADED"),
                data=direct_health,
                endpoint="direct_n8n_healthz",
                latency_ms=direct_health.get("latency_ms", 0),
                summary=f"n8n: {status.upper()}",
            )
        return resp

    def get_live_dashboard_summary(self) -> Dict[str, Any]:
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as executor:
            fut_health = executor.submit(self.get_system_health)
            fut_metrics = executor.submit(self.get_host_metrics)
            fut_sites = executor.submit(self.ping_sites)
            fut_queues = executor.submit(self.get_system_queues)
            health, metrics, sites, queues = fut_health.result(), fut_metrics.result(), fut_sites.result(), fut_queues.result()
        return {
            "health": health.data, "health_summary": health.summary,
            "metrics": metrics.data, "metrics_summary": metrics.summary,
            "sites": sites.data, "sites_summary": sites.summary,
            "queues": queues.data, "queues_summary": queues.summary,
            "has_pending_hitl": queues.requires_followup,
        }
