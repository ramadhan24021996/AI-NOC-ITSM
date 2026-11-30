"""
SERVER.jarvis.agentic.agentic_dispatcher — JARVIS Agentic ReAct Dispatcher
===========================================================================
Pilar 1 + 2: LLM Tool Calling + Deep Multi-Turn Memory orchestrating modular mixins (<= 350L).
"""
from __future__ import annotations

import logging
import time
from typing import Any, Dict, List, Optional, Tuple

from contracts.schemas import StructuredActionContext
from jarvis.agentic.agentic_constants import (
    FAST_TRACK_PATTERNS,
    JARVIS_ORCHESTRATOR_PROMPT,
    MAX_REACT_STEPS,
    REACT_STEP_TIMEOUT,
    TOOL_TO_INTENT,
)
from jarvis.agentic.agentic_llm_client import AgenticLLMMixin
from jarvis.agentic.agentic_tools_ops import AgenticOpsToolsMixin
from jarvis.agentic.agentic_tools_phase2 import AgenticPhase2ToolsMixin
from jarvis.agentic.proactive_reasoner import ProactiveReasoner
from jarvis.agentic.tool_registry import JarvisToolRegistry

logger = logging.getLogger("jarvis.agentic.dispatcher")

__all__ = [
    "FAST_TRACK_PATTERNS",
    "TOOL_TO_INTENT",
    "MAX_REACT_STEPS",
    "REACT_STEP_TIMEOUT",
    "JARVIS_ORCHESTRATOR_PROMPT",
    "AgenticDispatcher",
]


