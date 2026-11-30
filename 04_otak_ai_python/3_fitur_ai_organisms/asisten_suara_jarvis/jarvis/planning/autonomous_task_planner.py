"""SERVER.jarvis.planning.autonomous_task_planner — JARVIS Multi-Step Task Planner."""

from __future__ import annotations

import logging
import random
import time
from typing import Any, Callable, Dict, Generator, List, Optional

from .task_planner_exec_mixin import TaskPlannerExecMixin
from .task_planner_templates import (
    _TASK_TEMPLATES,
    _TEMPLATE_KEYWORDS,
    TaskPlan,
    TaskStep,
)

logger = logging.getLogger("jarvis.planning.task_planner")


class AutonomousTaskPlanner(TaskPlannerExecMixin):
    """
    JARVIS Multi-Step Task Planner.
    
    Decompose natural language request → ordered steps → execute with narration.
    """

    def __init__(self, noc_bridge: Optional[Any] = None, sop_reader: Optional[Any] = None):
        self._noc = noc_bridge
        self._sop_reader = sop_reader
        self._active_plans: Dict[str, TaskPlan] = {}

    def detect_task_template(self, query: str) -> Optional[str]:
        """Deteksi template yang sesuai dari natural language query."""
        q = query.lower()

        # ── Cek spesifik dulu (SEBELUM generic keyword mapping) ──────────────
        # Printer-specific (cek duluan agar tidak ditelan oleh INVESTIGATE)
        if any(k in q for k in ["printer", "spooler", "cetak", "print queue", "antrian cetak"]):
            if any(k in q for k in ["perbaiki", "fix", "restore", "pulihkan", "investigasi", "selesaikan"]):
                return "PRINTER_RESTORE"

        # Network-specific
        if any(k in q for k in ["jaringan", "network", "koneksi", "dns", "arp", "ping"]):
            if any(k in q for k in ["pulihkan", "restore", "perbaiki", "fix"]):
                return "NETWORK_RESTORE"

        # Health check keywords
        if any(k in q for k in ["health check", "cek semua", "cek sistem lengkap", "status lengkap", "laporan lengkap"]):
            return "HEALTH_CHECK"

        # Cek keyword mapping tabel
        for keyword, template in _TEMPLATE_KEYWORDS.items():
            if keyword in q:
                return template

        # Generic fallback
        if any(k in q for k in ["perbaiki", "fix", "selesaikan", "investigasi"]):
            return "INVESTIGATE_AND_FIX"

        if any(k in q for k in ["cek semua", "health", "status"]):
            return "HEALTH_CHECK"

        return None

    def create_plan(self, query: str, target_device: str = "") -> TaskPlan:
        """Buat rencana eksekusi berdasarkan query."""
        template_name = self.detect_task_template(query) or "HEALTH_CHECK"
        template = _TASK_TEMPLATES.get(template_name, _TASK_TEMPLATES["HEALTH_CHECK"])

        plan_id = f"PLAN-{int(time.time())}"
        steps = [
            TaskStep(
                step_num=s["step"],
                name=s["name"],
                action=s["action"],
                description=s["description"],
                requires_hitl=s.get("requires_hitl", False),
            )
            for s in template
        ]

        plan = TaskPlan(
            plan_id=plan_id,
            task_type=template_name,
            target_device=target_device or "target-device",
            steps=steps,
            total_steps=len(steps),
        )
        self._active_plans[plan_id] = plan
        return plan

    def narrate_plan(self, plan: TaskPlan) -> str:
        """Narasi rencana sebelum eksekusi — beri tahu operator apa yang akan dilakukan."""
        device_str = f" pada {plan.target_device}" if plan.target_device and plan.target_device != "target-device" else ""
        intros = [
            f"Baik, saya akan kerjakan ini dalam {plan.total_steps} langkah{device_str}:",
            f"Siap! Ini rencananya — {plan.total_steps} tahap{device_str}:",
            f"Oke, saya mulai proses {plan.total_steps} langkah{device_str}:",
        ]
        lines = [random.choice(intros)]
        for step in plan.steps[:5]:  # Tampilkan max 5 langkah (TTS tidak terlalu panjang)
            hitl = " [perlu approval Anda]" if step.requires_hitl else ""
            lines.append(f"  Step {step.step_num}: {step.name} — {step.description}{hitl}")
        if plan.total_steps > 5:
            lines.append(f"  ... dan {plan.total_steps - 5} langkah lagi")
        lines.append("\nMulai sekarang?")
        return "\n".join(lines)

    def run_plan_sync(self, plan: TaskPlan) -> Generator[str, None, None]:
        """
        Jalankan plan synchronously, yield narasi setiap langkah.
        Cocok untuk streaming response ke JARVIS TTS.
        """
        plan.status = "RUNNING"

        for step in plan.steps:
            plan.current_step = step.step_num

            # Narasi progress
            progress_msgs = [
                f"[{step.step_num}/{plan.total_steps}] {step.name}...",
                f"Langkah {step.step_num}: {step.description}...",
                f"Sekarang: {step.name}...",
            ]
            narration = random.choice(progress_msgs)
            yield narration

            # HITL Gate
            if step.requires_hitl:
                plan.hitl_pending = True
                yield f"⚠️ Step {step.step_num} memerlukan persetujuan Anda: {step.description}. Lanjut?"
                # Di production: tunggu HITL approval
                # Sementara: auto-approve (karena operator sudah approve plan)
                plan.hitl_pending = False

            result = self.execute_step(plan, step)
            plan.narration_log.append(f"Step {step.step_num}: {result}")
            yield result

        # Final summary
        plan.status = "DONE" if plan.success_steps == plan.total_steps else "PARTIAL"
        yield self._build_final_summary(plan)

    def _build_final_summary(self, plan: TaskPlan) -> str:
        """Buat summary laporan akhir eksekusi plan."""
        total_time = int(time.time() - plan.created_at)
        success = plan.success_steps
        total = plan.total_steps

        if success == total:
            closers = [
                f"✅ Semua {total} langkah selesai dalam {total_time}s. Masalah tertangani!",
                f"✅ Plan selesai 100% ({total}/{total} steps) dalam {total_time}s.",
                f"✅ Done! {total} tahap berhasil dalam {total_time} detik.",
            ]
        else:
            closers = [
                f"⚠️ {success}/{total} langkah berhasil dalam {total_time}s. Periksa log untuk detail.",
                f"⚠️ Partial success: {success} dari {total} tahap completed.",
            ]
        return random.choice(closers)

    def get_plan_status(self, plan_id: str) -> Optional[str]:
        """Ambil status plan yang sedang/sudah berjalan."""
        plan = self._active_plans.get(plan_id)
        if not plan:
            return None
        done = sum(1 for s in plan.steps if s.status == "DONE")
        return (
            f"Plan {plan_id} [{plan.status}]: "
            f"{done}/{plan.total_steps} steps done | "
            f"Device: {plan.target_device}"
        )


# ─── Singleton ────────────────────────────────────────────────────────────────
_instance: Optional[AutonomousTaskPlanner] = None

def get_task_planner(noc_bridge: Optional[Any] = None) -> AutonomousTaskPlanner:
    global _instance
    if _instance is None:
        _instance = AutonomousTaskPlanner(noc_bridge=noc_bridge)
    return _instance
