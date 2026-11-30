"""Private KEDB vector lookup, plan synthesis, voice narration, and n8n webhook helpers."""

import json
import logging
import os
import re
import time
from typing import Any, Dict, List, Tuple

from .agentic_rag_models import AgenticRAGPlanDTO

logger = logging.getLogger("AGENTIC_RAG_ENGINE")


class AgenticRAGHelpersMixin:
    """Provides KEDB vector probing, device extraction, actionable plan synthesis, and voice summary."""

    def _search_vector_kedb(self, query_text: str, limit: int = 5) -> List[Dict[str, Any]]:
        """Search KEDB via RAGEngine."""
        try:
            # Fast offline probe with 30s retry cooldown if DB connection is unavailable
            if not getattr(self.rag_vector_engine, "conn", None) or getattr(self.rag_vector_engine.conn, "closed", 1):
                last_offline_ts = getattr(self.rag_vector_engine, "_db_offline_ts", 0.0)
                if time.time() - last_offline_ts > 30.0:
                    setattr(self.rag_vector_engine, "_db_offline_ts", time.time())
                    try:
                        self.rag_vector_engine.connect()
                    except Exception:
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                if not getattr(self.rag_vector_engine, "conn", None) or getattr(self.rag_vector_engine.conn, "closed", 1):
                    return []
                else:
                    setattr(self.rag_vector_engine, "_db_offline_ts", 0.0)


            res = self.rag_vector_engine.embed_and_query(incident_text=query_text, limit=limit)
            if isinstance(res, dict) and "results" in res:
                results_data = res["results"]
                if isinstance(results_data, list):
                    return [x for x in results_data if isinstance(x, dict)]
            elif isinstance(res, list):
                return [x for x in res if isinstance(x, dict)]
        except Exception as e:
            logger.warning(f"[AGENTIC_RAG] Vector search warning: {e}")
        return []

    def _extract_device_from_text(self, text: str) -> str:
        """Ekstrak nama device dari teks."""
        m = re.search(r'\b(KASIR|PRINTER|SERVER|PC|SWITCH|ROUTER)[-_]?\w*(?:\s+\d+)?\b', text, re.IGNORECASE)
        if m:
            return m.group(0).upper().replace(" ", "-")
        return "GLOBAL-SYSTEM"

    def _synthesize_actionable_plan(
        self,
        query: str,
        device: str,
        vec_results: List[Dict[str, Any]],
        graph_nodes: List[Dict[str, Any]],
    ) -> Tuple[str, List[Dict[str, Any]], str, float]:
        """
        Sintesis bukti menjadi Root Cause, Executable Actions, Risk Level, dan Confidence.
        """
        q_lower = query.lower()
        actions = []
        risk = "LOW"
        confidence = 0.85

        if "printer" in q_lower or "cetak" in q_lower or "spooler" in q_lower:
            root_cause = f"Print spooler service mengalami dead lock / queue jam pada {device}."
            actions.append({
                "action_id": "RESTART_SPOOLER",
                "name": "Restart Print Spooler Service",
                "target_device": device,
                "command": "net stop spooler && net start spooler",
                "risk_level": "LOW",
                "success_probability": 0.92,
                "estimated_downtime_sec": 3.0,
            })
            actions.append({
                "action_id": "CLEAR_PRINT_QUEUE",
                "name": "Purge Stuck Print Queue",
                "target_device": device,
                "command": "del /Q /F %systemroot%\\System32\\Spool\\Printers\\*.*",
                "risk_level": "LOW",
                "success_probability": 0.88,
                "estimated_downtime_sec": 2.0,
            })

        elif "kasir" in q_lower or "pos" in q_lower or "db lock" in q_lower:
            root_cause = f"Database lokal POS Kasir mengalami lock transaction / connection limit."
            actions.append({
                "action_id": "FLUSH_POS_CONNECTIONS",
                "name": "Flush Stale POS DB Connections",
                "target_device": device,
                "command": "pg_terminate_backend(pid) FROM pg_stat_activity WHERE state='idle in transaction'",
                "risk_level": "MEDIUM",
                "success_probability": 0.90,
                "estimated_downtime_sec": 5.0,
            })
            risk = "MEDIUM"
            confidence = 0.88

        elif "jaringan" in q_lower or "offline" in q_lower or "ping" in q_lower:
            root_cause = f"Koneksi jaringan terputus atau DNS cache corrupt pada {device}."
            actions.append({
                "action_id": "FLUSH_DNS_CACHE",
                "name": "Flush DNS & Renew IP Lease",
                "target_device": device,
                "command": "ipconfig /flushdns && ipconfig /renew",
                "risk_level": "LOW",
                "success_probability": 0.85,
                "estimated_downtime_sec": 2.0,
            })

        else:
            root_cause = f"Anomali performa / resource utilization berlebihan pada {device}."
            actions.append({
                "action_id": "RESTART_CLIENT_AGENT",
                "name": "Restart Client Telemetry Agent",
                "target_device": device,
                "command": "systemctl restart osi-agent",
                "risk_level": "LOW",
                "success_probability": 0.95,
                "estimated_downtime_sec": 2.0,
            })

        for r in vec_results[:2]:
            sol = r.get("solution") or r.get("remediation")
            if sol and len(actions) < 4:
                actions.append({
                    "action_id": f"KEDB_RUNBOOK_{len(actions)+1}",
                    "name": r.get("title", "Runbook KEDB"),
                    "target_device": device,
                    "command": str(sol)[:120],
                    "risk_level": "LOW",
                    "success_probability": float(r.get("similarity_score", 0.80)),
                    "estimated_downtime_sec": 5.0,
                })

        return root_cause, actions, risk, confidence

    def _build_voice_narration(
        self,
        device: str,
        root_cause: str,
        actions: List[Dict[str, Any]],
        risk: str,
    ) -> str:
        """Buat narasi suara Bahasa Indonesia dengan persona Senior Witty Infrastructure Engineer."""
        act_names = [a.get("name", "remediasi") for a in actions[:2]]
        act_str = " serta ".join(act_names) if act_names else "tindakan penanganan"
        dev_display = f"pada {device}" if device and device != "GLOBAL-SYSTEM" else "pada sistem"

        if risk in ("HIGH", "CRITICAL"):
            return (
                f"Perhatian Senior! Hasil analisis telemetri {dev_display}: {root_cause} "
                f"Saya menyarankan langkah {act_str}. "
                f"Tindakan ini punya tingkat risiko {risk}, jadi butuh persetujuan Anda dulu nih. Gimana bos?"
            )

        return (
            f"Hasil investigasi telemetri {dev_display}: {root_cause} "
            f"Saran Senior: kita eksekusi {act_str}. Apakah Anda setuju saya jalankan sekarang?"
        )

    def dispatch_n8n_async_task(self, plan_dto: AgenticRAGPlanDTO) -> Dict[str, Any]:
        """Dispatches Agentic Plan task to n8n Workflow Node via N8NWorkflowDispatcher (Phase 1)."""
        try:
            from integration.n8n.n8n_dispatcher import get_dispatcher
            dispatcher = get_dispatcher()
            payload = plan_dto.to_dict()
            payload["action_id"] = "N8N_TASK_DISPATCH"
            return dispatcher.dispatch_action(
                action_id="N8N_TASK_DISPATCH",
                payload=payload,
                target_device=plan_dto.target_device
            )
        except Exception as e:
            logger.warning(f"[AGENTIC_RAG_ENGINE] n8n async task dispatch failed: {e}")
            return {"status": "FALLBACK_LOCAL", "error": str(e)}
