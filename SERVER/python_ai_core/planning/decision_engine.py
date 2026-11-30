"""
Enterprise Autonomous AI OS — Phase 4: Step 4.2
Decision Engine

Menentukan postur tindakan AI:
  ACT      → Eksekusi otomatis (confidence tinggi, risiko rendah, policy izinkan)
  LEARN    → Kirim ke learning queue untuk memperdalam pengetahuan dulu
  WAIT     → Tunda karena sistem sibuk atau resource habis
  ESCALATE → Human-in-the-Loop wajib

Wraps policy_engine.py dan goal_engine.py — tidak menggantikan mereka.
"""

import logging
import os
from enum import Enum
from typing import Dict, Any, Optional

logger = logging.getLogger("DECISION_ENGINE")


class DecisionSignal(str, Enum):
    ACT      = "ACT"
    LEARN    = "LEARN"
    WAIT     = "WAIT"
    ESCALATE = "ESCALATE"


class DecisionEngine:
    """
    Central decision hub that combines:
    - Policy Engine result
    - Goal Engine alignment score
    - Runtime resource availability
    - Trust score
    to emit a single DecisionSignal.
    """

    # Thresholds
    MIN_CONFIDENCE_AUTO  = 75.0   # Required for ACT
    MIN_ALIGNMENT_AUTO   = 0.6    # Required for ACT
    MIN_TRUST_AUTO       = 70.0   # Required for ACT
    RESOURCE_CPU_MAX     = 85.0   # Defer if CPU > this

    def __init__(self, db_conn=None):
        self._conn = db_conn

    @staticmethod
    def _normalize_conf_pct(confidence: Any) -> float:
        import math
        try:
            val = float(confidence if confidence is not None else 0.0)
        except (TypeError, ValueError):
            return 0.0
        if not math.isfinite(val) or val < 0.0:
            return 0.0
        if 0.0 < val <= 1.0:
            val *= 100.0
        return min(100.0, val)

    def decide(
        self,
        action: Optional[str],
        confidence: Optional[float],
        risk: Optional[str],
        severity: Optional[str],
        policy_effect: Optional[str],
        trust_score: float = 0.0,
        cpu_load_pct: float = 0.0,
        goal_alignment: float = 0.5,
        force_hitl: bool = False,
    ) -> Dict[str, Any]:
        """
        Evaluate all signals and return a DecisionSignal with rationale.
        Fail-closed defaults apply for invalid confidence, destructive actions, or missing trust.
        """
        rationale = []
        conf_pct = self._normalize_conf_pct(confidence)
        sev_upper = str(severity or "HIGH").upper()
        risk_upper = str(risk or "HIGH").upper()
        policy_upper = str(policy_effect or "REQUIRE_APPROVAL").upper()
        safe_action = str(action or "").strip()

        try:
            from shared.command_guard import find_dangerous_command_pattern
        except ImportError:
            from SERVER.python_ai_core.shared.command_guard import find_dangerous_command_pattern

        guard_hit = find_dangerous_command_pattern(safe_action)
        if guard_hit:
            rationale.append(f"Destructive/injection action rejected by guardrail ('{guard_hit}')")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        # Hard gates — always override
        if force_hitl or not safe_action:
            rationale.append("Force HITL gate triggered (cognitive, missing action, or immutable)")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        if sev_upper == "CRITICAL" or risk_upper in ("CRITICAL", "HIGH"):
            rationale.append(f"severity={sev_upper}/risk={risk_upper} → mandatory HITL")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        if policy_upper in ("REJECT", "BLOCK", "FORCE_HITL", "REQUIRE_APPROVAL"):
            rationale.append(f"Policy Engine gate: {policy_upper}")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        # Resource gate — defer learning if system overloaded
        if float(cpu_load_pct or 0.0) > self.RESOURCE_CPU_MAX:
            rationale.append(f"CPU load {float(cpu_load_pct):.0f}% exceeds threshold — deferring")
            return self._result(DecisionSignal.WAIT, rationale, conf_pct, goal_alignment)

        if conf_pct < 50.0:
            rationale.append(f"Confidence {conf_pct:.1f}% < 50% threshold")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        # Evaluate LEARN conditions (medium confidence, low trust)
        if conf_pct < self.MIN_CONFIDENCE_AUTO:
            rationale.append(f"Confidence {conf_pct:.1f}% < {self.MIN_CONFIDENCE_AUTO}% → queue learning")
            return self._result(DecisionSignal.LEARN, rationale, conf_pct, goal_alignment)

        if float(trust_score if trust_score is not None else 0.0) < self.MIN_TRUST_AUTO:
            rationale.append(f"Agent trust {float(trust_score or 0.0):.1f} < {self.MIN_TRUST_AUTO} → queue learning")
            return self._result(DecisionSignal.LEARN, rationale, conf_pct, goal_alignment)

        if float(goal_alignment or 0.0) < self.MIN_ALIGNMENT_AUTO:
            rationale.append(f"Goal alignment {float(goal_alignment or 0.0):.2f} < {self.MIN_ALIGNMENT_AUTO} → queue learning")
            return self._result(DecisionSignal.LEARN, rationale, conf_pct, goal_alignment)

        # All gates passed → ACT (only when policy explicitly allows AUTO_EXECUTE)
        if policy_upper != "AUTO_EXECUTE":
            rationale.append(f"Policy effect '{policy_upper}' does not authorize AUTO_EXECUTE")
            return self._result(DecisionSignal.ESCALATE, rationale, conf_pct, goal_alignment)

        rationale.append(
            f"All gates passed: confidence={conf_pct:.1f}%, trust={float(trust_score):.1f}, "
            f"alignment={float(goal_alignment):.2f}, policy={policy_upper}"
        )
        return self._result(DecisionSignal.ACT, rationale, conf_pct, goal_alignment)

    def _result(self, signal: DecisionSignal, rationale: list, confidence: float, alignment: float) -> Dict:
        result = {
            "signal":    signal.value,
            "rationale": rationale,
            "confidence": confidence,
            "alignment":  alignment,
        }
        logger.info("[DECISION_ENGINE] Signal=%s | Rationale: %s", signal.value, "; ".join(rationale))
        return result

    def record_decision(self, incident_id: int, decision_result: Dict, action: str) -> bool:
        """Persist decision to ai_audit_trail planning_trace."""
        if not self._conn:
            return False
        import json
        try:
            with self._conn.cursor() as cur:
                cur.execute("""
                    UPDATE ai_audit_trail
                    SET planning_trace = COALESCE(planning_trace, '{}'::jsonb) || %s::jsonb
                    WHERE (audit_id, created_at) IN (
                        SELECT audit_id, created_at
                        FROM ai_audit_trail
                        WHERE incident_id = %s
                        ORDER BY created_at DESC
                        LIMIT 1
                    )
                """, (
                    json.dumps({"decision_engine": decision_result, "proposed_action": action}),
                    incident_id
                ))
            self._conn.commit()
            return True
        except Exception as e:
            logger.warning("[DECISION_ENGINE] Failed to record decision: %s", e)
            try:
                self._conn.rollback()
            except Exception:
                pass
            return False
            return False
