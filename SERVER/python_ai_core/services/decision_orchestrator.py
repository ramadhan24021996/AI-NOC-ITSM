import json
import logging
import os
from datetime import datetime, timezone
from typing import Dict, Any, List
from schemas.decision_schema import (
    DecisionPackageSchema,
    AlternativeHypothesis,
    EvidenceDetail,
    RecommendedAction,
    RiskAssessment
)

logger = logging.getLogger("DECISION_ORCHESTRATOR")

class DecisionOrchestrator:
    def __init__(self):
        self.system_prompt = self._load_prompt()

    def _load_prompt(self) -> str:
        possible_paths = [
            os.path.join(os.path.dirname(__file__), "..", "..", "DOCUMENTATION", "prompts", "decision_orchestrator.md"),
            os.path.join(os.path.dirname(__file__), "..", "DOCUMENTATION", "prompts", "decision_orchestrator.md"),
            os.path.join(os.path.dirname(__file__), "DOCUMENTATION", "prompts", "decision_orchestrator.md"),
            "/app/DOCUMENTATION/prompts/decision_orchestrator.md",
            "/home/it-itsm/AI/incident-analysis/DOCUMENTATION/prompts/decision_orchestrator.md"
        ]
        for path in possible_paths:
            abspath = os.path.abspath(path)
            if os.path.exists(abspath):
                try:
                    with open(abspath, "r") as f:
                        return f.read()
                except Exception as e:
                    logger.warning(f"Failed reading prompt at {abspath}: {e}")
        return "You are the Enterprise Incident Commander and HITL Governance Engine. Output strict JSON."

    async def generate_decision_package(
        self,
        router,
        severity_score: int,
        incident_details: Dict[str, Any],
        historical_context: list,
        evidence_pkg: Any,
        causal_dag: Dict[str, Any],
        critic_res: Dict[str, Any],
        consensus_verdict: Dict[str, Any]
    ) -> DecisionPackageSchema:
        """
        Executes the Sprint R Decision Orchestrator prompt via the LLM Router.
        Provides Deterministic Real-Time Fast-Path (<50ms) for L1/L2 network outages
        and graceful fail-closed degradation if LLM cloud trips circuit breakers.
        """
        layer_str = str(incident_details.get("layer") or incident_details.get("osi_layer") or "").upper()
        is_realtime_network_outage = layer_str in ["L1", "L2", "L1_PHYSICAL", "L2_DATALINK"] or "LINK_DOWN" in str(incident_details).upper()
        critic_blocks = bool(
            (critic_res or {}).get("force_hitl")
            or (critic_res or {}).get("requires_hitl")
        )
        sev_upper = str(incident_details.get("severity", "HIGH")).upper()

        if is_realtime_network_outage and not critic_blocks and sev_upper not in ("CRITICAL", "HIGH"):
            logger.info(f"[DECISION ORCHESTRATOR] ⚡ Fast-Path: Bypassing LLM cloud latency for {layer_str} network incident.")
            return self._build_deterministic_decision_package(
                incident_details, historical_context, evidence_pkg, causal_dag, critic_res, consensus_verdict,
                fail_closed=False,
            )

        from ai_supervisor import execute_validated_llm

        # Build the dynamic payload
        payload = {
            "incident": incident_details,
            "historical_knowledge": historical_context,
            "evidence": evidence_pkg.to_dict() if hasattr(evidence_pkg, "to_dict") else str(evidence_pkg),
            "causal_graph": causal_dag,
            "critic_feedback": critic_res,
            "consensus_verdict": consensus_verdict
        }

        prompt = (
            f"{self.system_prompt}\n\n"
            f"--- CURRENT INCIDENT CONTEXT ---\n"
            f"{json.dumps(payload, indent=2, default=str)}\n\n"
            f"Generate the final Decision Package JSON now."
        )

        logger.info(f"Generating Enterprise Decision Package for incident {incident_details.get('incident_id')}...")

        try:
            # execute_validated_llm will enforce the output to match DecisionPackageSchema perfectly
            decision_package = await execute_validated_llm(
                router=router,
                severity_score=severity_score,
                prompt=prompt,
                schema_class=DecisionPackageSchema,
                max_attempts=3
            )
            if critic_blocks or sev_upper == "CRITICAL":
                decision_package.automation_allowed = False
                decision_package.requires_human = True
                decision_package.approval_level = "HITL_REQUIRED"
                decision_package.policy_result = "FORCE_HITL"
            return decision_package
        except Exception as e:
            logger.warning(
                f"[DECISION ORCHESTRATOR] LLM generation failed or timed out ({e}). "
                f"Falling back to FAIL-CLOSED HITL decision package."
            )
            return self._build_deterministic_decision_package(
                incident_details, historical_context, evidence_pkg, causal_dag, critic_res, consensus_verdict,
                fail_closed=True,
                failure_reason=str(e),
            )

    def _build_deterministic_decision_package(
        self,
        incident_details: Dict[str, Any],
        historical_context: list,
        evidence_pkg: Any,
        causal_dag: Dict[str, Any],
        critic_res: Dict[str, Any],
        consensus_verdict: Dict[str, Any],
        fail_closed: bool = True,
        failure_reason: str = "",
    ) -> DecisionPackageSchema:
        """Deterministic Decision Package builder: enforces FAIL-CLOSED HITL when LLM fails or Critic/severity requires oversight."""
        _ = (historical_context, evidence_pkg, causal_dag)
        critic_res = critic_res or {}
        consensus_verdict = consensus_verdict or {}

        inc_id = str(incident_details.get("incident_id", "0"))
        host = str(incident_details.get("hostname") or incident_details.get("pc_name") or incident_details.get("target_node") or "node-unknown")
        site = str(incident_details.get("site") or incident_details.get("site_id") or "default-site")
        sev = str(incident_details.get("severity", "HIGH")).upper()
        layer = str(incident_details.get("layer") or incident_details.get("osi_layer") or "L1").upper()
        root_cause = str(
            incident_details.get("root_cause")
            or consensus_verdict.get("root_cause")
            or ("LLM reasoning unavailable — manual root-cause confirmation required" if fail_closed else f"Physical / Datalink severance detected on {host}")
        )

        critic_forces_hitl = bool(critic_res.get("force_hitl") or critic_res.get("requires_hitl"))
        must_hitl = bool(fail_closed or critic_forces_hitl or sev in ("HIGH", "CRITICAL"))
        now_iso = datetime.now(timezone.utc).isoformat()

        evidence_item = EvidenceDetail(
            description=f"Deterministic causal evaluation for {layer} layer" + (f" (fallback reason: {failure_reason})" if failure_reason else ""),
            source="CausalReasoningEngine",
            timestamp=now_iso,
            confidence=0.45 if must_hitl else 0.90,
            reliability="MEDIUM" if must_hitl else "HIGH",
            freshness="LIVE",
            weight=1.0
        )

        proposed_action = str(
            critic_res.get("recommended_action")
            or consensus_verdict.get("recommended_action")
            or incident_details.get("recommended_action")
            or ("MANUAL_INVESTIGATION_REQUIRED" if fail_closed else "RESET_NETWORK_INTERFACE")
        )

        rec_action = RecommendedAction(
            action=proposed_action,
            reason="Fail-closed safety fallback requiring human review" if must_hitl else f"Fast-path deterministic playbook for {layer} network infrastructure event",
            expected_result=f"Restore verified service state on {host}",
            risk="HIGH" if must_hitl else "LOW",
            rollback_available=True,
            automation_allowed=not must_hitl,
            requires_hitl=must_hitl,
        )

        risk_assess = RiskAssessment(
            operational="HIGH" if must_hitl else "LOW",
            security="MEDIUM" if must_hitl else "LOW",
            availability="HIGH" if must_hitl else "MEDIUM",
            compliance="MEDIUM" if must_hitl else "LOW",
            overall="HIGH" if must_hitl else "LOW",
        )

        return DecisionPackageSchema(
            incident_id=inc_id,
            hostname=host,
            site=site,
            severity=sev,
            osi_layer=layer,
            root_cause=root_cause,
            confidence=0.45 if must_hitl else 0.90,
            summary=(
                f"Fail-closed HITL decision package generated for {layer} on {host} due to LLM fallback/risk policy."
                if must_hitl
                else f"Fast-path deterministic decision formulated for low-risk {layer} on {host}."
            ),
            alternative_hypotheses=[
                AlternativeHypothesis(
                    hypothesis=f"Manual triage needed to confirm underlying fault on {host}" if must_hitl else f"Transient transceiver or physical link drop on {host}",
                    confidence=0.50 if must_hitl else 0.85,
                    evidence=[f"Incident telemetry on {host}"],
                    counter_evidence=[],
                    accept_reason="Conservative safety classification" if must_hitl else "Matched physical layer telemetry threshold",
                    reject_reason=""
                )
            ],
            critical_evidence=[evidence_item],
            supporting_evidence=[],
            counter_evidence=[],
            missing_evidence=["Primary LLM validation incomplete"] if fail_closed else [],
            timeline=[f"{now_iso}: Anomaly detected", f"{now_iso}: {'Fail-closed HITL package created' if must_hitl else 'Fast-path decision formulated'}"],
            dependency_chain=[host],
            blast_radius={"nodes": 1, "services": [layer], "estimated_impact_pct": 5.0},
            business_impact={"tier": "TIER_1" if must_hitl else "TIER_2", "sla_impact": must_hitl},
            risk_assessment=risk_assess,
            recommended_action=[rec_action],
            rollback_plan=["REVERT_INTERFACE_STATE"] if not must_hitl else ["MANUAL_ROLLBACK_VERIFICATION"],
            verification_plan=["PING_DEVICE_ENDPOINT", "CHECK_INTERFACE_OPERSTATE"],
            knowledge_used=["KB-SOP-NETWORK-FASTPATH"] if not fail_closed else [],
            decision_trace=["FAIL_CLOSED_HITL_FALLBACK"] if must_hitl else ["DETERMINISTIC_FAST_PATH_L1_L2"],
            policy_result="FORCE_HITL" if must_hitl else "ALLOW_FASTPATH",
            automation_allowed=not must_hitl,
            requires_human=must_hitl,
            approval_level="HITL_REQUIRED" if must_hitl else "AUTOMATED",
        )

def get_decision_orchestrator():
    return DecisionOrchestrator()
