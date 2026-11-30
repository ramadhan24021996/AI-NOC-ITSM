"""
Regression & Governance Test Suite for AI Incident Analysis (WS-IA1 .. WS-IA5)
==============================================================================
Verifies:
- WS-IA1: Go Portal Strict Rule #6 Dual-Evidence & NATS approval.decision wiring
- WS-IA2: ActionVerifier 'success' contract, POST_REMEDIATION_EVIDENCE, & incident_triage verification trigger fix
- WS-IA3: ConsensusEngine Honest Confidence Degradation (zero hallucinated Winmgmt/Spooler fallback)
- WS-IA4: LLMRouter Process-Wide Singleton, Multi-Key Gemini 3.1/2.5 rotation, & Zombie Retry Loop quarantine
- WS-IA5: 3-Tier Cognitive Funnel & adaptive debate rounds
"""

import asyncio
import re
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock

import pytest

REPO_ROOT = Path(__file__).resolve().parent.parent


def test_ws_ia1_go_portal_rule6_and_nats_approval_contract():
    """
    WS-IA1:
    1. DirectApproveTimeline must NOT increment validated_knowledge_base or broadcast 'RESOLVED'.
    2. DirectApproveTimeline and ApproveMitigation must publish 'approval.decision' to NATS.
    3. GetIncidents must coalesce missing status to 'OPEN', not 'RESOLVED'.
    4. closed_loop.go and state_machine.go must enforce Rule #6 GuardTransition + POST_REMEDIATION_EVIDENCE.
    """
    inc_base = REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/manajemen_insiden"
    insiden_daftar_go = (inc_base / "insiden_daftar.go").read_text(encoding="utf-8")
    timeline_approval_go = (inc_base / "timeline_approval.go").read_text(encoding="utf-8")
    approval_mit_go = (inc_base / "approval_mitigasi.go").read_text(encoding="utf-8")
    closed_loop_go = (inc_base / "closed_loop.go").read_text(encoding="utf-8")
    state_machine_go = (inc_base / "state_machine.go").read_text(encoding="utf-8")

    # 1. GetIncidents default status is 'OPEN'
    assert "COALESCE(s.status, i.raw_data->>'status', 'OPEN') as status" in insiden_daftar_go
    assert "COALESCE(s.status, i.raw_data->>'status', 'RESOLVED') as status" not in insiden_daftar_go

    # 2. DirectApproveTimeline section check
    direct_approve_block = timeline_approval_go.split("func (h *Handler) DirectApproveTimeline")[1].split(
        "func (h *Handler) DirectRejectTimeline"
    )[0]
    assert "validated_knowledge_base" not in direct_approve_block, (
        "DirectApproveTimeline must NEVER run RLOF positive learning on HITL approval click (Rule #6 violation)"
    )
    assert '"incident.resolved"' not in direct_approve_block, (
        "DirectApproveTimeline must NEVER publish or broadcast incident.resolved before execution & verification"
    )
    assert '"approval.decision"' in direct_approve_block
    assert re.search(r'"status":\s+"IN_PROGRESS"', direct_approve_block)

    # 3. ApproveMitigation & RejectMitigation publish approval.decision with approvedIncidentID / rejectedIncidentID
    approve_mit_block = approval_mit_go.split("func (h *Handler) ApproveMitigation")[1]
    assert '"approval.decision"' in approve_mit_block
    assert "approvedIncidentID" in approve_mit_block

    # 4. closed_loop.go enforces 2 consecutive healthy checks + GuardTransition + POST_REMEDIATION_EVIDENCE
    assert "consecutiveHealthy >= 2" in closed_loop_go
    assert "POST_REMEDIATION_EVIDENCE" in closed_loop_go
    assert "GuardTransition(db, incidentID, StatePendingVerification, StateResolved)" in closed_loop_go

    # 5. state_machine.go checks POST_REMEDIATION_EVIDENCE >= EXECUTION_EVIDENCE
    assert "POST_REMEDIATION_EVIDENCE" in state_machine_go
    assert "EXECUTION_EVIDENCE" in state_machine_go
    assert "post_ev.created_at >= exec_ev.created_at" in state_machine_go


