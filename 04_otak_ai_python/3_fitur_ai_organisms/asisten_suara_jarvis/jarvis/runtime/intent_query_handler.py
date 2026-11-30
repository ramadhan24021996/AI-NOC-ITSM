"""
SERVER/jarvis/runtime/intent_query_handler.py
---------------------------------------------
Query intent handler orchestrating modular query sub-handlers (<= 350L each).
"""
from typing import Any

from jarvis.runtime.intent_query_briefings import handle_briefings_and_osi
from jarvis.runtime.intent_query_operations import handle_ops_commands_and_sla
from jarvis.runtime.intent_query_workflows import handle_workflows_and_incidents
from jarvis.runtime.intent_query_live_infra import handle_live_infra_telemetry
from jarvis.runtime.intent_query_intelligence import handle_intelligence_and_predictions
from jarvis.runtime.intent_query_conversational import handle_chat_media_and_fallback


class IntentQueryHandlerMixin:
    """Mixin for querying telemetry, printer status, knowledge graphs, and deep diagnostics."""

    deep_diag_adapter: Any
    browser_control: Any
    browser_bridge: Any
    kg_bridge: Any
    bi_bridge: Any
    kb_learning_bridge: Any
    noc_bridge: Any
    one_click_remediator: Any
    field_dispatcher: Any
    sandbox_verifier: Any
    predictive_forecaster: Any

    def _handle_query(self, query_text, intent_result, persona, action_context, session_id="default-session"):
        """Handle informational queries — live real-time data from dashboard API via NOC Bridge."""
        q = query_text.lower().strip()
        target_dev = intent_result.target_device or intent_result.target_site or ""
        session_id = session_id or getattr(action_context, "session_id", "default-session")

        handlers = (
            lambda: handle_briefings_and_osi(self, query_text, q, intent_result, target_dev, action_context, session_id),
            lambda: handle_ops_commands_and_sla(self, query_text, q, intent_result, target_dev, action_context, session_id),
            lambda: handle_workflows_and_incidents(self, query_text, q, intent_result, target_dev, action_context, session_id),
            lambda: handle_live_infra_telemetry(self, q, action_context),
            lambda: handle_intelligence_and_predictions(self, query_text, q, intent_result, target_dev, action_context),
            lambda: handle_chat_media_and_fallback(self, query_text, q, intent_result, target_dev, action_context, session_id),
        )
        for dispatch in handlers:
            res = dispatch()
            if res is not None:
                return res
        return "Detail informasi tersebut saat ini di luar jangkauan pengamatan telemetri saya.", action_context
