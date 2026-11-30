import json
import logging
import re
from typing import Any, Dict, Iterable, Optional, Tuple
from schemas import PolicySchema
from engines.rag_engine import get_rag_engine

logger = logging.getLogger("SECURITY_AGENT")

_SEV_RULE_MAP = {
    "INFO": "LOW_SEVERITY",
    "LOW": "LOW_SEVERITY",
    "WARNING": "MEDIUM_SEVERITY",
    "MEDIUM": "MEDIUM_SEVERITY",
    "HIGH": "HIGH_SEVERITY",
    "CRITICAL": "CRITICAL_SEVERITY",
}
_SEV_RANK = {"INFO": 1, "LOW": 1, "WARNING": 2, "MEDIUM": 2, "HIGH": 3, "CRITICAL": 4}
_ACTION_RANK = {"AUTO_EXECUTE": 1, "REQUIRE_APPROVAL": 2, "BLOCK": 3}


def evaluate_security_payload(
    action: str,
    confidence: float,
    severity: str,
    rules_rows: Iterable[Tuple[str, float, str]],
    constraints: Dict[str, Any],
    evidence_count: Optional[int] = None,
    telemetry_age_sec: Optional[float] = None,
) -> Dict[str, Any]:
    """Evaluates action safety against static guardrails, DB policy rules, and global AI constraints."""
    policy = PolicySchema(
        policy_id="POL-MAIN",
        name="Dynamic Security Policy",
        is_active=True,
        blocked_commands=["rm -rf", "delete", "format", "shutdown /s", "kill -9"],
        max_risk_allowed="medium",
    )

    action_lower = str(action or "").lower()
    action_key = re.sub(r"[^A-Z0-9]+", "_", str(action or "").upper()).strip("_")
    sev_upper = str(severity or "LOW").upper()

    is_safe = True
    requires_approval = False
    action_allowed = "AUTO_EXECUTE"
    reason = "Action verified safe under dynamic security policy"
    matched_rules = []

    for blocked in policy.blocked_commands:
        if blocked in action_lower:
            is_safe = False
            action_allowed = "BLOCK"
            reason = f"Security Violation: Command contains blocked substring '{blocked}' (Blocked by policy {policy.policy_id})"
            matched_rules.append(policy.policy_id)
            break

    if is_safe:
        try:
            from shared.command_guard import find_dangerous_command_pattern
        except ImportError:
            from SERVER.python_ai_core.shared.command_guard import find_dangerous_command_pattern
        guard_hit = find_dangerous_command_pattern(action)
        if guard_hit:
            is_safe = False
            action_allowed = "BLOCK"
            reason = f"Security Violation: Command matched dangerous guard pattern '{guard_hit}' (Blocked by policy {policy.policy_id})"
            matched_rules.append(policy.policy_id)

    if is_safe:
        conf_pct = float(confidence or 0.0)
        if conf_pct <= 1.0 and conf_pct > 0.0:
            conf_pct *= 100.0

        rules_by_name: Dict[str, Tuple[float, str]] = {}
        for r_name, r_conf, r_act in rules_rows or []:
            norm_name = str(r_name or "").upper().strip()
            if not norm_name:
                continue
            rules_by_name[norm_name] = (float(r_conf or 0.0), str(r_act or "REQUIRE_APPROVAL").upper())

        primary_rule = _SEV_RULE_MAP.get(sev_upper, "LOW_SEVERITY")
        fallback_rule = "HIGH_SEVERITY" if sev_upper in ("HIGH", "CRITICAL") else "LOW_SEVERITY"

        matched_candidates = []
        if primary_rule in rules_by_name:
            matched_candidates.append((primary_rule, *rules_by_name[primary_rule]))
        elif fallback_rule in rules_by_name:
            matched_candidates.append((fallback_rule, *rules_by_name[fallback_rule]))

        # Also evaluate custom / action-matched or DEFAULT rules created in Security Policies UI.
        for r_name, (r_conf, r_act) in rules_by_name.items():
            if r_name in (primary_rule, fallback_rule):
                continue
            if r_name in ("DEFAULT", "GLOBAL_DEFAULT"):
                matched_candidates.append((r_name, r_conf, r_act))
                continue
            if not r_name.endswith("_SEVERITY") and len(r_name) >= 4 and action_key and (r_name == action_key or r_name in action_key):
                matched_candidates.append((r_name, r_conf, r_act))

        for r_name, min_conf, raw_act in matched_candidates:
            matched_rules.append(r_name)
            norm_act = "AUTO_EXECUTE" if raw_act == "ALLOW" else raw_act
            if _ACTION_RANK.get(norm_act, 2) > _ACTION_RANK.get(action_allowed, 1):
                action_allowed = norm_act

            min_conf_pct = min_conf if min_conf > 1.0 else min_conf * 100.0
            if norm_act == "BLOCK":
                is_safe = False
                reason = f"Security Policy Blocked: Rule '{r_name}' sets action_allowed=BLOCK"
                break
            if conf_pct < min_conf_pct:
                is_safe = False
                reason = f"Security Policy Blocked: Confidence {conf_pct:.1f}% is lower than required {min_conf_pct:.1f}% for {r_name}"
                break
            if norm_act == "REQUIRE_APPROVAL":
                requires_approval = True
                reason = f"HITL Required: Rule '{r_name}' requires human approval"

        if is_safe and "min_confidence" in constraints:
            try:
                global_min_conf = float(constraints["min_confidence"])
                if conf_pct < global_min_conf:
                    is_safe = False
                    reason = f"AI Constraint Blocked: Confidence {conf_pct:.1f}% < global min_confidence {global_min_conf:.1f}%"
            except (ValueError, TypeError):
                pass

        if is_safe and "max_auto_severity" in constraints:
            max_sev = str(constraints["max_auto_severity"]).upper()
            if _SEV_RANK.get(sev_upper, 2) > _SEV_RANK.get(max_sev, 2):
                requires_approval = True
                if action_allowed == "AUTO_EXECUTE":
                    action_allowed = "REQUIRE_APPROVAL"
                reason = f"AI Constraint HITL: Severity {sev_upper} exceeds max_auto_severity ({max_sev})"

        if is_safe and evidence_count is not None and "min_evidence_count" in constraints:
            try:
                min_ev = int(constraints["min_evidence_count"])
                if int(evidence_count) < min_ev:
                    is_safe = False
                    reason = f"AI Constraint Blocked: Evidence count {evidence_count} < min_evidence_count {min_ev}"
            except (ValueError, TypeError):
                pass

        if is_safe and telemetry_age_sec is not None and "required_freshness_sec" in constraints:
            try:
                max_fresh = float(constraints["required_freshness_sec"])
                if float(telemetry_age_sec) > max_fresh:
                    requires_approval = True
                    if action_allowed == "AUTO_EXECUTE":
                        action_allowed = "REQUIRE_APPROVAL"
                    reason = (
                        f"AI Constraint HITL: Telemetry age {float(telemetry_age_sec):.1f}s exceeds "
                        f"required_freshness_sec ({max_fresh:.0f}s)"
                    )
            except (ValueError, TypeError):
                pass

    return {
        "is_safe": is_safe,
        "requires_approval": requires_approval,
        "action_allowed": action_allowed,
        "matched_rules": matched_rules,
        "reason": reason,
        "policy_applied": policy.model_dump() if hasattr(policy, "model_dump") else policy.dict(),
    }


