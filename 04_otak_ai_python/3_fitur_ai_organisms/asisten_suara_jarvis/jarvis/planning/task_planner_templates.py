"""Task templates, trigger keywords, and step/plan dataclasses for Task Planner."""

from __future__ import annotations

import time
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional


_TASK_TEMPLATES: Dict[str, List[Dict]] = {
    "INVESTIGATE_AND_FIX": [
        {"step": 1, "name": "Diagnosa Awal",    "action": "GET_STATUS",          "description": "Cek status dan kondisi terkini"},
        {"step": 2, "name": "Analisis Log",     "action": "ANALYZE_LOGS",        "description": "Baca log error 24 jam terakhir"},
        {"step": 3, "name": "Root Cause",       "action": "RCA_ANALYSIS",        "description": "Identifikasi akar masalah"},
        {"step": 4, "name": "Pilih SOP",        "action": "SELECT_SOP",          "description": "Pilih prosedur penanganan terbaik"},
        {"step": 5, "name": "Sandbox Verify",   "action": "SANDBOX_DRY_RUN",     "description": "Uji keamanan tindakan di sandbox"},
        {"step": 6, "name": "Eksekusi",         "action": "EXECUTE_REMEDIATION", "description": "Jalankan remediasi", "requires_hitl": True},
        {"step": 7, "name": "Verifikasi",       "action": "VERIFY_RESULT",       "description": "Konfirmasi masalah teratasi"},
        {"step": 8, "name": "Dokumentasi",      "action": "CREATE_SOP",          "description": "Catat solusi ke knowledge base"},
    ],
    "HEALTH_CHECK": [
        {"step": 1, "name": "CPU & RAM",        "action": "GET_HOST_METRICS",    "description": "Cek resource utilization"},
        {"step": 2, "name": "Network",          "action": "PING_SITES",          "description": "Cek konektivitas jaringan"},
        {"step": 3, "name": "Printer Fleet",    "action": "GET_PRINTERS",        "description": "Cek status semua printer"},
        {"step": 4, "name": "Incident Check",   "action": "GET_INCIDENTS",       "description": "Cek insiden aktif"},
        {"step": 5, "name": "SLA Status",       "action": "GET_SLA",             "description": "Cek kepatuhan SLA"},
    ],
    "NETWORK_RESTORE": [
        {"step": 1, "name": "Diagnosa",         "action": "PING_TARGET",         "description": "Ping target untuk identifikasi"},
        {"step": 2, "name": "Flush DNS",        "action": "FLUSH_DNS",           "description": "Bersihkan DNS cache"},
        {"step": 3, "name": "Reset ARP",        "action": "CLEAR_ARP",           "description": "Reset ARP table"},
        {"step": 4, "name": "Verifikasi",       "action": "VERIFY_CONNECTIVITY", "description": "Konfirmasi konektivitas pulih"},
    ],
    "PRINTER_RESTORE": [
        {"step": 1, "name": "Cek Status",       "action": "GET_PRINTER_STATUS",  "description": "Cek status printer"},
        {"step": 2, "name": "Clear Queue",      "action": "CLEAR_PRINT_QUEUE",   "description": "Bersihkan antrian cetak"},
        {"step": 3, "name": "Restart Spooler",  "action": "RESTART_SPOOLER",     "description": "Restart print spooler service", "requires_hitl": True},
        {"step": 4, "name": "Test Print",       "action": "TEST_PRINT",          "description": "Cetak halaman tes"},
        {"step": 5, "name": "Catat SOP",        "action": "UPDATE_SOP",          "description": "Update knowledge base"},
    ],
}

# Keyword mapping untuk auto-detect template
_TEMPLATE_KEYWORDS: Dict[str, str] = {
    "investigasi": "INVESTIGATE_AND_FIX",
    "perbaiki semua": "INVESTIGATE_AND_FIX",
    "diagnosa lengkap": "INVESTIGATE_AND_FIX",
    "health check": "HEALTH_CHECK",
    "cek semua": "HEALTH_CHECK",
    "cek sistem lengkap": "HEALTH_CHECK",
    "pulihkan jaringan": "NETWORK_RESTORE",
    "restore network": "NETWORK_RESTORE",
    "perbaiki printer": "PRINTER_RESTORE",
    "restore printer": "PRINTER_RESTORE",
}


# ─── Data Classes ─────────────────────────────────────────────────────────────

@dataclass
class TaskStep:
    """Satu langkah dalam rencana multi-step."""
    step_num: int
    name: str
    action: str
    description: str
    requires_hitl: bool = False
    status: str = "PENDING"      # PENDING | RUNNING | DONE | FAILED | SKIPPED
    result: str = ""
    duration_ms: int = 0
    started_at: float = 0.0
    completed_at: float = 0.0


@dataclass
class TaskPlan:
    """Rencana eksekusi multi-step lengkap."""
    plan_id: str
    task_type: str
    target_device: str
    steps: List[TaskStep] = field(default_factory=list)
    status: str = "PLANNED"          # PLANNED | RUNNING | DONE | FAILED | ABORTED
    created_at: float = field(default_factory=time.time)
    current_step: int = 0
    total_steps: int = 0
    success_steps: int = 0
    hitl_pending: bool = False
    narration_log: List[str] = field(default_factory=list)
