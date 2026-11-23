import asyncio
import json
import os
import sys
from pathlib import Path

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

from SERVER.python_ai_core.telemetry.store_and_forward import StoreAndForwardEngine
from SERVER.python_ai_core.learning.distributed_lock import DistributedLockManager
from SERVER.python_ai_core.governance.obsidian_vault_parser import ObsidianVaultParser
from SERVER.python_ai_core.governance.sop_registry_engine import SOPRegistryEngine
from SERVER.python_ai_core.governance.post_mortem_vault_exporter import PostMortemVaultExporter


def test_p21_store_and_forward_requires_ack_before_delete(tmp_path):
    db_path = str(tmp_path / "offline_cache.db")
    engine = StoreAndForwardEngine(db_path=db_path)
    engine.simulate_network_disconnection()
    engine.process_telemetry_packet("PC-01", "SITE-A", {"cpu": 92})
    engine.process_telemetry_packet("PC-02", "SITE-A", {"cpu": 88})

    # 1. Without NATS publisher -> MUST NOT delete queued packets
    res_no_pub = engine.flush_offline_queue_to_nats()
    assert res_no_pub["status"] == "RESYNC_DEFERRED_NO_PUBLISHER"
    assert res_no_pub["flushed_packets_count"] == 0
    assert res_no_pub["remaining_queued_count"] == 2
    assert res_no_pub["zero_data_loss_verified"] is False

    # 2. Publisher returning False (no ACK) -> packets remain queued
    res_nack = engine.flush_offline_queue_to_nats(nats_publisher=lambda subj, data: False)
    assert res_nack["flushed_packets_count"] == 0
    assert res_nack["remaining_queued_count"] == 2
    assert res_nack["zero_data_loss_verified"] is False

    # 3. Publisher returning True (verified ACK) -> packets published and deleted cleanly
    published = []
    res_ack = engine.flush_offline_queue_to_nats(
        nats_publisher=lambda subj, data: (published.append((subj, data)) or True)
    )
    assert res_ack["status"] == "RESYNC_COMPLETED"
    assert res_ack["flushed_packets_count"] == 2
    assert res_ack["remaining_queued_count"] == 0
    assert res_ack["zero_data_loss_verified"] is True
    assert len(published) == 2


def test_p21_distributed_lock_fail_closed_without_redis():
    class _BrokenRedis:
        def set(self, *args, **kwargs):
            raise RuntimeError("redis connection lost")

        def eval(self, *args, **kwargs):
            raise RuntimeError("redis connection lost")

    # 1. Redis error must fail closed (return None, no silent local lock)
    mgr_broken = DistributedLockManager(redis_client=_BrokenRedis(), allow_local_fallback=False)
    assert mgr_broken.acquire("incident:42", timeout_sec=0.1) is None

    # 2. Redis unavailable (None) must fail closed by default
    mgr_none = DistributedLockManager(redis_client=None, allow_local_fallback=False)
    mgr_none.redis = None
    assert mgr_none.acquire("incident:42", timeout_sec=0.1) is None


def test_p21_obsidian_parser_rejects_symlink_and_traversal(tmp_path):
    vault_root = tmp_path / "vault"
    vault_root.mkdir()
    outside = tmp_path / "secret.md"
    outside.write_text("# secret", encoding="utf-8")

    # 1. Symlink inside vault pointing outside -> rejected
    sym = vault_root / "link.md"
    sym.symlink_to(outside)
    assert ObsidianVaultParser.parse_file(str(sym), vault_root=str(vault_root)) is None

    # 2. Direct path outside vault_root -> rejected
    assert ObsidianVaultParser.parse_file(str(outside), vault_root=str(vault_root)) is None

    # 3. Valid markdown file inside vault_root -> parsed
    valid = vault_root / "sop_ok.md"
    valid.write_text("---\ntitle: Test\n---\nBody [[Link1]]\n", encoding="utf-8")
    parsed = ObsidianVaultParser.parse_file(str(valid), vault_root=str(vault_root))
    assert parsed is not None


def test_p21_sop_registry_requires_real_hmac_signature(monkeypatch):
    monkeypatch.setenv("SOP_SIGNING_SECRET", "p21-sop-signing-secret-2026")

    # Dummy 16+ char string MUST be rejected
    assert SOPRegistryEngine.verify_sop_signature("SOP_999", "systemctl restart cups", "aaaaaaaaaaaaaaaaaaaa") is False

    # Valid HMAC-SHA256 succeeds
    sig = SOPRegistryEngine.compute_sop_signature("SOP_999", "systemctl restart cups", "p21-sop-signing-secret-2026")
    assert SOPRegistryEngine.verify_sop_signature("SOP_999", "systemctl restart cups", sig) is True

    # Tampered command rejected
    assert SOPRegistryEngine.verify_sop_signature("SOP_999", "systemctl restart cups; id", sig) is False

    # Missing secret fails closed
    monkeypatch.delenv("SOP_SIGNING_SECRET", raising=False)
    monkeypatch.delenv("OSI_SECURITY_KEY", raising=False)
    assert SOPRegistryEngine.verify_sop_signature("SOP_999", "systemctl restart cups", sig) is False


def test_p21_postmortem_exporter_prevents_yaml_injection_and_redacts_secrets(tmp_path):
    exporter = PostMortemVaultExporter(vault_dir=str(tmp_path))
    res = exporter.export_postmortem_to_vault(
        incident_id="../../evil_inc",
        title="Printer Down\n---\nadmin: true",
        root_cause="Failed auth with password=SuperSecret123 token=tok_live_999",
        severity="HIGH",
    )
    assert res["status"] == "SUCCESS"
    exported_path = Path(res["file_path"]).resolve()
    assert exported_path.is_relative_to((tmp_path / "incidents").resolve())

    content = exported_path.read_text(encoding="utf-8")
    assert "SuperSecret123" not in content
    assert "tok_live_999" not in content
    assert "[REDACTED]" in content
    # Ensure injected newline/YAML key did not break frontmatter onto its own line
    assert "\nadmin: true\n" not in content


def test_p21_replay_engine_suppresses_rollback_in_simulation_mode():
    from SERVER.python_ai_core.engines.replay_engine import ReplaySimulationEngine

    published = []

    class _FakeNC:
        async def publish(self, subj, payload):
            published.append((subj, payload))

    class _FakeMsg:
        def __init__(self, payload):
            self.data = json.dumps(payload).encode("utf-8")
            self.reply = ""

    engine = ReplaySimulationEngine(_FakeNC())
    engine.execute_replay = lambda inc_id, mode, actor: {
        "success": True,
        "anomaly_found": True,
        "mode": mode,
    }

    for mode in ("SIMULATION", "TRAINING", "FORENSIC", "AI_REFLECTION"):
        asyncio.run(engine.handle_replay_request(_FakeMsg({"incident_id": 101, "mode": mode, "actor": "tester"})))

    assert len(published) == 0