def test_ws_ia2_action_verifier_and_triage_background_verification():
    """
    WS-IA2:
    1. ActionVerifier returns {'status': 'SUCCESS', 'success': True, ...} on predicate pass
       and {'success': False, 'failure_reason': ...} on failure.
    2. incident_triage.py runs run_background_verification ONLY when action_executed starts with
       AUTO_EXECUTED or EXECUTING_ (never inside the else: branch!).
    """
    from verification.action_verifier import ActionVerifier

    verifier = ActionVerifier(db_conn=None, rollback_engine=None, shadow_mode=True)
    verifier._fetch_current_metrics = MagicMock(
        return_value={"status": "ONLINE", "cpu_percent": 25.0, "ram_percent": 40.0}
    )

    res = asyncio.run(
        verifier.verify_execution(
            incident_id=101,
            execution_id="exec-101",
            action_name="DEFAULT",
            pc_name="PC-TEST-01",
        )
    )
    assert res["status"] == "SUCCESS"
    assert res["success"] is True

    # Failure path
    fail_res = asyncio.run(
        verifier._handle_failure(101, "DEFAULT", "PC-TEST-01", "exec-101", 0, 50, False, "VERIFY_TIMEOUT")
    )
    assert fail_res["success"] is False
    assert fail_res["failure_reason"] == "VERIFY_TIMEOUT"

    # Check triage execution module indentation & condition
    triage_src = (
        REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/supervisor/handlers/triage_execution.py"
    ).read_text(encoding="utf-8")
    assert 'action_executed.startswith("AUTO_EXECUTED")' in triage_src
    # Ensure run_background_verification is before 'else:\n        exec_id = None'
    idx_verify = triage_src.index("run_background_verification(")
    idx_else_none = triage_src.index("else:\n        exec_id = None")
    assert idx_verify < idx_else_none, "run_background_verification must run inside the if-executed block, NOT in else!"


def test_ws_ia3_consensus_engine_honest_degradation():
    """
    WS-IA3:
    ConsensusEngine._simulated_verdict must NEVER fabricate 0.92 Winmgmt or 0.80 Spooler verdicts.
    When all cloud providers fail, get_consensus_verdict must degrade confidence honestly (<= 0.45)
    and force HIGH risk (HITL) without mutating caller's historical_context list.
    """
    from engines.consensus_engine import ConsensusEngine

    engine = ConsensusEngine()
    degraded = engine._simulated_verdict("Gemini-Test", "INCIDENT: CPU 99%", reason="HTTP 429")
    assert degraded["unavailable"] is True
    assert degraded["confidence"] == 0.0
    assert "Winmgmt" not in degraded["recommended_action"]
    assert "Spooler" not in degraded["recommended_action"]

    # Force all 3 cloud models to return degraded/unavailable verdicts
    engine.execute_model_a_gemini = AsyncMock(return_value=degraded)
    engine.execute_model_b_deepseek = AsyncMock(return_value=degraded)
    engine.execute_model_c_groq = AsyncMock(return_value=degraded)
    engine.execute_model_d_local_nli = AsyncMock(
        return_value={"model": "local-nli", "recommended_action": "Restart Nginx", "confidence": 0.40}
    )

    caller_history = [{"incident_id": 1, "recommended_action": "Restart Nginx", "similarity": 0.91}]
    verdict = asyncio.run(
        engine.get_consensus_verdict(
            incident_details={"type": "CPU_SPIKE", "description": "High CPU on web node"},
            historical_context=caller_history,
        )
    )
    # Caller's list must not be mutated with local_nli_verdict
    assert len(caller_history) == 1
    assert verdict["confidence"] <= 0.45
    assert verdict["risk_level"] == "HIGH"


