"""Regression & Governance Test Suite for Level 5 Sovereign AIOps (WS-IA7 .. WS-IA9)."""

import asyncio
import re
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock

import pytest

REPO_ROOT = Path(__file__).resolve().parents[2]


def test_ws_ia7_level5_sovereign_aiops_enhancements():
    """
    WS-IA7 Level 5 Sovereign AIOps Architecture:
    1. Domain-Aware + Statistical Z-Score Metric Severity Evaluator in TemporalReasoningEngine
       (fixes packet_loss=5% false-INFO and throughput=500 false-HIGH) + Change-Event Correlation.
    2. Topological Alert Suppression & EpisodeDeduplicator + ActiveDiagnosticProber wired into incident_triage.py.
    3. CausalDAGEngine 4-tuple dependency unpacking + CO_OCCURRING_TOPOLOGY auto-discovery.
    4. RAGEngine Hybrid RRF Golden SOP & Freshness Calibration + Golden SOP Crystallizer in incident_learning.py.
    5. ActionVerifier Pre-Remediation Snapshot, Regression Detection, and Rule #6 T_post >= T_exec freshness check.
    """
    from cognition.temporal_reasoning_engine import (
        evaluate_metric_severity,
        TemporalReasoningEngine,
    )
    from cognition.diagnostic_prober import (
        EpisodeDeduplicator,
        ActiveDiagnosticProber,
    )
    from engines.rag_engine import RAGEngine
    from verification.action_verifier import ActionVerifier

    # 1. Domain-aware metric severity evaluation
    assert evaluate_metric_severity("packet_loss", 5.5) == "CRITICAL"
    assert evaluate_metric_severity("packet_loss", 1.5) == "HIGH"
    assert evaluate_metric_severity("latency_ms", 350.0) == "CRITICAL"
    assert evaluate_metric_severity("throughput_mbps", 500.0, [490.0, 500.0, 505.0, 495.0]) == "INFO"
    assert hasattr(TemporalReasoningEngine, "correlate_recent_changes")

    # 2. EpisodeDeduplicator & ActiveDiagnosticProber
    dedup = EpisodeDeduplicator(db_conn=None)
    res = dedup.find_or_correlate_active_episode("PC-01", "Packet loss 10%")
    assert res["is_duplicate_episode"] is False
    prober = ActiveDiagnosticProber(db_conn=None, nc=None)
    assert hasattr(prober, "run_pre_triage_probes")

    triage_src = (REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/supervisor/handlers/triage_preflight.py").read_text(encoding="utf-8")
    assert "EpisodeDeduplicator" in triage_src
    assert "ActiveDiagnosticProber" in triage_src

    # 3. CausalDAGEngine 4-tuple dependency handling & auto-discovery
    dag_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/causal_dag_engine.py").read_text(encoding="utf-8")
    assert "CO_OCCURRING_TOPOLOGY" in dag_src
    assert "for dep_row in dependencies:" in dag_src

    # 4. RAGEngine RRF Golden SOP calibration & Golden SOP Crystallizer
    rag = RAGEngine()
    fused = rag.reciprocal_rank_fusion(
        vector_results=[
            {"incident_id": "SOP-DRAFT", "freshness_score": 0.6, "status": "DRAFT", "similarity_score": 0.85},
            {"incident_id": "SOP-GOLDEN", "freshness_score": 1.3, "status": "CANONICAL_GOLDEN_SOP", "similarity_score": 0.85},
        ],
        bm25_results=[
            {"incident_id": "SOP-GOLDEN", "freshness_score": 1.3, "status": "CANONICAL_GOLDEN_SOP"},
            {"incident_id": "SOP-DRAFT", "freshness_score": 0.6, "status": "DRAFT"},
        ],
    )
    assert fused[0]["incident_id"] == "SOP-GOLDEN"
    assert fused[0]["is_golden_sop"] is True

    learn_src = (REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/supervisor/handlers/incident_learning.py").read_text(encoding="utf-8")
    assert "GOLDEN SOP CRYSTALLIZER" in learn_src
    assert "CANONICAL_GOLDEN_SOP" in learn_src

    # 5. ActionVerifier Pre-Remediation Snapshot & Regression Detection
    verifier = ActionVerifier(db_conn=None, shadow_mode=True)
    is_reg, reason = verifier._detect_post_remediation_regression(
        {"status": "ONLINE", "packet_loss": 0.0, "cpu_percent": 30.0},
        {"status": "OFFLINE", "packet_loss": 100.0, "cpu_percent": 0.0},
    )
    assert is_reg is True
    assert "regressed from ONLINE to OFFLINE" in reason

    # 6. RollbackEngine positional (db_conn, nc) auto-detection & MultiHostCorrelator / AssetContextEngine
    from verification.rollback_engine import RollbackEngine

    class _DummyDB:
        def cursor(self):
            pass

    class _DummyNC:
        def publish(self):
            pass

    rb = RollbackEngine(_DummyDB(), _DummyNC())
    assert hasattr(rb.db, "cursor")
    assert hasattr(rb.nc, "publish")

    corr_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/analisis_akar_masalah_rca/cognition/correlation_engine.py").read_text(encoding="utf-8")
    assert "if len(all_hosts) < self.MIN_HOSTS_THRESHOLD:" in corr_src
    assert "FROM device_dependencies" in corr_src

    ace_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/analisis_akar_masalah_rca/cognition/asset_context_engine.py").read_text(encoding="utf-8")
    assert "FROM fleet_devices" in ace_src


def test_ws_ia8_distribution_pipeline_and_agent_mesh():
    """WS-IA8: Distribution Pipeline (Jalur Distribusi) and Distribution Agent (Agent Distribusi) audit & verification."""
    # 1. NATS "remediation.execute" & "remediation.rollback" Execution Relay in Go Portal
    srv_dir = REPO_ROOT / "03_logika_server_go/4_pintu_api_dan_satpam_templates/server"
    auditor_src = (srv_dir / "server_auditor.go").read_text(encoding="utf-8")
    rem_worker_src = (srv_dir / "nats_remediation_worker.go").read_text(encoding="utf-8")
    rb_worker_src = (srv_dir / "nats_rollback_worker.go").read_text(encoding="utf-8")
    assert 'QueueSubscribe("remediation.execute", "dashboard-remediation-group"' in rem_worker_src
    assert 'QueueSubscribe("remediation.rollback", "dashboard-remediation-group"' in rb_worker_src
    assert "agentkey.AgentHMACKey()" in auditor_src
    assert "remediation.site.%s.%s" in rem_worker_src
    assert "offline_queue:jobs" in rem_worker_src

    # 2. fleet_devices SQL Schema Alignment (no nonexistent 'name' or 'ip_address' columns)
    ota_src = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/armada_perangkat_dan_printer/fleet_ota.go").read_text(encoding="utf-8")
    assert "hardware_info->>'ip'" in ota_src
    assert "fleet_devices WHERE LOWER(pc_name) = LOWER(?) OR LOWER(COALESCE(hostname, '')) = LOWER(?)" in ota_src

    dp_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/analisis_akar_masalah_rca/cognition/diagnostic_prober.py").read_text(encoding="utf-8")
    assert "hardware_info->>'ip'" in dp_src

    ace_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/analisis_akar_masalah_rca/cognition/asset_context_engine.py").read_text(encoding="utf-8")
    assert "hardware_info->>'ip'" in ace_src
    assert "hardware_info->>'os'" in ace_src

    # 3. Dynamic SHA-256 Checksums in Auto-Upgrade Service
    upgrade_src = (REPO_ROOT / "03_logika_server_go/4_pintu_api_dan_satpam_templates/ingestion/autoupgrade_service.go").read_text(encoding="utf-8")
    assert "CalculateFileSHA256" in upgrade_src
    assert "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" not in upgrade_src

    # 4. Distribution Agent Real OS Command Execution (Axiom Rule #6)
    sub_src = (REPO_ROOT / "02_program_siap_jalan_apps/agen_windows_endpoint/remediation_subscriber.go").read_text(encoding="utf-8")
    assert "executeAgentCommand(cmd.ActionType, cmd.Params)" in sub_src
    assert 'if statusStr == "success" {' in sub_src
    assert 's.sendACK(cmd.CommandID, "ACK_SUCCESS"' in sub_src
    assert 's.sendACK(cmd.CommandID, "ACK_FAILED"' in sub_src

    # 5. Linux Agent Capability Manifest Playbook Registration
    linux_src = (REPO_ROOT / "02_program_siap_jalan_apps/agen_linux_endpoint/command_server.go").read_text(encoding="utf-8")
    assert "CLEAR_SPOOLER" in linux_src
    assert "RESTART_SPOOLER" in linux_src
    assert "EXECUTE_PLAYBOOK_L3_ROUTE_FLUSH" in linux_src
    assert "SERVICE_RESTART" in linux_src


def test_ws_ia9_frontend_backend_api_and_dashboard_alignment():
    """WS-IA9: Comprehensive API, Dashboard, Frontend & Backend Alignment Audit."""
    # 1. Nginx Exact Match Block (Zero-Trust protection for /api/approval without blocking /api/approval_queue)
    nginx_src = (REPO_ROOT / "05_infrastruktur_dan_database/pengaman_gerbang_nginx/nginx_ha.conf").read_text(encoding="utf-8")
    assert "location = /api/approval" in nginx_src
    assert "location ^~ /api/approval" not in nginx_src

    # 2. Go Portal Backend Route Alignment
    incident_src = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/manajemen_insiden/incident.go").read_text(encoding="utf-8")
    assert 'r.GET("/api/fleet/incidents", h.GetIncidents)' in incident_src
    assert 'r.POST("/api/hitl/replay/:id", h.ReplayDLQ)' in incident_src
    assert 'r.POST("/api/hitl/replay_all", h.ReplayAllDLQ)' in incident_src
    assert 'r.POST("/api/hitl/replay-all", h.ReplayAllDLQ)' in incident_src
    assert 'r.POST("/api/v1/enterprise/rag/reindex", h.ReindexRAG)' in incident_src

    api_src = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/armada_perangkat_dan_printer/api.go").read_text(encoding="utf-8")
    assert 'r.GET("/api/health", h.Health)' in api_src
    assert 'r.GET("/api/health/services", h.GetSystemHealth)' in api_src
    assert 'r.GET("/api/printers", h.GetPrintersLive)' in api_src

    # 3. Middleware Public Exact Whitelist Alignment
    mw_src = (REPO_ROOT / "03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware/middleware.go").read_text(encoding="utf-8")
    assert '"/api/health":' in mw_src
    assert '"/api/health/services":' in mw_src
    assert '"/api/ai_command":' in mw_src

    # 4. Portal Guest AI Command Handler
    chat_handler_src = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/obrolan_operator_dan_klien/handler.go").read_text(encoding="utf-8")
    chat_src = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/obrolan_operator_dan_klien/rest_ai_command.go").read_text(encoding="utf-8")
    assert 'r.POST("/api/ai_command", h.AICommand)' in chat_handler_src
    assert "func (h *Handler) AICommand" in chat_src

