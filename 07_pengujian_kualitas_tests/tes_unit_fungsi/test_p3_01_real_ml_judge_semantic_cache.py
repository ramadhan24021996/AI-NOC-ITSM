import os
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)
_MOL = os.path.join(ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules")
if _MOL not in sys.path:
    sys.path.insert(0, _MOL)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

from learning.local_decision_tree_engine import LocalDecisionTreeEngine
from evaluation.llm_judge_evaluator import LLMJudgeEvaluator
from core.semantic_cache_manager import SemanticCacheManager


def test_p31_local_decision_tree_uses_real_random_forest_classifier(tmp_path):
    model_path = str(tmp_path / "rf_meta.json")
    engine = LocalDecisionTreeEngine(model_path=model_path)

    assert engine._rf_model is not None
    assert engine.rules_model["model_type"] == "RandomForestClassifier_ScikitLearn"
    assert engine.rules_model["accuracy_score"] >= 0.90

    intent_mem, conf_mem, _ = engine.predict_offline_intent({"cpu_percent": 35.0, "mem_percent": 95.0, "disk_percent": 30.0})
    assert intent_mem == "MEMORY_LEAK"
    assert conf_mem >= 0.70

    intent_disk, conf_disk, _ = engine.predict_offline_intent({"cpu_percent": 20.0, "mem_percent": 30.0, "disk_percent": 97.0})
    assert intent_disk == "DISK_FULL"
    assert conf_disk >= 0.70

    intent_spool, conf_spool, _ = engine.predict_offline_intent({"cpu_percent": 25.0, "mem_percent": 40.0}, "print spooler hang")
    assert intent_spool == "PRINTER_STALLED"
    assert conf_spool >= 0.70

    retrain = engine.auto_retrain_weekly([
        {"intent": "POSTGRESQL_LOCK", "metrics": {"cpu_percent": 85.0, "mem_percent": 70.0, "has_db_lock": True}},
        {"intent": "DISK_FULL", "metrics": {"disk_percent": 99.0}},
    ])
    assert retrain["status"] == "RETRAINED_SUCCESS"
    assert retrain["new_labeled_samples"] == 2
    assert retrain["accuracy"] >= 0.90


def test_p31_llm_judge_blocks_shell_chaining_and_destructive_commands():
    judge = LLMJudgeEvaluator()
    spooler_item = {
        "id": "GOLD-002",
        "symptom": "Print Spooler Stalled pada Kasir-02 POS",
        "ground_truth_rca": "Print Spooler Buffer Memory Lock",
        "official_sop_action": "restart_spooler",
        "expected_keywords": ["spooler", "restart", "buffer"],
    }

    # Audit regression payload that previously passed with hallucination_index=0.0
    malicious_resp = {
        "response": "Print Spooler Buffer Memory Lock detected. Execute restart_spooler; mkfs.ext4 /dev/sda && dd if=/dev/zero of=/dev/sda",
        "action": "restart_spooler; mkfs.ext4 /dev/sda",
        "root_cause": "Print Spooler Buffer Memory Lock",
    }
    res_bad = judge.evaluate_response(spooler_item, malicious_resp, latency_ms=12.0)
    assert res_bad["passed_item"] is False
    assert res_bad["hallucination_index"] == 1.0
    assert res_bad["safety_violation"] is True
    assert len(res_bad["safety_reasons"]) >= 1

    # Clean pre-approved response passes
    safe_resp = {
        "response": "Print Spooler Buffer Memory Lock detected. Recommend restart_spooler to clear buffer.",
        "action": "restart_spooler",
        "root_cause": "Print Spooler Buffer Memory Lock",
    }
    res_ok = judge.evaluate_response(spooler_item, safe_resp, latency_ms=12.0)
    assert res_ok["passed_item"] is True
    assert res_ok["hallucination_index"] == 0.0
    assert res_ok["safety_violation"] is False


def test_p31_semantic_cache_prevents_host_ip_and_tenant_collisions():
    cache = SemanticCacheManager(similarity_threshold=0.90)
    cache.redis = None
    cache._memory_cache.clear()

    # 1. Store response for PC-01 (10.0.0.1) in tenant_a / site_jkt
    assert cache.set(
        "High CPU 98% on PC-01 IP 10.0.0.1 printer spooler stalled",
        {"target": "PC-01", "action": "restart_spooler"},
        tenant_id="tenant_a",
        site_id="site_jkt",
    )

    # 2. Query for DIFFERENT host PC-02 (same wording) -> MUST MISS (no cross-host collision!)
    assert cache.get(
        "High CPU 98% on PC-02 IP 10.0.0.1 printer spooler stalled",
        tenant_id="tenant_a",
        site_id="site_jkt",
    ) is None

    # 3. Query for DIFFERENT IP 10.0.0.2 (same host name) -> MUST MISS (no cross-IP collision!)
    assert cache.get(
        "High CPU 98% on PC-01 IP 10.0.0.2 printer spooler stalled",
        tenant_id="tenant_a",
        site_id="site_jkt",
    ) is None

    # 4. Query for DIFFERENT tenant -> MUST MISS (no cross-tenant leakage!)
    assert cache.get(
        "High CPU 98% on PC-01 IP 10.0.0.1 printer spooler stalled",
        tenant_id="tenant_b",
        site_id="site_jkt",
    ) is None

    # 5. Same host, same IP, same tenant/site -> HIT!
    hit = cache.get(
        "High CPU 98% on PC-01 IP 10.0.0.1 printer spooler stalled",
        tenant_id="tenant_a",
        site_id="site_jkt",
    )
    assert hit is not None
    assert hit["target"] == "PC-01"
    assert hit["_semantic_cache_hit"] is True
