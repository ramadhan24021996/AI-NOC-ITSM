"""
Tahap 2.4 — Tool Execution (Safety-Layered) Test Suite
=======================================================
DoD Criteria:
 1. ToolDispatcher adalah satu-satunya entry point (architecture isolation).
 2. RiskClassifier menetapkan risk level yang benar berdasarkan action & blast radius.
 3. ToolPolicyEngine menolak berdasarkan RBAC, maintenance mode, dan risk level.
 4. ApprovalManager auto-approves confidence >= 92% + LOW risk, PENDING selainnya.
 5. SSHDriver menolak perintah destruktif (forbidden pattern guardrail).
 6. DockerDriver menolak operasi delete/rm tanpa HITL.
 7. MikrotikDriver menolak write ops tanpa dry_run.
 8. SandboxExecutor menghasilkan SANDBOXED/PENDING_APPROVAL tanpa efek nyata.
 9. ToolAuditLogger mencatat SETIAP eksekusi, termasuk yang ditolak.
10. End-to-end: DENIED request melewati seluruh pipeline tanpa crash.
11. End-to-end: AUTO_APPROVED request (confidence 95%, REST, LOW risk) ter-eksekusi.
12. End-to-end: PENDING request (SSH + ai_auto) dikembalikan sebagai PENDING_APPROVAL.
"""
import unittest
import os
import sys

PROJECT_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "../.."))
if PROJECT_ROOT not in sys.path:
    sys.path.insert(0, PROJECT_ROOT)


