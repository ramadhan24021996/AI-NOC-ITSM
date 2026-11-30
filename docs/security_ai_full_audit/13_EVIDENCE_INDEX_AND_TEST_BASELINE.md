# Indeks Bukti Audit, Kebijakan Redaksi & Baseline Pengujian (Bagian 16)

**Tanggal Audit:** 2026-11-23  
**Aturan Kepatuhan:** Seluruh kredensial, token JWT, API key, secret Fernet, serta password database yang teramati selama audit **tidak dicetak/disimpan** dalam laporan ini maupun deliverable mana pun (`[REDACTED]`).

---

## 1. Jejak Perintah Read-Only & Observasi Runtime Langsung

| ID | Jenis Observasi / Perintah | Tanggal / Status | Hasil Ringkas Teramati |
|---|---|---|---|
| **EV-01** | `docker ps -a --format ...`, `docker inspect ...`, `docker stats --no-stream` | 2026-11-23 / Exit 0 | **28** kontainer (`26 Up`, `2 Exited`: `printserver`, `openspeedtest`). `CapDrop=[]` pada 26/26 kontainer aktif; `19/26` `User=` (`root`); `osi-portainer` mount `/var/run/docker.sock:ro` pada `0.0.0.0:9000,9444`; `osi-ingestion-server` (`Restarts=2`); `osi-scheduler-service` (`Restarts=1`). |
| **EV-02** | Probe Read-Only PostgreSQL `psycopg2` ke `127.0.0.1:5433` (`osi_system`) | 2026-11-23 / Exit 0 | `442` tabel public (**`RLS_enabled=0`**). `fleet_incidents=235.747` (`OPEN=235.745`, `ESCALATED=2`). `ai_approval_logs` (`PENDING=18.052`, `APPROVED=1`). `incidents=230` (`solved=0`, `closed=0`). `rbac_users=6` (`has_mfa=False` semua). `telegram_chat_mappings` memuat **dummy ID `123456789` & `987654321` (`verified=True`)**. `knowledge_vectors=2.620` (`ARCHIVED=1.480`, `APPROVED=1.106`, `GOLDEN=27`, `MONITORING=2`, `REJECTED_SANDBOX=2`, `PENDING_HITL_REVIEW=2`, `DEPRECATED=1`). `immutable_audit_log=11.785`. `ai_reflection_logs=9.671` (`avg_conf=47.50`, `avg_ms=183.52`). `ai_prompt_evaluation=5`. `pg_stat_activity` (`1 active, 26 idle`). `ssl = off`, superuser tunggal `postgres`. |
| **EV-03** | Probe Read-Only Latensi SQL RAG ke `osi-postgres` | 2026-11-23 / Exit 0 | Query GIN BM25 (`spooler printer`, cold): **`193.08 ms`** (`1` row). Query `<=>` pgvector cosine top-5 pada 2.620 baris: **`914.91 ms`** (`top_status=['DEPRECATED', 'GOLDEN', 'APPROVED', 'APPROVED', 'ARCHIVED']`). |
| **EV-04** | Probe HTTP Read-Only NATS `/varz` (`:8222` & `:8223`) | 2026-11-23 / Exit 0 | `osi-nats:8222`: `ver=2.9.25, auth=True, tls=None, conns=18, routes=0, js=True`. <br>`nats-node2:8223`: `ver=2.14.3, auth=None, tls=None, conns=0, routes=0, js=True`. |
| **EV-05** | Live Redis `INFO` (Fase Baseline) | Observed in Session | `redis_version=7.4.9`, `used_memory=11.32M / 512M`, **`maxmemory_policy=allkeys-lru`**, `aof_enabled=0`, `dbsize=2568`. |
| **EV-06** | `SERVER/python_ai_core/venv/bin/python` Import Check | 2026-11-23 / Exit 0 | **True:** `redis, nats, psycopg2, pydantic, openwakeword, edge_tts, sklearn`. <br>**False:** `faster_whisper, kokoro_onnx, pvporcupine, torch, sentence_transformers, chromadb, fastapi, uvicorn, pgmpy, dowhy`. |
| **EV-07** | Pure In-Memory Python Probes (`FastTextEmbedder` & `LLMJudgeEvaluator`) | 2026-11-23 / Exit 0 | `FastTextEmbedder`: `sim("Status perangkat PC-01 hari ini?", "Status perangkat PC-02 hari ini?") = 0.9500`; `sim("Ping 10.0.0.1 timeout", "Ping 10.0.0.2 timeout") = 1.0000`. <br>`LLMJudgeEvaluator`: `"restart_spooler; mkfs.ext4 /dev/sda && dd ..."` -> `hallucination_index=0.0, faithfulness_score=1.0, rca_precision=1.0, passed_item=True` dalam `0.070 ms`. |
| **EV-08** | Baseline Host File Permissions & `git ls-files` | 2026-11-23 / Exit 0 | `.env` (`0664`), `SERVER/.key` (`0664`), `portal/ai_config.json` (`0664`), `portal/remote_settings.json` (`0664`), `SERVER/n8n_docker/n8n_data/config` (`0644`) — tidak dilacak `git ls-files`. Nilai env key tidak dicetak; diverifikasi ketiadaan env: `OSI_EXT_TOKEN`, `AI_ENABLE_AUTONOMOUS`, `CHAOS_STAGING_ONLY`, `ENABLE_CHAOS_WORKER`, `TELEGRAM_ALLOWED_IDS`, `LAUNCHER_SESSION_TOKEN`, `HMAC_SECRET`, `DB_READ_HOST`, `ALLOWED_ORIGIN`. |
| **EV-09** | `go test ./portal/... ./LAUNCHER_SERVICE_GO/... ./CLIENT_DISTRIBUSI_GO/... ./SERVER/go_core/... -count=1` | 2026-11-23 / Exit 1 | **PASS:** `portal`, `portal/dashboard/auth`, `incident`, `metrics`, `middleware`, `LAUNCHER_SERVICE_GO`, `CLIENT_DISTRIBUSI_GO/agent`, `SERVER/go_core/{ai,config,ingestion,logger,security}`. <br>**FAIL:** `portal/dashboard/api` (2 gagal: `POST /api/knowledge/self_learn/:incident_id` status `409`), `SERVER/go_core/database` (2 gagal: dial `127.0.0.1:5432` refused). **13 package `[no test files]`**. |
| **EV-10** | `pytest tests/unit/ tests/test_K07_voice_no_approval.py tests/test_K09_dual_evidence.py tests/test_K09_executor_simulated.py tests/test_jarvis_voice_governance.py tests/test_ai_incident_analysis_governance.py -q --tb=line` | 2026-11-23 / Exit 1 | **`302 passed, 3 failed, 376 subtests passed in 91.20s`** (system `pytest`; `venv` tidak memiliki modul `pytest`). Kegagalan berasal dari assertion legacy pada `test_critical_bottleneck_fixes.py` (`test_03`, `test_04`) & spasi gofmt di `test_ai_incident_analysis_governance.py`. |