def test_ws_ia4_llm_router_singleton_and_zombie_retry_quarantine():
    """
    WS-IA4:
    1. get_router() returns the exact same singleton instance across calls, and new LLMRouter()
       instances share _SHARED_COGNITIVE without re-initializing SQLite schemas.
    2. Retired gemini-1.5-flash / gemini-1.5-pro are replaced with gemini-3.1-flash-lite-preview / gemini-2.5-flash.
    3. ai_supervisor.py passes nc_client=nc to ai_retry_handler, and incident_retry.py quarantines NULL device_name rows.
    """
    from engines.llm_router import LLMRouter, get_router

    r1 = get_router()
    r2 = get_router()
    r3 = LLMRouter()
    assert r1 is r2
    assert r1.memory_graph is r3.memory_graph
    assert r1.key_manager is r3.key_manager

    route_low = r1._plan_route(30)
    route_high = r1._plan_route(90)
    all_models = [item["model"] if isinstance(item, dict) else item[1] for item in route_low + route_high]
    assert "gemini-1.5-flash" not in all_models
    assert "gemini-1.5-pro" not in all_models
    assert r1.route_incident(30) == "gemini-3.1-flash-lite-preview"
    assert r1.route_incident(90) == "gemini-2.5-flash"

    sup_src = (REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/ai_supervisor.py").read_text(encoding="utf-8")
    retry_src = (REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/supervisor/handlers/incident_retry.py").read_text(encoding="utf-8")
    assert "await ai_retry_handler(msg, nc_client=nc)" in sup_src
    assert "ABANDONED_NO_DEVICE" in retry_src
    assert "UPDATE incident_states SET status = 'ANALYZING'" in retry_src


def test_ws_ia5_three_tier_cognitive_funnel():
    """
    WS-IA5:
    incident_triage pipeline implements Tier-1 HypothesisEngine fast-track, adaptive max_debate_rounds,
    conditional OutputAdapterFacade synthesis with gemini-3.1-flash-lite-preview, and PENDING_VERIFICATION governance hook.
    """
    hdir = REPO_ROOT / "04_otak_ai_python/4_jalur_layanan_templates/supervisor/handlers"
    triage_src = "\n".join(
        (hdir / f).read_text(encoding="utf-8")
        for f in ("incident_triage.py", "triage_debate.py", "triage_execution.py")
    )
    assert "Tier-1 Deterministic Hypothesis Fast-Track" in triage_src
    assert "max_debate_rounds = 2 if severity_score >= 85 else 1" in triage_src
    assert 'model_version="gemini-3.1-flash-lite-preview"' in triage_src
    assert 'model_version="gemini-1.5-flash"' not in triage_src
    assert 'human_resolution="PENDING_VERIFICATION"' in triage_src


def test_ws_ia6_system_wide_embeddings_taxonomy_and_auditor():
    """
    WS-IA6:
    1. EnterpriseLayerProfile in osi_taxonomy.py provides primary_layer, primary_name,
       secondary_layers, confidence_score, and dict-compatible .get().
    2. LLMRouter provides centralized embed_text_768(text), and knowledge_worker / KnowledgeMemory
       use it with deterministic 768-dim fallback.
    3. docker-compose.yml passes OSI_SECURITY_KEY & volume mounts to ai-consensus, ai-critic,
       ai-policy, ai-rag, and ai-daemons, and defaults ENABLE_CHAOS_MONKEY to false.
    4. portal/state_machine.go enforces Rule #6 Dual-Evidence Binding and portal/server_auditor.go
       checks AI Sub-Agents in agent_heartbeats + AI REST/JARVIS endpoints.
    """
    from cognition.osi_taxonomy import classify_incident_layer
    from engines.llm_router import get_router

    profile = classify_incident_layer("OSPF neighbor down and packet loss on gateway router, HTTP 503 timeout")
    assert isinstance(profile.primary_layer, int)
    assert profile.primary_layer == 3
    assert isinstance(profile.primary_name, str) and profile.primary_name
    assert isinstance(profile.secondary_layers, list)
    assert isinstance(profile.confidence_score, float) and 0.0 < profile.confidence_score <= 1.0
    assert profile.get("primary_layer") == 3

    router = get_router()
    assert hasattr(router, "embed_text_768")

    compose_src = (REPO_ROOT / "05_infrastruktur_dan_database/pengaturan_kontainer_docker/docker-compose.yml").read_text(encoding="utf-8")
    assert "ENABLE_CHAOS_MONKEY=${ENABLE_CHAOS_MONKEY:-false}" in compose_src
    assert "ENABLE_CHAOS_MONKEY=true" not in compose_src

    portal_sm = (REPO_ROOT / "03_logika_server_go/3_fitur_utama_organisms/manajemen_insiden/state_machine.go").read_text(encoding="utf-8")
    assert "RULE_6_VIOLATION" in portal_sm
    assert "POST_REMEDIATION_EVIDENCE" in portal_sm

    auditor_src = (REPO_ROOT / "03_logika_server_go/4_pintu_api_dan_satpam_templates/server/server_auditor.go").read_text(encoding="utf-8")
    assert "aiSubAgentOnlineCount" in auditor_src
    assert 'checkTCP("osi-python-ai-core:8088")' in auditor_src
    assert 'checkTCP("osi-jarvis-voice-server:8089")' in auditor_src

    kw_src = (REPO_ROOT / "04_otak_ai_python/3_fitur_ai_organisms/pembelajaran_mandiri/learning/knowledge_worker.py").read_text(encoding="utf-8")
    assert "with PGConnection() as conn:" in kw_src
    assert "PGConnection().__enter__()" not in kw_src

    pool_src = (REPO_ROOT / "04_otak_ai_python/2_penghubung_ai_molecules/shared/db_pool.py").read_text(encoding="utf-8")
    assert "class _PooledConnectionProxy:" in pool_src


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


def test_ws_ia10_five_sovereign_pillars():
    """WS-IA10: Verification of all 5 Sovereign AIOps Pillars (Level 5 Autonomous AIOps)."""
    # ── PILLAR 1: Multi-Variate & Seasonal Diurnal Anomaly Detection ────────
    from cognition.temporal_reasoning_engine import (
        get_diurnal_multiplier,
        evaluate_multivariate_anomaly,
        evaluate_metric_severity,
    )

    # 1a. Diurnal Multipliers
    peak_mult = get_diurnal_multiplier("cpu_usage", hour=14, is_weekend=False)
    night_mult = get_diurnal_multiplier("cpu_usage", hour=2, is_weekend=False)
    assert peak_mult == 1.08, f"Expected 1.08 during peak business hours, got {peak_mult}"
    assert night_mult == 0.82, f"Expected 0.82 during quiet night hours, got {night_mult}"

    # 1b. Multi-Variate Patterns
    # Silent Deadlock: Low CPU + high queue depth
    deadlock_res = evaluate_multivariate_anomaly({"cpu": 15.0, "queue_depth": 25.0})
    assert deadlock_res["is_multivariate_anomaly"] is True
    assert deadlock_res["pattern_detected"] == "SILENT_DEADLOCK"
    assert deadlock_res["composite_severity"] == "CRITICAL"

    # Memory Thrashing: High RAM + high disk
    thrashing_res = evaluate_multivariate_anomaly({"ram": 92.0, "disk_io": 88.0})
    assert thrashing_res["is_multivariate_anomaly"] is True
    assert thrashing_res["pattern_detected"] == "MEMORY_THRASHING"

    # Network Blackhole: Packet loss + high latency
    blackhole_res = evaluate_multivariate_anomaly({"packet_loss": 8.0, "latency": 250.0})
    assert blackhole_res["is_multivariate_anomaly"] is True
    assert blackhole_res["pattern_detected"] == "NETWORK_BLACKHOLE"

    # Normal Metrics:
    normal_res = evaluate_multivariate_anomaly({"cpu": 40.0, "ram": 55.0, "queue_depth": 2.0})
    assert normal_res["is_multivariate_anomaly"] is False
    assert normal_res["pattern_detected"] == "NORMAL"

    # 1c. Domain Severity with Diurnal Calibration
    # 75% CPU at night (multiplier=0.82, med=57.4, high=65.6, crit=75.4) -> HIGH or CRITICAL
    sev_night = evaluate_metric_severity("cpu", 75.0, hour=2)
    assert sev_night in ("HIGH", "CRITICAL")

    # ── PILLAR 2: Downstream Blast Radius Predictive Simulator ──────────────
    from governance.execution_orchestrator import evaluate_downstream_blast_radius

    class MockCursor:
        def __init__(self, rows):
            self.rows = rows
        def __enter__(self):
            return self
        def __exit__(self, *args):
            pass
        def execute(self, query, params=None):
            pass
        def fetchall(self):
            return self.rows

    class MockConn:
        def __init__(self, rows):
            self.rows = rows
        def cursor(self):
            return MockCursor(self.rows)

    # 2a. Disruptive Action on host with >= 3 downstream dependents -> Downgrades to HITL
    mock_db_3dep = MockConn([
        ("POS-01", "NETWORK", "HIGH"),
        ("POS-02", "NETWORK", "HIGH"),
        ("PRINTER-01", "USB", "MEDIUM"),
    ])
    blast_res = evaluate_downstream_blast_radius(mock_db_3dep, "GATEWAY-01", "SERVICE_RESTART", hour=14)
    assert blast_res["risk_downgrade_required"] is True
    assert blast_res["downstream_count"] == 3
    assert "will disrupt 3 dependent hosts" in blast_res["reason"]

    # 2b. Disruptive Action on host with 1 critical child during peak business hours -> Downgrades to HITL
    mock_db_crit = MockConn([
        ("CORE-DATABASE", "DATABASE", "CRITICAL"),
    ])
    blast_res_crit = evaluate_downstream_blast_radius(mock_db_crit, "DB-SWITCH", "REBOOT", hour=10)
    assert blast_res_crit["risk_downgrade_required"] is True
    assert "affects critical infrastructure" in blast_res_crit["reason"]

    # 2c. Non-disruptive Action (NOTIFY) -> No downgrade
    blast_notify = evaluate_downstream_blast_radius(mock_db_3dep, "GATEWAY-01", "NOTIFY", hour=14)
    assert blast_notify["risk_downgrade_required"] is False

    # ── PILLAR 3: Synthetic Functional Canary Probing in ActionVerifier ─────
    from verification.action_verifier import ActionVerifier
    import asyncio

    # 3a. Printer Canary Probe: Jammed Printer Fails Probe
    class MockPrinterFailCursor:
        def __enter__(self): return self
        def __exit__(self, *args): pass
        def execute(self, q, p=None): pass
        def fetchall(self):
            return [(1, "KASIR-PRINTER", "PAPER_OUT", 5, 0, "Out of paper")]

    class MockPrinterFailDB:
        def cursor(self): return MockPrinterFailCursor()

    verifier_fail = ActionVerifier(db_conn=MockPrinterFailDB())
    canary_fail = asyncio.run(verifier_fail._run_synthetic_canary_probe("CLEAR_SPOOLER", "POS-01"))
    assert canary_fail["canary_passed"] is False
    assert "Hardware printer buffer not cleared" in canary_fail["failure_reason"]

    # 3b. Printer Canary Probe: Healthy Cleared Queue Passes Probe
    class MockPrinterPassCursor:
        def __enter__(self): return self
        def __exit__(self, *args): pass
        def execute(self, q, p=None): pass
        def fetchall(self):
            return [(1, "KASIR-PRINTER", "READY", 0, 100, "")]

    class MockPrinterPassDB:
        def cursor(self): return MockPrinterPassCursor()

    verifier_pass = ActionVerifier(db_conn=MockPrinterPassDB())
    canary_pass = asyncio.run(verifier_pass._run_synthetic_canary_probe("RESTART_SPOOLER", "POS-01"))
    assert canary_pass["canary_passed"] is True
    assert canary_pass["probe_type"] == "PRINTER_BUFFER_CANARY"

    # ── PILLAR 4: Semantic Environment & Constraint Tagging on Golden SOPs ──
    from engines.rag_engine import RAGEngine
    rag = RAGEngine()

    test_vector_results = [
        {
            "incident_id": "KB-WIN-01",
            "title": "Windows Spooler Service Fix",
            "tags": ["target_os:windows", "service:printer", "GOLDEN_SOP_TIER1"],
            "status": "CANONICAL_GOLDEN_SOP",
            "similarity_score": 0.90,
            "confidence": 0.95,
            "freshness_score": 1.4,
        },
        {
            "incident_id": "KB-LINUX-01",
            "title": "Linux CUPS Daemon Restart",
            "tags": ["target_os:linux", "service:printer"],
            "status": "ACTIVE",
            "similarity_score": 0.88,
            "confidence": 0.90,
            "freshness_score": 1.0,
        }
    ]
    test_bm25_results = []

    # 4a. Query with host_os="windows_10": Windows SOP boosted, Linux SOP suppressed
    win_fused = rag.reciprocal_rank_fusion(test_vector_results, test_bm25_results, host_os="windows_10")
    assert len(win_fused) == 1, f"Expected cross-OS Linux SOP to be suppressed, got {len(win_fused)}"
    assert win_fused[0]["incident_id"] == "KB-WIN-01"
    assert win_fused[0]["os_compatibility_score"] == 1.25

    # 4b. Query with host_os="ubuntu_linux": Linux SOP boosted, Windows SOP suppressed
    linux_fused = rag.reciprocal_rank_fusion(test_vector_results, test_bm25_results, host_os="ubuntu_linux")
    assert len(linux_fused) == 1
    assert linux_fused[0]["incident_id"] == "KB-LINUX-01"
    assert linux_fused[0]["os_compatibility_score"] == 1.25

    # ── PILLAR 5: Disconnected Edge Autonomy & Local Offline Survivability ───
    # Verify Go Agent source implementation of offline survivability
    edge_src = (REPO_ROOT / "02_program_siap_jalan_apps/agen_windows_endpoint/edge_anomaly_watcher.go").read_text(encoding="utf-8")
    assert "func (w *EdgeAnomalyWatcher) UpdateWANStatus(connected bool)" in edge_src
    assert "func (w *EdgeAnomalyWatcher) IsWANDisconnected() bool" in edge_src
    assert "3*time.Minute" in edge_src
    assert "sc query spooler" in edge_src

    remed_src = (
        (REPO_ROOT / "02_program_siap_jalan_apps/agen_windows_endpoint/remediation_idempotency.go").read_text(encoding="utf-8")
        + "\n"
        + (REPO_ROOT / "02_program_siap_jalan_apps/agen_windows_endpoint/remediation_subscriber.go").read_text(encoding="utf-8")
    )
    assert "CREATE TABLE IF NOT EXISTS offline_remediation_evidence" in remed_src
    assert "func (s *AgentRemediationSubscriber) RecordOfflineEvidence" in remed_src
    assert "func (s *AgentRemediationSubscriber) SyncOfflineEvidence() int" in remed_src
    assert "telemetry.offline_sync" in remed_src







