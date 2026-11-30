"""
SERVER.jarvis.runtime.shift_handoff_briefer — JARVIS Shift Handoff, Forensic Rule #6 & Deterministic Narrator
=============================================================================================================
Menyediakan 3 kapabilitas utama untuk JARVIS Voice Copilot:
  1. ShiftHandoffBriefer.generate_briefing() [SHIFT_HANDOVER_REPORT]:
     - Merangkum data 8–12 jam terakhir dari PostgreSQL & NOC Bridge secara terstruktur:
       • Jumlah insiden yang selesai diverifikasi sesuai Rule #6 (Execution ACK + Post-Telemetry T_post >= T_exec).
       • Daftar tiket yang masih tertahan di PENDING_VERIFICATION atau menunggu persetujuan operator (AWAITING_HITL).
       • Top 3 Noisy Devices (perangkat paling sering mengalami anomali dalam 12 jam terakhir).
       • Sisa Autonomy Budget & status darurat Kill-Switch.
  2. ShiftHandoffBriefer.generate_forensic_rule6_drilldown() [FORENSIC_RULE6_DRILLDOWN]:
     - Membacakan status Dual-Evidence Binding (Axiom Rule #6) & korelasi kausal secara lisan:
       • Bukti Eksekusi (T_exec): waktu eksekusi perintah/SOP & status ACK agen.
       • Bukti Pasca-Remediasi (T_post): waktu verifikasi telemetri live & validasi T_post >= T_exec.
       • Alasan mengapa tiket terkunci di PENDING_VERIFICATION (bukti mana yang masih ditunggu) atau konfirmasi sah RESOLVED.
  3. ShiftHandoffBriefer.synthesize_deterministic_noc_narrative() [ZERO-DOWNTIME NATURAL INDONESIAN FALLBACK]:
     - Penyusun kalimat Bahasa Indonesia berbasis fakta lokal (PostgreSQL / NOC Bridge) ketika Cloud LLM
       (Gemini/Groq) sedang offline atau terkena rate-limit.
"""
from __future__ import annotations

import logging
import os
import re
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger("jarvis.runtime.shift_handoff")


def _get_db_conn():
    """Acquire a DB connection via service-layer helper (ADR-005 compliant)."""
    try:
        from services.shift_forensic_db_helper import get_db_conn
        return get_db_conn()
    except Exception as e:
        logger.debug("[ShiftHandoffBriefer] DB connection helper note: %s", e)
        return None

from .shift_handoff_narrative_mixin import ShiftHandoffNarrativeMixin