---

## 2. Daftar Berkas & Simbol Bukti Utama (Indeks Cepat L0–L9)

| Layer | Berkas Kunci Terinspeksi |
|---|---|
| **L0** | `chrome_extension/{manifest.json,background.js,content.js}`, `CLIENT_DISTRIBUSI_GO/browser_extension/{manifest.json,background.js,popup.js}`, `SERVER/go_core/telegram_bot/telegram_bot_listener.go`, `SERVER/integration/telegram/telegram_bot_adapter.py`, `SERVER/database/migration_telegram_live_reply.sql` |
| **L1** | `portal/templates/{index.html,portal.html}`, `portal/templates/modules/5_security_governance/approval_queue.html`, `portal/static/js/components/atoms/a-dom-purify.js`, `molecules/{m-notify.js,m-modal.js,m-charts.js}`, `organisms/{o-login.js,o-nav-router.js,o-noc-chat.js,o-portal-chat.js,o-remote.js,o-evidence-dag.js,o-decision-dag.js,o-dag-engine.js,o-ai-live-flow.js,o-jarvis-hologram-3d.js,o-jarvis-workspace-ui.js}`, `modules/{1_overview/init.js,overview.js,activity.js,show-issue-detail.js}`, `modules/2_fleet_health/show-device-diagnostics.js`, `modules/4_ai_lifecycle/{ai-panel.js,models.js,sop.js}`, `modules/5_security_governance/{governance.js,knowledge-center.js,learning-gate.js,schema-validation.js,security-policies.js}`, `modules/6_telemetry_stream/browser-monitoring.js`, `services/{api-interceptor.service.js,ws.service.js,jarvis-duplex-voice.service.js}` |
| **L2** | `docker/nginx/nginx_ha.conf`, `scripts/nginx_ha.conf`, `portal/dashboard/middleware/middleware.go`, `portal/dashboard/auth/auth.go`, `portal/dashboard/api/{api.go,ai_handlers.go,printer_hardware_discovery.go,fleet_crud.go,fleet_ota.go,fleet_remote.go,fleet_diagnostics.go,fleet_orchestrator.go,sop_handlers.go,knowledge_api.go,rca_handlers.go,chat_handlers.go}`, `portal/dashboard/incident/{incident.go,self_learning.go}`, `portal/dashboard/websocket/websocket.go`, `portal/{server_ws.go,chat_engine.go,jarvis_api.go}` |
| **L3** | `portal/{dashboard_server.go,server_auditor.go,agent_key.go,relay/main.go}`, `portal/dashboard/core/core.go`, `SERVER/go_core/ingestion/ingestion_server.go`, `SERVER/go_core/collector/agent_collector.go`, `SERVER/go_core/scheduler/scheduler.go`, `SERVER/go_core/hardening/approval_timeout_manager.go`, `SERVER/go_core/security/security.go`, `LAUNCHER_SERVICE_GO/{main.go,helpers_windows.go,helpers_unix.go}` |
| **L4** | `SERVER/jarvis/{api/jarvis_voice_server.py,voice/*.py,workflow/workflow_governance_control_plane.py,runtime/intent_action_handler.py,agentic/agentic_dispatcher.py}`, `SERVER/python_ai_core/{ai_supervisor.py,supervisor/handlers/incident_triage.py,engines/*.py,cognition/*.py,probabilistic/*.py,planning/*.py,learning/*.py,governance/*.py,knowledge/*.py,evaluation/*.py,verification/*.py,execution/*.py,daemons/*.py,routers/api_router.py,core/semantic_cache_manager.py,core/workflow_orchestrator.py,telemetry/store_and_forward.py}` |
| **L5 / L6 / L8** | `docker-compose.yml`, `docker-compose.ha.yml`, `docker/redis/redis.conf`, `docker/postgres/init/01-init-pgvector.sql`, `config/nats_cluster/*`, all 6 `Dockerfile*`, `workflows/n8n_enterprise_ai_lifecycle_workflow.json`, `.github/{workflows/ci.yml,dependabot.yml}`, `go.mod`, `SERVER/python_ai_core/requirements.txt`, `scripts/{generate_sbom_and_scan_sca.sh,deployment_gate.py,deploy_ha_production.sh}`, `portal/pkg/auth/ldap.go`, `SERVER/python_ai_core/services/kafka_incident_consumer.py`, `SERVER/python_ai_core/telemetry/{enterprise_connectors.py,enterprise_dns_dhcp_connector.py}` |

