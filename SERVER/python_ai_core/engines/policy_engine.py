import logging
import json
import ast
import math
import os
from typing import Optional, Tuple, Dict, Any

logger = logging.getLogger("POLICY_ENGINE")

FORBIDDEN_POLICY_IDENTIFIERS = {
    "__class__", "__import__", "__bases__", "__subclasses__",
    "__builtins__", "__globals__", "__code__", "__reduce__"
}

_MAX_POLICY_EXPR_LEN = 512
_MAX_POLICY_AST_DEPTH = 12


def _measure_ast_depth(node: ast.AST, depth: int = 0) -> int:
    if depth > _MAX_POLICY_AST_DEPTH:
        return depth
    children = list(ast.iter_child_nodes(node))
    if not children:
        return depth
    return max(_measure_ast_depth(child, depth + 1) for child in children)


def safe_eval_policy_condition(expr: str, context: Dict[str, Any]) -> bool:
    """[WS-6 / S-01] Bounded safe AST expression evaluator for policy engine without eval()."""
    if not expr or not isinstance(expr, str):
        return False
    if len(expr) > _MAX_POLICY_EXPR_LEN:
        raise ValueError("Policy expression exceeds maximum allowed length")
    for forbidden in FORBIDDEN_POLICY_IDENTIFIERS:
        if forbidden in expr:
            raise ValueError(f"Forbidden token in policy expression: {forbidden}")

    tree = ast.parse(expr, mode='eval')
    if _measure_ast_depth(tree) > _MAX_POLICY_AST_DEPTH:
        raise ValueError("Policy expression exceeds maximum allowed AST depth")

    def _eval_node(node):
        if isinstance(node, ast.Expression):
            return _eval_node(node.body)
        elif isinstance(node, ast.Constant):
            return node.value
        elif isinstance(node, ast.Name):
            if node.id in ("True", "true"):
                return True
            if node.id in ("False", "false"):
                return False
            if node.id in ("None", "null"):
                return None
            if node.id in context:
                return context[node.id]
            raise ValueError(f"Unknown variable in policy: {node.id}")
        elif isinstance(node, ast.UnaryOp):
            if isinstance(node.op, ast.Not):
                return not _eval_node(node.operand)
            if isinstance(node.op, ast.USub):
                return -_eval_node(node.operand)
            if isinstance(node.op, ast.UAdd):
                return +_eval_node(node.operand)
        elif isinstance(node, ast.BoolOp):
            if isinstance(node.op, ast.And):
                return all(_eval_node(val) for val in node.values)
            elif isinstance(node.op, ast.Or):
                return any(_eval_node(val) for val in node.values)
        elif isinstance(node, ast.Compare):
            left = _eval_node(node.left)
            for op, comparator in zip(node.ops, node.comparators):
                right = _eval_node(comparator)
                if isinstance(op, ast.Eq) and not (left == right):
                    return False
                elif isinstance(op, ast.NotEq) and not (left != right):
                    return False
                elif isinstance(op, ast.Lt) and not (left < right):
                    return False
                elif isinstance(op, ast.LtE) and not (left <= right):
                    return False
                elif isinstance(op, ast.Gt) and not (left > right):
                    return False
                elif isinstance(op, ast.GtE) and not (left >= right):
                    return False
                elif isinstance(op, ast.In) and not (left in right):
                    return False
                elif isinstance(op, ast.NotIn) and not (left not in right):
                    return False
                left = right
            return True
        raise ValueError(f"Unsupported AST node in policy expression: {type(node).__name__}")

    return bool(_eval_node(tree))


def _safe_int_id(val: Any) -> Optional[int]:
    if val is None or isinstance(val, bool):
        return None
    if isinstance(val, int):
        return val
    s = str(val).strip()
    if s.isdigit() or (s.startswith("-") and s[1:].isdigit()):
        try:
            return int(s)
        except Exception:
            return None
    return None


def _is_destructive_action(action_type: str) -> Optional[str]:
    if not action_type:
        return None
    try:
        from shared.command_guard import find_dangerous_command_pattern
    except ImportError:
        from SERVER.python_ai_core.shared.command_guard import find_dangerous_command_pattern
    matched = find_dangerous_command_pattern(action_type)
    if matched:
        return matched
    upper = action_type.upper()
    for kw in ("DROP_", "DELETE_", "WIPE_", "FORMAT_", "SHUTDOWN", "REBOOT", "ISOLATE", "FIREWALL"):
        if kw in upper:
            return kw
    return None

