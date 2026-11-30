"""P18 — JARVIS Browser Monitor Bridge."""

import logging
from typing import Optional

from jarvis.noc.noc_bridge import JarvisNOCBridge

logger = logging.getLogger("jarvis.diagnostics.deep_diagnostics")


class JarvisBrowserMonitorBridge:
    """
    P18 — JARVIS Browser Monitor Bridge.
    Menghubungkan browser extension telemetry (via browser_ext_server.go)
    ke JARVIS Runtime.

    Browser extension mengirim data ke agent (port 10001)
    → agent relay ke server → /api/browser_monitoring/
    → JARVIS bisa query via NOCBridge

    Commands yang bisa dijawab:
      "Jarvis, lihat aktivitas browser PC-STORE-01"
      "Jarvis, browser analytics hari ini"
      "Jarvis, device mana yang banyak browsing non-produktif?"
    """

    # Daftar domain yang dianggap tidak produktif untuk di-flag
    UNPRODUCTIVE_DOMAINS = [
        "youtube.com", "tiktok.com", "instagram.com", "facebook.com",
        "twitter.com", "x.com", "reddit.com", "9gag.com",
        "shopee.co.id", "tokopedia.com", "lazada.co.id",
        "netflix.com", "vidio.com",
    ]

    def __init__(self, noc_bridge: Optional[JarvisNOCBridge] = None):
        self.bridge = noc_bridge or JarvisNOCBridge()

    def get_live_tabs(self, device: str = "") -> str:
        """Ambil tab browser aktif secara live."""
        resp = self.bridge.get_live_browser_tabs()
        if not resp.success:
            return f"❌ Gagal mengambil live browser data: {resp.error}"

        all_tabs = resp.data if isinstance(resp.data, list) else []

        # Filter per device jika disebutkan
        if device:
            all_tabs = [
                t for t in all_tabs
                if device.lower() in str(t.get("device", "")).lower()
            ]

        if not all_tabs:
            return f"Tidak ada tab browser aktif {'untuk ' + device if device else 'saat ini'}."

        # Group by device
        by_device: Dict[str, List] = {}
        for tab in all_tabs:
            dev = tab.get("device", "unknown")
            by_device.setdefault(dev, []).append(tab)

        lines = [f"🌍 Live Browser Activity ({len(all_tabs)} tab aktif):\n"]
        for dev_name, tabs in sorted(by_device.items()):
            unproductive = sum(
                1 for t in tabs
                if any(d in str(t.get("url", "")) for d in self.UNPRODUCTIVE_DOMAINS)
            )
            lines.append(
                f"📱 {dev_name} — {len(tabs)} tab "
                f"{'| ⚠️ ' + str(unproductive) + ' non-produktif' if unproductive else ''}"
            )
            for tab in tabs[:3]:
                title = str(tab.get("title", "?"))[:45]
                url = str(tab.get("url", "?"))[:50]
                is_np = any(d in url for d in self.UNPRODUCTIVE_DOMAINS)
                icon = "🔴" if is_np else "✅"
                lines.append(f"  {icon} {title}")

        return "\n".join(lines)

    def get_analytics_summary(self) -> str:
        """Browser analytics ringkasan hari ini."""
        resp = self.bridge.get_browser_analytics()
        if not resp.success:
            return f"❌ Gagal mengambil browser analytics: {resp.error}"

        data = resp.data
        total_sessions = data.get("total_sessions", 0)
        total_tabs = data.get("total_tabs", 0)
        avg_duration = data.get("avg_session_duration_min", 0)
        top_sites = data.get("top_sites", [])
        devices_monitored = data.get("devices_monitored", 0)

        lines = [
            f"📊 Browser Analytics Summary:\n",
            f"├── Device monitored  : {devices_monitored}",
            f"├── Total sessions    : {total_sessions}",
            f"├── Total tab dibuka  : {total_tabs}",
            f"└── Avg. session dur. : {avg_duration} menit",
        ]

        if top_sites:
            lines.append("\nTop Sites:")
            for site in top_sites[:5]:
                domain = site.get("domain", "?")
                visits = site.get("visits", 0)
                is_np = any(d in domain for d in self.UNPRODUCTIVE_DOMAINS)
                icon = "🔴" if is_np else "✅"
                lines.append(f"  {icon} {domain}: {visits} kunjungan")

        return "\n".join(lines)

    def get_unproductive_report(self) -> str:
        """Laporan device dengan aktivitas browser tidak produktif."""
        resp = self.bridge.get_live_browser_tabs()
        if not resp.success:
            return f"❌ Tidak bisa generate laporan: {resp.error}"

        all_tabs = resp.data if isinstance(resp.data, list) else []
        device_np: Dict[str, int] = {}

        for tab in all_tabs:
            url = str(tab.get("url", ""))
            if any(d in url for d in self.UNPRODUCTIVE_DOMAINS):
                dev = tab.get("device", "unknown")
                device_np[dev] = device_np.get(dev, 0) + 1

        if not device_np:
            return "✅ Tidak ada aktivitas browser tidak produktif terdeteksi saat ini."

        lines = [f"⚠️ Device dengan aktivitas tidak produktif ({len(device_np)} device):\n"]
        for dev, count in sorted(device_np.items(), key=lambda x: -x[1]):
            lines.append(f"  🔴 {dev}: {count} tab non-produktif")

        return "\n".join(lines)