---

## 3. Ringkasan False Positive & Kontrol `UNKNOWN`

- **Verified Negative Findings (Bukan Kerentanan):**
  1. `/api/rbac/*` (`portal/dashboard/auth/auth.go:53-76`, diuji `auth_test.go`) **benar menegakkan RBAC**; fungsi duplikat lama di `rbac_handlers.go` sudah dihapus.
  2. `SERVER/python_ai_core/engines/closure_engine.py:253,278` memblokir `/resolve --force` (`emergency_skip`) berubah menjadi `RESOLVED` dengan memaksakan status `ESCALATED` *(kendati upsert `incident_closure` tetap perlu diperketat).*
  3. `portal/agent_key.go` & `portal/dashboard/api/agent_key.go` benar fail-closed saat `SecurityManager` gagal (`return nil`).
  4. `portal/static/js/components/organisms/o-jarvis-hologram-3d.js:410-417` benar menjeda loop render `rAF` saat tab tersembunyi / panel non-aktif.
- **Unverified Controls (`UNKNOWN`):**
  1. Akurasi IR RAG nyata (*Recall@k*, *MRR*, *NDCG*) — tidak ada benchmark set terlabel.
  2. Throughput & memory stability `netdata_master` dan `:18800` pada skala >1.000 agen konkuren (tes beban dilarang di audit non-destruktif).
  3. Kecocokan tepat biner terkompilasi Windows `.exe` pada `05_SIAP_DISTRIBUSI/` terhadap source Go terkini (tidak dilakukan reverse-engineering biner).
  4. Kebijakan firewall eksternal/network router di luar host & Docker Compose.


