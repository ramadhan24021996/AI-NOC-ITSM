"""Vendor profile dataclasses and diagnostic signature profiles catalog."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Dict, List


@dataclass
class VendorProfile:
    """Profil diagnostik untuk satu vendor."""
    vendor: str
    device_type: str        # PRINTER | SWITCH | ROUTER | SERVER | WORKSTATION | AP
    model_pattern: str      # Regex untuk detect model
    sop_codes: List[str]    # Kode SOP yang berlaku
    diagnostic_commands: List[str]
    known_issues: List[Dict[str, str]]  # [{"symptom": ..., "fix": ...}]
    snmp_oids: Dict[str, str] = field(default_factory=dict)
    web_api_endpoints: Dict[str, str] = field(default_factory=dict)
    default_credentials_hint: str = ""  # Hint saja, bukan password real


@dataclass
class DiagnosticResult:
    """Hasil diagnostik vendor-aware."""
    device: str
    vendor: str
    device_type: str
    model_hint: str
    sop_recommended: List[str]
    diagnostic_steps: List[str]
    known_issue_matches: List[Dict[str, str]]
    confidence: float
    raw_evidence: str = ""

    def to_text(self) -> str:
        """Human-readable untuk JARVIS TTS."""
        lines = [
            f"🔧 Diagnostik {self.vendor} ({self.device_type}) — {self.device}:",
            f"  Model terdeteksi: {self.model_hint}",
            f"  SOP yang berlaku: {', '.join(self.sop_recommended[:2])}",
        ]
        if self.known_issue_matches:
            ki = self.known_issue_matches[0]
            lines.append(f"  Known issue: {ki['symptom']}")
            lines.append(f"  Fix: {ki['fix']}")
        if self.diagnostic_steps:
            lines.append(f"  Langkah 1: {self.diagnostic_steps[0]}")
        return "\n".join(lines)


# ─── Vendor Profiles Database ─────────────────────────────────────────────────

_VENDOR_PROFILES: List[VendorProfile] = [

    # HP Printers
    VendorProfile(
        vendor="HP", device_type="PRINTER",
        model_pattern=r'hp|laserjet|officejet|deskjet|pagewide|m\d{3}[a-z]',
        sop_codes=["SOP-PRINT-001-HP", "SOP-PRINT-002-HP"],
        diagnostic_commands=[
            "Cetak halaman konfigurasi: tahan tombol OK 3 detik saat idle",
            "Reset ke factory: Menu > Setup > Service > Restore Factory Defaults",
            "Cek ink/toner level: Menu > Setup > Reports > Supplies Status",
            "HP Print Diagnostic Tool: http://<printer-ip>/hp/device/diagnostics",
            "Web UI: http://<printer-ip>/hp/device/SuppliesStatus",
        ],
        known_issues=[
            {"symptom": "Printer offline setelah update Windows", 
             "fix": "Jalankan HP Print and Scan Doctor, atau reinstall driver dari hp.com/support"},
            {"symptom": "49 Error / Firmware Error",
             "fix": "Matikan printer 30 detik, nyalakan. Jika berulang, update firmware via EWS"},
            {"symptom": "79 Service Error",
             "fix": "Bersihkan print queue, restart spooler, update firmware HP"},
            {"symptom": "Print queue stuck",
             "fix": "Stop Print Spooler → hapus C:\\Windows\\System32\\spool\\PRINTERS\\* → Start"},
            {"symptom": "Cartridge tidak dikenali",
             "fix": "Bersihkan kontak tinta dengan cotton bud isopropyl, reinstall cartridge"},
        ],
        snmp_oids={
            "status": "1.3.6.1.2.1.25.3.2.1.5",
            "toner_level": "1.3.6.1.4.1.11.2.3.9.4.2.1.4.1.2.58",
            "page_count": "1.3.6.1.2.1.43.10.2.1.4.1.1",
        },
        web_api_endpoints={
            "status": "/hp/device/this.LCDispatcher?nav=hp.PrinterStatus",
            "supplies": "/hp/device/SuppliesStatus",
            "configuration": "/hp/device/InternalPages/Index",
        },
    ),

    # Epson Printers
    VendorProfile(
        vendor="Epson", device_type="PRINTER",
        model_pattern=r'epson|workforce|ecotank|l\d{3,4}|et-\d+|wf-\d+',
        sop_codes=["SOP-PRINT-001-EPSON", "SOP-PRINT-003-EPSON"],
        diagnostic_commands=[
            "Print nozzle check pattern: Menu > Maintenance > Nozzle Check",
            "Head cleaning: Menu > Maintenance > Head Cleaning",
            "Reset counter: Epson Adjustment Program (hanya dengan izin IT)",
            "Web UI: http://<printer-ip> → Status Monitor",
            "EPSON Status Monitor 3: aplikasi di komputer host",
        ],
        known_issues=[
            {"symptom": "Ink pad almost/full error",
             "fix": "Gunakan Epson Adjustment Program untuk reset waste ink counter (hanya IT)"},
            {"symptom": "Printer tidak terdeteksi setelah hibernasi",
             "fix": "Matikan printer, cabut USB/jaringan 10 detik, hubungkan ulang"},
            {"symptom": "Cetakan bergaris/pudar",
             "fix": "Jalankan nozzle check, lalu head cleaning 2-3 kali"},
            {"symptom": "Paper jam palsu",
             "fix": "Matikan printer, periksa manual feed path, bersihkan dengan kuas"},
        ],
        snmp_oids={
            "status": "1.3.6.1.2.1.25.3.2.1.5",
            "ink_level": "1.3.6.1.4.1.1248.1.2.2.44.1.1.2.1.1.1.1",
        },
        web_api_endpoints={
            "status": "/PRESENTATION/HTML/TOP/PRTINFO.HTML",
            "supplies": "/PRESENTATION/HTML/TOP/PRTINFO.HTML",
        },
    ),

    # Cisco Switches & Routers
    VendorProfile(
        vendor="Cisco", device_type="SWITCH",
        model_pattern=r'cisco|catalyst|c\d{4}|c\d{2}xx|ws-c\d{4}|asr|isr',
        sop_codes=["SOP-NET-002-CISCO", "SOP-NET-003-CISCO"],
        diagnostic_commands=[
            "show interfaces status",
            "show ip interface brief",
            "show version",
            "show logging | last 50",
            "show spanning-tree",
            "show mac address-table count",
            "show power inline",
            "show cdp neighbors detail",
            "show ip arp | include <target-ip>",
            "ping <target-ip> repeat 100",
        ],
        known_issues=[
            {"symptom": "Port flapping",
             "fix": "Cek physical cable, periksa duplex/speed mismatch: show interfaces"},
            {"symptom": "STP loop / broadcast storm",
             "fix": "Aktifkan portfast dan BPDU guard di access ports"},
            {"symptom": "VLAN tidak propagasi",
             "fix": "Cek VTP mode, pastikan trunk links: show vlan brief"},
            {"symptom": "CPU spike 100%",
             "fix": "show processes cpu sorted | head 20, identifikasi proses penyebab"},
        ],
        snmp_oids={
            "cpu": "1.3.6.1.4.1.9.9.109.1.1.1.1.3.1",
            "memory": "1.3.6.1.4.1.9.9.48.1.1.1.5.1",
            "port_status": "1.3.6.1.2.1.2.2.1.8",
        },
        web_api_endpoints={
            "status": "/api/v1/system/info",
        },
        default_credentials_hint="Default: admin/cisco (SEGERA GANTI!)",
    ),

    # MikroTik
    VendorProfile(
        vendor="MikroTik", device_type="ROUTER",
        model_pattern=r'mikrotik|routerboard|rb\d+|ccr\d+|hex|hap|crs\d+',
        sop_codes=["SOP-NET-002-MIKROTIK"],
        diagnostic_commands=[
            "/ip address print",
            "/interface print",
            "/log print where time>-00:30:00",
            "/tool ping <target> count=10",
            "/ip arp print",
            "/interface monitor-traffic <interface> once",
            "/ip dhcp-server lease print",
            "/system resource print",
            "/system health print",
        ],
        known_issues=[
            {"symptom": "Router tidak bisa diakses setelah update",
             "fix": "Reboot via Winbox, atau reset dengan tombol fisik jika perlu"},
            {"symptom": "CPU tinggi di RouterOS",
             "fix": "/system resource monitor — cek connection tracking: /ip settings set max-neighbor-entries=1024"},
            {"symptom": "DHCP tidak memberikan IP",
             "fix": "Cek /ip dhcp-server print, pastikan pool dan interface benar"},
            {"symptom": "Bandwidth menurun drastis",
             "fix": "Cek /queue tree dan /queue simple, periksa firewall rules"},
        ],
        web_api_endpoints={
            "status": "/rest/system/resource",
            "interfaces": "/rest/interface",
            "logs": "/rest/log",
        },
        default_credentials_hint="Default: admin/[blank] (SEGERA SET PASSWORD!)",
    ),

    # Linux Server
    VendorProfile(
        vendor="Linux", device_type="SERVER",
        model_pattern=r'linux|ubuntu|centos|debian|rhel|srv|server|nuc|vm-\d+',
        sop_codes=["SOP-SRV-001-LINUX"],
        diagnostic_commands=[
            "top -bn1 | head -20",
            "df -h",
            "free -h",
            "journalctl -n 50 --no-pager",
            "netstat -tlnp | grep LISTEN",
            "systemctl list-units --failed",
            "ss -s",
            "dmesg | tail -20",
            "iostat -xz 1 3",
            "lsof | wc -l",
        ],
        known_issues=[
            {"symptom": "Disk penuh (100%)",
             "fix": "find / -name '*.log' -size +100M 2>/dev/null | sort -k5 -rn | head -10"},
            {"symptom": "Load average sangat tinggi",
             "fix": "ps aux --sort=-%cpu | head -10 — identifikasi proses bermasalah"},
            {"symptom": "Service crash berulang",
             "fix": "journalctl -u <service> -n 100 --no-pager untuk cek error"},
            {"symptom": "Memory leak",
             "fix": "Gunakan valgrind atau restart service yang memory-nya terus naik"},
            {"symptom": "OOM Killer aktif",
             "fix": "dmesg | grep -i 'oom' — tambah swap atau upgrade RAM"},
        ],
        web_api_endpoints={},
    ),

    # Windows Workstation
    VendorProfile(
        vendor="Windows", device_type="WORKSTATION",
        model_pattern=r'pc-|workstation|ws-|desktop|kasir|reception|office',
        sop_codes=["SOP-WIN-001"],
        diagnostic_commands=[
            "Get-Process | Sort-Object CPU -Descending | Select-Object -First 10",
            "Get-EventLog -LogName System -Newest 20 -EntryType Error",
            "Test-NetConnection -ComputerName <host> -Port 80",
            "Get-PSDrive | Where Used",
            "ipconfig /all",
            "ipconfig /flushdns",
            "netsh winsock reset",
            "sfc /scannow",
            "DISM /Online /Cleanup-Image /ScanHealth",
            "Get-Service | Where-Object {$_.Status -ne 'Running'}",
        ],
        known_issues=[
            {"symptom": "Print spooler crash",
             "fix": "Stop-Service Spooler; Remove-Item C:\\Windows\\System32\\spool\\PRINTERS\\* -Force; Start-Service Spooler"},
            {"symptom": "Windows update stuck",
             "fix": "Stop-Service wuauserv; Remove-Item C:\\Windows\\SoftwareDistribution -Recurse; Start-Service wuauserv"},
            {"symptom": "Disk 100% usage",
             "fix": "Disable SysMain: Set-Service SysMain -StartupType Disabled && Stop-Service SysMain"},
            {"symptom": "DNS tidak resolve",
             "fix": "ipconfig /flushdns && Set-DnsClientServerAddress -ServerAddresses 8.8.8.8"},
            {"symptom": "Blue Screen / BSOD",
             "fix": "Cek Event Viewer: Get-EventLog -LogName System -Source BugCheck -Newest 5"},
        ],
    ),
]
