"""Causal graph, XAI explainability, capacity planning, and event correlation API handlers."""

import logging
from typing import Any, Dict, Tuple

logger = logging.getLogger("AI_REST_ROUTER")


class ApiAnalyticsHandlersMixin:
    """Handles Gap #5 causal graph, XAI, capacity forecast, and correlation endpoints."""

    def _handle_causal_graph(
        self, params: Dict[str, Any], body: Dict[str, Any]
    ) -> Tuple[int, Dict[str, Any]]:
        """
        GET/POST /api/v1/causal/graph
        Build causal DAG dari insiden aktif.
        Query params: incident_id, device (optional)
        """
        incident_id = str(body.get("incident_id", params.get("incident_id", "0")))
        root_device = str(body.get("device", params.get("device", "")))

        try:
            from engines.causal_dag_engine import get_causal_dag_engine
            from database.connector import DatabaseConnector

            db = DatabaseConnector()
            conn = db.get_connection()
            engine = get_causal_dag_engine(conn)

            # Ambil incidents dari DB untuk build DAG
            incident_data = {}
            events = []
            try:
                with conn.cursor() as cur:
                    cur.execute(
                        """SELECT incident_id, device_name, severity, evidence, created_at
                           FROM incidents
                           WHERE (incident_id = %s OR device_name = %s)
                           AND created_at > NOW() - INTERVAL '24 hours'
                           LIMIT 50""",
                        (incident_id, root_device or incident_id)
                    )
                    rows = cur.fetchall()
                    for r in rows:
                        events.append({
                            "incident_id": str(r[0]),
                            "device_name": str(r[1]),
                            "severity": str(r[2]),
                            "evidence": str(r[3] or ""),
                            "timestamp": str(r[4]),
                        })
                    incident_data = {
                        "incident_id": incident_id,
                        "device": root_device,
                        "event_count": len(events),
                    }
            except Exception as _de:
                logger.debug("[CausalGraph] DB incident fetch: %s", _de)

            if root_device:
                dag = engine.build_causal_graph(
                    incident_id=int(incident_id) if incident_id.isdigit() else 0,
                    root_device=root_device,
                    incident_data=incident_data,
                )
            elif events:
                dag = engine.build_cross_layer_cascading_dag(
                    incident_id=incident_id,
                    events=events,
                    window_seconds=300,
                )
            else:
                dag = {"nodes": [], "edges": [], "root": None, "message": "No incidents found"}

            return 200, {
                "status": "SUCCESS",
                "causal_graph": dag,
                "incident_id": incident_id,
                "root_device": root_device,
                "event_count": len(events),
            }

        except Exception as e:
            logger.error("[CausalGraph] Error: %s", e)
            return 500, {"error": "CAUSAL_GRAPH_ERROR", "detail": str(e)}

    # ── Gap #9: XAI Explain API ───────────────────────────────────────────────

    def _handle_xai_explain(self, body: Dict[str, Any]) -> Tuple[int, Dict[str, Any]]:
        """
        POST /api/v1/xai/explain
        Body: { "incident": {...}, "action": "RESTART_SPOOLER", "device": "PC-KASIR-3" }
        """
        incident  = body.get("incident", body)
        action    = str(body.get("action", ""))
        device    = str(body.get("device", incident.get("device_name", "")))
        live_metrics = body.get("live_metrics")

        try:
            from engines.xai_engine import get_xai_engine
            try:
                from jarvis.memory.episodic_memory import get_episodic_memory
                mem = get_episodic_memory()
            except Exception:
                mem = None

            xai = get_xai_engine(episodic_memory=mem)

            if action:
                explanation = xai.explain_remediation(action=action, device=device,
                                                      context=incident)
            else:
                explanation = xai.explain_incident_priority(incident=incident,
                                                            live_metrics=live_metrics)

            return 200, {
                "status": "SUCCESS",
                "explanation": explanation.to_dict(),
                "tts_summary": explanation.to_tts_text(),
            }

        except Exception as e:
            logger.error("[XAI] Explain error: %s", e)
            return 500, {"error": "XAI_ERROR", "detail": str(e)}

    # ── Gap #7: Capacity Planner API ─────────────────────────────────────────

    def _handle_capacity(
        self, body: Dict[str, Any], method: str
    ) -> Tuple[int, Dict[str, Any]]:
        """
        GET  /api/v1/capacity/forecast  — Forecast fleet capacity
        POST /api/v1/capacity/record    — Record new metric sample
        Body (GET): { "devices": ["SRV-01", ...], "metrics": ["disk", "cpu"] }
        Body (POST): { "device": "SRV-01", "metric": "disk", "value": 78.5 }
        """
        try:
            from planning.capacity_planner import get_capacity_planner
            planner = get_capacity_planner()

            if method == "POST":
                device  = str(body.get("device", ""))
                metric  = str(body.get("metric", "disk"))
                value   = float(body.get("value", 0.0))
                if not device:
                    return 400, {"error": "device required"}
                planner.record_sample(device, metric, value)
                return 200, {
                    "status": "RECORDED",
                    "device": device, "metric": metric, "value": value
                }

            # GET — forecast
            devices = body.get("devices", [])
            metrics = body.get("metrics", ["disk", "cpu", "ram"])

            if devices:
                forecasts = planner.forecast_fleet(devices, metrics)
            else:
                # Ambil device list dari DB jika tidak diberikan
                try:
                    from database.connector import DatabaseConnector
                    db = DatabaseConnector()
                    with db.get_connection().cursor() as cur:
                        cur.execute(
                            "SELECT DISTINCT agent_id FROM telemetry_metrics "
                            "WHERE timestamp > NOW() - INTERVAL '1 hour' LIMIT 50"
                        )
                        devices = [r[0] for r in cur.fetchall()]
                except Exception:
                    devices = []
                forecasts = planner.forecast_fleet(devices, metrics) if devices else []

            forecast_dicts = [f.to_dict() for f in forecasts]
            summary = planner.get_fleet_summary(devices) if devices else "Tidak ada device terdaftar"

            critical_count = sum(1 for f in forecasts if f.severity in ("CRITICAL", "EMERGENCY"))

            return 200, {
                "status": "SUCCESS",
                "device_count": len(devices),
                "forecast_count": len(forecasts),
                "critical_count": critical_count,
                "forecasts": forecast_dicts,
                "summary": summary,
            }

        except Exception as e:
            logger.error("[Capacity] Forecast error: %s", e)
            return 500, {"error": "CAPACITY_ERROR", "detail": str(e)}

    # ── Gap #1: Event Correlation API ────────────────────────────────────────

    def _handle_event_correlation(self, body: Dict[str, Any]) -> Tuple[int, Dict[str, Any]]:
        """
        GET /api/v1/incidents/correlate
        Ambil insiden aktif dan kelompokkan berdasarkan cascade correlation.
        """
        try:
            from engines.event_correlation_engine import get_correlation_engine

            # Ambil incidents aktif dari DB atau dari body
            incidents = body.get("incidents", [])
            if not incidents:
                try:
                    from database.connector import DatabaseConnector
                    db = DatabaseConnector()
                    with db.get_connection().cursor() as cur:
                        cur.execute(
                            """SELECT incident_id, device_name, severity,
                                      evidence, EXTRACT(EPOCH FROM created_at) as ts_epoch
                               FROM incidents
                               WHERE status IN ('OPEN','ACTIVE','NEW')
                               AND created_at > NOW() - INTERVAL '6 hours'
                               ORDER BY created_at DESC LIMIT 200"""
                        )
                        rows = cur.fetchall()
                        incidents = [
                            {
                                "incident_id": str(r[0]),
                                "device_name": str(r[1]),
                                "severity": str(r[2]),
                                "evidence": str(r[3] or ""),
                                "_ts_epoch": float(r[4] or 0),
                            }
                            for r in rows
                        ]
                except Exception as _de:
                    logger.debug("[EventCorrelation] DB fetch: %s", _de)

            if not incidents:
                return 200, {
                    "status": "NO_INCIDENTS",
                    "groups": [],
                    "standalone": [],
                    "suppressed_count": 0,
                    "summary": "Tidak ada insiden aktif untuk dianalisis",
                }

            engine = get_correlation_engine()
            result = engine.correlate(incidents)

            groups_out = [
                {
                    "root_cause_device": g.root_cause_device,
                    "root_cause_confidence": round(g.root_cause_confidence, 3),
                    "cascade_devices": g.cascade_devices,
                    "incident_ids": g.incident_ids,
                    "incident_count": len(g.incident_ids),
                    "temporal_span_minutes": round(g.temporal_span_seconds / 60, 1),
                    "correlation_type": g.correlation_type,
                    "recommended_action": g.recommended_action,
                }
                for g in result.groups
            ]

            return 200, {
                "status": "SUCCESS",
                "input_count": len(incidents),
                "groups": groups_out,
                "standalone_count": len(result.standalone_incidents),
                "suppressed_count": result.suppressed_count,
                "processing_ms": result.processing_ms,
                "summary": engine.get_correlation_summary_text(incidents)
                           if hasattr(engine, "get_correlation_summary_text") else
                           f"{len(result.groups)} grup korelasi ditemukan",
            }

        except Exception as e:
            logger.error("[EventCorrelation] API error: %s", e)
            return 500, {"error": "CORRELATION_ERROR", "detail": str(e)}