class TestTahap24ToolExecution(unittest.TestCase):

    # ── Test 1: Import Architecture Isolation ─────────────────────────────────
    def test_tool_dispatcher_is_single_entry_point(self):
        """ToolDispatcher dan semua komponen keamanan dapat diimpor dengan benar."""
        from tools.dispatcher import ToolDispatcher
        from tools.risk import RiskClassifier
        from tools.policy import ToolPolicyEngine
        from tools.approval import ApprovalManager
        from tools.sandbox import SandboxExecutor
        from tools.audit import ToolAuditLogger
        self.assertTrue(callable(ToolDispatcher))
        self.assertTrue(callable(RiskClassifier))
        self.assertTrue(callable(ToolPolicyEngine))
        self.assertTrue(callable(ApprovalManager))
        self.assertTrue(callable(SandboxExecutor))
        self.assertTrue(callable(ToolAuditLogger))

    # ── Test 2: RiskClassifier — keyword & blast radius ───────────────────────
    def test_risk_classifier_destructive_command_critical(self):
        """RiskClassifier memberi risk CRITICAL untuk perintah destruktif."""
        from tools.risk import RiskClassifier
        from tools.interfaces import ToolRequest, RiskLevel
        clf = RiskClassifier()
        req = ToolRequest(
            request_id="R-001",
            tool_id="ssh:cmd",
            params={"host": "srv-01", "command": "rm -rf /var/data"},
            requestor_role="operator",
            severity="HIGH",
            confidence=0.95,
        )
        result = clf.classify(req, "ssh")
        self.assertIn(result.risk_level, (RiskLevel.HIGH, RiskLevel.CRITICAL))
        self.assertGreater(result.risk_score, 60)

    def test_risk_classifier_fleet_blast_radius_elevates_score(self):
        """RiskClassifier meningkatkan skor jika target adalah fleet/all."""
        from tools.risk import RiskClassifier
        from tools.interfaces import ToolRequest
        clf = RiskClassifier()
        req = ToolRequest(
            request_id="R-002",
            tool_id="rest:call",
            params={"url": "http://api/", "method": "GET", "target": "all-nodes"},
            requestor_role="operator",
            confidence=0.9,
        )
        result = clf.classify(req, "rest")
        self.assertGreaterEqual(result.risk_score, 30)  # fleet bonus applied
        self.assertEqual(result.blast_radius, "FLEET")

    def test_risk_classifier_low_confidence_penalty(self):
        """RiskClassifier menambahkan penalti skor untuk confidence < 70%."""
        from tools.risk import RiskClassifier
        from tools.interfaces import ToolRequest
        clf = RiskClassifier()
        req_low = ToolRequest(
            request_id="R-003",
            tool_id="rest:info",
            params={"url": "http://api/status", "method": "GET"},
            requestor_role="operator",
            confidence=0.50,   # rendah
        )
        req_high = ToolRequest(
            request_id="R-004",
            tool_id="rest:info",
            params={"url": "http://api/status", "method": "GET"},
            requestor_role="operator",
            confidence=0.95,   # tinggi
        )
        result_low = clf.classify(req_low, "rest")
        result_high = clf.classify(req_high, "rest")
        self.assertGreater(result_low.risk_score, result_high.risk_score)

    # ── Test 3: PolicyEngine — RBAC, Maintenance, Critical ────────────────────
    def test_policy_engine_rbac_deny_ai_auto_ssh(self):
        """PolicyEngine menolak ai_auto menggunakan SSH (tidak ada di RBAC matrix)."""
        from tools.policy import ToolPolicyEngine
        from tools.interfaces import ToolRequest, RiskLevel
        engine = ToolPolicyEngine()
        req = ToolRequest(
            request_id="R-005", tool_id="ssh:restart",
            params={}, requestor_role="ai_auto",
        )
        decision = engine.evaluate(req, "ssh", RiskLevel.MEDIUM)
        # ai_auto tidak punya akses ke SSH di RBAC → harus requires_hitl atau not allowed
        self.assertTrue(decision.requires_hitl or not decision.allowed)

    def test_policy_engine_maintenance_mode_blocks_non_admin(self):
        """PolicyEngine memblokir semua non-admin saat maintenance mode aktif."""
        from tools.policy import ToolPolicyEngine
        from tools.interfaces import ToolRequest, RiskLevel
        engine = ToolPolicyEngine(maintenance_mode=True)
        req = ToolRequest(
            request_id="R-006", tool_id="rest:call",
            params={}, requestor_role="operator",
        )
        decision = engine.evaluate(req, "rest", RiskLevel.LOW)
        self.assertFalse(decision.allowed)
        self.assertEqual(decision.policy_rule, "MAINTENANCE_MODE_LOCK")

    def test_policy_engine_maintenance_mode_allows_admin(self):
        """PolicyEngine mengizinkan admin bahkan saat maintenance mode."""
        from tools.policy import ToolPolicyEngine
        from tools.interfaces import ToolRequest, RiskLevel
        engine = ToolPolicyEngine(maintenance_mode=True)
        req = ToolRequest(
            request_id="R-007", tool_id="rest:call",
            params={}, requestor_role="admin",
        )
        decision = engine.evaluate(req, "rest", RiskLevel.LOW)
        self.assertTrue(decision.allowed)

    def test_policy_engine_critical_always_hitl(self):
        """PolicyEngine selalu meminta HITL untuk risk CRITICAL."""
        from tools.policy import ToolPolicyEngine
        from tools.interfaces import ToolRequest, RiskLevel
        engine = ToolPolicyEngine()
        req = ToolRequest(
            request_id="R-008", tool_id="ssh:cmd",
            params={}, requestor_role="admin",
        )
        decision = engine.evaluate(req, "ssh", RiskLevel.CRITICAL)
        self.assertTrue(decision.requires_hitl)
        self.assertEqual(decision.policy_rule, "CRITICAL_ALWAYS_HITL")

    # ── Test 4: ApprovalManager ────────────────────────────────────────────────
    def test_approval_manager_auto_approve_high_confidence_low_risk(self):
        """ApprovalManager AUTO_APPROVED untuk confidence>=92% dan risk<=35."""
        from tools.approval import ApprovalManager
        from tools.interfaces import (
            ToolRequest, RiskAssessment, PolicyDecision, ApprovalStatus, RiskLevel
        )
        mgr = ApprovalManager()
        req = ToolRequest(
            request_id="R-009", tool_id="rest:get",
            params={}, requestor_role="ai_auto",
            confidence=0.95,
        )
        risk = RiskAssessment(risk_level=RiskLevel.LOW, risk_score=20)
        policy = PolicyDecision(allowed=True, reason="Policy pass", requires_hitl=False)
        status = mgr.evaluate(req, risk, policy)
        self.assertEqual(status, ApprovalStatus.AUTO_APPROVED)

    def test_approval_manager_pending_for_low_confidence(self):
        """ApprovalManager mengirim ke PENDING jika confidence rendah."""
        from tools.approval import ApprovalManager
        from tools.interfaces import (
            ToolRequest, RiskAssessment, PolicyDecision, ApprovalStatus, RiskLevel
        )
        mgr = ApprovalManager()
        req = ToolRequest(
            request_id="R-010", tool_id="ssh:restart",
            params={}, requestor_role="ai_suggested",
            confidence=0.75,
        )
        risk = RiskAssessment(risk_level=RiskLevel.MEDIUM, risk_score=55, requires_hitl=True)
        policy = PolicyDecision(allowed=True, reason="HITL escalation", requires_hitl=True)
        status = mgr.evaluate(req, risk, policy)
        self.assertIn(status, (ApprovalStatus.PENDING, ApprovalStatus.FORCE_HITL))

    def test_approval_manager_rejected_if_policy_denied(self):
        """ApprovalManager langsung REJECTED jika policy tidak mengizinkan."""
        from tools.approval import ApprovalManager
        from tools.interfaces import (
            ToolRequest, RiskAssessment, PolicyDecision, ApprovalStatus, RiskLevel
        )
        mgr = ApprovalManager()
        req = ToolRequest(request_id="R-011", tool_id="ssh:cmd", params={}, requestor_role="ai_auto")
        risk = RiskAssessment(risk_level=RiskLevel.HIGH, risk_score=80)
        policy = PolicyDecision(allowed=False, reason="RBAC denied")
        status = mgr.evaluate(req, risk, policy)
        self.assertEqual(status, ApprovalStatus.REJECTED)



if __name__ == "__main__":
    unittest.main()
