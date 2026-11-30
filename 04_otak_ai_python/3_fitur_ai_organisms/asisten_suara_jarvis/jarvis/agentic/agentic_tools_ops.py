"""
Operational Tool Executors Mixin for AgenticDispatcher:
Live incidents, metrics, printer, remediation, KB search, panels, health, topology & field dispatch.
"""
from __future__ import annotations

import logging

logger = logging.getLogger("jarvis.agentic.dispatcher")


class AgenticOpsToolsMixin:
    """Core NOC tool implementations delegating cleanly to JarvisPresentationRuntime handlers."""

    def _tool_get_incidents(self, args, query, rt, action_context):
        from jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = ""
        persona = rt.persona_reg.get("noc_engineer")
        answer, action_context = rt._handle_query(query, intent_result, persona, action_context)
        if "incident" in (action_context.action_taken or "").lower() or "GET_INCIDENTS" not in (action_context.action_taken or ""):
            action_context.action_taken = "GET_INCIDENTS_LIVE"
        return answer, action_context

    def _tool_get_metrics(self, device, query, rt, action_context):
        from jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = device
        persona = rt.persona_reg.get("noc_engineer")
        enriched_query = f"{query} {device}".strip() if device and device not in query else query
        answer, action_context = rt._handle_query(enriched_query, intent_result, persona, action_context)
        action_context.action_taken = "GET_HOST_METRICS_LIVE"
        return answer, action_context

    def _tool_get_printer(self, device, query, rt, action_context):
        from jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = device
        persona = rt.persona_reg.get("noc_engineer")
        enriched_query = f"status printer {device}".strip() if device else "status printer"
        answer, action_context = rt._handle_query(enriched_query, intent_result, persona, action_context)
        action_context.action_taken = "GET_PRINTER_STATUS"
        return answer, action_context

    def _tool_execute_remediation(
        self, action_name, device, incident_id, query, rt, action_context, session_id: str = "agentic-session"
    ):
        from jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.REMEDIATE, confidence=0.99)
        intent_result.target_device = device
        intent_result.target_incident = incident_id
        intent_result.extracted_entities["action_name"] = action_name
        eff_session_id = session_id or "agentic-session"
        session = rt.session_mgr.get_session(eff_session_id) or rt.session_mgr.create_session(eff_session_id, "voice_user")
        enriched_query = f"{action_name} {device} {incident_id}".strip()
        return rt._handle_remediate(enriched_query, intent_result, eff_session_id, session, action_context)

    def _tool_search_knowledge(self, search_query, rt, action_context, session_id: str = "agentic-session"):
        action_context.action_taken = "SEARCH_KNOWLEDGE_RAG"
        for path, params in (
            ("/api/knowledge/rag/search", {"q": search_query, "category": "ALL"}),
            ("/api/rag/search", {"q": search_query}),
        ):
            try:
                resp = rt.noc_bridge._get(path, params=params)
                if resp and getattr(resp, "success", False) and resp.data:
                    results = resp.data if isinstance(resp.data, list) else resp.data.get("results", [])
                    if results:
                        lines = ["📚 KNOWLEDGE BASE RESULTS (RAG 2.0):"]
                        for i, r in enumerate(results[:3], 1):
                            title = r.get("title", r.get("name", f"Dokumen {i}"))
                            snippet = str(r.get("snippet", r.get("content", r.get("description", ""))))[:200]
                            lines.append(f"  {i}. {title}\n     {snippet}")
                        action_context.execution_status = "SUCCESS"
                        return "\n".join(lines), action_context
            except Exception:
                logger.debug("Suppressed exception", exc_info=True)
        return self._fallback_gateway(search_query, rt, action_context, session_id=session_id)

    def _tool_open_panel(self, panel_id, rt, action_context):
        action_context.action_taken = "OPEN_DASHBOARD_PANEL"
        action_context.execution_status = "SUCCESS"
        panel_map = {
            "overview": "p-overview", "pchealth": "p-pchealth",
            "network": "p-monitoring", "printer": "p-printer",
            "rca": "p-rca", "incidents": "p-incident", "incident": "p-incident",
            "ai-governance": "p-gov", "gov": "p-gov", "fleet": "p-fleet",
            "training": "p-training", "jarvis-voice": "p-jarvis_voice_overview",
            "kgraph": "p-kgraph", "evidence": "p-evidence",
            "knowledge_center": "p-knowledge_center", "nats_subjects": "p-nats_subjects",
            "smart_stream": "p-smart_stream", "chat": "p-chat",
        }
        panel_selector = panel_map.get(panel_id, f"p-{panel_id}")
        try:
            if hasattr(rt, "browser_control") and rt.browser_control:
                rt.browser_control.click_panel(panel_selector)
        except Exception:
            logger.debug("Suppressed exception", exc_info=True)
        return f"✅ Panel '{panel_id}' telah dibuka di dashboard.", action_context

    def _tool_get_system_health(self, rt, action_context):
        action_context.action_taken = "GET_SYSTEM_HEALTH"
        try:
            resp = rt.noc_bridge._get("/api/system/health")
            if resp and resp.success:
                action_context.execution_status = "SUCCESS"
                return resp.summary or "Semua service berjalan normal.", action_context
        except Exception:
            logger.debug("Suppressed exception", exc_info=True)
        action_context.execution_status = "PARTIAL"
        return "Status sistem: cek manual diperlukan (bridge tidak merespons).", action_context

    def _tool_get_topology(self, rt, action_context):
        action_context.action_taken = "GET_NETWORK_TOPOLOGY"
        try:
            resp = rt.noc_bridge._get("/api/knowledge_graph")
            if resp and resp.success and isinstance(resp.data, dict):
                metrics = resp.data.get("metrics") or {}
                nodes_cnt = metrics.get("nodes") or len(resp.data.get("nodes") or [])
                edges_cnt = metrics.get("relationships") or len(resp.data.get("edges") or [])
                crit_cnt = metrics.get("critical") or 0
                action_context.execution_status = "SUCCESS"
                return (
                    f"Topologi Knowledge Graph enterprise aktif dengan {nodes_cnt} node aset, "
                    f"{edges_cnt} relasi dependensi, dan {crit_cnt} titik kritis terpantau."
                ), action_context
            resp_legacy = rt.noc_bridge._get("/api/topology")
            if resp_legacy and resp_legacy.success and resp_legacy.data:
                action_context.execution_status = "SUCCESS"
                return resp_legacy.summary or "Topologi jaringan berhasil diambil.", action_context
        except Exception:
            logger.debug("Suppressed exception", exc_info=True)
        action_context.execution_status = "PARTIAL"
        return "Data topologi tidak tersedia saat ini.", action_context

    def _tool_assign_engineer(self, args, query, rt, action_context):
        action_context.action_taken = "ASSIGN_FIELD_ENGINEER"
        incident_id = args.get("incident_id", "")
        engineer = args.get("engineer_name", "")
        location = args.get("location", "")
        try:
            if hasattr(rt, "field_dispatcher") and rt.field_dispatcher:
                rt.field_dispatcher.dispatch(
                    incident_id=incident_id, engineer_name=engineer, location=location, query=query
                )
                action_context.execution_status = "SUCCESS"
                return f"✅ Teknisi '{engineer}' ditugaskan ke insiden {incident_id} di {location}.", action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] Field dispatch error: %s", e)
        action_context.execution_status = "FAILED"
        return "Gagal menugaskan teknisi. Silakan dispatch manual via Telegram.", action_context

    def _fallback_gateway(self, query, rt, action_context, session_id: str = "agentic-fallback"):
        action_context.action_taken = "GATEWAY_FALLBACK"
        eff_session_id = session_id or "agentic-fallback"
        session = rt.session_mgr.get_session(eff_session_id) or rt.session_mgr.create_session(eff_session_id, "voice_user")
        return rt._handle_gateway_fallback(query, eff_session_id, session, action_context)
