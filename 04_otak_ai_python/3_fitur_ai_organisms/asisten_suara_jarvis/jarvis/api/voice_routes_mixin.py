"""
REST GET/POST Endpoint Dispatch, Assurance, Session, Governance & Proactive Announcement Mixin.
"""
import dataclasses
import logging
import time
from urllib.parse import parse_qs, urlparse

from jarvis.api.voice_runtime_loader import get_proactive_announcer

logger = logging.getLogger("jarvis.api.voice_server")


class JarvisVoiceRoutesMixin:
    """Routing & handlers for governance, assurance, session & proactive announcement APIs."""

    def do_GET(self):
        if not self._verify_auth():
            return
        path = self.path.split("?")[0]
        routes = {
            "/jarvis/voice/config": self._handle_voice_config_get,
            "/jarvis/health": self._handle_health,
            "/jarvis/voice/health": self._handle_voice_health,
            "/jarvis/voice/duplex": self._handle_voice_duplex_ws,
            "/jarvis/reliability/health": self._handle_reliability_health,
            "/jarvis/governance/gates": self._handle_governance_gates,
            "/jarvis/assurance/adversarial_audit": self._handle_assurance_adversarial_audit,
            "/jarvis/assurance/v42_audit": self._handle_assurance_v42_audit,
            "/jarvis/assurance/slo": self._handle_assurance_slo,
            "/jarvis/session/causal_evidence": self._handle_session_causal_evidence,
            "/jarvis/session/remediation_recommendation": self._handle_session_remediation_recommendation,
            "/jarvis/session/historical_outcome": self._handle_session_historical_outcome,
            "/jarvis/session/memory_snapshot": self._handle_session_memory_snapshot,
            "/jarvis/proactive/voice_replay": self._handle_proactive_voice_replay,
        }
        handler = routes.get(path)
        if handler:
            handler()
        else:
            self._send_json(404, {"error": "Not found", "path": path})

    def do_POST(self):
        if not self._verify_auth():
            return
        path = self.path.split("?")[0]
        routes = {
            "/jarvis/voice/query": self._handle_voice_query,
            "/jarvis/voice/config": self._handle_voice_config_post,
            "/jarvis/proactive/announce": self._handle_proactive_announce,
            "/jarvis/proactive/delivery_ack": self._handle_proactive_delivery_ack,
            "/jarvis/workflow/simulate": self._handle_workflow_simulate,
        }
        handler = routes.get(path)
        if handler:
            handler()
        else:
            self._send_json(404, {"error": "Not found", "path": path})

    def _handle_voice_health(self):
        try:
            from jarvis.voice.voice_health import get_voice_health
            self._send_json(200, get_voice_health())
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Voice health check error: {e}")
            self._send_json(500, {"status": "error", "error": str(e)})

    def _handle_assurance_v42_audit(self):
        try:
            from jarvis.assurance.adversarial_validation_suite import get_expanded_adversarial_assurance_matrix_v42
            self._send_json(200, get_expanded_adversarial_assurance_matrix_v42().run_full_assurance_matrix_suite())
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] V4.2 Assurance audit error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_assurance_slo(self):
        try:
            from jarvis.assurance.adversarial_validation_suite import get_expanded_adversarial_assurance_matrix_v42
            matrix = get_expanded_adversarial_assurance_matrix_v42()
            slo_data = matrix.slo_engine.calculate_rolling_slo()
            slo_data["global_safety_state"] = matrix.global_safety.get_state_summary()
            self._send_json(200, slo_data)
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] SLO query error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_assurance_adversarial_audit(self):
        try:
            from jarvis.assurance.adversarial_validation_suite import get_adversarial_validation_suite_v41
            self._send_json(200, get_adversarial_validation_suite_v41().run_full_adversarial_certification_suite())
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Adversarial audit error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_governance_gates(self):
        try:
            from jarvis.workflow.workflow_governance_control_plane import get_workflow_governance_control_plane_v38
            is_killed, kill_reason = get_workflow_governance_control_plane_v38().kill_switch.is_active()
            self._send_json(200, {
                "version": "4.0.0",
                "architecture_type": "Outcome-Aware Governed Bounded Autonomous NOC Control Plane",
                "global_kill_switch_active": is_killed,
                "kill_switch_reason": kill_reason or "NONE",
                "ten_control_gates": {
                    "GATE-01_identity_and_voice_signature": "ACTIVE (SignedVoiceApprovalV40)",
                    "GATE-02_live_truth_verification": "ACTIVE (Live Telemetry Query)",
                    "GATE-03_evidence_sufficiency": "ACTIVE (EvidenceSufficiencyV36)",
                    "GATE-04_action_registry": "ACTIVE (ActionRegistryV40)",
                    "GATE-05_policy_and_dependency_radius": "ACTIVE (BlastRadiusEvaluator)",
                    "GATE-06_toctou_revalidation": "ACTIVE (TOCTOURevalidatorV40)",
                    "GATE-07_autonomy_budget_and_loop_protection": "ACTIVE (RULE-AUTO-007)",
                    "GATE-08_rollback_and_reversibility": "ACTIVE (Explicit Rollback Metadata)",
                    "GATE-09_signed_voice_readback_approval": "ACTIVE (Spoken Approval & Nonce)",
                    "GATE-10_toctou_execution_and_verification": "ACTIVE (PRECHECK->EXECUTE->VERIFY->JOURNAL)",
                },
            })
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Governance gates error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_reliability_health(self):
        try:
            from jarvis.reliability.llm_resilience_control_plane import get_llm_resilience_control_plane_v37
            self._send_json(200, get_llm_resilience_control_plane_v37().get_health_status())
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] LLM resilience status error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_workflow_simulate(self):
        try:
            body = self._read_body()
            device = body.get("device", "PC-STORE-01")
            action = body.get("action", "RESTART_AGENT")
            from jarvis.workflow.workflow_governance_control_plane import get_workflow_governance_control_plane_v38
            wf_cp = get_workflow_governance_control_plane_v38()
            wf_ir = wf_cp.compile_voice_query_to_workflow_ir("restart agent di PC-STORE-01", target_device=device, candidate_action=action)
            self._send_json(200, wf_cp.execute_governed_workflow(wf_ir.workflow_id, event_id=f"EVT-{int(time.time())}", operator_approved=False))
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Workflow simulation error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_session_causal_evidence(self):
        try:
            action = parse_qs(urlparse(self.path).query).get("action", ["RESTART_AGENT"])[0]
            from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
            self._send_json(200, dataclasses.asdict(get_multi_turn_memory_manager_v31().evaluate_causal_evidence_v36(action=action)))
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Causal evidence error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_session_remediation_recommendation(self):
        try:
            qs = parse_qs(urlparse(self.path).query)
            device, action = qs.get("device", ["PC-STORE-01"])[0], qs.get("action", ["RESTART_AGENT"])[0]
            from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
            self._send_json(200, dataclasses.asdict(get_multi_turn_memory_manager_v31().evaluate_remediation_learning_v35(candidate_action=action, device=device)))
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Remediation recommendation error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_session_historical_outcome(self):
        try:
            device = parse_qs(urlparse(self.path).query).get("device", ["PC-STORE-01"])[0]
            from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
            self._send_json(200, get_multi_turn_memory_manager_v31().analyze_incident_historical_outcome(device=device))
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Historical outcome error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_session_memory_snapshot(self):
        try:
            session_id = parse_qs(urlparse(self.path).query).get("session_id", ["default_session"])[0]
            from jarvis.session.multi_turn_session_memory import get_multi_turn_memory_manager_v31
            snapshot = get_multi_turn_memory_manager_v31().get_snapshot(session_id)
            if snapshot:
                self._send_json(200, dataclasses.asdict(snapshot))
            else:
                self._send_json(404, {"error": "Snapshot not found for session", "session_id": session_id})
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Memory snapshot error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_proactive_voice_replay(self):
        try:
            incident_id = parse_qs(urlparse(self.path).query).get("incident_id", ["INC-2026-0813-001"])[0]
            from jarvis.proactive.noc_voice_intelligence import get_voice_intelligence_engine_v22
            self._send_json(200, get_voice_intelligence_engine_v22().reconstruct_voice_timeline(incident_id))
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Voice replay error: {e}")
            self._send_json(500, {"error": str(e)})

    def _handle_voice_config_get(self):
        try:
            from jarvis.voice.voice_config_store import get_voice_config_store
            self._send_json(200, {"ok": True, "config": get_voice_config_store().get()})
        except Exception as e:
            logger.error("[JarvisVoiceServer] voice/config GET error: %s", e)
            self._send_json(500, {"ok": False, "error": str(e)})

    def _handle_voice_config_post(self):
        data = self._read_body()
        if not isinstance(data, dict):
            self._send_json(400, {"ok": False, "error": "Invalid payload"})
            return
        try:
            from jarvis.voice.voice_config_store import get_voice_config_store
            updated = get_voice_config_store().update(data)
            logger.info("[JarvisVoiceServer] Voice config updated: voice=%s persona=%s engine=%s",
                        updated.get("voice_name"), updated.get("active_persona"), updated.get("tts_engine"))
            self._send_json(200, {"ok": True, "config": updated})
        except Exception as e:
            logger.error("[JarvisVoiceServer] voice/config POST error: %s", e)
            self._send_json(500, {"ok": False, "error": str(e)})

    def _handle_proactive_delivery_ack(self):
        data = self._read_body()
        event_id = data.get("voice_event_id") or data.get("event_id", "")
        status = data.get("status", "DELIVERED")
        if not event_id:
            self._send_json(400, {"error": "Missing voice_event_id", "updated": False})
            return
        try:
            from jarvis.proactive.noc_voice_intelligence import get_voice_intelligence_engine_v22
            ok = get_voice_intelligence_engine_v22().update_voice_delivery(event_id, status)
            self._send_json(200, {"voice_event_id": event_id, "updated": ok, "status": status})
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Delivery ack error: {e}")
            self._send_json(500, {"error": str(e), "updated": False})

    def _handle_proactive_announce(self):
        t0 = time.time()
        event_dict = self._read_body()
        if not event_dict:
            self._send_json(400, {"error": "Empty body", "skipped": True})
            return
        announcer = get_proactive_announcer()
        if announcer is None:
            self._send_json(503, {"error": "ProactiveAnnouncer unavailable", "skipped": True, "skip_reason": "announcer_not_initialized"})
            return
        try:
            result = announcer.announce(event_dict)
        except Exception as e:
            logger.error(f"[JarvisVoiceServer] Proactive announce error: {e}")
            self._send_json(500, {"error": str(e), "skipped": True})
            return
        result["latency_ms"] = int((time.time() - t0) * 1000)
        if result.get("skipped"):
            logger.info(f"[JarvisVoiceServer] Proactive SKIP | type={event_dict.get('event_type')} | reason={result.get('skip_reason')}")
        else:
            logger.info(f"[JarvisVoiceServer] Proactive OK | type={event_dict.get('event_type')} | sev={event_dict.get('severity')} | {result['latency_ms']}ms")
        self._send_json(200, result)
