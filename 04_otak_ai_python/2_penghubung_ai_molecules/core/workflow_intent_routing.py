"""
Emergency Escalation Path, NLU-aware Intent Detection & Target Extraction Mixin for WorkflowOrchestrator.
"""
import logging
import time
from typing import Any, Dict, Optional

from core.nlu_engine import NLUPayload

logger = logging.getLogger(__name__)


class WorkflowRoutingMixin:
    """Emergency handling, NLU-first intent routing, target extraction & OSI layer inference."""

    def _handle_emergency_path(self, session_id: str, raw_query: str, nlu: NLUPayload) -> Dict[str, Any]:
        device = nlu.entities.get("device_name", "")
        ip = nlu.entities.get("ip_address", "")
        symptoms = nlu.entities.get("symptoms", [])
        target_str = device or ip or "Infrastruktur"
        symptom_str = ", ".join(symptoms) if symptoms else raw_query
        logger.warning(f"[ORCHESTRATOR] 🚨 EMERGENCY PATH activated: target={target_str}, symptoms={symptom_str}")

        incidents = self.db.query_active_incidents(limit=5)
        incident_summary = ""
        if incidents:
            details = [f"{inc.get('device_name', '?')} [{inc.get('flag', '?')}]" for inc in incidents]
            incident_summary = f" Insiden aktif: {'; '.join(details)}."

        hitl_note = ""
        if self._consensus:
            plan = {
                "plan_id": f"EMERGENCY-{int(time.time())}",
                "recommended_action": f"EMERGENCY_ESCALATE: {symptom_str}",
                "confidence": 0.99,
                "risk": 0.05,
            }
            verdict = self._consensus.evaluate_dual_brain_consensus(f"EMG-{session_id}", plan)
            if verdict.get("requires_hitl_approval"):
                hitl_note = " Kasus ini telah diteruskan ke antrian HITL untuk persetujuan operator senior."

        self.context_manager.update_context(
            session_id, state="EMERGENCY_ACTIVE", active_device=device or None, current_intent="EMERGENCY"
        )
        answer = (
            f"🚨 EMERGENCY ALERT AKTIF pada {target_str}. Gejala terdeteksi: {symptom_str}.{incident_summary}"
            f" Saya memprioritas\xadkan analisis sistem dan mempersiapkan playbook remediasi segera.{hitl_note}"
        )
        return {
            "answer": answer,
            "intent": "NOC_EMERGENCY",
            "urgency": "EMERGENCY",
            "confidence": 0.99,
            "action": {"type": "PROMPT_CONFIRMATION", "target": "EMERGENCY_PLAYBOOK"},
        }

    def _detect_intent(self, query: str, session_id: str, nlu: Optional[NLUPayload] = None) -> str:
        query_lower = query.lower()
        ctx = self.context_manager.get_context(session_id)

        if ctx.get("state") == "WAITING_PRINTER_CONFIRMATION":
            if any(w in query_lower for w in ["ya", "hapus", "bersihkan", "lanjut"]):
                return "CLEAR_PRINT_QUEUE"
            if any(w in query_lower for w in ["tidak", "jangan", "batal"]):
                self.context_manager.update_context(session_id, state="IDLE")
                return "FALLBACK"

        if ctx.get("state") == "WAITING_NOC_CONFIRMATION":
            if any(w in query_lower for w in ["ya", "jalankan", "eksekusi", "lanjut"]):
                return "EXECUTE_NOC_COMMAND"

        if nlu and nlu.entities.get("actions"):
            actions = nlu.entities["actions"]
            for act, target in (("OPEN_REMOTE", "OPEN_REMOTE"), ("CLEAR_QUEUE", "CLEAR_PRINT_QUEUE"), ("RUN_PLAYBOOK", "EXECUTE_NOC_COMMAND")):
                if act in actions:
                    return target

        keyword_rules = (
            (["tutup insiden", "close incident", "selesai insiden", "resolve"], "CLOSE_INCIDENT"),
            (["spooler", "restart spooler", "clear print queue", "antrian cetak", "bersihkan antrian"], "RESTART_SPOOLER"),
            (["flush dns", "bersihkan dns", "clear arp", "reset dns", "hapus dns"], "FLUSH_DNS"),
            (["sandbox", "uji remediasi", "test sandbox", "apa saja yang diuji", "hasil sandbox", "history sandbox"], "SANDBOX_TEST"),
            (["teknisi", "assign teknisi", "tugaskan", "work order", "kirim teknisi", "dispatch"], "DISPATCH_ENGINEER"),
            (["approve", "setujui", "hitl", "konfirmasi remediasi", "tolak", "reject hitl", "batalkan hitl"], "HITL_APPROVAL"),
            (["service", "cek service", "status service", "cek layanan", "layanan aktif", "n8n", "nats", "core service"], "SYSTEM_SERVICE_STATUS"),
            (["buka panel", "tampilkan panel", "navigate", "pergi ke panel", "ke dashboard", "buka dashboard"], "NAVIGATE_PANEL"),
            (["panel insiden", "panel fleet", "panel ai", "panel log", "panel printer", "panel sla", "panel overview"], "NAVIGATE_PANEL"),
            (["ping", "traceroute", "cek koneksi", "tes jaringan", "network test", "diagnosa jaringan"], "NETWORK_DIAGNOSTICS"),
            (["siapa offline", "mana offline", "perangkat mati", "device offline", "node mati", "yang offline", "berapa offline"], "OFFLINE_DEVICES"),
            (["sla", "kepatuhan", "laporan sla", "skor uptime", "compliance"], "SLA_COMPLIANCE"),
            (["audit", "riwayat", "log audit", "history", "audit trail", "rekam jejak"], "AUDIT_LOG_QUERY"),
            (["youtube", "play musik", "putar musik", "play lagu", "chatgpt", "chat gpt", "gpt.ai", "openai", "buka website", "buka site", "buka tab"], "OPEN_BROWSER"),
            (["buka remot", "remote", "rustdesk", "vnc"], "OPEN_REMOTE"),
            (["printer"], "CHECK_PRINTERS"),
            (["insiden", "issue", "isu", "masalah", "kendala", "gangguan", "problem", "error", "trouble", "alarm", "alert"], "CHECK_INCIDENTS"),
            (["analisa", "cek pc", "status pc", "pc", "analisis"], "ANALYZE_DEVICE"),
            (["status", "kesehatan", "health", "uptime"], "HEALTH_CHECK"),
            (["jalankan perintah", "instruksi", "playbook", "remediasi"], "EXECUTE_NOC_COMMAND"),
        )
        for kws, route_name in keyword_rules:
            if any(w in query_lower for w in kws):
                return route_name
        return "FALLBACK"

    def _extract_target(self, query: str, session_id: str, nlu: Optional[NLUPayload] = None) -> str:
        if nlu and nlu.entities.get("device_name"):
            return nlu.entities["device_name"]
        if nlu and nlu.entities.get("ip_address"):
            return nlu.entities["ip_address"]
        for w in query.replace("?", "").replace("!", "").split():
            if any(prefix in w.lower() for prefix in ["pc", "tms", "kasir", "gudang", "nuc", "router", "switch", "server", "srv"]):
                return w
        return self.context_manager.get_context(session_id).get("active_device") or "PC-TMS"

    def _infer_osi_layer(self, flag: str) -> str:
        flag_upper = flag.upper()
        for kws, layer in (
            (["PING", "PACKET", "INTERFACE", "LINK"], "L1_NETWORK"),
            (["DNS", "DHCP", "IP", "ROUTER", "GATEWAY"], "L3_MICROSERVICE"),
            (["DB", "DATABASE", "POSTGRES", "MYSQL"], "L3_DATABASE"),
            (["HTTP", "API", "PORT", "TIMEOUT", "503", "500"], "L4_TRANSPORT"),
            (["AUTH", "LOGIN", "SESSION", "LDAP", "AD"], "L5_SESSION"),
            (["APP", "WEB", "BROWSER", "SPOOLER", "PRINTER"], "L7_APPLICATION"),
        ):
            if any(k in flag_upper for k in kws):
                return layer
        return "L3_MICROSERVICE"
