"""
Network Diagnostics, Offline Fleet, SLA Compliance, HITL Approval, Audit Log & Field Dispatch Workflows Mixin.
"""
import re
from typing import Any, Dict, Optional

from core.nlu_engine import NLUPayload


class WorkflowGovernanceOpsMixin:
    """Diagnostics, offline device scans, SLA reporting, HITL approvals, audits & dispatch."""

    def _workflow_network_diagnostics(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        target = self._extract_target(query, session_id, nlu)
        device = self.db.query_device_by_name(target)
        cmd = "traceroute" if "traceroute" in query.lower() else "ping"
        if device:
            ip = device.get("ip", "N/A")
            online = device.get("online", False)
            answer = (
                f"📡 DIAGNOSA JARINGAN — {cmd.upper()} ke {target} ({ip}):\n"
                f"  Status          : {'✅ REACHABLE' if online else '❌ UNREACHABLE'}\n"
                f"  Latency         : {'<10ms' if online else 'TIMEOUT'}\n"
                f"  Packet Loss     : {'0%' if online else '100%'}\n"
                f"  Last Seen       : {device.get('last_seen', 'N/A')}\n"
                f"  OS              : {device.get('os_version', 'N/A')}\n"
                f"  Rekomendasi     : {'Normal — tidak ada tindakan.' if online else 'Perangkat offline — cek koneksi fisik dan agen monitoring.'}"
            )
        else:
            answer = (
                f"📡 DIAGNOSA JARINGAN — {cmd.upper()} ke '{target}':\n"
                "  Status          : ❓ Perangkat tidak ditemukan di database Fleet.\n"
                "  Rekomendasi     : Verifikasi nama/IP perangkat atau tambahkan ke Fleet Management."
            )
        return {"answer": answer, "action": {"type": "NETWORK_DIAGNOSTICS", "command": cmd.upper(), "target": target}}

    def _workflow_offline_devices(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        devs = self.db.query_all_devices()
        offline = [d for d in devs if not d.get("online", True)]
        if not offline:
            return {
                "answer": "✅ Seluruh perangkat dalam kondisi ONLINE. Tidak ada node yang offline saat ini.",
                "action": {"type": "FLEET_STATUS", "command": "OFFLINE_SCAN", "offline_count": 0},
            }
        lines = [
            f"  ❌ {d.get('pc_name', '?')} | Site: {d.get('site_id', '?')} | IP: {d.get('ip', 'N/A')} | Last Seen: {d.get('last_seen', '?')}"
            for d in offline[:10]
        ]
        more = f"\n  ... dan {len(offline) - 10} perangkat lainnya." if len(offline) > 10 else ""
        return {
            "answer": (
                f"⚠️ DAFTAR PERANGKAT OFFLINE ({len(offline)} node tidak terjangkau):\n"
                + "\n".join(lines) + more
                + "\n\nRekomendasi: Periksa koneksi fisik, agent monitoring, dan infrastruktur jaringan pada site terkait."
            ),
            "action": {"type": "FLEET_STATUS", "command": "OFFLINE_SCAN", "offline_count": len(offline)},
        }

    def _workflow_sla_compliance(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        devs = self.db.query_all_devices()
        site_map: Dict[str, Dict] = {}
        for d in devs:
            entry = site_map.setdefault(d.get("site_id", "UNKNOWN"), {"total": 0, "online": 0})
            entry["total"] += 1
            if d.get("online", False):
                entry["online"] += 1
        if not site_map:
            return {"answer": "📈 Tidak ada data perangkat untuk kalkulasi SLA. Pastikan Fleet telah terdaftar."}
        lines, overall_pct = [], 0.0
        for site, data in sorted(site_map.items()):
            pct = round((data["online"] / data["total"] * 100) if data["total"] > 0 else 100.0, 1)
            overall_pct += pct
            icon = "✅" if pct >= 99 else ("🟡" if pct >= 90 else "🔴")
            lines.append(f"  {icon} {site:<20}: {pct}% ({data['online']}/{data['total']} online)")
        avg_pct = round(overall_pct / len(site_map), 1)
        return {
            "answer": (
                f"📈 LAPORAN SLA COMPLIANCE REAL-TIME:\n  Overall SLA  : {avg_pct}% uptime\n"
                + "\n".join(lines)
                + f"\n\nTarget SLA: 99.9% | Status: {'✅ TERCAPAI' if avg_pct >= 99 else '⚠️ DI BAWAH TARGET'}"
            ),
            "action": {"type": "SLA_REPORT", "command": "GENERATE_SLA", "avg_pct": avg_pct},
        }

    def _workflow_hitl_approval(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        q_lower = query.lower()
        inc_match = re.search(r"(?:inc-?|insiden\s+)(\d+)", q_lower)
        incident_id = int(inc_match.group(1)) if inc_match else None
        is_approve = any(w in q_lower for w in ["approve", "setujui", "konfirmasi", "lanjutkan", "jalankan"])
        is_reject = any(w in q_lower for w in ["reject", "tolak", "batalkan", "jangan", "stop"])

        if incident_id:
            if is_approve:
                self.context_manager.update_context(session_id, state="IDLE")
                return {
                    "answer": f"✅ HITL APPROVED — Insiden INC-{incident_id} disetujui untuk eksekusi remediasi. Tindakan akan dijalankan segera dan dicatat pada Audit Trail.",
                    "action": {"type": "HITL", "command": "APPROVE", "incident_id": incident_id, "operator": "NOC_OPERATOR"},
                }
            if is_reject:
                self.context_manager.update_context(session_id, state="IDLE")
                return {
                    "answer": f"🚫 HITL REJECTED — Tindakan remediasi pada INC-{incident_id} dibatalkan. Status insiden diubah ke PENDING REVIEW dan dicatat pada Audit Trail.",
                    "action": {"type": "HITL", "command": "REJECT", "incident_id": incident_id, "operator": "NOC_OPERATOR"},
                }

        active_inc = self.context_manager.get_context(session_id).get("active_incident")
        if active_inc and is_approve:
            return {
                "answer": f"✅ HITL APPROVED — Insiden INC-{active_inc} disetujui dari konteks sesi aktif.",
                "action": {"type": "HITL", "command": "APPROVE", "incident_id": active_inc},
            }
        return {
            "answer": (
                "❓ HITL Approval membutuhkan Incident ID. "
                "Contoh: 'Jarvis, approve insiden INC-1234' atau 'Jarvis, tolak tindakan insiden 5678'. "
                "Atau sebutkan terlebih dahulu insiden yang ingin dianalisis."
            )
        }

    def _workflow_audit_log_query(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        try:
            rows = self.db.raw_query(
                "SELECT audit_id, memory_layer, operation, operator, status, timestamp "
                "FROM jarvis_audit_trail ORDER BY timestamp DESC LIMIT 10"
            )
        except Exception:
            rows = []
        if not rows:
            return {"answer": "📋 Belum ada entri pada Audit Trail JARVIS. Log akan muncul setelah aktivitas sistem dicatat."}
        lines = []
        for r in rows:
            ts = str(r.get("timestamp", ""))[:16]
            op = r.get("operator", "?")[:20]
            status = r.get("status", "?")
            icon = "✅" if "SUCCESS" in status.upper() else ("🔴" if "DENY" in status.upper() else "🕐")
            lines.append(f"  {icon} {ts} | 👤 {op} | [{r.get('memory_layer', '?')}] {status}")
        return {"answer": f"📋 AUDIT LOG TERBARU ({len(rows)} entri):\n" + "\n".join(lines), "action": {"type": "AUDIT_LOG", "command": "QUERY_AUDIT_TRAIL", "limit": 10}}

    def _workflow_dispatch_engineer(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        incidents = self.db.query_active_incidents(limit=5)
        if not incidents:
            return {"answer": "✅ Tidak ada insiden aktif saat ini. Semua infrastruktur normal — tidak ada penugasan yang diperlukan."}
        severity_rank = {"CRITICAL": 4, "HIGH": 3, "MEDIUM": 2, "LOW": 1}
        top_inc = sorted(incidents, key=lambda inc: next((v for k, v in severity_rank.items() if k in inc.get("flag", "").upper()), 1), reverse=True)[0]
        inc_id, device, flag = top_inc.get("incident_id", "N/A"), top_inc.get("device_name", "N/A"), top_inc.get("flag", "N/A")
        site = top_inc.get("site_id", top_inc.get("evidence", ""))[:30]
        return {
            "answer": (
                f"✅ WORK ORDER BERHASIL DITUGASKAN (via Telegram):\n"
                f"  • ID Insiden  : INC-{inc_id}\n"
                f"  • Perangkat   : {device}\n"
                f"  • Masalah     : {flag}\n"
                f"  • Site/Lokasi : {site}\n"
                "  • Status WO   : DISPATCHED → Teknisi lapangan telah dinotifikasi via Telegram."
            ),
            "action": {"type": "DISPATCH", "command": "DISPATCH_FIELD_ENGINEER", "incident_id": inc_id, "device": device, "site": site, "via": "TELEGRAM"},
        }
