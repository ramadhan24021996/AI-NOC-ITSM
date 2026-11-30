"""
Chat, Issue Reporting, Audits, Remote Access, Browser & Orchestrator Mixin for JARVIS NOC Bridge.
"""
import logging
from typing import Any, Dict, Optional

from jarvis.noc.noc_bridge_models import NOCBridgeResponse

logger = logging.getLogger("jarvis.noc.bridge")


class NOCBridgeOpsMixin:
    """Dashboard Chat, Issue tracking, Remote launcher, Browser monitoring & Orchestrator calls."""

    def get_chat_context(self, client_id: str) -> NOCBridgeResponse:
        resp = self._get(f"/api/dashboard_chat/device_context/{client_id}")
        if resp.success:
            resp.summary = f"Chat context {client_id}: {len(resp.data.get('incidents', []))} insiden terkait"
        return resp

    def send_chat_message(self, session_id: str, message: str, sender_type: str = "OPERATOR") -> NOCBridgeResponse:
        resp = self._post("/api/dashboard_chat/send", {"session_id": session_id, "message": message, "sender_type": sender_type})
        if resp.success:
            resp.action_taken = "SEND_CHAT_MESSAGE"
            resp.execution_status = "SUCCESS"
            resp.summary = f"Pesan terkirim ke session {session_id}"
        return resp

    def get_chat_suggestion(self, client_id: str, context: str = "") -> NOCBridgeResponse:
        resp = self._get("/api/dashboard_chat/suggest", {"client_id": client_id, "context": context})
        if resp.success:
            resp.summary = f"Saran balasan: {resp.data.get('suggestion', '')[:100]}"
        return resp

    def update_chat_session_status(self, client_id: str, status: str) -> NOCBridgeResponse:
        resp = self._post(f"/api/dashboard_chat/sessions/{client_id}/status", {"status": status})
        if resp.success:
            resp.action_taken = f"UPDATE_CHAT_STATUS_{status}"
            resp.execution_status = "SUCCESS"
            resp.summary = f"Chat session {client_id} → status: {status}"
        return resp

    def report_issue(self, pc_name: str, severity: str, details: str) -> NOCBridgeResponse:
        resp = self._post("/api/issues", {"pc_name": pc_name, "severity": severity, "details": details})
        if resp.success:
            resp.action_taken = "REPORT_ISSUE"
            resp.execution_status = "SUCCESS"
            resp.summary = f"Issue [{severity.upper()}] dilaporkan untuk {pc_name}"
        return resp

    def get_system_audits(self) -> NOCBridgeResponse:
        return self._get("/api/system/audits")

    def get_activity_log(self) -> NOCBridgeResponse:
        return self._get("/api/activity-log")

    def detect_remote_tools(self, tool: str = "all") -> NOCBridgeResponse:
        resp = self._get("/api/remote/detect", {"tool": tool})
        if resp.success:
            tools = [k for k, v in resp.data.items() if isinstance(v, dict) and v.get("installed", False)]
            resp.summary = f"Remote tools tersedia: {', '.join(tools) or 'tidak ada'}"
        return resp

    def launch_remote(self, remote_type: str, host: str, token: str = "", port: int = 0) -> NOCBridgeResponse:
        body: Dict[str, Any] = {"host": host, "type": remote_type}
        if token:
            body["token"] = token
        if port:
            body["port"] = port
        resp = self._post(f"/api/remote/launch/{remote_type}", body)
        if resp.success:
            resp.action_taken = f"LAUNCH_{remote_type.upper()}"
            resp.execution_status = "SUCCESS"
            resp.summary = f"Sesi {remote_type.upper()} berhasil dibuka ke {host}. Token: {resp.data.get('session_token', 'N/A')}"
        else:
            resp.summary = f"Gagal buka remote {remote_type.upper()} ke {host}: {resp.error}"
        return resp

    def get_launcher_status(self) -> NOCBridgeResponse:
        resp = self._get("/api/launcher/status")
        if resp.success:
            resp.summary = f"Launcher service: {'ONLINE ✅' if resp.data.get('running', False) else 'OFFLINE ❌'}"
        return resp

    def start_launcher(self) -> NOCBridgeResponse:
        resp = self._post("/api/launcher/start")
        if resp.success:
            resp.action_taken = "START_LAUNCHER"
            resp.execution_status = "SUCCESS"
            resp.summary = "Launcher service berhasil distart."
        return resp

    def get_remote_settings(self) -> NOCBridgeResponse:
        return self._get("/api/remote/settings")

    def get_deep_diagnostics(self, device: str) -> NOCBridgeResponse:
        resp = self._get(f"/api/agent_deep_diagnostics/{device}")
        if resp.success:
            resp.summary = f"Deep diagnostics {device} berhasil diambil."
        return resp

    def trigger_ota_update(self, device: str = "", site: str = "") -> NOCBridgeResponse:
        resp = self._post("/api/fleet/ota/trigger", {"device": device, "site": site})
        if resp.success:
            resp.action_taken = "TRIGGER_OTA_UPDATE"
            resp.execution_status = "SUCCESS"
            resp.summary = f"OTA update ditrigger untuk {device or site or 'semua'}."
        return resp

    def orchestrator_command(self, command: str, target: str = "", params: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        resp = self._post("/api/orchestrator/command", {"command": command, "target": target, "params": params or {}})
        if resp.success:
            resp.action_taken = f"ORCHESTRATOR_{command.upper()}"
            resp.execution_status = resp.data.get("status", "SUCCESS")
            resp.summary = resp.data.get("message", f"Command '{command}' dikirim ke orchestrator.")
        return resp

    def execute_action(self, action_code: str, device: str = "", params: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        logger.info(f"[NOCBridge] execute_action → orchestrator_command: action={action_code}, device={device}")
        return self.orchestrator_command(command=action_code, target=device, params=params)

    def search_knowledge(self, query: str) -> NOCBridgeResponse:
        resp = self._post("/api/ai/knowledge/search", {"query": query})
        if resp.success:
            resp.summary = f"Ditemukan {len(resp.data.get('results', []))} hasil untuk '{query}'"
        return resp

    def get_ai_status(self) -> NOCBridgeResponse:
        return self._get("/api/ai_status")

    def get_live_browser_tabs(self) -> NOCBridgeResponse:
        return self._get("/api/browser_monitoring/live")

    def get_browser_analytics(self) -> NOCBridgeResponse:
        return self._get("/api/browser_monitoring/analytics")

    def push_notification(self, message: str, site_id: str = "", device: str = "") -> NOCBridgeResponse:
        resp = self._post("/api/fleet/notify", {"message": message, "site_id": site_id, "device": device})
        if resp.success:
            resp.action_taken = "PUSH_NOTIFICATION"
            resp.execution_status = "SUCCESS"
            resp.summary = f"Notifikasi terkirim ke {site_id or device or 'semua'}."
        return resp
