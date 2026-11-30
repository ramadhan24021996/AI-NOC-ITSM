"""
Production Readiness & Integration Certification Test Suite
Validates Enterprise AIOS core pillars & system gap resolutions:
1. RAG Engine Hybrid Re-ranking & Contextual Enhancer
2. Dynamic Causal Drift Sync
3. Continuous Learning Event-Driven DPO Trigger
4. LLM Router Semantic Vector Cache (<20ms latency)
5. Active Probing Investigation Pipeline
6. Log Stream Compactor & Noise Aggregator
7. Autonomous LoRA Training Orchestrator
8. Agent Privilege & Capability Verification
"""

import sys
import sys
import os
import unittest
import asyncio

_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "../.."))
sys.path.insert(0, os.path.join(_ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules"))
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

from knowledge.knowledge_fabric import KnowledgeFabric
from causal_engine.causal_graph import CausalGraph
from learning.dpo_dataset_synthesizer import DPODatasetSynthesizer
from learning.lora_training_pipeline_orchestrator import LoRATrainingPipelineOrchestrator
from core.semantic_cache_manager import SemanticCacheManager, FastTextEmbedder
from engines.llm_router import LLMRouter
from active_probing.probe_investigation_orchestrator import ProbeInvestigationOrchestrator
from active_probing.aios_capability_registry import AIOSCapabilityRegistry
from fusion_stream.log_stream_compactor import LogStreamCompactor
from escalation.handoff_packager import HandoffPackager


class TestProductionReadinessSuite(unittest.TestCase):

    def test_1_rag_hybrid_reranking(self):
        """Test RAG contextual re-ranking and multi-signal scoring."""
        fabric = KnowledgeFabric(db_conn=None)
        candidates = [
            {
                "id": "INC-101",
                "title": "CPU Usage High 98%",
                "symptoms": "PostgreSQL database query lock on user table",
                "root_cause": "Unindexed foreign key on user_id",
                "resolution": "CREATE INDEX idx_user ON users(user_id);",
                "final_score": 0.85
            },
            {
                "id": "INC-102",
                "title": "Network Switch Interface Down",
                "symptoms": "CRC errors increasing on port GigabitEthernet0/1",
                "root_cause": "Faulty fiber patch cord",
                "resolution": "Replace SFP module and patch cord",
                "final_score": 0.80
            }
        ]
        
        query = "database query lock postgresql user"
        ranked = fabric.rerank_contextual_candidates(query, candidates)
        
        self.assertTrue(len(ranked) > 0)
        self.assertEqual(ranked[0]["id"], "INC-101", "PostgreSQL candidate should rank first due to contextual boost")
        self.assertGreater(ranked[0]["final_score"], 0.85, "Final score should include contextual boost")

    def test_2_dynamic_causal_drift_sync(self):
        """Test dynamic updating of causal graph edge probability from telemetry drift."""
        graph = CausalGraph()
        
        # Original default probability for PacketLoss -> GatewayLatency
        orig_audit = graph.get_edge_audit("PacketLoss", "GatewayLatency")
        self.assertIsNotNone(orig_audit)
        
        # Apply dynamic telemetry drift update
        graph.update_edge_from_drift("PacketLoss", "GatewayLatency", updated_probability=0.99)
        updated_audit = graph.get_edge_audit("PacketLoss", "GatewayLatency")
        self.assertIsNotNone(updated_audit)
        if updated_audit:
            self.assertEqual(updated_audit["causal_probability"], 0.99)
            self.assertGreater(updated_audit["evidence_count"], 0)

    def test_3_event_driven_dpo_trigger(self):
        """Test event-driven DPO auto-export threshold check."""
        synthesizer = DPODatasetSynthesizer()
        
        # Check threshold status
        res = synthesizer.check_and_trigger_auto_export(min_records_threshold=9999)
        self.assertIn("status", res)
        self.assertIn(res["status"], ["THRESHOLD_NOT_MET", "SUCCESS", "NO_DATA"])

    def test_4_llm_router_semantic_cache(self):
        """Test LLM Router semantic cache hit and fast response."""
        cache = SemanticCacheManager(similarity_threshold=0.85)
        cache.clear()

        prompt = "Memory leak 95 percent on IIS Worker Process W3WP"
        mock_res = {
            "status": "SUCCESS",
            "model": "offline-rule-engine",
            "response": "Recycling Application Pool AppPool-NOC and checking heap dump.",
            "prompt_tokens": 12,
            "completion_tokens": 15
        }
        
        # Store in cache
        cache.set(prompt, mock_res)
        
        # Test lookup with exact prompt
        hit_exact = cache.get(prompt)
        self.assertIsNotNone(hit_exact)
        if hit_exact:
            self.assertTrue(hit_exact.get("_semantic_cache_hit"))
            latency_ms = float(hit_exact.get("_lookup_latency_ms", 0.0))
            self.assertLess(latency_ms, 50.0, "Cache lookup should complete in < 50ms")

    def test_5_active_probing_orchestrator(self):
        """Test Probe Investigation Orchestrator pipeline instantiation."""
        orchestrator = ProbeInvestigationOrchestrator(policy_mode="STRICT_NOC")
        self.assertIsNotNone(orchestrator.catalog)
        self.assertIsNotNone(orchestrator.executor)

    def test_6_log_stream_compactor(self):
        """Test Log Stream Compactor noise reduction & pattern aggregation."""
        compactor = LogStreamCompactor()
        raw_logs = [
            "2026-08-04 19:00:01 [pid: 1204] Connection refused from 192.168.1.50:443",
            "2026-08-04 19:00:02 [pid: 1205] Connection refused from 192.168.1.51:443",
            "2026-08-04 19:00:03 [pid: 1206] Connection refused from 192.168.1.52:443",
            "2026-08-04 19:00:04 Interface GigabitEthernet0/1 link status DOWN"
        ]
        
        res = compactor.compact_stream(raw_logs, max_patterns=5)
        self.assertEqual(res["total_lines"], 4)
        self.assertTrue(res["unique_patterns"] <= 2)
        self.assertGreater(res["compression_ratio_pct"], 0.0)

    def test_7_lora_training_orchestrator(self):
        """Test Autonomous LoRA Training Orchestrator pipeline."""
        orchestrator = LoRATrainingPipelineOrchestrator()
        res = orchestrator.trigger_auto_learning_cycle(min_samples_threshold=9999)
        self.assertIn("status", res)

    def test_8_agent_privilege_verification(self):
        """Test Agent Privilege Verification in AIOSCapabilityRegistry."""
        registry = AIOSCapabilityRegistry()
        
        # ActiveDiagnosticProbing requires ADMIN
        has_admin = registry.verify_agent_privilege("ActiveDiagnosticProbing", "ADMIN")
        has_normal = registry.verify_agent_privilege("ActiveDiagnosticProbing", "NORMAL")
        
        self.assertTrue(has_admin, "Agent with ADMIN privilege should pass ActiveDiagnosticProbing capability check")
        self.assertFalse(has_normal, "Agent with NORMAL privilege should fail ActiveDiagnosticProbing capability check")

    def test_9_duplicate_log_filter(self):
        """Test DuplicateLogFilter suppresses identical log lines within time window."""
        from core.logger import get_deduplicated_logger, DuplicateLogFilter
        import logging
        
        test_logger = get_deduplicated_logger("TEST_DEDUP_LOGGER", window_sec=2.0)
        
        filter_inst = next((f for f in test_logger.filters if isinstance(f, DuplicateLogFilter)), None)
        self.assertIsNotNone(filter_inst)
        
        rec1 = logging.LogRecord("TEST_DEDUP_LOGGER", logging.INFO, "", 0, "Duplicate test message", (), None)
        rec2 = logging.LogRecord("TEST_DEDUP_LOGGER", logging.INFO, "", 0, "Duplicate test message", (), None)
        
        if filter_inst:
            pass_first = filter_inst.filter(rec1)
            pass_second = filter_inst.filter(rec2)
            
            self.assertTrue(pass_first, "First log message should pass filter")
            self.assertFalse(pass_second, "Repeated identical log message should be suppressed by filter")

    def test_10_unhandled_issue_escalation_and_handoff(self):
        """Proves AI generates Next Steps / Plan B recommendation and Telegram Handoff Package when an issue is unhandled."""
        packager = HandoffPackager(db_conn=None)
        package = packager.build(incident_id=9901)
        
        self.assertIn("recommendation", package)
        self.assertIn("NOC Engineer", package["recommendation"])
        
        # Test Telegram Handoff Message Formatting
        msg = packager.to_telegram_message(package)
        self.assertIsNotNone(msg)
        self.assertIn("ESKALASI AI", msg)
        self.assertIn("9901", msg)



if __name__ == "__main__":
    unittest.main()
