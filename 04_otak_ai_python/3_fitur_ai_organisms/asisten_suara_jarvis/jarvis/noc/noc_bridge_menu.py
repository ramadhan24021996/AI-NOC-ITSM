"""
n8n Workflow Dispatch and 26-Menu Live Data / Action Governance Mixin for JARVIS NOC Bridge.
"""
import logging
from typing import Any, Dict, Optional

from jarvis.noc.noc_bridge_models import NOCBridgeResponse

try:
    from integration.n8n.n8n_dispatcher import get_dispatcher as get_n8n_dispatcher
except Exception:
    get_n8n_dispatcher = None

logger = logging.getLogger("jarvis.noc.bridge")


class NOCBridgeMenuMixin:
    """n8n workflows and 26-menu governance action dispatcher (K-07 & Rule #6 enforced)."""

    def trigger_n8n_workflow(self, workflow_id: str = "", payload: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        resp = self._post("/api/n8n/trigger", {"workflow_id": workflow_id, "payload": payload or {}})
        if resp.success:
            resp.action_taken = "TRIGGER_N8N_WORKFLOW"
            resp.execution_status = "SUCCESS"
            resp.summary = f"n8n workflow '{workflow_id}' berhasil ditrigger."
            return resp
        if get_n8n_dispatcher:
            res = get_n8n_dispatcher().dispatch(action_id=workflow_id or "TRIGGER_N8N_WORKFLOW", parameters=payload or {})
            return NOCBridgeResponse(
                success=res.get("success", False), data=res, endpoint="direct_n8n_dispatcher",
                latency_ms=res.get("latency_ms", 0), action_taken="TRIGGER_N8N_WORKFLOW",
                execution_status="SUCCESS" if res.get("success") else "FAILED",
                summary=(f"n8n workflow '{workflow_id}' ditrigger via direct dispatcher."
                         if res.get("success") else f"n8n workflow '{workflow_id}' gagal: {res.get('error')}"),
            )
        return resp

    def dispatch_action_workflow(self, action_id: str, target_device: str = "", parameters: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        if get_n8n_dispatcher:
            res = get_n8n_dispatcher().dispatch(action_id=action_id, target_device=target_device, parameters=parameters or {})
            return NOCBridgeResponse(
                success=res.get("success", False), data=res, endpoint="n8n_action_dispatcher",
                latency_ms=res.get("latency_ms", 0), action_taken=action_id,
                execution_status="SUCCESS" if res.get("success") else "FAILED",
                summary=(f"Aksi '{action_id}' pada {target_device or 'perangkat'} berhasil dikirim ke n8n workflow engine."
                         if res.get("success") else f"Gagal mengirim aksi '{action_id}' ke n8n: {res.get('error')}"),
            )
        return NOCBridgeResponse(success=False, error="N8NWorkflowDispatcher tidak tersedia.", endpoint="n8n_action_dispatcher")

    def publish_post_mortem(self, incident_id: str) -> NOCBridgeResponse:
        resp = self._post("/api/n8n/publish_postmortem", {"incident_id": incident_id})
        if resp.success:
            resp.summary = f"Post-mortem {incident_id} berhasil dipublikasikan via n8n."
            return resp
        if get_n8n_dispatcher:
            res = get_n8n_dispatcher().dispatch(action_id="N8N_PUBLISH_POSTMORTEM", incident_id=incident_id)
            return NOCBridgeResponse(
                success=res.get("success", False), data=res, endpoint="direct_n8n_publish_postmortem",
                latency_ms=res.get("latency_ms", 0), summary=f"Post-mortem {incident_id} dipublikasikan via direct n8n dispatcher.",
            )
        return resp

    def query_menu_live_data(self, panel_id: str, params: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        from jarvis.cognition.menu_knowledge_registry import get_menu_info
        menu_info = get_menu_info(panel_id)
        if not menu_info:
            return NOCBridgeResponse(
                success=False, error=f"Panel menu '{panel_id}' tidak ditemukan dalam registri.",
                summary=f"Panel '{panel_id}' tidak dikenal.",
            )
        resp = self._get(menu_info.get("live_query_endpoint", "/api/overview/metrics"), params=params)
        if resp.success:
            resp.summary = f"Data live untuk panel {menu_info['title']} ({menu_info['category']}) berhasil diambil."
            resp.data["menu_info"] = menu_info
        return resp

    def execute_menu_action(self, action_code: str, panel_id: str, parameters: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        params = parameters or {}
        logger.info(f"[NOCBridge] Executing Menu Action '{action_code}' for panel '{panel_id}' with params={params}")

        if action_code == "RESTART_PRINT_SPOOLER":
            target = params.get("device", params.get("hostname", "PC-LOCAL"))
            resp = self._post("/api/fleet/printer/restart_spooler", {"hostname": target})
            resp.summary = f"Spooler printer di host {target} berhasil di-restart."
            resp.action_taken, resp.execution_status = "RESTART_PRINT_SPOOLER", ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code == "CLEAR_PRINT_QUEUE":
            target = params.get("device", params.get("hostname", "PC-LOCAL"))
            resp = self._post("/api/fleet/printer/clear_queue", {"hostname": target})
            resp.summary = f"Antrean cetak printer di host {target} telah dibersihkan."
            resp.action_taken, resp.execution_status = "CLEAR_PRINT_QUEUE", ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code == "TRIGGER_RCA_ANALYSIS":
            inc_id = params.get("incident_id", "INC-001")
            resp = self._post("/api/rca/analysis", {"incident_id": inc_id})
            resp.summary = f"Engine RCA berhasil dipicu untuk insiden {inc_id}."
            resp.action_taken, resp.execution_status = "TRIGGER_RCA_ANALYSIS", ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code == "UPDATE_INCIDENT_STATUS":
            inc_id = params.get("incident_id")
            if not inc_id:
                return NOCBridgeResponse(
                    success=False, summary="Gagal memperbarui status insiden: incident_id wajib disertakan secara eksplisit.",
                    action_taken="UPDATE_INCIDENT_STATUS", execution_status="FAILED", error="MISSING_INCIDENT_ID",
                )
            requested_status = str(params.get("status", "PENDING_VERIFICATION")).upper()
            status = "PENDING_VERIFICATION" if requested_status in ("RESOLVED", "CLOSED") else requested_status
            resp = self._post(f"/api/incidents/{inc_id}/transition", {"incident_id": inc_id, "to_state": status, "status": status})
            resp.summary = (
                f"Sesuai tata kelola Rule #6, insiden {inc_id} tidak dapat langsung ditutup via perintah suara. "
                f"Status dialihkan ke {status} menunggu verifikasi bukti eksekusi dan telemetri pasca-remediasi."
                if requested_status in ("RESOLVED", "CLOSED")
                else f"Status insiden {inc_id} telah diperbarui menjadi {status}."
            )
            resp.action_taken = "UPDATE_INCIDENT_STATUS"
            resp.execution_status = "PENDING_VERIFICATION" if status == "PENDING_VERIFICATION" else ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code in ["APPROVE_HITL_ITEM", "REJECT_HITL_ITEM"]:
            hitl_id = params.get("hitl_id", params.get("incident_id", ""))
            verb = "persetujuan" if action_code == "APPROVE_HITL_ITEM" else "penolakan"
            return NOCBridgeResponse(
                success=True,
                summary=(
                    f"Sesuai kebijakan keamanan K-07, {verb} otorisasi HITL {hitl_id} tidak dapat dieksekusi langsung "
                    f"melalui kanal suara/bridge. Silakan konfirmasi secara eksplisit di Dashboard NOC."
                ),
                data={"hitl_id": hitl_id, "requires_dashboard_confirmation": True},
                action_taken=action_code, execution_status="PENDING_DASHBOARD_CONFIRMATION",
            )

        if action_code == "SET_PRIMARY_LLM_MODEL":
            model_name = params.get("model", "gemini-3.5-flash")
            resp = self._post("/api/ai/router/set_model", {"model": model_name})
            resp.summary = f"Model LLM utama telah diganti menjadi '{model_name}'." if resp.success else f"Gagal mengganti model LLM ke '{model_name}': {resp.error or 'NOC API tidak merespons'}."
            resp.action_taken, resp.execution_status = "SET_PRIMARY_LLM_MODEL", ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code == "SYNC_OBSIDIAN_VAULT":
            resp = self._post("/api/knowledge/obsidian/sync", {})
            resp.summary = "Sinkronisasi Obsidian SOP Vault telah dipicu."
            resp.action_taken, resp.execution_status = "SYNC_OBSIDIAN_VAULT", ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code in ("REINDEX_KNOWLEDGE_GRAPH", "SYNC_KNOWLEDGE_GRAPH"):
            resp = self._post("/api/knowledge_graph/discovery", {})
            resp.summary = "Sinkronisasi dan discovery topologi Knowledge Graph berhasil dijalankan." if resp.success else f"Gagal menjalankan discovery Knowledge Graph: {resp.error or 'Endpoint tidak merespons'}."
            resp.action_taken, resp.execution_status = action_code, ("SUCCESS" if resp.success else "FAILED")
            return resp

        if action_code == "GENERATE_EVIDENCE_BUNDLE":
            inc_id = params.get("incident_id", "1")
            resp = self._get(f"/api/evidence_explorer/{inc_id}")
            resp.action_taken = "GENERATE_EVIDENCE_BUNDLE"
            if resp.success:
                resp.summary, resp.execution_status = f"Paket audit bukti forensik digital untuk insiden #{inc_id} berhasil dikompilasi dengan kepatuhan Rule #6.", "SUCCESS"
            else:
                resp.summary, resp.execution_status = f"Gagal mengompilasi paket bukti untuk insiden #{inc_id}: {resp.error or 'Data insiden tidak ditemukan'}.", "FAILED"
            return resp

        resp = self._post(f"/api/actions/{action_code.lower()}", params)
        resp.summary = f"Aksi '{action_code}' untuk panel '{panel_id}' telah diproses."
        resp.action_taken = action_code
        resp.execution_status = "SUCCESS" if resp.success else "FAILED"
        return resp