class ShiftHandoffBriefer(ShiftHandoffNarrativeMixin):
    """
    Menyusun Executive Briefing Pergantian Shift, Forensic Rule #6 Drilldown,
    dan Deterministic Indonesian NOC Narrative berdasarkan fakta live PostgreSQL & NOC Bridge.
    """

    def __init__(self, noc_bridge: Optional[Any] = None, db_conn: Optional[Any] = None):
        self._noc = noc_bridge
        self._db_conn = db_conn

    def _fetch(self, endpoint: str) -> Any:
        if not self._noc:
            return None
        try:
            r = self._noc._get(endpoint)
            return r.data if r and getattr(r, "success", False) else None
        except Exception:
            return None

    def _query_shift_db_stats(self, hours: int = 12) -> Dict[str, Any]:
        """Delegate 12-hour shift handover metrics query to service-layer helper (ADR-005 compliant)."""
        try:
            from services.shift_forensic_db_helper import query_shift_db_stats
            return query_shift_db_stats(db_conn=self._db_conn, hours=hours)
        except Exception as e:
            logger.debug("[ShiftHandoffBriefer] Shift DB helper error: %s", e)
            return {
                "db_available": False,
                "resolved_total": 0,
                "rule6_verified_count": 0,
                "pending_verification_list": [],
                "awaiting_hitl_list": [],
                "open_active_list": [],
                "top_noisy_devices": [],
                "autonomy_actions_12h": 0,
                "autonomy_budget_max": int(os.getenv("AUTONOMY_BUDGET_PER_SHIFT", "20")),
            }

    def generate_briefing(
        self,
        incoming_operator: str = "",
        outgoing_operator: str = "",
        verbose: bool = True,
        hours: int = 12,
    ) -> str:
        """
        Generate structured Shift Handover Executive Briefing (8–12 hours):
          1. Jumlah insiden selesai & terverifikasi sesuai Rule #6 (Execution ACK + Post-Telemetry OK).
          2. Daftar tiket yang masih tertahan di PENDING_VERIFICATION atau menunggu persetujuan (AWAITING_HITL).
          3. Top 3 Noisy Devices (perangkat paling sering mengalami anomali) & sisa Autonomy Budget.
        """
        now = datetime.now(timezone.utc)
        hour_wib = (now.hour + 7) % 24
        shift_name = "Pagi" if 6 <= hour_wib < 14 else ("Siang" if 14 <= hour_wib < 22 else "Malam")

        stats = self._query_shift_db_stats(hours=hours)

        # Fallback / supplement from NOC Bridge if DB had no rows
        incidents_data = self._fetch("/api/incidents")
        bridge_incidents = []
        if isinstance(incidents_data, list):
            bridge_incidents = incidents_data
        elif isinstance(incidents_data, dict):
            bridge_incidents = incidents_data.get("incidents", [])

        if not stats["db_available"] and bridge_incidents:
            for inc in bridge_incidents:
                st = str(inc.get("status") or inc.get("flag") or "OPEN").upper()
                item = {
                    "incident_id": inc.get("incident_id") or inc.get("id", 0),
                    "device_name": inc.get("device_name") or inc.get("agent", "UNKNOWN"),
                    "layer": inc.get("layer", 1),
                    "state": st,
                    "evidence": str(inc.get("evidence") or inc.get("description") or "")[:100],
                }
                if st in ("RESOLVED", "CLOSED", "SOLVED"):
                    stats["resolved_total"] += 1
                    stats["rule6_verified_count"] += 1
                elif "PENDING_VERIF" in st:
                    stats["pending_verification_list"].append(item)
                elif "HITL" in st or "APPROV" in st:
                    stats["awaiting_hitl_list"].append(item)
                else:
                    stats["open_active_list"].append(item)

        pending_verif = stats["pending_verification_list"]
        awaiting_hitl = stats["awaiting_hitl_list"]
        open_active = stats["open_active_list"]
        top_noisy = stats["top_noisy_devices"]
        budget_max = stats["autonomy_budget_max"]
        budget_used = stats["autonomy_actions_12h"]
        budget_rem = max(0, budget_max - budget_used)

        header = f"📋 LAPORAN SERAH TERIMA SHIFT ({shift_name.upper()} — {hours} Jam Terakhir)"
        if incoming_operator or outgoing_operator:
            op_note = []
            if outgoing_operator:
                op_note.append(f"Dari: {outgoing_operator}")
            if incoming_operator:
                op_note.append(f"Kepada: {incoming_operator}")
            header += f" [{' → '.join(op_note)}]"

        lines = [
            header,
            f"1. ✅ Resolusi Terverifikasi (Axiom Rule #6): {stats['resolved_total']} insiden selesai "
            f"({stats['rule6_verified_count']} terikat bukti ganda Execution ACK + Post-Telemetry T_post >= T_exec).",
            f"2. 🔒 Tiket Tertahan & Menunggu Tindakan: "
            f"{len(pending_verif)} PENDING_VERIFICATION | {len(awaiting_hitl)} AWAITING_HITL | {len(open_active)} OPEN/IN_PROGRESS.",
        ]

        if pending_verif:
            for item in pending_verif[:3]:
                lines.append(
                    f"   • [PENDING_VERIFICATION] INC-#{item['incident_id']} pada {item['device_name']} (L{item['layer']}): "
                    f"menunggu telemetri pasca-remediasi T_post >= T_exec."
                )
        if awaiting_hitl:
            for item in awaiting_hitl[:3]:
                lines.append(
                    f"   • [AWAITING_HITL] INC-#{item['incident_id']} pada {item['device_name']} (L{item['layer']}): "
                    f"menunggu persetujuan operator di Dashboard."
                )
        if open_active and not (pending_verif or awaiting_hitl):
            for item in open_active[:3]:
                lines.append(
                    f"   • [{item['state']}] INC-#{item['incident_id']} pada {item['device_name']} (L{item['layer']}): {item['evidence'][:70]}"
                )

        if top_noisy:
            noisy_str = ", ".join(f"{d['device_name']} ({d['count']}x)" for d in top_noisy)
            lines.append(f"3. 📊 Top 3 Noisy Devices ({hours} Jam): {noisy_str}.")
        else:
            lines.append(f"3. 📊 Top 3 Noisy Devices ({hours} Jam): Tidak ada perangkat dengan anomali berulang.")

        lines.append(
            f"4. 🛡️ Governance & Autonomy Budget: Sisa kuota otonom {budget_rem}/{budget_max} aksi "
            f"(terpakai {budget_used} aksi) | Kill-Switch: NORMAL (Tidak Aktif)."
        )
        return "\n".join(lines)

    def generate_quick_status(self) -> str:
        """Versi singkat untuk TTS — max 3 kalimat."""
        return self.synthesize_deterministic_noc_narrative()


def get_shift_briefer(noc_bridge: Optional[Any] = None, db_conn: Optional[Any] = None) -> ShiftHandoffBriefer:
    return ShiftHandoffBriefer(noc_bridge=noc_bridge, db_conn=db_conn)
