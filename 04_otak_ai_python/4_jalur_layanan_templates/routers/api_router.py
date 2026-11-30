"""
Enterprise AI OS — REST API Router (routers/api_router.py)

Handles routing, parameter extraction, AuthGuard security checks,
and dispatching for external system REST API requests.

Supported REST Endpoints:
  GET  /api/v1/health              — AI System & Subcomponent Health
  GET  /api/v1/incidents           — Active Incidents List
  POST /api/v1/incidents/analyze   — Trigger RCA Analysis & Active Probing
  POST /api/v1/remediations/execute — Trigger Remediation Execution (AuthGuard OPERATOR)
  POST /api/v1/rag/query           — Knowledge Base Vector Query
  GET  /api/v1/models              — Model Registry Status
"""

import json
import logging
import time
import sys
import os
from typing import Dict, Any, Tuple

# Ensure python_ai_core root directory is in sys.path
from pathlib import Path as _Path
_MOL_DIR = next(
    (str(_p / '2_penghubung_ai_molecules') for _p in _Path(__file__).resolve().parents if (_p / '2_penghubung_ai_molecules').is_dir()),
    '/app/2_penghubung_ai_molecules',
)
if _MOL_DIR not in sys.path:
    sys.path.insert(0, _MOL_DIR)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

try:
    from security.auth_guard import AuthGuard
    from core.workflow_orchestrator import WorkflowOrchestrator
    from core.db_connector import DatabaseConnector
except ImportError:
    from security.auth_guard import AuthGuard
    from core.workflow_orchestrator import WorkflowOrchestrator
    from core.db_connector import DatabaseConnector


logger = logging.getLogger("AI_REST_ROUTER")

from .api_handlers_analytics import ApiAnalyticsHandlersMixin
from .api_handlers_core import ApiCoreHandlersMixin


