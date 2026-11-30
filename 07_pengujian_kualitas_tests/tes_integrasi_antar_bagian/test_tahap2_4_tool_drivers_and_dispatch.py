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



class TestTahap24ToolDriversAndDispatch(unittest.TestCase):

    # ── Test 5: Driver Guardrails ─────────────────────────────────────────────
    def test_ssh_driver_rejects_destructive_command(self):
        """SSHDriver menolak perintah rm -rf / meskipun driver dipanggil langsung."""
        from tools.drivers.ssh_driver import SSHDriver
        from tools.interfaces import ToolStatus
        driver = SSHDriver()
        result = driver.execute({"host": "server-01", "command": "rm -rf /"}, dry_run=False)
        self.assertEqual(result.status, ToolStatus.DENIED)

    def test_docker_driver_rejects_rm_without_hitl(self):
        """DockerDriver menolak operasi 'rm' tanpa HITL."""
        from tools.drivers.docker_driver import DockerDriver
        from tools.interfaces import ToolStatus
        driver = DockerDriver()
        result = driver.execute({"operation": "rm", "container": "app-container"}, dry_run=False)
        self.assertEqual(result.status, ToolStatus.DENIED)

    def test_mikrotik_driver_rejects_write_without_dry_run(self):
        """MikrotikDriver menolak write operations tanpa dry_run."""
        from tools.drivers.mikrotik_driver import MikrotikDriver
        from tools.interfaces import ToolStatus
        driver = MikrotikDriver()
        result = driver.execute({"host": "router-01", "operation": "add_route"}, dry_run=False)
        self.assertEqual(result.status, ToolStatus.DENIED)

    # ── Test 6: SandboxExecutor ────────────────────────────────────────────────
    def test_sandbox_executor_produces_sandboxed_result(self):
        """SandboxExecutor selalu menghasilkan SANDBOXED tanpa eksekusi nyata."""
        from tools.sandbox import SandboxExecutor
        from tools.interfaces import ToolRequest, ToolStatus
        executor = SandboxExecutor()
        req = ToolRequest(
            request_id="R-012", tool_id="docker:restart",
            params={"operation": "restart", "container": "nats-server"},
            requestor_role="operator",
        )
        result = executor.execute_dry_run(req, "docker")
        self.assertIn(result.status, (ToolStatus.SANDBOXED, ToolStatus.PENDING_APPROVAL))
        self.assertTrue(result.is_dry_run)

    # ── Test 7: AuditLogger ────────────────────────────────────────────────────
    def test_audit_logger_records_all_executions_including_denied(self):
        """ToolAuditLogger mencatat SEMUA eksekusi, termasuk yang ditolak."""
        from tools.audit import ToolAuditLogger
        from tools.interfaces import (
            ToolRequest, ToolResult, ToolStatus, ApprovalStatus, RiskLevel
        )
        logger = ToolAuditLogger()
        req = ToolRequest(request_id="R-013", tool_id="ssh:cmd", params={}, requestor_role="ai_auto")
        denied_result = ToolResult(
            request_id="R-013", tool_id="ssh:cmd",
            status=ToolStatus.DENIED, error="RBAC denied",
            executed_by="tool_dispatcher",
        )
        audit_id = logger.log(req, denied_result, ApprovalStatus.REJECTED)
        self.assertTrue(audit_id.startswith("AUD-"))
        self.assertEqual(logger.total_entries, 1)
        denied = logger.get_denied_entries()
        self.assertEqual(len(denied), 1)
        self.assertEqual(denied[0]["execution_status"], "DENIED")

    # ── Test 8: End-to-End — DENIED (ai_auto + ssh + HIGH risk) ──────────────
    def test_e2e_dispatch_denied_ai_auto_ssh_high_risk(self):
        """
        E2E: ai_auto meminta SSH dengan perintah yang di-blok policy RBAC.
        ToolDispatcher harus mengembalikan DENIED/PENDING_APPROVAL tanpa crash.
        """
        from tools.dispatcher import ToolDispatcher
        from tools.interfaces import ToolRequest, ToolStatus
        dispatcher = ToolDispatcher()
        req = ToolRequest(
            request_id="R-014",
            tool_id="ssh:restart_service",
            params={"host": "server-01", "command": "systemctl restart nginx"},
            requestor_role="ai_auto",
            severity="HIGH",
            confidence=0.85,
            incident_id="INC-9001",
        )
        result = dispatcher.dispatch(req)
        # ai_auto + SSH → policy blocks or sends to sandbox/pending
        self.assertIn(result.status, (
            ToolStatus.DENIED, ToolStatus.PENDING_APPROVAL, ToolStatus.SANDBOXED
        ))
        # Audit trail HARUS tercatat
        trail = dispatcher.get_audit_trail()
        self.assertGreater(len(trail), 0)

    # ── Test 9: End-to-End — AUTO_APPROVED (operator + REST + LOW risk) ───────
    def test_e2e_dispatch_auto_approved_operator_rest_low_risk(self):
        """
        E2E: operator meminta REST GET dengan confidence tinggi.
        ToolDispatcher harus AUTO_APPROVED dan mengeksekusi REST driver.
        """
        from tools.dispatcher import ToolDispatcher
        from tools.interfaces import ToolRequest, ToolStatus, ApprovalStatus
        dispatcher = ToolDispatcher()
        req = ToolRequest(
            request_id="R-015",
            tool_id="rest:get",
            params={"url": "http://netdata/api/v1/info", "method": "GET"},
            requestor_role="operator",
            severity="LOW",
            confidence=0.95,
            incident_id="INC-9002",
        )
        result = dispatcher.dispatch(req)
        self.assertEqual(result.status, ToolStatus.SUCCESS)
        self.assertEqual(result.approval_status, ApprovalStatus.AUTO_APPROVED)

    # ── Test 10: Maintenance Mode E2E ─────────────────────────────────────────
    def test_e2e_dispatch_blocked_during_maintenance(self):
        """E2E: Semua non-admin request diblokir saat maintenance mode aktif."""
        from tools.dispatcher import ToolDispatcher
        from tools.interfaces import ToolRequest, ToolStatus
        dispatcher = ToolDispatcher(maintenance_mode=True)
        req = ToolRequest(
            request_id="R-016",
            tool_id="rest:post",
            params={"url": "http://api/restart", "method": "POST"},
            requestor_role="operator",
            confidence=0.99,
        )
        result = dispatcher.dispatch(req)
        self.assertEqual(result.status, ToolStatus.DENIED)

    # ── Test 11: Architecture Rule — Jarvis tidak boleh import drivers ─────────
    def test_jarvis_does_not_import_tool_drivers_directly(self):
        """
        Aturan Arsitektur: SERVER/jarvis TIDAK BOLEH mengimpor driver langsung.
        Hanya ToolDispatcher yang boleh dipanggil dari luar SERVER/tools/.
        """
        import ast
        jarvis_root = os.path.join(
            PROJECT_ROOT, "04_otak_ai_python", "3_fitur_ai_organisms", "asisten_suara_jarvis", "jarvis"
        )
        violations = []
        for root, _, files in os.walk(jarvis_root):
            for f in files:
                if not f.endswith(".py"):
                    continue
                fp = os.path.join(root, f)
                with open(fp, encoding="utf-8") as fh:
                    try:
                        tree = ast.parse(fh.read(), filename=fp)
                    except SyntaxError:
                        continue
                for node in ast.walk(tree):
                    if isinstance(node, (ast.Import, ast.ImportFrom)):
                        module = getattr(node, "module", "") or ""
                        if "tools.drivers" in module or "tools.risk" in module or "tools.policy" in module:
                            violations.append(f"{fp}: imports {module}")
        self.assertEqual(violations, [], f"Architecture violation:\n" + "\n".join(violations))


if __name__ == "__main__":
    unittest.main()
