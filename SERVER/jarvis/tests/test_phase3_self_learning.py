"""
Unit tests for Phase 3 Self-Learning:
  - EpisodicMemory.ingest_verified_resolution enforces Rule #6 (blocks unverified)
  - Ingests verified resolution into facts + device history and makes it recallable
"""
import os
import tempfile
import unittest

from SERVER.jarvis.memory.episodic_memory import EpisodicMemory


class TestPhase3SelfLearning(unittest.TestCase):
    def setUp(self):
        self._tmpdir = tempfile.TemporaryDirectory()
        self.mem = EpisodicMemory()
        self.mem._memory_dir = self._tmpdir.name
        self.mem._devices_file = os.path.join(self._tmpdir.name, "device_history.json")
        self.mem._operators_file = os.path.join(self._tmpdir.name, "operator_profiles.json")
        self.mem._facts_file = os.path.join(self._tmpdir.name, "facts.json")
        self.mem._devices = {}
        self.mem._operators = {}
        self.mem._facts = {}

    def tearDown(self):
        self._tmpdir.cleanup()

    def test_blocks_unverified_resolution_rule6(self):
        res = self.mem.ingest_verified_resolution(
            incident_id=999,
            device_id="KASIR-01",
            flag="SPOOLER_DOWN",
            root_cause="Print Spooler stopped",
            resolution="Restart Spooler",
            rule6_verified=False,
        )
        self.assertFalse(res["ingested"])
        self.assertEqual(res["reason"], "RULE_6_UNVERIFIED")
        self.assertEqual(len(self.mem._facts), 0)

    def test_ingests_rule6_verified_resolution_and_recalls(self):
        res = self.mem.ingest_verified_resolution(
            incident_id=1896725,
            device_id="LINUX-it-mkt-NUC12WSH-B",
            flag="FLEET_WATCHDOG",
            root_cause="Scheduled Printer Test failed",
            resolution="RESTART_SERVICE_SPOOLER verified RUNNING",
            confidence=0.95,
            rule6_verified=True,
            vector_id="PM-VERIFIED-1896725",
        )
        self.assertTrue(res["ingested"])
        self.assertEqual(res["total_facts"], 1)
        self.assertIn("LINUX-IT-MKT-NUC12WSH-B", self.mem._devices)
        recalled = self.mem.recall("printer spooler watchdog")
        self.assertTrue(len(recalled) >= 1)
        self.assertIn("1896725", recalled[0]["fact"])


if __name__ == "__main__":
    unittest.main()
