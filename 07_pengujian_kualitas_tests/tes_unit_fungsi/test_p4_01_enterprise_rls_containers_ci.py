import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
OPS_SCRIPTS = ROOT / "06_alat_bantu_operasional" / "skrip_deploy_dan_pengecekan"
for _p in (str(ROOT), str(OPS_SCRIPTS)):
    if _p not in sys.path:
        sys.path.insert(0, _p)

from deployment_gate import ORRGateEvaluator


def test_p41_real_orr_gate_static_and_config_checks():
    gate = ORRGateEvaluator(repo_root=ROOT, run_subprocess_tests=False)
    assert gate.evaluate_all() is True


def test_p41_rls_migration_is_fail_closed():
    sql = (
        ROOT
        / "05_infrastruktur_dan_database"
        / "riwayat_migrasi_database"
        / "migration_p4_row_level_security.sql"
    ).read_text(encoding="utf-8")
    for tbl in ("fleet_incidents", "fleet_devices", "fleet_printers", "chat_sessions", "ai_approval_logs"):
        assert tbl in sql
    assert "ENABLE ROW LEVEL SECURITY" in sql
    assert "FORCE ROW LEVEL SECURITY" in sql
    assert "app.current_site_id" in sql


def test_p41_orr_gate_fails_closed_on_missing_root(tmp_path):
    bad_gate = ORRGateEvaluator(repo_root=tmp_path, run_subprocess_tests=False)
    assert bad_gate.evaluate_all() is False