class AgenticDispatcher(AgenticLLMMixin, AgenticOpsToolsMixin, AgenticPhase2ToolsMixin):
    """ReAct Loop Engine: Fast-Track -> Gemini Tool Calling -> IntentRouter / Gateway fallback."""

    def __init__(
        self,
        runtime_instance: Any,
        tool_registry: Optional[JarvisToolRegistry] = None,
        proactive_reasoner: Optional[ProactiveReasoner] = None,
    ):
        self.runtime = runtime_instance
        self.registry = tool_registry or JarvisToolRegistry()
        self.reasoner = proactive_reasoner or ProactiveReasoner()
        try:
            from jarvis.conversation.conversational_llm import load_gemini_key_pool, resolve_gemini_models
            self._gemini_keys = load_gemini_key_pool()
            self._models = resolve_gemini_models()
        except Exception:
            self._gemini_keys = []
            self._models = ["gemini-3.1-flash-lite-preview", "gemini-3-flash-preview"]
        self._key_idx = 0
        self._gemini_api_key = self._gemini_keys[0] if self._gemini_keys else self._load_gemini_key()
        if self._gemini_api_key and self._gemini_api_key not in self._gemini_keys:
            self._gemini_keys.insert(0, self._gemini_api_key)
        self._model = self._models[0]
        self._enabled = bool(self._gemini_api_key)
        logger.info("[AgenticDispatcher] ✅ Gemini Tool Calling ACTIVE — Hybrid Dispatch enabled.") if self._enabled else logger.warning("[AgenticDispatcher] ⚠️ Gemini key not found — fallback-only mode.")

    def dispatch(
        self,
        query_text: str,
        session_id: str,
        action_context: StructuredActionContext,
        conversation_history: Optional[List[Dict[str, str]]] = None,
        context_dict: Optional[Dict[str, Any]] = None,
    ) -> Tuple[Optional[str], StructuredActionContext]:
        t0 = time.time()
        ft_result = self._fast_track_check(query_text, action_context)
        if ft_result is not None:
            return ft_result

        if self._enabled:
            try:
                eff_ctx = dict(context_dict or {})
                eff_ctx["session_id"] = session_id
                answer, action_context = self._gemini_tool_calling(query_text, conversation_history or [], eff_ctx, action_context)
                logger.info("[AgenticDispatcher] Agentic dispatch completed in %dms | action: %s", int((time.time() - t0) * 1000), action_context.action_taken)
                return answer, action_context
            except Exception as e:
                logger.warning("[AgenticDispatcher] Gemini tool calling failed (%s) — falling through to intent router.", e)

        logger.info("[AgenticDispatcher] Using legacy intent router fallback.")
        return None, action_context

    def _fast_track_check(
        self, query: str, action_context: StructuredActionContext
    ) -> Optional[Tuple[str, StructuredActionContext]]:
        q = query.lower().strip()
        for pattern, (action, param) in FAST_TRACK_PATTERNS.items():
            if pattern in q:
                action_context.action_taken = action
                action_context.execution_status = "SUCCESS"
                if action == "OPEN_PANEL" and hasattr(self.runtime, "browser_control"):
                    try:
                        self.runtime.browser_control.open_panel(param)
                    except Exception:
                        logger.debug("Suppressed exception", exc_info=True)
                return f"[FAST-TRACK] {action} executed.", action_context

        is_compound = any(w in f" {q} " for w in (" dan ", " lalu ", " kemudian ", " serta "))
        is_analytical = any(w in q for w in ("kenapa", "mengapa", "analisis", "akar masalah", "root cause", "jelaskan", "prediksi"))
        if not is_compound and not is_analytical:
            if any(p in q for p in ("kabar sistem", "status sistem", "kesehatan sistem", "system health", "kondisi sistem", "status server semua")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_system_health")
                return self._tool_get_system_health(self.runtime, action_context)
            if any(p in q for p in ("insiden aktif", "daftar insiden", "ada insiden apa", "cek insiden", "status insiden", "berapa insiden", "live incident")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_live_incidents")
                return self._tool_get_incidents({}, query, self.runtime, action_context)
            if any(p in q for p in ("status printer", "cek printer", "kondisi printer", "semua printer", "antrian printer")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_printer_status")
                return self._tool_get_printer("", query, self.runtime, action_context)
            if any(p in q for p in ("topologi jaringan", "network topology", "peta jaringan")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_network_topology")
                return self._tool_get_topology(self.runtime, action_context)
        return None

    def _gemini_tool_calling(
        self,
        query: str,
        history: List[Dict[str, str]],
        ctx: Dict[str, Any],
        action_context: StructuredActionContext,
    ) -> Tuple[str, StructuredActionContext]:
        tool_schemas = self.registry.get_all_schemas()
        messages = self._build_messages(query, history, ctx)
        collected_results: List[str] = []
        last_tool_name: str = "answer_directly"
        step = 0

        while step < MAX_REACT_STEPS:
            step += 1
            logger.info("[AgenticDispatcher] 🤔 ReAct Step %d/%d | messages=%d", step, MAX_REACT_STEPS, len(messages))
            gemini_response = self._call_gemini_with_tools(messages, tool_schemas)
            if not gemini_response:
                logger.warning("[AgenticDispatcher] Gemini empty at step %d", step)
                break

            direct_text = self._extract_text_response(gemini_response)
            if direct_text:
                logger.info("[AgenticDispatcher] ✅ ReAct STOP step %d — final answer synthesized from %d tool(s).", step, len(collected_results))
                action_context.action_taken = TOOL_TO_INTENT.get(last_tool_name, "AGENTIC_SYNTHESIS")
                if not action_context.execution_status:
                    action_context.execution_status = "SUCCESS"
                return direct_text, action_context

            tool_call = self._parse_tool_call(gemini_response)
            if not tool_call:
                logger.warning("[AgenticDispatcher] No tool call and no text at step %d", step)
                break

            tool_name = tool_call.get("name", "answer_directly")
            tool_args = tool_call.get("args", {})
            last_tool_name = tool_name
            logger.info("[AgenticDispatcher] 🔧 ReAct Act step %d: tool='%s' args=%s", step, tool_name, tool_args)

            tool_result_text, action_context = self._execute_tool(tool_name, tool_args, query, ctx, action_context)
            collected_results.append(f"[Tool: {tool_name}]\n{tool_result_text}")

            if tool_name == "answer_directly":
                final = tool_args.get("answer", tool_result_text)
                action_context.execution_status = "SUCCESS"
                return final, action_context

            is_compound_query = any(w in f" {query.lower()} " for w in (" dan ", " lalu ", " kemudian ", " serta "))
            if step == 1 and tool_result_text and not is_compound_query:
                if not action_context.execution_status:
                    action_context.execution_status = "SUCCESS"
                logger.info("[AgenticDispatcher] ⚡ Single-Pass Fast Return on step 1 (tool='%s', %d chars)", tool_name, len(tool_result_text))
                return tool_result_text, action_context

            model_turn = gemini_response.get("candidates", [{}])[0].get("content", {})
            messages.append(model_turn)
            messages.append({
                "role": "user",
                "parts": [{"functionResponse": {"name": tool_name, "response": {"result": tool_result_text[:2000]}}}],
            })

        if collected_results:
            logger.info("[AgenticDispatcher] ReAct exhausted %d steps — manual synthesis from %d results.", step, len(collected_results))
            if not action_context.execution_status:
                action_context.execution_status = "SUCCESS"
            if not action_context.action_taken:
                action_context.action_taken = "REACT_SYNTHESIS"
            return "\n\n".join(collected_results), action_context

        raise RuntimeError("ReAct loop produced no results after all steps")

    def _execute_tool(
        self,
        tool_name: str,
        args: Dict[str, Any],
        query: str,
        ctx: Dict[str, Any],
        action_context: StructuredActionContext,
    ) -> Tuple[str, StructuredActionContext]:
        action_context.action_taken = TOOL_TO_INTENT.get(tool_name, tool_name.upper())
        rt = self.runtime
        active_session_id = ctx.get("session_id") or "agentic-session"
        try:
            dispatch_map = {
                "get_live_incidents": lambda: self._tool_get_incidents(args, query, rt, action_context),
                "get_host_metrics": lambda: self._tool_get_metrics(args.get("device_name", "") or ctx.get("last_device", ""), query, rt, action_context),
                "get_printer_status": lambda: self._tool_get_printer(args.get("device_name", "") or ctx.get("last_device", ""), query, rt, action_context),
                "execute_remediation": lambda: self._tool_execute_remediation(args.get("action_name", ""), args.get("device_name", "") or ctx.get("last_device", ""), args.get("incident_id", "") or ctx.get("last_incident", ""), query, rt, action_context, session_id=active_session_id),
                "search_knowledge": lambda: self._tool_search_knowledge(args.get("query", query), rt, action_context, session_id=active_session_id),
                "open_dashboard_panel": lambda: self._tool_open_panel(args.get("panel_id", "overview"), rt, action_context),
                "get_system_health": lambda: self._tool_get_system_health(rt, action_context),
                "get_network_topology": lambda: self._tool_get_topology(rt, action_context),
                "answer_directly": lambda: (setattr(action_context, "execution_status", "SUCCESS") or args.get("answer", ""), action_context),
                "assign_field_engineer": lambda: self._tool_assign_engineer(args, query, rt, action_context),
                "graph_rag_diagnose": lambda: self._tool_graph_rag_diagnose(args, query, ctx, rt, action_context),
                "simulate_blast_radius": lambda: self._tool_simulate_blast_radius(args, ctx, rt, action_context),
                "inspect_evidence_readiness": lambda: self._tool_inspect_evidence_readiness(args, ctx, rt, action_context),
                "query_nats_stream_health": lambda: self._tool_query_nats_stream_health(args, rt, action_context),
                "generate_postmortem_draft": lambda: self._tool_generate_postmortem_draft(args, ctx, rt, action_context),
            }
            handler = dispatch_map.get(tool_name)
            if handler:
                return handler()
            logger.warning("[AgenticDispatcher] Unknown tool '%s' — using gateway fallback.", tool_name)
            return self._fallback_gateway(query, rt, action_context, session_id=ctx.get("session_id") or "agentic-fallback")
        except Exception as e:
            logger.error("[AgenticDispatcher] Tool '%s' execution error: %s", tool_name, e)
            action_context.execution_status = "FAILED"
            return f"Maaf Bosku, ada error saat menjalankan {tool_name}: {e}", action_context
