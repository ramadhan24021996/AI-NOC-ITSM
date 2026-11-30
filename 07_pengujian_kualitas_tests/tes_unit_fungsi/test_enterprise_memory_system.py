"""Enterprise Memory System Tests — Core Memory Tiers & Facade (tests 01–07)."""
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


class TestJarvisEnterpriseMemorySystem(BaseEnterpriseMemoryTest):

    def test_01_short_term_memory(self):
        stm = ShortTermMemoryManager(default_ttl=5)
        ok = stm.set_session_context(
            session_id=self.session_id,
            user_id="operator_01",
            active_device="srv-accounting-01",
            incident_id=101,
            conversation_state={"intent": "DIAGNOSE_CPU"},
            troubleshooting_steps=[{"step": 1, "action": "CHECK_TOP"}]
        )
        self.assertTrue(ok)

        ctx = stm.get_session_context(self.session_id)
        self.assertIsNotNone(ctx)
        self.assertEqual(ctx["active_device"], "srv-accounting-01")
        self.assertEqual(ctx["incident_id"], 101)

        # Test adding troubleshooting step
        stm.add_troubleshooting_step(self.session_id, {"step": 2, "action": "RESTART_WORKER"})
        ctx2 = stm.get_session_context(self.session_id)
        self.assertEqual(len(ctx2["troubleshooting_steps"]), 2)

        # Test clear session
        stm.clear_session(self.session_id)
        self.assertIsNone(stm.get_session_context(self.session_id))

    def test_02_long_term_memory(self):
        ltm = LongTermMemoryManager()
        rec = ltm.record_event(
            record_type="INCIDENT_HISTORY",
            entity_id="srv-accounting-01",
            data={"cpu_load": 98.5, "cause": "backup_lock"},
            confidence=0.96,
            author="TEST_SUITE"
        )
        self.assertIn("uuid", rec)
        self.assertEqual(rec["record_type"], "INCIDENT_HISTORY")
        self.assertEqual(rec["confidence"], 0.96)
        self.assertEqual(rec["author"], "TEST_SUITE")

        records = ltm.get_records_by_type("INCIDENT_HISTORY", limit=5)
        self.assertTrue(len(records) > 0)

    def test_03_knowledge_memory_and_embedding(self):
        km = KnowledgeMemoryManager()
        # Embedding vector check
        vec = km.generate_embedding("Solusi Latensi BGP Route Flapping pada Router Core")
        self.assertEqual(len(vec), 768)

        # Freshness score check
        freshness = km.calculate_freshness_score(time.time() - 3600)
        self.assertTrue(0.0 < freshness <= 1.0)

        # Insert knowledge
        title = f"Test SOP BGP Dampening {uuid.uuid4().hex[:6]}"
        k_rec = km.insert_knowledge(
            title=title,
            category="MIKROTIK",
            description="Langkah penanganan route flapping",
            symptoms="Packet loss tinggi",
            root_cause="Unstable BGP Peer",
            solution="Apply bgp dampening-rule",
            tags=["bgp", "mikrotik", "routing"],
            severity="HIGH"
        )
        self.assertIn("uuid", k_rec)

        # Hybrid search
        results = km.hybrid_search("bgp dampening routing", category_filter="MIKROTIK", limit=3)
        self.assertTrue(isinstance(results, list))

    def test_04_experience_memory_closed_loop(self):
        em = ExperienceMemoryManager()
        incident_id = 9901
        res = em.process_incident_learning(
            incident_id=incident_id,
            device_name="PC-MKT-NUC",
            rca_id="RCA-9901-A",
            root_cause="Disk I/O lock saturation",
            recovery_action="Clear log cache and restart agent",
            verification_status="SUCCESS"
        )
        self.assertEqual(res["status"], "LEARNING_COMPLETED")
        self.assertIn("experience_uuid", res)
        self.assertIn("knowledge_uuid", res)

    def test_05_policy_memory_evaluation(self):
        pm = PolicyMemoryManager()
        policies = pm.get_all_policies()
        self.assertTrue(len(policies) >= 4)

        # Test router reboot restriction
        res1 = pm.evaluate_command_against_policies("reboot router core-01", risk_level="HIGH")
        self.assertEqual(res1["final_effect"], "REQUIRE_APPROVAL")
        self.assertTrue(res1["requires_approval"])
        self.assertTrue(res1["requires_hitl"])

        # Test production shutdown restriction
        res2 = pm.evaluate_command_against_policies("shutdown service production-db", risk_level="CRITICAL")
        self.assertEqual(res2["final_effect"], "REQUIRE_APPROVAL")
        self.assertTrue(res2["requires_approval"])

    def test_06_teaching_command_handler(self):
        handler = TeachingCommandHandler()
        unique_id = uuid.uuid4().hex[:6]
        raw_cmd = f"""
        Jarvis, simpan pengetahuan berikut
        Judul: Restorasi Koneksi OSPF Area 0 {unique_id}
        Gejala: OSPF Neighbor State Down
        Penyebab: Mismatch MTU pada Interface Ether1
        Solusi: Ubah MTU menjadi 1500 pada kedua interface router
        Kategori: NETWORK
        Tags: ospf, mtu, routing
        Confidence: 0.98
        Source: SENIOR_NETWORK_ENGINEER
        Severity: MEDIUM
        """

        parsed = handler.parse_teaching_command(raw_cmd)
        self.assertTrue(parsed["title"].startswith("Restorasi Koneksi OSPF Area 0"))
        self.assertEqual(parsed["symptoms"], "OSPF Neighbor State Down")
        self.assertEqual(parsed["confidence"], 0.98)

        res = handler.process_teaching_command(raw_cmd, operator_name="ADMIN_TEST")
        self.assertIn(res["status"], ["SUCCESS", "SUCCESS_VALIDATED", "PENDING_HITL_APPROVAL"])
        self.assertIn("uuid", res)
        self.assertIn("completeness_score", res)

    def test_07_unified_memory_manager_facade(self):
        mgr = get_unified_memory_manager()
        self.assertIsNotNone(mgr.short_term)
        self.assertIsNotNone(mgr.long_term)
        self.assertIsNotNone(mgr.knowledge)
        self.assertIsNotNone(mgr.experience)
        self.assertIsNotNone(mgr.policy)
        self.assertIsNotNone(mgr.tools)
        self.assertIsNotNone(mgr.teaching)

        # Test search via facade
        results = mgr.search_knowledge("OSPF MTU", limit=2)
        self.assertTrue(isinstance(results, list))



if __name__ == "__main__":
    unittest.main()
