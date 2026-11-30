# Phase Zero — Inventarisasi Arsitektur, Service Discovery & Baseline Operasional

> **Status Baseline Pra-Remediasi (`2026-11-23`):** Dokumen ini dipertahankan utuh sebagai potret temuan audit pra-remediasi. Untuk status perbaikan pasca-remediasi (`aa1c5c5..72c6524`) dan bukti verifikasi live runtime (Rule #6), rujuk `01_EXECUTIVE_SUMMARY.md` (§4), `10_SECURITY_RISK_SCORECARD_0_TO_100.md` (§5), `13_EVIDENCE_INDEX_AND_TEST_BASELINE.md` (§4), `14_REMEDIATION_ROADMAP_P0_TO_P4.md`, dan `15_SECURITY_HARDENING_CHECKLIST.md`.

**Tanggal Audit:** 2026-11-23  
**Mode:** Read-Only Baseline Verification  

---

## 1. Inventarisasi Struktur Repositori (`file tree` & Komponen Nyata vs Klaim)

| Direktori / File Utama | Fungsi Nyata dalam Repositori | Status Verifikasi |
|---|---|---|
| `portal/` (`main.go`, `dashboard_server.go`, `dashboard/*`, `relay/*`, `pkg/*`, `templates/*`, `static/*`) | Server Portal NOC Go (Gin, `:9999`), Auth/RBAC/JWT, APIs, WebSocket Hub, Secure Relay Go (`:9998`), Frontend SPA (6.605 baris `index.html` + 74 file modul/komponen JS) | **Aktif & Berjalan** (`osi-dashboard-server`, `osi-secure-relay`) |
| `SERVER/go_core/` (`main.go`, `ingestion/*`, `scheduler/*`, `telegram_bot/*`, `security/*`, `collector/*`, `hardening/*`, `database/*`, `discovery/*`) | Ingestion Server Go (`:18800/:18802`), Scheduler ticks NATS, Telegram Bot Listener Go, Collector FTP-share lokal, SNMP/Syslog | **Aktif** (`osi-ingestion-server`, `osi-scheduler-service`, `osi-telegram-bot`) |
| `SERVER/python_ai_core/` (`ai_supervisor.py`, `engines/*`, `cognition/*`, `probabilistic/*`, `governance/*`, `learning/*`, `evaluation/*`, `verification/*`, `daemons/*`, `services/*`, `routers/api_router.py`, `telemetry/*`) | Inti AI Python (Multi-LLM, RAG, DBN, Causal DAG, Policy, Escalation, Daemon Observer, Evaluation, Telemetry ingest & offline spool) | **Aktif** (`osi-python-ai-core`, `osi-ai-daemons`, `osi-ai-rag`, `osi-ai-consensus`, `osi-ai-policy`, `osi-ai-critic`) |
| `SERVER/jarvis/` (`api/jarvis_voice_server.py`, `voice/*`, `agentic/*`, `runtime/*`, `workflow/*`, `hitl/*`, `knowledge/*`, `remediation/*`) | HTTP/RFC6455 Duplex Voice Server (`:8089`), ReAct agentic dispatcher, TTS cloud fallback, WakeWord | **Aktif** (`osi-jarvis-voice-server`; `faster_whisper`/`kokoro_onnx`/`pvporcupine` tidak terpasang di venv) |
| `LAUNCHER_SERVICE_GO/` (`main.go`, `helpers_*.go`) | Daemon peluncur desktop tool remote (RustDesk, AnyDesk, VNC, RDP, Explorer/Notepad) pada `:44600` | **Ada di Kode** (host endpoint sidecar) |
| `CLIENT_DISTRIBUSI_GO/` (`agent/*`, `linux_agent/*`, `updater/*`, `collectors/*`, `browser_extension/*`, `05_SIAP_DISTRIBUSI/*`) | Agen endpoint Windows (`agent.exe`) & Linux (`osi_linux_agent`), OTA updater (`updater.exe` — tidak terhubung di `runAutoUpdateLoop`), ekstensi browser + kolektor dummy | **Terdistribusi & Parsial** (beberapa komponen `remediation_subscriber`/`tier0_self_healing` dead code) |
| `chrome_extension/` | Ekstensi Chrome ke-2 (`manifest.json`, `background.js`, `content.js`) mengirim langsung ke portal `:9999` | **Duplikat Ekstensi** di luar `CLIENT_DISTRIBUSI_GO/browser_extension/` |
| `docker/`, `config/nats_cluster/`, `docker-compose*.yml` | Konfigurasi Nginx HA, Postgres init SQL, Redis, pgAdmin, NATS server + kluster 2-node/3-node HA, Kafka/Zookeeper Compose | **Aktif** (`26` kontainer menyala) |
| `workflows/n8n_enterprise_ai_lifecycle_workflow.json` & `SERVER/integration/n8n/` | Kanvas JSON n8n (16 node) + dispatcher Python | **Discrepancy** (`SERVER/n8n_docker/docker-compose.yml` hilang, target localhost:8000 fiktif) |
| `.github/workflows/ci.yml`, `dependabot.yml`, `scripts/*` | Pipeline CI (Go + Python), generator SCA/SBOM mock, deployment gate mock | **Parsial / Simulasi** |
| **Kubernetes / Helm / FTP Server** | Diklaim pada arsitektur `L8_K8S`, `get_kubernetes_metrics()`, & FTP Collector | **HILANG TOTAL** (0 manifest K8s/Helm, 0 FTP daemon) |

---

## 2. Grafik & Ketimpangan Arsitektur: Rencana vs Kode vs Runtime Live

```mermaid
flowchart LR
    EXT["L0: Browser Ext (2 varian) & Telegram (Go+Py)"] -->|Unauth ingest / Dummy IDs live| NGX["L2: Nginx :80 / :9443 (Port 80 open, /uploads & /webhook bypass)"]
    UI["L1: Web UI (XSS sinks, dual storage JWT)"] --> NGX
    NGX --> PRT["L2/L3: Go Portal :9999 (Missing RBAC di mutasi & AI files)"]
    NGX --> ING["L3: Go Ingestion :18800 (Pre-auth EXECUTE_COMMAND & /api/chat/ws)"]
    PRT -->|"Plaintext HTTP + env secret"| JRV["L4: Jarvis Voice :8089 (Noisy/broken _verify_auth, no Whisper/Kokoro)"]
    PRT --> NATS["L5: osi-nats :4222 (SINGLE NODE, routes=0)"]
    ING --> NATS
    NATS --> AI["L4: 6 AI Containers (./python_ai_core:/app:ro -> SQLite /tmp split-brain)"]
    PRT --> PG["L5: osi-postgres (442 tables, RLS=0, ssl=off, 235k OPEN storm)"]
    PRT --> RED["L5: osi-redis (allkeys-lru evict blacklist, aof=0)"]
    ROGUE["ORPHAN: nats-node2 :4223 (0.0.0.0, auth=None!) + pgadmin_container :5051 + Portainer socket"] -.-> HOST["Docker Host Root Plane"]
```

**Discrepancy Kritis Runtime vs Desain Dokumen:**
1. **NATS HA:** Dokumen/compose HA mengklaim kluster Raft 3-node (`nats1..3`) atau 2-node (`config/nats_cluster`), tetapi runtime `osi-nats` berjalan **tunggal (`routes=0`)**, sedangkan `nats-node2` (versi berbeda `2.14.3` vs `2.9.25`) terekspos di **`0.0.0.0:4223` tanpa autentikasi/TLS**.
2. **PostgreSQL HA:** `docker-compose.ha.yml` mendefinisikan `postgres-replica` tanpa streaming replication; `database.go:274` membuang `readDSN`.
3. **Database `sprint_o.db`:** Dirender di UI topologi sebagai SQLite terpisah, padahal tidak ada — semuanya di PostgreSQL (`portal/sprint_o_api.go`).
4. **Python Venv (`SERVER/python_ai_core/venv`):** Kurang paket kritis yang dirujuk di kode/arsitektur (`faster_whisper`, `kokoro_onnx`, `pvporcupine`, `sentence_transformers`, `chromadb`, `fastapi`, `uvicorn`, `pgmpy`, `dowhy`), namun memasang `sklearn=True` yang justru tidak dipakai `LocalDecisionTreeEngine`.

---

## 3. Baseline Runtime Container (`docker ps -a` & `docker inspect` — 2026-11-23)

Total kontainer di host: **28 (`26 Up`, `2 Exited`)**. Seluruh 26 kontainer aktif memiliki **`CapDrop=[]`**.
- **Berjalan sebagai `root` (`User=`, 19 kontainer):** `osi-dashboard-server`, `osi-python-ai-core`, `osi-telegram-bot`, `osi-portainer` (`docker.sock:ro` di `0.0.0.0:9000,9444`), `osi-ingestion-server` (`0.0.0.0:18800,18802`, `Restarts=2`), `osi-secure-relay` (`0.0.0.0:9998`), `osi-scheduler-service` (`Restarts=1`), `osi-jarvis-voice-server`, `osi-ai-daemons`, `osi-ai-rag`, `osi-ai-consensus`, `osi-ai-policy`, `osi-ai-critic`, `osi-redis`, `osi-postgres`, `osi-nats`, `osi-nginx` (`0.0.0.0:80,9443`), `nats-node1` (`SecOpt=[]`), `nats-node2` (`0.0.0.0:4223,6223,8223`, `SecOpt=[]`), `netdata_master` (`0.0.0.0:19999,8125/udp`). *(Total non-root hanya 7: `n8n_workflow_engine` User=`node` di `0.0.0.0:5678` `SecOpt=[]`, `osi-pgadmin` & `pgadmin_container` (`0.0.0.0:5051`) User=`pgadmin`, `osi-kafka-ui` User=`kafkaui`, `osi-kafka` & `osi-zookeeper` User=`appuser`).*
- **Kontainer Exited (Orphan):** `printserver` (Exited 137, 3 minggu), `openspeedtest` (Exited 137, 2 bulan).

---

## 4. Baseline Konfigurasi Host, Dependensi & CI/CD

- **File Konfigurasi Sensitif Host (Tidak dilacak git `git ls-files` kosong):**
  - `.env` (`0664`), `SERVER/.key` (`0664`), `portal/ai_config.json` (`0664`), `portal/remote_settings.json` (`0664`), `SERVER/n8n_docker/n8n_data/config` (`0644`).
  - Env vars **tidak ditemukan** di `.env`: `OSI_EXT_TOKEN`, `AI_ENABLE_AUTONOMOUS`, `CHAOS_STAGING_ONLY`, `ENABLE_CHAOS_WORKER`, `TELEGRAM_ALLOWED_IDS`, `LAUNCHER_SESSION_TOKEN`, `HMAC_SECRET`, `DB_READ_HOST`, `ALLOWED_ORIGIN`. Mismatch env LDAP: `.env` mendefinisikan `ENTERPRISE_LDAP_*`, Go membaca `LDAP_*`.
- **Dependensi & CI:**
  - `go.mod`: Go `1.26.4`, masih mengimpor `github.com/go-redis/redis/v8 v8.11.5` (archived). `.github/workflows/ci.yml:90` mem-build rilis pakai Go `1.23`, menekan error SQL memakai `|| true`, dan mengabaikan tes `portal/dashboard/api` & frontend.
  - `SERVER/python_ai_core/requirements.txt`: **14 paket tanpa versi pin sama sekali** (`nats-py`, `psycopg2-binary`, `redis`, dll.), tidak mencantumkan `requests` & `scikit-learn`.
  - `.github/dependabot.yml`: hanya mengawasi ekosistem `devcontainers`.

---

## 5. Baseline Pengujian Otomatis (`2026-11-23`)

| Suite Pengujian | Perintah Eksekusi | Hasil Aktual Terukur | Detail Kegagalan / Kesenjangan |
|---|---|---|---|
| **Python Root Governance & Unit Suite** | `pytest tests/unit/ tests/test_K07_voice_no_approval.py tests/test_K09_dual_evidence.py tests/test_K09_executor_simulated.py tests/test_jarvis_voice_governance.py tests/test_ai_incident_analysis_governance.py -q --tb=line` | **`302 passed, 3 failed, 376 subtests passed` (`91.20s`)** | 1) `test_03` & `test_04` (`test_critical_bottleneck_fixes.py`): asersi legacy mengharapkan fast-path bypass yang kini fail-closed HITL; <br>2) `test_ws_ia1_go_portal_rule6_and_nats_approval_contract`: gagal kecocokan string `'"status":      "IN_PROGRESS"'` akibat gofmt spacing di `incident.go` |
| **Go Backend & Agent Test Suite** | `go test ./portal/... ./LAUNCHER_SERVICE_GO/... ./CLIENT_DISTRIBUSI_GO/... ./SERVER/go_core/... -count=1` | **Passed:** `portal`, `auth`, `incident`, `metrics`, `middleware`, `LAUNCHER_SERVICE_GO`, `agent`, `go_core/{ai,config,ingestion,logger,security}` <br>**FAILED:** `portal/dashboard/api`, `SERVER/go_core/database` | - `portal/dashboard/api`: `TestRoutesReconciliation_186vs224` & `TestRoutesRuntime_224EndpointsAudit` gagal karena `POST /api/knowledge/self_learn/:incident_id` membalikkan HTTP `409`; <br>- `go_core/database`: dial `127.0.0.1:5432` refused (PG Docker aktif di `:5433`); <br>- **13 sub-package `[no test files]`** (termasuk `linux_agent`, `scheduler`, `telegram_bot`, `websocket`, `ldap`, `relay`). |
