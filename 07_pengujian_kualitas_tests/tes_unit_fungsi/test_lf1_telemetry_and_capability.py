"""
LF-1 Learning Framework — Metrics, Telemetry Validation, Feature Registry & Capability Tests
"""
import asyncio
import hashlib
import json
import logging
import os
import sys
import time
import unittest

_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "../.."))
sys.path.insert(0, os.path.join(_ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules"))
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

logging.basicConfig(level=logging.WARNING)

# ==============================================================================
# 6. Metrics Tests
# ==============================================================================
class TestPrometheusMetricsTracker(unittest.TestCase):
    """Tests for PrometheusMetricsTracker."""

    def setUp(self):
        from learning.metrics.metrics_impl import PrometheusMetricsTracker
        self.tracker = PrometheusMetricsTracker()
        self.tracker._redis = None  # Disable Redis for tests

    def test_record_increments_count(self):
        from learning.metrics.interfaces import LearningKPI
        self.tracker.record(LearningKPI.LEARNING_ACCURACY, 0.85)
        self.assertEqual(self.tracker._counts[LearningKPI.LEARNING_ACCURACY], 1)

    def test_average_calculated_correctly(self):
        from learning.metrics.interfaces import LearningKPI
        self.tracker.record(LearningKPI.LEARNING_ACCURACY, 0.8)
        self.tracker.record(LearningKPI.LEARNING_ACCURACY, 0.9)
        avg = self.tracker.average(LearningKPI.LEARNING_ACCURACY)
        self.assertAlmostEqual(avg, 0.85, places=4)

    def test_min_max_tracked(self):
        from learning.metrics.interfaces import LearningKPI
        self.tracker.record(LearningKPI.FALSE_POSITIVE, 0.03)
        self.tracker.record(LearningKPI.FALSE_POSITIVE, 0.12)
        self.tracker.record(LearningKPI.FALSE_POSITIVE, 0.05)
        self.assertAlmostEqual(self.tracker._mins[LearningKPI.FALSE_POSITIVE], 0.03, places=4)
        self.assertAlmostEqual(self.tracker._maxs[LearningKPI.FALSE_POSITIVE], 0.12, places=4)


    def test_history_capped_at_500(self):
        from learning.metrics.interfaces import LearningKPI
        for i in range(600):
            self.tracker.record(LearningKPI.TOKEN_COST, float(i))
        self.assertEqual(len(self.tracker._history[LearningKPI.TOKEN_COST]), 500)

    def test_exposition_contains_all_kpis(self):
        from learning.metrics.interfaces import LearningKPI
        self.tracker.record(LearningKPI.LEARNING_ACCURACY, 0.9)
        output = self.tracker.exposition()
        for kpi in LearningKPI:
            self.assertIn(kpi.value, output)

    def test_summary_returns_all_kpis(self):
        summary = self.tracker.summary()
        from learning.metrics.interfaces import LearningKPI
        for kpi in LearningKPI:
            self.assertIn(kpi.value, summary)

    def test_reset_clears_all(self):
        from learning.metrics.interfaces import LearningKPI
        self.tracker.record(LearningKPI.LEARNING_ACCURACY, 0.9)
        self.tracker.reset()
        self.assertEqual(len(self.tracker._counts), 0)
        self.assertEqual(self.tracker._total_records, 0)


# ==============================================================================
# 7. Feature Validator Tests
# ==============================================================================
class TestTelemetryFeatureValidator(unittest.TestCase):
    """Tests for TelemetryFeatureValidator."""

    def setUp(self):
        from learning.feature_store.validators.validator_impl import TelemetryFeatureValidator
        self.validator = TelemetryFeatureValidator()
        self.valid_payload = {
            "header": {"protocol_version": "v6.1", "message_type": "TELEMETRY", "message_id": "m-1"},
            "routing": {"tenant_id": "customer-B", "device_id": "pc-202"},
            "payload": {"metric_class": "TCP", "value": 0.0, "quality_score": 0.85},
        }

    def test_validate_schema_valid(self):
        self.assertTrue(self.validator.validate_schema(self.valid_payload))

    def test_validate_schema_missing_header(self):
        bad = {"payload": self.valid_payload["payload"]}
        self.assertFalse(self.validator.validate_schema(bad))

    def test_validate_schema_missing_payload_fields(self):
        bad = dict(self.valid_payload)
        bad["payload"] = {"metric_class": "TCP"}  # missing value, quality_score
        self.assertFalse(self.validator.validate_schema(bad))

    def test_validate_tenant_isolation_valid(self):
        self.assertTrue(self.validator.validate_tenant_isolation(self.valid_payload))

    def test_validate_tenant_isolation_missing_tenant(self):
        bad = dict(self.valid_payload)
        bad["routing"] = {"device_id": "pc-1"}  # no tenant_id
        self.assertFalse(self.validator.validate_tenant_isolation(bad))

    def test_validate_tenant_isolation_empty_device_id(self):
        bad = dict(self.valid_payload)
        bad["routing"] = {"tenant_id": "cust-A", "device_id": ""}
        self.assertFalse(self.validator.validate_tenant_isolation(bad))

    def test_validate_checksum_no_checksum_passes(self):
        """No checksum field = optional, should pass."""
        self.assertTrue(self.validator.validate_checksum(self.valid_payload))

    def test_validate_checksum_correct_checksum_passes(self):
        content_str = json.dumps(self.valid_payload["payload"], sort_keys=True)
        checksum = hashlib.sha256(content_str.encode()).hexdigest()
        payload_with_checksum = {**self.valid_payload, "checksum": checksum}
        self.assertTrue(self.validator.validate_checksum(payload_with_checksum))

    def test_validate_checksum_wrong_checksum_fails(self):
        payload_with_bad_checksum = {**self.valid_payload, "checksum": "deadbeef" * 8}
        self.assertFalse(self.validator.validate_checksum(payload_with_bad_checksum))

    def test_validate_quality_range_valid(self):
        self.assertTrue(self.validator.validate_quality_range(self.valid_payload))

    def test_validate_quality_range_out_of_range(self):
        bad = dict(self.valid_payload)
        bad["payload"] = {**self.valid_payload["payload"], "quality_score": 1.5}
        self.assertFalse(self.validator.validate_quality_range(bad))

    def test_validate_quality_range_negative(self):
        bad = dict(self.valid_payload)
        bad["payload"] = {**self.valid_payload["payload"], "quality_score": -0.1}
        self.assertFalse(self.validator.validate_quality_range(bad))

    def test_validate_all_passes_valid_payload(self):
        self.assertTrue(self.validator.validate_all(self.valid_payload))


# ==============================================================================
# 8. Feature Registry Tests
# ==============================================================================
class TestPostgresFeatureRegistry(unittest.TestCase):
    """Tests for PostgresFeatureRegistry (in-memory fallback)."""

    def setUp(self):
        from learning.feature_store.registry.registry_impl import PostgresFeatureRegistry
        self.registry = PostgresFeatureRegistry()
        self.registry._db_available = False  # Force in-memory

    def test_register_feature_metadata(self):
        ok = self.registry.register_feature_metadata({
            "feature_id": "feat-dns-latency",
            "description": "DNS query latency in ms",
            "type": "float",
            "layer": 5,
        })
        self.assertTrue(ok)

    def test_get_feature_metadata_exists(self):
        self.registry.register_feature_metadata({
            "feature_id": "feat-tcp-retransmit",
            "description": "TCP retransmit count",
        })
        meta = self.registry.get_feature_metadata("feat-tcp-retransmit")
        self.assertEqual(meta["feature_id"], "feat-tcp-retransmit")

    def test_get_feature_metadata_not_found(self):
        meta = self.registry.get_feature_metadata("nonexistent-feature")
        self.assertEqual(meta, {})

    def test_cache_hit_after_register(self):
        self.registry.register_feature_metadata({
            "feature_id": "feat-wifi-rssi",
            "description": "WiFi RSSI signal strength",
        })
        # Second get should hit cache
        meta = self.registry.get_feature_metadata("feat-wifi-rssi")
        self.assertIn("feat-wifi-rssi", self.registry._cache)
        self.assertEqual(meta["feature_id"], "feat-wifi-rssi")

    def test_register_requires_feature_id(self):
        ok = self.registry.register_feature_metadata({"description": "No feature_id"})
        self.assertFalse(ok)


# ==============================================================================
# 9. Capability Registry Tests
# ==============================================================================
class TestCapabilityRegistry(unittest.TestCase):
    """Tests for CapabilityRegistry."""

    def setUp(self):
        from learning.registry.registry_impl import CapabilityRegistry
        self.registry = CapabilityRegistry()

    def test_discover_returns_8_capabilities(self):
        manifests = self.registry.discover()
        self.assertEqual(len(manifests), 8)

    def test_discover_populates_internal_manifests(self):
        self.registry.discover()
        self.assertIn("knowledge_store", self.registry._manifests)
        self.assertIn("evaluator", self.registry._manifests)
        self.assertIn("scheduler", self.registry._manifests)
        self.assertIn("audit", self.registry._manifests)
        self.assertIn("metrics", self.registry._manifests)

    def test_validate_valid_manifest(self):
        manifests = self.registry.discover()
        for m in manifests:
            self.assertTrue(self.registry.validate(m))

    def test_check_compatibility_schema_v1(self):
        manifests = self.registry.discover()
        for m in manifests:
            self.assertTrue(self.registry.check_compatibility(m))

    def test_load_evaluator(self):
        self.registry.discover()
        ok = self.registry.load("evaluator")
        self.assertTrue(ok)
        self.assertIsNotNone(self.registry.get("evaluator"))

    def test_load_scheduler(self):
        self.registry.discover()
        ok = self.registry.load("scheduler")
        self.assertTrue(ok)

    def test_load_versioning(self):
        self.registry.discover()
        ok = self.registry.load("versioning")
        self.assertTrue(ok)

    def test_load_metrics(self):
        self.registry.discover()
        ok = self.registry.load("metrics")
        self.assertTrue(ok)

    def test_load_feature_validator(self):
        self.registry.discover()
        ok = self.registry.load("feature_validator")
        self.assertTrue(ok)

    def test_load_feature_registry(self):
        self.registry.discover()
        ok = self.registry.load("feature_registry")
        self.assertTrue(ok)

    def test_activate_loaded_engine(self):
        self.registry.discover()
        self.registry.load("evaluator")
        ok = self.registry.activate("evaluator")
        self.assertTrue(ok)
        self.assertTrue(self.registry._active.get("evaluator"))

    def test_activate_unloaded_engine_fails(self):
        self.registry.discover()
        ok = self.registry.activate("knowledge_store")  # not loaded
        self.assertFalse(ok)

    def test_load_unknown_engine_fails(self):
        ok = self.registry.load("quantum_optimizer")
        self.assertFalse(ok)

    def test_metrics_returns_registry_stats(self):
        self.registry.discover()
        self.registry.load("evaluator")
        self.registry.activate("evaluator")
        stats = self.registry.metrics()
        self.assertEqual(stats["total_registered"], 8)
        self.assertEqual(stats["total_loaded"], 1)
        self.assertEqual(stats["total_active"], 1)

    def test_health_true_when_any_active(self):
        self.registry.discover()
        self.registry.load("evaluator")
        self.registry.activate("evaluator")
        self.assertTrue(self.registry.health())

    def test_health_false_when_none_active(self):
        self.assertFalse(self.registry.health())

    def test_version(self):
        self.assertEqual(self.registry.version(), "1.0.0")

    def test_dependency_status(self):
        self.registry.discover()
        status = self.registry.dependency_status()
        self.assertIn("evaluator", status)
        self.assertIn("scheduler", status)


if __name__ == "__main__":
    unittest.main()
