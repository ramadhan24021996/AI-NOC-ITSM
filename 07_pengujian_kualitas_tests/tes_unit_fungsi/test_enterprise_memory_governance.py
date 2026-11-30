"""Enterprise Memory System Tests — Tool Registry, Validation & Lifecycle (tests 08–12)."""
import time
import unittest
import uuid

from memory.short_term_memory import ShortTermMemoryManager
from memory.long_term_memory import LongTermMemoryManager
from memory.knowledge_memory import KnowledgeMemoryManager
from memory.experience_memory import ExperienceMemoryManager
from memory.policy_memory import PolicyMemoryManager
from memory.command_handler import TeachingCommandHandler
from memory.unified_memory_manager import UnifiedMemoryManager, get_unified_memory_manager

from memory_test_helpers import BaseEnterpriseMemoryTest


class TestJarvisEnterpriseMemoryGovernance(BaseEnterpriseMemoryTest):

    def test_08_tools_memory_registry_and_execution_history(self):
        mgr = get_unified_memory_manager()
        tm = mgr.tools

        # 1. Test listing tools
        tools = tm.list_tools()
        self.assertTrue(len(tools) >= 6)
        tool_ids = [t["tool_id"] for t in tools]
        self.assertIn("restart_service", tool_ids)
        self.assertIn("flush_routing_cache", tool_ids)

        # 2. Test registering a custom tool
        t_rec = tm.register_tool(
            tool_id="test_ping_sweep",
            tool_name="Diagnostic ICMP Ping Sweep",
            description="Sweeps subnet for responsive hosts",
            category="NETWORK",
            risk_level="LOW",
            requires_approval=False,
            requires_hitl=False,
            parameter_schema={"subnet": "string"}
        )
        self.assertEqual(t_rec["tool_id"], "test_ping_sweep")

        # 3. Test logging execution history
        exec_rec = tm.log_tool_execution(
            tool_id="test_ping_sweep",
            incident_id=7701,
            device_name="PC-MKT-NUC",
            operator="TEST_SUITE",
            parameters={"subnet": "10.20.0.0/24"},
            execution_duration_ms=145,
            status="SUCCESS",
            output_summary="Ping sweep completed: 18 hosts active"
        )
        self.assertIn("execution_id", exec_rec)
        self.assertEqual(exec_rec["status"], "SUCCESS")

        # 4. Test retrieving execution history
        history = tm.get_execution_history(tool_id="test_ping_sweep", limit=5)
        self.assertTrue(len(history) > 0)
        self.assertEqual(history[0]["device_name"], "PC-MKT-NUC")

        # 5. Test tool analytics
        analytics = tm.get_tool_analytics(tool_id="test_ping_sweep")
        self.assertTrue(analytics["total_executions"] >= 1)
        self.assertEqual(float(analytics["success_rate_percent"]), 100.0)

    def test_09_capability_command_gateway(self):
        mgr = get_unified_memory_manager()
        gateway = mgr.gateway
        self.assertIsNotNone(gateway)

        # 1. Total tools in whitelist should be >= 23
        all_tools = mgr.tools.list_tools()
        self.assertTrue(len(all_tools) >= 23)

        # 2. Test DENIED for non-whitelisted shell command
        res1 = gateway.execute_tool_capability(tool_id="rm_rf_root", parameters={"path": "/"})
        self.assertEqual(res1["status"], "DENIED_NOT_IN_WHITELIST")

        # 3. Test ALLOW & SUCCESS for Whitelisted Low-Risk Diagnostic Tool (ping)
        res2 = gateway.execute_tool_capability(
            tool_id="ping",
            parameters={"target": "8.8.8.8", "count": 4},
            operator="UNIT_TEST"
        )
        self.assertEqual(res2["status"], "SUCCESS")

        # 4. Test ALLOW & SUCCESS for Whitelisted Identity Tool (whoami)
        res3 = gateway.execute_tool_capability(tool_id="whoami", operator="UNIT_TEST")
        self.assertEqual(res3["status"], "SUCCESS")

        # 5. Test HITL ENFORCEMENT for Critical-Risk Command (shutdown_prod_service)
        res4 = gateway.execute_tool_capability(
            tool_id="shutdown_prod_service",
            parameters={"service_name": "billing-api"},
            operator="UNIT_TEST"
        )
        self.assertEqual(res4["status"], "REQUIRE_HITL_APPROVAL")
        self.assertTrue(res4["requires_hitl"])

    def test_10_knowledge_validation_and_policy_conflict_detection(self):
        mgr = get_unified_memory_manager()
        val_engine = mgr.validation_engine
        self.assertIsNotNone(val_engine)

        # Test policy conflict detection: "Reboot router untuk memperbaiki OSPF"
        val_res = val_engine.validate_new_knowledge(
            title="Reboot Router Solusi OSPF",
            solution="Reboot router core untuk memperbaiki OSPF flapping",
            category="NETWORK",
            symptoms="OSPF Neighbor State Down",
            root_cause="OSPF Flapping",
            severity="HIGH"
        )

        self.assertFalse(val_res["is_valid"])
        self.assertIn(val_res["validation_status"], ["PENDING_HITL_APPROVAL", "REJECTED_BY_POLICY"])
        self.assertTrue(val_res["requires_hitl"])
        self.assertIn("NO_UNAPPROVED_ROUTER_REBOOT", [p["policy_code"] for p in val_res.get("triggered_policies", [])])

    def test_11_memory_governance_and_deduplication(self):
        mgr = get_unified_memory_manager()
        gov = mgr.governance
        self.assertIsNotNone(gov)

        title = f"Governance Test SOP {uuid.uuid4().hex[:6]}"
        # 1. First ingestion -> Validated and activated
        res1 = gov.govern_new_knowledge_ingestion(
            title=title,
            solution="Apply route dampening rule",
            category="NETWORK",
            symptoms="BGP Flapping",
            root_cause="Unstable BGP Peer",
            tags=["bgp", "governance"],
            severity="MEDIUM"
        )
        self.assertEqual(res1["status"], "SUCCESS_VALIDATED")
        self.assertTrue(res1["is_active"])

        # 2. Duplicate ingestion attempt -> Rejected by deduplication gate
        res2 = gov.govern_new_knowledge_ingestion(
            title=title,
            solution="Apply route dampening rule",
            category="NETWORK",
            symptoms="BGP Flapping",
            root_cause="Unstable BGP Peer"
        )
        self.assertEqual(res2["status"], "REJECTED_DUPLICATE")
        self.assertFalse(res2["is_active"])

    def test_12_knowledge_lifecycle_versioning_and_confidence_calibration(self):
        mgr = get_unified_memory_manager()
        lc = mgr.lifecycle
        self.assertIsNotNone(lc)

        # 1. Ingest initial v1 knowledge
        k1 = mgr.knowledge.insert_knowledge(
            title="Optimasi MTU Interface Ether1",
            category="NETWORK",
            solution="Ubah MTU menjadi 1492 pada Ether1",
            symptoms="Fragmented packets",
            confidence=0.80
        )
        v1_uuid = k1["uuid"]

        # 2. Publish Version 2 (MTU 1492 -> MTU 1500)
        v2_res = lc.publish_new_version(
            old_knowledge_uuid=v1_uuid,
            new_title="Optimasi MTU Interface Ether1 (v2)",
            new_solution="Ubah MTU menjadi 1500 pada Ether1",
            author="SENIOR_ARCHITECT",
            version_notes="Upgrade MTU 1492 ke 1500 untuk jumbo frames"
        )
        self.assertEqual(v2_res["status"], "VERSION_UPDATED")
        self.assertEqual(v2_res["version"], 2)
        v2_uuid = v2_res["new_uuid"]

        # 3. Dynamic Confidence Calibration on production execution
        # Execution Success -> Confidence +0.05
        cal_res1 = lc.update_confidence_on_outcome(v2_uuid, is_success=True)
        self.assertEqual(cal_res1["confidence"], 1.0)

        # Execution Failure -> Confidence -0.15
        cal_res2 = lc.update_confidence_on_outcome(v2_uuid, is_success=False)
        self.assertEqual(cal_res2["confidence"], 0.85)

        # 4. SOP Deprecation
        dep_res = lc.deprecate_knowledge(v2_uuid, reason="Migrasi ke interface Ether2")
        self.assertEqual(dep_res["validation_status"], "DEPRECATED")
        self.assertFalse(dep_res["is_active"])


if __name__ == '__main__':
    unittest.main()