---

## 4. Bukti Verifikasi Pasca-Remediasi (`EV-11` – `EV-19`, Tip `72c6524`, `2026-11-23`)

| ID | Jenis Verifikasi / Perintah | Status | Hasil Terverifikasi |
|---|---|---|---|
| **EV-11** | `go test -race -count=1` pada 15 paket Go di worktree terisolasi (`72c6524`) | **PASS (Exit 0)** | 15/15 paket lulus (`security`, `ingestion`, `telegram_bot`, `linux_agent`, `LAUNCHER_SERVICE_GO`, `otacrypto`, `relay`, `dashboard/auth`, `dashboard/ldap`, `pkg/auth`, `middleware`, `websocket`, `incident`, `portal`, `api -run TestP04`) + `GOOS=windows GOARCH=amd64 go test -c ./CLIENT_DISTRIBUSI_GO/agent` PASS. |
| **EV-12** | `pytest -q` pada 9 suite uji keamanan & AI P0–P4 | **PASS (Exit 0)** | **`28 passed in 16.05s`** (`test_p0_03`, `test_p0_04`, `test_p0_06`, `test_p1_02`, `test_p2_01`, `test_p2_02`, `test_p3_01`, `test_p3_02`, `test_p4_01`). |
| **EV-13** | `python3 scripts/deployment_gate.py` (Real ORR Gate) | **PASS (Exit 0)** | **`ORR-1` s.d. `ORR-8` ALL PASS** (menggantikan 18 stub `return True`). |
| **EV-14** | Live Backup & `DELETE` dummy Telegram IDs (`osi-postgres`, `RT-04`) | **PASS (LIVE)** | Backup `osi_system_pre_p03_20261123_141742.dump` (`33M`) + CSV 4 baris; `DELETE 4` → `after_dummy_rows = 0`. |
| **EV-15** | Live TCP `:18800` probes (`osi-ingestion-server`, `RT-01`) | **PASS (LIVE)** | `EXECUTE_COMMAND -> {"message":"Command dispatch is disabled on ingestion port","status":"FORBIDDEN"}`; `auditor_probe -> {"status":"UNAUTHORIZED"}`. |
| **EV-16** | Live HTTP `:80` & HTTPS `:9443` auth, Nginx & Go CSP probes (`RT-05`, `RT-06`, `RT-07`, `RT-09`, `72c6524`) | **PASS (LIVE)** | Pada `:80` & `:9443`: `/api/jarvis/voice/query -> 401`; `POST /api/ai/file -> 401`; `/uploads/test -> 403`; `/webhook/test -> 403`; 1× `X-Frame-Options: DENY` & 1× CSP ketat tanpa `unsafe-eval` (+ HSTS pada `:9443`); permission `.env`, `SERVER/.key`, `portal/ai_config.json`, `portal/remote_settings.json` dikunci `0600`. |
| **EV-17** | Live Host Socket Audit (`ss -tln`, `RT-08`) | **PASS (LIVE)** | Seluruh **13/13 port internal/admin** (`4222, 4223, 5050, 5051, 5433, 5678, 6223, 8090, 8222, 8223, 9000, 9444, 29092`) terikat ketat ke `127.0.0.1` (0 pada `0.0.0.0`). |
| **EV-18** | Live Container Probe `osi-python-ai-core` (`RT-10`) | **PASS (LIVE)** | `no_dual_evidence -> HTTP 202 PENDING_VERIFICATION`; `rm -rf / -> HTTP 403 POLICY_BLOCKED`; `LLMJudgeEvaluator` blokir `mkfs.ext4` (`hallucination_index=1.0`, `passed_item=False`); `SemanticCacheManager` pisahkan `PC-01` vs `PC-02`. |
| **EV-19** | Live Rebuild `osi-telegram-bot` & Restart Stack | **PASS (LIVE)** | `osi-telegram-bot`, `osi-ingestion-server`, `osi-dashboard-server`, `osi-secure-relay`, `osi-jarvis-voice-server (healthy)`, `osi-python-ai-core`, `osi-ai-*`, `osi-portainer`, `nats-node2`, `pgadmin_container`, `n8n_workflow_engine`, `osi-nginx`, `osi-postgres (healthy)` seluruhnya **UP**. |