class PolicyEngine:
    """
    Hardened Policy Engine for NOC IT AI v3.0.
    Enforces dynamic OPA-style governance rules, policy versioning,
    database-backed invariant inputs, and audit trails.
    """

    def __init__(self):
        logger.info("Initializing Hardened OPA Governance Policy Engine.")

    def evaluate_policy(
        self,
        conn,
        confidence: Optional[float],
        risk: Optional[str],
        severity: Optional[str],
        action_type: str = "",
        incident_id: Optional[Any] = None,
        trust_score: Optional[float] = None,
        blast_radius: Optional[int] = None,
        site_criticality: Optional[str] = None,
        agent_name: Optional[str] = None
    ) -> str:
        """
        Evaluates the active governance policy ruleset in order of priority.
        Fail-closed defaults apply when DB parameters or agent trust records are missing.
        Returns policy effect: "FORCE_HITL", "REQUIRE_APPROVAL", "AUTO_EXECUTE", etc.
        """
        # 1. Normalize confidence score to 0..1 range safely
        try:
            conf_val = float(confidence if confidence is not None else 0.0)
        except (TypeError, ValueError):
            conf_val = 0.0
        if not math.isfinite(conf_val) or conf_val < 0.0:
            conf_val = 0.0
        if conf_val > 1.0:
            conf_val = conf_val / 100.0
        conf_val = min(1.0, conf_val)

        safe_inc_id = _safe_int_id(incident_id)
        safe_action = str(action_type or "")

        # 2. Kill Switch: Emergency abort for full autonomous mode
        if os.getenv("AI_ENABLE_AUTONOMOUS", "true").lower() == "false":
            logger.warning("KILL SWITCH ACTIVATED: AI_ENABLE_AUTONOMOUS=false. Forcing HITL.")
            return "FORCE_HITL"

        # 3. Hard destructive command guardrail check (never allow auto-execution)
        destructive_hit = _is_destructive_action(safe_action)
        if destructive_hit:
            logger.warning(
                "BLOCKED DESTRUCTIVE ACTION in PolicyEngine ('%s' matched '%s'). Forcing HITL.",
                safe_action[:120], destructive_hit,
            )

        # 4. Retrieve missing inputs from database if connection is available
        db_trust_score = trust_score
        db_blast_radius = blast_radius
        db_site_criticality = site_criticality
        pc_name = None
        site_id = None
        db_severity = severity
        spoof_detected = False

        if conn:
            try:
                with conn.cursor() as cur:
                    # A. Fetch incident properties when numeric incident_id is available
                    if safe_inc_id is not None:
                        cur.execute(
                            "SELECT pc_name, site_id, severity FROM fleet_incidents WHERE incident_id = %s",
                            (safe_inc_id,)
                        )
                        inc_row = cur.fetchone()
                        if inc_row:
                            pc_name, site_id, db_severity = inc_row
                            if not severity:
                                severity = db_severity

                    # B. Fetch trust score + spoof flag (check even if caller omitted trust_score, or check target spoof)
                    lookup_agent = pc_name or agent_name
                    if lookup_agent:
                        cur.execute(
                            """
                            SELECT trust_score, COALESCE(spoof_detection_flag, FALSE),
                                   COALESCE(telemetry_integrity_score, 100.0)
                            FROM agent_trust_scores WHERE agent_name = %s
                            """,
                            (lookup_agent,)
                        )
                        ts_row = cur.fetchone()
                        if not ts_row and agent_name and pc_name and agent_name != pc_name:
                            cur.execute(
                                """
                                SELECT trust_score, COALESCE(spoof_detection_flag, FALSE),
                                       COALESCE(telemetry_integrity_score, 100.0)
                                FROM agent_trust_scores WHERE agent_name = %s
                                """,
                                (agent_name,)
                            )
                            ts_row = cur.fetchone()
                        if ts_row:
                            raw_ts, spoof_flag, integ_score = float(ts_row[0]), bool(ts_row[1]), float(ts_row[2])
                            if spoof_flag or integ_score < 60.0:
                                spoof_detected = True
                                db_trust_score = 0.0
                            elif db_trust_score is None:
                                db_trust_score = raw_ts

                    # C. Fetch blast_radius from incident raw_data if numeric incident_id is available
                    if db_blast_radius is None and safe_inc_id is not None:
                        cur.execute(
                            "SELECT raw_data FROM incidents WHERE incident_id = %s",
                            (safe_inc_id,)
                        )
                        raw_row = cur.fetchone()
                        if raw_row and raw_row[0]:
                            raw_data = raw_row[0]
                            if isinstance(raw_data, str):
                                try:
                                    raw_data = json.loads(raw_data)
                                except Exception:
                                    raw_data = {}
                            if isinstance(raw_data, dict):
                                db_blast_radius = (
                                    raw_data.get("blast_radius") or
                                    raw_data.get("metadata", {}).get("blast_radius")
                                )

                    # D. Fetch site criticality if not passed
                    if db_site_criticality is None and site_id:
                        cur.execute(
                            "SELECT criticality FROM fleet_sites WHERE site_id = %s",
                            (site_id,)
                        )
                        site_row = cur.fetchone()
                        db_site_criticality = site_row[0] if site_row else "HIGH"

            except Exception as db_err:
                logger.warning(f"Error querying policy parameters from DB (rolling back): {db_err}")
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Policy rollback skipped", exc_info=True)

        # Fail-closed fallbacks: unregistered/unknown agents or DB failures must NEVER default to trust=100.0
        eval_trust_score = float(db_trust_score) if db_trust_score is not None else 0.0
        if spoof_detected:
            eval_trust_score = 0.0
        eval_blast_radius = int(db_blast_radius) if db_blast_radius is not None else 1
        eval_site_criticality = str(db_site_criticality).upper() if db_site_criticality else "HIGH"
        eval_severity = str(severity or db_severity or "HIGH").upper()
        eval_risk = str(risk or "HIGH").upper()

        # Build context object for rule evaluation
        context = {
            "confidence": conf_val,
            "risk_str": eval_risk,
            "severity": eval_severity,
            "trust_score": eval_trust_score,
            "blast_radius": eval_blast_radius,
            "site_criticality": eval_site_criticality,
            "action_type": safe_action,
            "spoof_detected": spoof_detected,
            "incident_id_raw": str(incident_id) if incident_id is not None else None,
            # Backwards compatibility and numeric mapping
            "LOW": 1,
            "MEDIUM": 2,
            "HIGH": 3,
            "CRITICAL": 4,
            "risk": {"LOW": 1, "MEDIUM": 2, "HIGH": 3, "CRITICAL": 4}.get(eval_risk, 3),
            "severity_val": {"LOW": 1, "MEDIUM": 2, "HIGH": 3, "CRITICAL": 4}.get(eval_severity, 3),
        }

        logger.info(f"Policy evaluation context: {context}")

        matched_rule = "None"
        effect = "REQUIRE_APPROVAL"  # default fallback
        policy_version = 0

        # Try to load rules from active version (Versioning Model)
        rules = []
        if conn:
            try:
                with conn.cursor() as cur:
                    cur.execute(
                        "SELECT version, rules_json FROM policy_versions WHERE is_active = TRUE LIMIT 1"
                    )
                    row = cur.fetchone()
                    if row:
                        policy_version = row[0]
                        rules_data = row[1]
                        if isinstance(rules_data, str):
                            rules_data = json.loads(rules_data)
                        rules = rules_data.get("rules", [])
                        rules = sorted(rules, key=lambda x: x.get("priority", 0), reverse=True)
            except Exception as e:
                logger.warning(f"Failed to fetch active ruleset version: {e}")
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug('_ = None suppressed')

        # Fallback to legacy opa_policy_rules table if active version table is empty or failed
        if not rules and conn:
            try:
                with conn.cursor() as cur:
                    cur.execute(
                        "SELECT rule_name, condition_expr, effect FROM opa_policy_rules ORDER BY priority DESC"
                    )
                    legacy_rows = cur.fetchall()
                    for r_name, expr, eff in legacy_rows:
                        rules.append({
                            "name": r_name,
                            "condition": expr,
                            "effect": eff
                        })
            except Exception as e:
                logger.warning(f"Failed to fetch legacy policy rules: {e}")
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug('_ = None suppressed')

        # Evaluate security invariants BEFORE trusting permissive policy rules
        if destructive_hit:
            matched_rule = f"SecurityInvariant:DestructiveAction({destructive_hit})"
            effect = "FORCE_HITL"
        elif spoof_detected:
            matched_rule = "SecurityInvariant:SpoofOrLowIntegrityAgent"
            effect = "FORCE_HITL"
        else:
            # Evaluate OPA/DB rules
            matched = False
            for r in rules:
                r_name = r.get("name")
                expr = r.get("condition")
                eff = r.get("effect")
                try:
                    result = safe_eval_policy_condition(expr, context)
                    if result:
                        matched_rule = r_name
                        effect = eff
                        matched = True
                        logger.info(f"Rule matched: '{r_name}' -> Effect: {effect}")
                        break
                except Exception as eval_err:
                    logger.error(f"Error evaluating rule condition '{expr}': {eval_err}")

            # If no rule matched, execute deterministic fallback logic
            if not matched:
                effect = self._fallback_evaluate(
                    conf_val, eval_risk, eval_severity, eval_trust_score, eval_blast_radius, action_type=safe_action
                )
                matched_rule = "System fallback logic"

        # Calculate rules signature hash for perfect replay
        import hashlib
        rules_str = json.dumps(rules, sort_keys=True)
        signature_hash = hashlib.sha256(rules_str.encode()).hexdigest()
        policy_snapshot_id = f"PSNP-v{policy_version}-{signature_hash[:16]}"

        # Log policy evaluation event to audit trail (Audit Trail Model)
        if conn:
            try:
                with conn.cursor() as cur:
                    cur.execute(
                        "SELECT id FROM policy_snapshots WHERE policy_snapshot_id = %s",
                        (policy_snapshot_id,)
                    )
                    if not cur.fetchone():
                        cur.execute(
                            """
                            INSERT INTO policy_snapshots (policy_snapshot_id, policy_version, policy_content, signature_hash, created_at)
                            VALUES (%s, %s, %s, %s, NOW())
                            """,
                            (policy_snapshot_id, policy_version, rules_str, signature_hash)
                        )

                    if safe_inc_id is not None:
                        cur.execute(
                            "UPDATE incidents SET policy_snapshot_id = %s WHERE incident_id = %s",
                            (policy_snapshot_id, safe_inc_id)
                        )
                        cur.execute(
                            "UPDATE fleet_incidents SET policy_snapshot_id = %s WHERE incident_id = %s",
                            (policy_snapshot_id, safe_inc_id)
                        )

                    cur.execute(
                        """
                        INSERT INTO policy_audit_trail
                            (incident_id, policy_version, input_context, matched_rule, effect, evaluated_at)
                        VALUES (%s, %s, %s, %s, %s, NOW())
                        """,
                        (safe_inc_id, policy_version, json.dumps(context), matched_rule, effect)
                    )
                    cur.execute(
                        """
                        INSERT INTO security_events (rule_name, event_type, payload)
                        VALUES (%s, %s, %s)
                        """,
                        (matched_rule, "POLICY_EVALUATED", json.dumps({"context": context, "effect": effect, "incident_id": incident_id, "policy_snapshot_id": policy_snapshot_id}))
                    )
                    conn.commit()
            except Exception as log_err:
                logger.error(f"Failed to persist policy audit logs: {log_err}")
                try:
                    conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug('_ = None suppressed')

        return effect

    def _fallback_evaluate(
        self,
        confidence: float,
        risk: str,
        severity: str,
        trust_score: float = 0.0,
        blast_radius: int = 1,
        action_type: str = ""
    ) -> str:
        """
        Fallback safety guardrail using deterministic HITL Matrix (fail-closed defaults).
        """
        if _is_destructive_action(action_type):
            return "FORCE_HITL"

        # Rule 1: Any CRITICAL severity incident ALWAYS requires HITL.
        if severity == "CRITICAL":
            return "FORCE_HITL"

        # Rule 2: Any action deemed HIGH/CRITICAL risk ALWAYS requires HITL.
        if risk in ("HIGH", "CRITICAL"):
            return "FORCE_HITL"

        # Rule 3: Actions affecting more than 3 devices (Blast Radius) require HITL.
        if blast_radius > 3:
            return "FORCE_HITL"

        # Rule 4: Untrusted agents (trust_score < 70) cannot perform autonomous actions.
        if trust_score < 70.0:
            return "FORCE_HITL"

        # Rule 5: Medium risk requires high confidence (>=85%) to auto-execute.
        if risk == "MEDIUM":
            if confidence >= 0.85:
                return "AUTO_EXECUTE"
            return "REQUIRE_APPROVAL"

        # Rule 6: Low risk auto-executes if confidence is acceptable (>=70%).
        if risk == "LOW":
            if confidence >= 0.70:
                return "AUTO_EXECUTE"
            return "REQUIRE_APPROVAL"

        return "REQUIRE_APPROVAL"

def get_policy_engine():
    return PolicyEngine()