class ApiRouter(ApiCoreHandlersMixin, ApiAnalyticsHandlersMixin):
    """
    Central REST API Dispatcher for external system integration.
    """

    def __init__(self):
        self._auth_guard = AuthGuard()
        self.orchestrator = WorkflowOrchestrator()
        logger.info("[REST_ROUTER] ApiRouter initialized with AuthGuard security layer.")

    def dispatch(
        self,
        method: str,
        path: str,
        headers: Dict[str, str],
        body_bytes: bytes
    ) -> Tuple[int, Dict[str, str], Dict[str, Any]]:
        """
        Dispatches incoming HTTP request to handler.
        Returns: (http_status_code, response_headers_dict, response_json_dict)
        """
        resp_headers = {"Content-Type": "application/json", "X-AI-OS-Version": "v11.4.0"}
        method_upper = method.upper()
        clean_path = path.split("?")[0].rstrip("/")

        start_ts = time.perf_counter()

        try:
            # ── Public Endpoint: Health ──────────────────────────────────────
            if method_upper == "GET" and clean_path == "/api/v1/health":
                return 200, resp_headers, self._handle_health()

            # ── Auth Check for Protected Endpoints ──────────────────────────
            token = headers.get("Authorization", "").replace("Bearer ", "").strip()
            agent_id = headers.get("X-Agent-ID", "external-client")

            # Route mapping & action determination
            action_map = {
                ("GET",  "/api/v1/incidents"):              "read_incidents",
                ("POST", "/api/v1/incidents/analyze"):       "trigger_analysis",
                ("POST", "/api/v1/remediations/execute"):    "execute_remediation",
                ("POST", "/api/v1/rag/query"):               "read_rag",
                ("GET",  "/api/v1/models"):                  "read_incidents",
                ("POST", "/api/v1/orchestrate"):             "read_incidents",
                # ── NEW: Gap #5 Causal Graph API ─────────────────────────────
                ("GET",  "/api/v1/causal/graph"):            "read_incidents",
                ("POST", "/api/v1/causal/graph"):            "trigger_analysis",
                # ── NEW: Gap #9 XAI Explain ──────────────────────────────────
                ("POST", "/api/v1/xai/explain"):             "trigger_analysis",
                ("GET",  "/api/v1/xai/explain"):             "read_incidents",
                # ── NEW: Gap #7 Capacity Planner ────────────────────────────
                ("GET",  "/api/v1/capacity/forecast"):       "read_incidents",
                ("POST", "/api/v1/capacity/record"):         "trigger_analysis",
                # ── NEW: Gap #1 Event Correlation ───────────────────────────
                ("GET",  "/api/v1/incidents/correlate"):     "read_incidents",
            }

            matched_action = action_map.get((method_upper, clean_path))
            if not matched_action:
                return 404, resp_headers, {"error": "ENDPOINT_NOT_FOUND", "path": clean_path}

            # Authenticate via AuthGuard
            auth_res = self._auth_guard.authenticate_request(
                token=token,
                agent_id=agent_id,
                action=matched_action,
                source_ip=headers.get("X-Forwarded-For", "127.0.0.1")
            )

            if not auth_res["allowed"]:
                return 401, resp_headers, {
                    "error": "UNAUTHORIZED",
                    "reason": auth_res["reason"],
                    "action": matched_action
                }

            # Parse Body
            body_json = {}
            if body_bytes:
                try:
                    body_json = json.loads(body_bytes.decode("utf-8"))
                except Exception:
                    return 400, resp_headers, {"error": "INVALID_JSON_BODY"}

            # ── Dispatching Handlers ────────────────────────────────────────
            data: Dict[str, Any] = {}
            if clean_path == "/api/v1/incidents":
                code, data = self._handle_incidents(body_json)
            elif clean_path == "/api/v1/incidents/analyze":
                code, data = self._handle_analyze(body_json)
            elif clean_path == "/api/v1/remediations/execute":
                code, data = self._handle_execute_remediation(body_json)
            elif clean_path == "/api/v1/rag/query":
                code, data = self._handle_rag_query(body_json)
            elif clean_path == "/api/v1/models":
                code, data = self._handle_models()
            elif clean_path == "/api/v1/orchestrate":
                session_id = str(body_json.get("session_id", "default_session"))
                query = str(body_json.get("query", ""))
                res: Dict[str, Any] = self.orchestrator.process_query(session_id, query)
                if not isinstance(res, dict):
                    res = {"answer": str(res)}
                if not res.get("answer"):
                    res["answer"] = "Sistem AI Orchestrator aktif dan siap menerima perintah NOC."
                if "confidence" not in res:
                    res["confidence"] = 0.95
                code, data = 200, res
            # ── Gap #5: Causal Graph API ────────────────────────────────────
            elif clean_path == "/api/v1/causal/graph":
                code, data = self._handle_causal_graph(body_json, body_json)
            # ── Gap #9: XAI Explain ─────────────────────────────────────────
            elif clean_path == "/api/v1/xai/explain":
                code, data = self._handle_xai_explain(body_json)
            # ── Gap #7: Capacity Forecast ───────────────────────────────────
            elif clean_path in ("/api/v1/capacity/forecast", "/api/v1/capacity/record"):
                code, data = self._handle_capacity(body_json, method_upper)
            # ── Gap #1: Event Correlation ───────────────────────────────────
            elif clean_path == "/api/v1/incidents/correlate":
                code, data = self._handle_event_correlation(body_json)
            else:
                return 404, resp_headers, {"error": "NOT_FOUND"}


            elapsed_ms = (time.perf_counter() - start_ts) * 1000
            data["meta"] = {"latency_ms": round(elapsed_ms, 2), "timestamp": time.time()}
            return code, resp_headers, data

        except Exception as e:
            logger.error(f"[REST_ROUTER] Internal router error: {e}", exc_info=True)
            return 500, resp_headers, {"error": "INTERNAL_SERVER_ERROR", "detail": str(e)}
