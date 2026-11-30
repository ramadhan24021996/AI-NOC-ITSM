import asyncio
import os
import sys
import unittest
from unittest.mock import AsyncMock, MagicMock, patch

sys.path.insert(0, os.path.abspath(os.path.join(os.path.dirname(__file__), "..")))

from agents.security_agent import evaluate_security_payload
from verification.action_verifier import ActionVerifier


class TestSecurityPoliciesRuntime(unittest.TestCase):
    def test_blocked_command_always_denied(self):
        res = evaluate_security_payload(
            action="rm -rf /tmp/data",
            confidence=99.0,
            severity="LOW",
            rules_rows=[("LOW_SEVERITY", 0.2, "AUTO_EXECUTE")],
            constraints={"min_confidence": "10", "max_auto_severity": "CRITICAL"},
        )
        self.assertFalse(res["is_safe"])
        self.assertEqual(res["action_allowed"], "BLOCK")

    def test_custom_action_rule_and_evidence_and_freshness_constraints(self):
        rules = [
            ("LOW_SEVERITY", 0.2, "AUTO_EXECUTE"),
            ("CLEAR_SPOOLER", 0.7, "REQUIRE_APPROVAL"),
        ]
        constraints = {
            "min_confidence": "85",
            "max_auto_severity": "WARNING",
            "min_evidence_count": "2",
            "required_freshness_sec": "30",
        }

        # Custom rule matched + triggers REQUIRE_APPROVAL
        r_custom = evaluate_security_payload(
            action="clear_spooler_queue",
            confidence=92.0,
            severity="LOW",
            rules_rows=rules,
            constraints=constraints,
            evidence_count=3,
            telemetry_age_sec=5.0,
        )
        self.assertTrue(r_custom["is_safe"])
        self.assertTrue(r_custom["requires_approval"])
        self.assertIn("CLEAR_SPOOLER", r_custom["matched_rules"])

        # min_evidence_count gate enforced when below threshold
        r_ev = evaluate_security_payload(
            action="restart nginx",
            confidence=92.0,
            severity="LOW",
            rules_rows=[("LOW_SEVERITY", 0.2, "AUTO_EXECUTE")],
            constraints=constraints,
            evidence_count=1,
            telemetry_age_sec=5.0,
        )
        self.assertFalse(r_ev["is_safe"])
        self.assertIn("min_evidence_count", r_ev["reason"])

        # required_freshness_sec enforced when telemetry is stale
        r_fresh = evaluate_security_payload(
            action="restart nginx",
            confidence=92.0,
            severity="LOW",
            rules_rows=[("LOW_SEVERITY", 0.2, "AUTO_EXECUTE")],
            constraints=constraints,
            evidence_count=3,
            telemetry_age_sec=95.0,
        )
        self.assertTrue(r_fresh["is_safe"])
        self.assertTrue(r_fresh["requires_approval"])
        self.assertIn("required_freshness_sec", r_fresh["reason"])

    def test_action_verifier_forwards_timeout_seconds(self):
        verifier = ActionVerifier(db_conn=None, rollback_engine=MagicMock(), shadow_mode=True, nc=None)
        mock_wait = AsyncMock(return_value={"status": "SUCCESS", "success": True})
        with patch.object(verifier, "wait_and_verify", mock_wait):
            res = asyncio.run(
                verifier.verify_execution(
                    incident_id=101,
                    execution_id="exec-1",
                    action_name="RESTART_NGINX",
                    pc_name="pc-01",
                    timeout_seconds=180,
                )
            )
            self.assertTrue(res["success"])
            mock_wait.assert_awaited_once()
            self.assertEqual(mock_wait.call_args.kwargs.get("timeout_seconds"), 180)


if __name__ == "__main__":
    unittest.main()
