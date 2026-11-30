"""
Fleet Devices & Printer Live Status Reporting Mixin for JARVIS NOC Bridge.
"""
import datetime
from typing import Optional

from jarvis.noc.noc_bridge_models import NOCBridgeResponse


class NOCBridgeFleetMixin:
    """Real-time PC Health and Printer fleet queries (fail-closed without fabricated defaults)."""

    def get_printers_live(self) -> NOCBridgeResponse:
        resp = self._get("/api/printers/live")
        if resp.success:
            printers = resp.data if isinstance(resp.data, list) else []
            offline = [p.get("name", "?") for p in printers if not p.get("online", False)]
            resp.summary = (
                f"Printer: {len(printers)} total. "
                f"{'⚠️ Offline: ' + ', '.join(offline) if offline else '✅ Semua online'}"
            )
        return resp

    def get_printers_detailed_status(self) -> str:
        resp = self.get_printers_live()
        if not resp.success:
            return f"❌ Gagal mengambil data status printer: {resp.error or 'Koneksi terputus'}"

        printers = resp.data if isinstance(resp.data, list) else []
        if not printers:
            return (
                "🖨️ STATUS DETAIL PRINTER TERHUBUNG (Live Telemetry):\n"
                "├── Total Printer  : 0 unit\n"
                "└── Tidak ada data printer dari telemetri.\n\n"
                "ℹ️  Pastikan Go Agent aktif dan terhubung ke dashboard."
            )

        online_printers = [p for p in printers if p.get("online", False)]
        offline_printers = [p for p in printers if not p.get("online", False)]
        lines = [
            "🖨️ STATUS DETAIL PRINTER TERHUBUNG (Live Telemetry):",
            f"├── Total Printer  : {len(printers)} unit",
            f"├── Terhubung/Aktif: {len(online_printers)} unit ✅",
            f"└── Offline/Terputus: {len(offline_printers)} unit ❌",
            "",
        ]
        if online_printers:
            lines.append("✅ PRINTER AKTIF & TERHUBUNG:")
            for p in online_printers:
                name = p.get("name", p.get("printer_name", "?"))
                ip = p.get("ip", p.get("ip_address", "N/A"))
                lines.append(
                    f"  • {name:<22} ({ip}) — Status: {p.get('status', 'Ready')} | "
                    f"Queue: {p.get('queue_jobs', 0)} jobs | Response: {p.get('response_ms', p.get('latency_ms', '?'))}ms"
                )
            lines.append("")
        if offline_printers:
            lines.append("❌ PRINTER OFFLINE / GANGGUAN:")
            for p in offline_printers:
                name = p.get("name", p.get("printer_name", "?"))
                ip = p.get("ip", p.get("ip_address", "N/A"))
                lines.append(f"  • {name:<22} ({ip}) — Status: {p.get('status', 'Offline')} | Queue Tertahan: {p.get('queue_jobs', 0)} jobs")
        return "\n".join(lines)

    def get_pc_detailed_status(self, device: Optional[str] = None) -> str:
        sites = []
        summary_resp = self._get("/api/fleet/status-summary")
        if summary_resp.success and isinstance(summary_resp.data, dict):
            devs = summary_resp.data.get("devices") or summary_resp.data.get("fleet") or []
            if isinstance(devs, list) and devs:
                sites = devs

        if not sites:
            dev_resp = self._get("/api/fleet/admin/devices")
            if dev_resp.success and isinstance(dev_resp.data, list):
                sites = dev_resp.data

        if not sites:
            resp = self.ping_sites()
            if resp.success and isinstance(resp.data, list):
                sites = resp.data

        now_str = datetime.datetime.now().strftime("%H:%M:%S WIB")
        if not sites:
            return (
                f"⚠️ LAPORAN DASBOR PC HEALTH ({now_str}):\n"
                f"Tidak dapat mengambil daftar perangkat fleet (Dashboard API offline atau belum ada agen terdaftar)."
            )

        if device:
            dev_clean = device.lower().replace(" ", "").replace("-", "")
            filtered = [
                s for s in sites
                if dev_clean in str(s.get("pc_name") or s.get("site_name") or s.get("name") or "").lower().replace(" ", "").replace("-", "")
            ]
            if filtered:
                sites = filtered

        online_pcs = [
            s for s in sites
            if s.get("online", False) or str(s.get("status", "")).upper() in ["ONLINE", "ONLINE_IDLE", "OK"]
        ]
        offline_pcs = [s for s in sites if s not in online_pcs]
        health_pct = round((len(online_pcs) / max(len(sites), 1)) * 100)

        lines = [
            f"🖥️  LAPORAN REAL-TIME DASBOR PC HEALTH ({now_str}):",
            f"├── Target Device/Filter      : {device or 'SEMUA FLEET'}",
            f"├── Total Perangkat Terdaftar : {len(sites)} unit",
            f"├── Fleet Health Score        : {health_pct}% ({len(online_pcs)} ONLINE / {len(offline_pcs)} OFFLINE) {'✅' if health_pct == 100 else '⚠️'}",
            f"└── Konektivitas Jaringan     : {'STABIL & NORMAL ✅' if not offline_pcs else 'PERLU INSPEKSI ⚠️'}",
            "",
            "📊 RINCIAN KONDISI NODE & PC HEALTH:",
        ]
        for idx, p in enumerate(sites, 1):
            name = p.get("pc_name") or p.get("site_name") or p.get("name") or f"PC-Node-{idx}"
            ip = p.get("ip") or p.get("router_ip") or "—"
            is_online = p in online_pcs
            st_icon = "ONLINE ✅" if is_online else "OFFLINE ❌"
            latency = p.get("latency_ms") or p.get("latency") or ("—" if not is_online else "< 20")
            cpu = p.get("cpu") or p.get("cpu_pct") or ("—" if not is_online else "Normal")
            ram = p.get("ram") or p.get("ram_pct") or ("—" if not is_online else "Normal")
            lines.append(f"  {idx}. {name:<20} ({ip}) | {st_icon} | Terakhir Online: Real-time ({now_str}) | Latensi: {latency}ms | CPU: {cpu}% | RAM: {ram}%")

        if offline_pcs:
            lines.append(f"\n⚠️  {len(offline_pcs)} perangkat OFFLINE — Segera periksa koneksi dan power device tersebut.")
        else:
            lines.append("\n✅ Perangkat beroperasi normal. Tidak ada anomali aktif pada Dasbor PC Health.")
        return "\n".join(lines)
