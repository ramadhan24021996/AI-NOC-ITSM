"""
Core Workflow Orchestrator assembling routing, device, remediation & governance mixins (<= 350L).
"""
import logging
from typing import Any, Dict

from core.conversation_context import ConversationContextManager
from core.db_connector import DatabaseConnector
from core.event_correlation_engine import EventCorrelationEngine
from core.gpt_connector import GPTConnector
from core.intent_router import IntentRouter
from core.jarvis_response_engine import JarvisResponseEngine
from core.nlu_engine import NLUEngine, NLUPayload
from core.workflow_device_ops import WorkflowDeviceOpsMixin
from core.workflow_governance_ops import WorkflowGovernanceOpsMixin
from core.workflow_intent_routing import WorkflowRoutingMixin
from core.workflow_remediation_ops import WorkflowRemediationOpsMixin

logger = logging.getLogger(__name__)


class WorkflowOrchestrator(
    WorkflowRoutingMixin,
    WorkflowDeviceOpsMixin,
    WorkflowRemediationOpsMixin,
    WorkflowGovernanceOpsMixin,
):
    """Main NLU + Semantic Cache + Consensus + Multi-Workflow Orchestrator."""

    def __init__(self):
        self.context_manager = ConversationContextManager()
        self.db = DatabaseConnector()
        self.router = IntentRouter()
        self.gpt = GPTConnector()
        self.response_engine = JarvisResponseEngine()
        self.correlation_engine = EventCorrelationEngine(time_window_seconds=30)
        self.nlu = NLUEngine()

        try:
            from core.semantic_cache_manager import SemanticCacheManager
            self._cache = SemanticCacheManager()
            logger.info("[ORCHESTRATOR] SemanticCacheManager loaded — sub-20ms cache active.")
        except Exception:
            self._cache = None
            logger.info("[ORCHESTRATOR] SemanticCacheManager unavailable — cache disabled.")

        try:
            from multi_agent.planner_critic_consensus import PlannerCriticConsensusEngine
            self._consensus = PlannerCriticConsensusEngine()
            logger.info("[ORCHESTRATOR] PlannerCriticConsensusEngine loaded — dual-brain active.")
        except Exception:
            self._consensus = None

        self.workflows = {
            "ANALYZE_DEVICE": self._workflow_analyze_device,
            "OPEN_REMOTE": self._workflow_open_remote,
            "OPEN_BROWSER": self._workflow_open_browser,
            "CHECK_PRINTERS": self._workflow_check_printers,
            "CLEAR_PRINT_QUEUE": self._workflow_clear_print_queue,
            "CHECK_INCIDENTS": self._workflow_check_incidents,
            "HEALTH_CHECK": self._workflow_health_check,
            "EXECUTE_NOC_COMMAND": self._workflow_execute_noc_command,
            "CLOSE_INCIDENT": self._workflow_close_incident,
            "RESTART_SPOOLER": self._workflow_restart_spooler,
            "FLUSH_DNS": self._workflow_flush_dns,
            "SANDBOX_TEST": self._workflow_sandbox_test,
            "SYSTEM_SERVICE_STATUS": self._workflow_system_service_status,
            "NAVIGATE_PANEL": self._workflow_navigate_panel,
            "NETWORK_DIAGNOSTICS": self._workflow_network_diagnostics,
            "OFFLINE_DEVICES": self._workflow_offline_devices,
            "SLA_COMPLIANCE": self._workflow_sla_compliance,
            "HITL_APPROVAL": self._workflow_hitl_approval,
            "AUDIT_LOG_QUERY": self._workflow_audit_log_query,
            "DISPATCH_ENGINEER": self._workflow_dispatch_engineer,
            "FALLBACK": self._workflow_fallback,
        }

    def process_query(self, session_id: str, raw_query: str) -> Dict[str, Any]:
        nlu_payload: NLUPayload = self.nlu.understand(raw_query)
        logger.info(
            f"[ORCHESTRATOR] NLU: urgency={nlu_payload.urgency}, "
            f"sentiment={nlu_payload.sentiment}, entities={nlu_payload.entities}"
        )
        if nlu_payload.urgency == "EMERGENCY":
            return self._handle_emergency_path(session_id, raw_query, nlu_payload)

        resolved_query = self.context_manager.resolve_pronouns(session_id, raw_query)
        ctx = self.context_manager.get_context(session_id)
        q_lower = resolved_query.strip().lower()

        confirm_words = {"ya", "yes", "oke", "ok", "lanjut", "lanjutkan", "jalankan", "eksekusi", "setuju"}
        cancel_words = {"tidak", "no", "batal", "jangan", "stop", "cancel", "batalkan"}
        if ctx.get("state", "IDLE") in ("WAITING_PRINTER_CONFIRMATION", "WAITING_NOC_CONFIRMATION", "EMERGENCY_ACTIVE"):
            if q_lower in confirm_words or any(q_lower.startswith(w) for w in confirm_words):
                noc_intent = self._detect_intent(resolved_query, session_id, nlu_payload)
                res = self.workflows.get(noc_intent, self.workflows["FALLBACK"])(session_id, resolved_query, nlu_payload)
                if "answer" in res:
                    res["answer"] = self.response_engine.format_noc_response(res["answer"])
                res["intent"] = "NOC"
                return res
            if q_lower in cancel_words or any(q_lower.startswith(w) for w in cancel_words):
                self.context_manager.update_context(session_id, state="IDLE")
                return {"answer": "Baik. Tindakan telah dibatalkan. Sistem kembali ke mode siaga.", "intent": "NOC"}

        route = self.router.route_query(resolved_query)
        if route["intent"] == "NOC" and self._cache:
            cached = self._cache.get(resolved_query)
            if cached and cached.get("answer"):
                logger.info(f"[ORCHESTRATOR] Cache HIT for query: '{resolved_query[:40]}...'")
                return {"answer": cached["answer"], "intent": "NOC", "source": "SEMANTIC_CACHE", "confidence": cached.get("confidence", 0.95)}
        return self._dispatch(session_id, resolved_query, route, nlu_payload)

    def _dispatch(self, session_id: str, resolved_query: str, route: Dict[str, Any], nlu_payload: NLUPayload) -> Dict[str, Any]:
        intent = route["intent"]
        logger.info(f"[ORCHESTRATOR] Session={session_id} Intent={intent}")
        if intent == "GENERAL_CHAT":
            q_clean = resolved_query.strip().lower().replace(".", "").replace("!", "").replace("?", "")
            greeting_words = {
                "halo", "hallo", "hai", "hi", "pagi", "siang", "sore", "malam",
                "selamat pagi", "selamat siang", "selamat sore", "selamat malam",
                "selamat datang", "tes", "test", "jarvis", "halo cantik", "hallo jarvis", "halo jarvis",
                "hi jarvis", "ada", "ada?", "ada apa", "siap", "standby",
            }
            if q_clean in greeting_words or any(q_clean.startswith(gw) for gw in ["halo ", "hallo ", "hai ", "hi ", "selamat "]):
                final_speech = self.response_engine.get_dynamic_opening({"active_incidents": self.db.query_active_incidents(limit=3)})
            else:
                final_speech = self.response_engine.format_general_response(self.gpt.ask(resolved_query))
            return {"answer": final_speech, "intent": "GENERAL_CHAT"}

        if intent == "MIXED":
            noc_query = route.get("noc_query") if isinstance(route.get("noc_query"), str) else resolved_query
            noc_intent = self._detect_intent(noc_query, session_id)
            noc_res = self.workflows.get(noc_intent, self.workflows["FALLBACK"])(session_id, noc_query, nlu_payload)
            gen_query = route.get("general_query") if isinstance(route.get("general_query"), str) else resolved_query
            res_dict: Dict[str, Any] = {
                "answer": self.response_engine.format_mixed_response(noc_res.get("answer", ""), self.gpt.ask(gen_query)),
                "intent": "MIXED",
            }
            if "action" in noc_res:
                res_dict["action"] = noc_res["action"]
            return res_dict

        noc_intent = self._detect_intent(resolved_query, session_id, nlu_payload)
        self.context_manager.update_context(session_id, current_intent=noc_intent)
        res = self.workflows.get(noc_intent, self.workflows["FALLBACK"])(session_id, resolved_query, nlu_payload)
        if "answer" in res:
            res["answer"] = self.response_engine.format_noc_response(res["answer"])
        res["intent"] = "NOC"
        if self._cache and res.get("answer"):
            self._cache.set(resolved_query, {"answer": res["answer"], "confidence": 0.95})
        return res
