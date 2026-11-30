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
    from shared.command_guard import find_dangerous_command_pattern
    matched = find_dangerous_command_pattern(action_type)
    if matched:
        return matched
    upper = action_type.upper()
    for kw in ("DROP_", "DELETE_", "WIPE_", "FORMAT_", "SHUTDOWN", "REBOOT", "ISOLATE", "FIREWALL"):
        if kw in upper:
            return kw
    return None


class PolicyFallbackMixin:
    """Provides offline fallback rule evaluation when PostgreSQL is unavailable."""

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