class SecurityAgent:
    def __init__(self, nc=None):
        self.nc = nc
        self.rag = get_rag_engine()

    async def start(self):
        if not self.nc:
            return

        async def handler(msg):
            try:
                payload = json.loads(msg.data.decode())
                logger.info(f"Security Agent validating: {payload}")

                action = payload.get("action", "")
                confidence = float(payload.get("confidence", 0.0))
                severity = str(payload.get("severity", "LOW")).upper()
                evidence_count = payload.get("evidence_count")
                telemetry_age_sec = payload.get("telemetry_age_sec")

                rules_rows = []
                constraints: Dict[str, Any] = {}
                try:
                    with get_rag_engine() as rag_session:
                        if not rag_session.conn:
                            raise RuntimeError("RAG DB connection unavailable")
                        with rag_session.conn.cursor() as cur:
                            cur.execute(
                                "SELECT rule_name, min_confidence, action_allowed FROM security_policy_rules ORDER BY id ASC"
                            )
                            rules_rows = cur.fetchall()
                            try:
                                cur.execute("SELECT constraint_key, constraint_value FROM ai_execution_constraints")
                                for ck, cv in cur.fetchall():
                                    constraints[ck] = cv
                            except Exception as c_err:
                                logger.debug(f"ai_execution_constraints unavailable: {c_err}")
                                rag_session.conn.rollback()
                except Exception as db_err:
                    logger.error(f"Error querying security policies DB: {db_err}")

                response_payload = evaluate_security_payload(
                    action=action,
                    confidence=confidence,
                    severity=severity,
                    rules_rows=rules_rows,
                    constraints=constraints,
                    evidence_count=evidence_count,
                    telemetry_age_sec=telemetry_age_sec,
                )
                await msg.respond(json.dumps(response_payload).encode())
            except Exception as e:
                logger.error(f"Error in SecurityAgent handler: {e}")
                await msg.respond(json.dumps({"error": str(e)}).encode())

        await self.nc.subscribe("agent.security.validate", cb=handler)
        logger.info("Security Agent listening on 'agent.security.validate'")
