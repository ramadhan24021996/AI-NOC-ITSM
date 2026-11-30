import os
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)
AI_CORE = os.path.join(ROOT, "04_otak_ai_python")
for sub in ("", "2_penghubung_ai_molecules", "3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai"):
    p = os.path.join(AI_CORE, sub) if sub else AI_CORE
    if p not in sys.path:
        sys.path.insert(0, p)

from governance.sop_canary_deployment import SOPCanaryDeploymentEngine


def test_p32_rag_engine_excludes_deprecated_archived_rejected_in_all_paths():
    import glob
    engines_dir = os.path.join(
        AI_CORE,
        "3_fitur_ai_organisms",
        "pengawas_aturan_dan_hakim_ai",
        "engines",
    )
    src = ""
    for path in sorted(glob.glob(os.path.join(engines_dir, "rag_*.py"))):
        with open(path, "r", encoding="utf-8") as f:
            src += f.read() + "\n"

    # All 3 SQL retrieval paths (pgvector, BM25 FTS, ILIKE fallback) must exclude DEPRECATED, ARCHIVED, REJECTED
    assert src.count("COALESCE(status, 'ACTIVE') NOT IN ('DEPRECATED', 'ARCHIVED', 'REJECTED')") >= 3


def test_p32_sop_canary_separates_control_and_canary_arms(tmp_path):
    reg_file = str(tmp_path / "canary_reg.json")
    eng = SOPCanaryDeploymentEngine(storage_file=reg_file)
    eng.register_new_sop("SOP-TEST-01", "Restart Spooler", "new_cmd", previous_version_content="old_cmd")

    # 1. Recording 6 successes on CONTROL arm must NOT promote the canary arm!
    for _ in range(6):
        eng.record_result("SOP-TEST-01", is_success=True, side_effect_detected=False, arm="control")
    entry = eng.registry["SOP-TEST-01"]
    assert entry["canary_stage"] == SOPCanaryDeploymentEngine.STAGE_10
    assert entry["metrics"]["total_evaluations"] == 0
    assert entry["control_metrics"]["total_evaluations"] == 6
    assert entry["control_metrics"]["success_rate_pct"] == 100.0

    # 2. Recording a failure on CONTROL arm must NOT roll back the canary arm!
    eng.record_result("SOP-TEST-01", is_success=False, side_effect_detected=True, arm="control")
    assert eng.registry["SOP-TEST-01"]["canary_stage"] == SOPCanaryDeploymentEngine.STAGE_10
    assert eng.registry["SOP-TEST-01"]["control_metrics"]["side_effects"] == 1

    # 3. Recording 5 clean successes on CANARY arm promotes 10% -> 50%
    for _ in range(5):
        eng.record_result("SOP-TEST-01", is_success=True, side_effect_detected=False, arm="canary")
    assert eng.registry["SOP-TEST-01"]["canary_stage"] == SOPCanaryDeploymentEngine.STAGE_50
    assert eng.registry["SOP-TEST-01"]["metrics"]["total_evaluations"] == 5
