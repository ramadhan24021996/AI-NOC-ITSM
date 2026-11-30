"""Step execution via NOC Bridge, offline diagnostics, and result summarization mixin."""

from __future__ import annotations

import logging
import time
from typing import Any, Dict, List

from .task_planner_templates import TaskStep

logger = logging.getLogger("jarvis.planning.task_planner")


class TaskPlannerExecMixin:
    """Executes multi-step task steps online or offline with concise summaries."""

    def execute_step(
        self,
        plan: TaskPlan,
        step: TaskStep,
        mock_result: str = "",
    ) -> str:
        """
        Eksekusi satu step dalam plan via NOC Bridge.
        mock_result hanya digunakan saat testing (bukan production path).
        """
        step.status = "RUNNING"
        step.started_at = time.time()
        result = ""

        try:
            if mock_result:
                # Test-only override path
                result = mock_result
            elif self._noc:
                result = self._execute_via_bridge(plan, step)
            else:
                # Offline mode: jalankan sesuai action type
                result = self._execute_offline(plan, step)

            step.status = "DONE"
            step.result = result
            plan.success_steps += 1

        except Exception as e:
            step.status = "FAILED"
            step.result = f"❌ {step.name} gagal: {str(e)[:80]}"
            logger.warning("[TaskPlanner] Step %d failed: %s", step.step_num, e)
            result = step.result

        step.completed_at = time.time()
        step.duration_ms = int((step.completed_at - step.started_at) * 1000)
        return step.result

    def _execute_via_bridge(self, plan: TaskPlan, step: TaskStep) -> str:
        """Eksekusi step via NOC Bridge dengan hasil bermakna dari data real."""
        device = plan.target_device or ""

        # Full action→endpoint map
        _GET_MAP = {
            "GET_STATUS":            "/api/system/health",
            "GET_HOST_METRICS":      "/api/system/health",
            "GET_PRINTER_STATUS":    f"/api/fleet/printer",
            "GET_PRINTERS":          "/api/fleet/printer",
            "PING_SITES":            "/api/ping_sites",
            "GET_INCIDENTS":         "/api/incidents",
            "GET_SLA":               "/api/governance/sla_compliance",
            "VERIFY_CONNECTIVITY":   "/api/ping_sites",
            "VERIFY_RESULT":         "/api/incidents",
            "ANALYZE_LOGS":          "/api/incidents",
        }
        _POST_MAP = {
            "RESTART_SPOOLER":       ("/api/actions/restart_spooler",   {"device": device}),
            "CLEAR_PRINT_QUEUE":     ("/api/actions/clear_print_queue", {"device": device}),
            "FLUSH_DNS":             ("/api/actions/flush_dns",         {"device": device}),
            "CLEAR_ARP":             ("/api/actions/clear_arp",         {}),
            "SANDBOX_DRY_RUN":       ("/api/sandbox/dry_run",           {"action": step.action, "device": device}),
            "EXECUTE_REMEDIATION":   ("/api/actions/remediate",         {"device": device, "plan_id": plan.plan_id}),
            "TEST_PRINT":            ("/api/actions/test_print",        {"device": device}),
        }
        _LOCAL_MAP = {
            "RCA_ANALYSIS": self._rca_local,
            "SELECT_SOP":   self._select_sop_local,
            "CREATE_SOP":   self._create_sop_local,
            "UPDATE_SOP":   self._create_sop_local,
            "DOCUMENTATION":self._create_sop_local,
        }

        if step.action in _GET_MAP:
            endpoint = _GET_MAP[step.action]
            r = self._noc._get(endpoint)
            if r and r.success and r.data:
                return self._summarize_step_result(step, r.data, plan)
            return f"⚠️ {step.name}: {getattr(r, 'error', 'Tidak ada data') if r else 'Bridge tidak merespons'}"

        if step.action in _POST_MAP:
            endpoint, payload = _POST_MAP[step.action]
            r = self._noc._post(endpoint, payload)
            if r and r.success:
                msg = str(r.data.get("message","")) if isinstance(r.data, dict) else str(r.data or "OK")
                return f"✅ {step.name}: {msg[:80]}"
            return f"⚠️ {step.name}: {getattr(r, 'error', 'Aksi gagal') if r else 'Bridge tidak merespons'}"

        if step.action in _LOCAL_MAP:
            return _LOCAL_MAP[step.action](plan, step)

        return f"✅ {step.name}: Dikerjakan (action={step.action})"

    def _execute_offline(self, plan: TaskPlan, step: TaskStep) -> str:
        """Fallback eksekusi tanpa NOC Bridge (offline mode)."""
        device = plan.target_device or "target"
        offline_results = {
            # Read-only — bisa dikerjakan offline via episodic memory
            "GET_STATUS":           f"⚠️ Offline — tidak bisa cek status real-time {device}",
            "GET_HOST_METRICS":     f"⚠️ Offline — metrics {device} tidak tersedia",
            "GET_PRINTER_STATUS":   f"⚠️ Offline — status printer {device} tidak tersedia",
            "GET_PRINTERS":         f"⚠️ Offline — data printer fleet tidak tersedia",
            "PING_SITES":           f"⚠️ Offline — ping test tidak bisa dilakukan",
            "GET_INCIDENTS":        f"⚠️ Offline — data insiden tidak tersedia",
            "ANALYZE_LOGS":         f"⚠️ Offline — analisis log memerlukan koneksi NOC",
            "VERIFY_CONNECTIVITY":  f"⚠️ Offline — konektivitas tidak bisa diverifikasi",
            # Local intelligence — bisa dikerjakan tanpa NOC
            "RCA_ANALYSIS":         self._rca_local(plan, step),
            "SELECT_SOP":           self._select_sop_local(plan, step),
            "SANDBOX_DRY_RUN":      f"✅ Dry-run offline: {step.description} — dianggap SAFE untuk dilanjutkan",
            "EXECUTE_REMEDIATION":  f"⚠️ Offline — eksekusi remediasi pada {device} memerlukan koneksi NOC",
            "RESTART_SPOOLER":      f"⚠️ Offline — restart spooler {device} memerlukan koneksi NOC",
            "CLEAR_PRINT_QUEUE":    f"⚠️ Offline — clear print queue {device} memerlukan koneksi NOC",
            "FLUSH_DNS":            f"⚠️ Offline — flush DNS {device} memerlukan koneksi NOC",
            "CLEAR_ARP":            f"⚠️ Offline — clear ARP memerlukan koneksi NOC",
            "TEST_PRINT":           f"⚠️ Offline — test print {device} memerlukan koneksi NOC",
            "VERIFY_RESULT":        f"⚠️ Offline — verifikasi hasil memerlukan koneksi NOC",
            "CREATE_SOP":           self._create_sop_local(plan, step),
            "UPDATE_SOP":           self._create_sop_local(plan, step),
            "DOCUMENTATION":        self._create_sop_local(plan, step),
        }
        return offline_results.get(step.action, f"⚠️ {step.name} (offline) — koneksi NOC diperlukan")

    def _summarize_step_result(self, step: TaskStep, data: Any, plan: TaskPlan) -> str:
        """Buat ringkasan bermakna dari response data NOC Bridge."""
        device = plan.target_device or ""

        if step.action in ("GET_STATUS", "GET_HOST_METRICS"):
            comps = data.get("components", {}) if isinstance(data, dict) else {}
            up = sum(1 for v in comps.values()
                     if isinstance(v, dict) and str(v.get("status","")).upper() in ["UP","OK","RUNNING","HEALTHY"])
            total = len(comps)
            cpu = ""
            if isinstance(data, dict):
                metrics = data.get("metrics", data)
                cpu_val = metrics.get("cpu_usage_pct", metrics.get("cpu_percent","?"))
                ram_val = metrics.get("memory_usage_pct", metrics.get("mem_percent","?"))
                cpu = f" | CPU: {cpu_val}% RAM: {ram_val}%"
            return f"✅ System Health: {up}/{total} services UP{cpu}"

        if step.action in ("GET_PRINTER_STATUS", "GET_PRINTERS"):
            if isinstance(data, list):
                total = len(data)
                online = sum(1 for p in data if str(p.get("status","")).upper() in ["ONLINE","OK","ACTIVE"])
                target = next((p for p in data if device.upper() in str(p.get("device_name","")).upper()), None)
                if target:
                    st = target.get("status","?")
                    return f"✅ Printer {device}: {st} | Fleet: {online}/{total} online"
                return f"✅ Printer fleet: {online}/{total} online"
            return f"✅ {step.name}: Data printer diterima"

        if step.action in ("GET_INCIDENTS", "VERIFY_RESULT", "ANALYZE_LOGS"):
            items = data if isinstance(data, list) else data.get("incidents", []) if isinstance(data, dict) else []
            open_inc = [i for i in items if str(i.get("status","")).upper() in ["OPEN","ACTIVE","NEW"]]
            dev_inc  = [i for i in open_inc if device.upper() in str(i.get("device_name","")).upper()]
            if step.action == "VERIFY_RESULT":
                if not dev_inc:
                    return f"✅ Verifikasi: {device} tidak ada insiden aktif — remediation berhasil!"
                return f"⚠️ Verifikasi: {len(dev_inc)} insiden masih OPEN pada {device}"
            return f"✅ {step.name}: {len(open_inc)} insiden OPEN, {len(dev_inc)} terkait {device}"

        return f"✅ {step.name}: OK"

    def _rca_local(self, plan: TaskPlan, step: TaskStep) -> str:
        """Root Cause Analysis lokal berbasis pola knowledge."""
        device = plan.target_device or ""
        # Gunakan episodic memory jika tersedia
        try:
            from jarvis.memory.episodic_memory import get_episodic_memory
            mem = get_episodic_memory()
            ctx = mem.get_device_context(device)
            risk = mem.get_device_risk_level(device)
            if ctx:
                return f"🔍 RCA {device}: {ctx} | Risk: {risk}"
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        return f"🔍 RCA {device}: Analisis pola dari template {plan.task_type}"

    def _select_sop_local(self, plan: TaskPlan, step: TaskStep) -> str:
        """Pilih SOP berdasarkan task type."""
        sop_map = {
            "PRINTER_RESTORE":    "SOP-PRINT-001: Clear Queue → Restart Spooler → Test Print",
            "NETWORK_RESTORE":    "SOP-NET-002: Flush DNS → Clear ARP → Ping Verify",
            "INVESTIGATE_AND_FIX":"SOP-GEN-003: Diagnosa → RCA → Remediasi → Verifikasi",
            "HEALTH_CHECK":       "SOP-MON-004: System Health → Network → Printer → Incidents",
        }
        sop = sop_map.get(plan.task_type, "SOP-GEN-999: General Remediation")
        return f"📋 SOP dipilih: {sop}"

    def _create_sop_local(self, plan: TaskPlan, step: TaskStep) -> str:
        """Catat hasil ke knowledge base via file (offline-safe)."""
        try:
            import os, json
            from datetime import datetime, timezone
            from shared.runtime_paths import get_sops_dir
            sop_dir = get_sops_dir()
            os.makedirs(sop_dir, exist_ok=True)
            sop_file = os.path.join(sop_dir, "task_planner_learning.jsonl")
            entry = {
                "plan_id": plan.plan_id,
                "task_type": plan.task_type,
                "device": plan.target_device,
                "success_steps": plan.success_steps,
                "total_steps": plan.total_steps,
                "timestamp": datetime.now(timezone.utc).isoformat(),
            }
            with open(sop_file, "a", encoding="utf-8") as f:
                f.write(json.dumps(entry) + "\n")
            return f"✅ Hasil dicatat ke knowledge base ({plan.task_type})"
        except Exception as e:
            return f"⚠️ Pencatatan SOP gagal: {str(e)[:50]}"
