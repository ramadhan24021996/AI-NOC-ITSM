# Scorecard Risiko & Keamanan Sistem (Skala 0–100) — Bagian 13

**Tanggal Audit:** 2026-11-23  
**Mode:** Read-Only Evidence-Based Audit  

---

## 1. Rubrik Penilaian Konservatif (0–100)

- **Baseline per komponen:** dimulai dari `100` poin, lalu dikurangi secara konservatif berdasarkan kerentanan/cacat terverifikasi aktual:
  - **Confirmed Critical (RCE / Pre-Auth Bypass / Socket Escape / Secret Exposure / Cross-Layer HITL Override):** `-25` s/d `-35` poin
  - **Confirmed High (Stored/DOM XSS / Auth Bypass / Plaintext Secret/Transport / SSRF / Broken Quorum / TOCTOU):** `-12` s/d `-20` poin
  - **Confirmed Medium / Defect (Unbounded buffer / Cache collision / Hardcoded mock fallback / Missing metrics):** `-5` s/d `-10` poin
  - **Missing Critical Control (Zero TLS, Zero RLS, Missing K8s/SCA):** `-10` s/d `-20` poin
- **Rentang Rating:**
  - `90–100`: Production Hardened
  - `75–89`: Acceptable with Minor Hardening
  - `50–74`: Moderate-High Risk (Gating Required)
  - `30–49`: High Risk (Unsafe for Untrusted Networks)
  - `0–29`: **Critical Risk (Immediate Containment Required)**

---

## 2. Skor Keamanan Per-Lapisan & Per-Komponen (`0–100`)

| Layer | Komponen / Domain Audit | Skor (0–100) | Rating Risiko | Pengemudi Pengurangan Skor Utama (Terverifikasi) |
|---|---|---:|---|---|
| **L0** | Browser Extensions & Local Relay | **38** | High | Auth mismatch (`X-OSI-Token`), HTTP plaintext `127.0.0.1`/`localhost`, kebocoran full URL tanpa filter incognito, host scope broad |
| **L0** | Telegram Bot Gateway & Adapter | **32** | Critical | Dummy admin ID `123456789`/`987654321` aktif di PG prod, unauth callbacks, pre-auth upload, `/resolve --force`, Python adapter fail-open |
| **L1** | Web Portal Frontend Security (XSS/CSP/SRI/Auth) | **24** | Critical | Wormable WebSocket->Toast XSS (`m-notify.js`), XSS di `o-remote.js`/DAG/telemetry/Wi-Fi SSID, fail-open `DOMPurify` stub, dual `localStorage` JWT, `viewer->all` |
| **L1** | Portal Performance ("60 FPS") & HITL/RAG UI | **31** | High | 1 Hz MetricBucket vs klaim 60 FPS, dead code throttle, HITL/RAG UI XSS (`security-policies.js`, `schema-validation.js`), static cosmetic badges |
| **L2** | Nginx Gateway (`docker/nginx/nginx_ha.conf`) | **40** | High | Auth bypass proxy pada `/uploads/` & `/webhook/`, HTTP plaintext port 80, CSP `'unsafe-inline' 'unsafe-eval'`, legacy cipher di `scripts/` |
| **L2** | HTTP REST API, Auth, Middleware & RBAC | **22** | Critical | Unauth `/api/jarvis/voice/*` (`noc_operator`), `/api/ai_command`, `/api/issues`; 24h expired JWT grace; refresh `"superseded"` bypass; `viewer` AI Python RCE (`SaveAIFile`); printer SSRF/file write; missing RBAC di Incident/SOP/Fleet/N8N; LDAP any-user fallback |
| **L2** | WebSocket Servers (`portal/`) | **34** | High | `CheckSameOrigin` terima empty Origin & abaikan port, blocking write mutex global (`server_ws.go`), zero `SetReadLimit`, chat `client_id` IDOR |
| **L3** | Portal Server Core & `server_auditor.go` | **34** | Critical | Omitted `execution_token` bypass total, fallback key hardcoded, unsigned rollback, non-atomic audit hash chain |
| **L3** | Telemetry Ingestion Server `:18800` | **22** | Critical | Pre-auth TCP `EXECUTE_COMMAND` signing oracle, `auditor_probe` auth bypass, unauth `/api/chat/ws` resolve + eksfiltrasi file `.png/.jpg`, goroutine/buffer OOM DoS |
| **L3** | Scheduler, Cron & `LAUNCHER_SERVICE_GO` | **33** | Critical | Fail-open `LAUNCHER_SESSION_TOKEN`, arbitrary `ExePath`/arg injection & CLI secret; broadcast `Subscribe` scheduler tanpa distributed lock |
| **L3** | Secure Encrypted Relay (`portal/relay/main.go`) | **30** | Critical | HTTP plaintext `:9998`, tidak ada replay cache dalam window 60s, fallback key hardcoded di caller, unbounded Base64 read, zero HTTP timeout |
| **L4** | Python AI Core (Voice, RAG, Governance, Engines) | **27** | Critical | Broken Jarvis `_verify_auth`, REST `/api/v1/remediations/execute` bypass Policy+fake HTTP 200, fake LLMJudge/RF/Chaos, tenant leak SemanticCache & RAG, Vault symlink/traversal/no redaction/weak sig check |
| **L5** | Persistence (PostgreSQL, Redis, SQLite) & Brokers (NATS) | **29** | Critical | `sslmode=disable` + `RLS=0/442` + single PG superuser; broken HA replica; Redis `allkeys-lru` pada JWT blacklist; standalone `osi-nats` vs unauth `nats-node2` exposed `0.0.0.0:4223`; SQLite `:ro` split-brain; `store_and_forward` silent data loss |
| **L6** | Containers, n8n, Replay, CI/CD & SCA | **26** | Critical | Container `User=root` + `CapDrop=[]`; Portainer `docker.sock` exposure; n8n Node 8->9 bypass CAB; `replay_engine` live rollback di simulasi + crash cursor; skrip SCA palsu & ORR gate selalu `True` |
| **L7** | Agents (Windows, Linux, Idempotency & OTA) | **29** | Critical | Linux agent `User=root` + `127.0.0.1` bypass + legacy HMAC (`cmd:ts`) tanpa expiry; Windows PowerShell injection + `schtasks`; idempotency TOCTOU; dead ECDSA OTA + downgrade flaw + HTTP `/tmp` staging |
| **L8** | External Enterprise Integrations (LDAP/Kafka/DNS/K8s) | **26** | Critical | Cleartext `ldap://` + fallback auth; unauth `PLAINTEXT` Kafka & consumer stub; DNS TCP ping only; Kubernetes Multi-Site hilang total (100% mock metrics) |
| **L9** | Dashboard Control Flow & UI Verification | **42** | Medium | 7 terminal dead-end nodes (`L9_MultiAgent`/`CogMem` hilang), `SIMULATED (DEMO)` inspector, wrong token key `noc_token` |

---

## 3. Skor Komposit Platform Keseluruhan

Menggunakan pembobotan eksposur serangan & kekritisan tata kelola (`L2/L3 Backend & Ingestion = 25%`, `L4 AI & Governance = 20%`, `L0/L1 Clients & Portal = 15%`, `L5/L6 Brokers & Infra = 20%`, `L7 Agents & OTA = 15%`, `L8/L9 Ext & Control = 5%`):

- **Skor Keamanan Komposit Platform:** **`29 / 100` (CRITICAL RISK — Tidak Layak Eksposur Jaringan Tidak Dipercaya / Produksi Tanpa Containment P0)**  
- **Skor Tata Kelola & Kepatuhan Rule #6:** **`35 / 100`** *(State machine dasar Go/Python sudah kuat di jalur standar, namun ditembus oleh jalur bypass aktif di Voice, REST `/api/v1/remediations/execute`, Go Portal tanpa RBAC, n8n workflow, dan Ingestion WS).*

---

## 4. Histogram Temuan & Klasifikasi Audit

*(Dihitung berdasarkan pengelompokan temuan unik lintas laporan komponen L0–L9 yang telah terverifikasi langsung pada kode dan runtime)*:

| Kategori Klasifikasi | Estimasi Jumlah Temuan Terkonsolidasi | Contoh Representatif |
|---|---:|---|
| **Confirmed Vulnerability (Critical / High)** | **54** | S01 Pre-auth `EXECUTE_COMMAND` oracle; Linux agent `127.0.0.1` `root` bypass; `SaveAIFile` viewer Python RCE; `RunPrinterHardwareDiagnosticTest` file write/SSRF; Jarvis `_verify_auth` bypass; Nginx `/uploads/` & `/webhook/` bypass; WebSocket->Toast XSS; `allkeys-lru` JWT blacklist eviction; `nats-node2` unauth; Portainer socket mount; dummy Telegram IDs `123456789`/`987654321` live di DB |
| **Confirmed Defect (Functional / Concurrency / Data)** | **32** | `replay_engine.py` closed cursor crash & live rollback di simulasi; `store_and_forward.py` delete without NATS publish; `sop_clarity_synthesizer` duplicate function overwrite; `CognitiveKPIEngine` SQL `INTERVAL '%s'`; `notification`/`escalation` triple-fire & naive datetime; `incident.go:7373` invalid `+` JSON SQL; SQLite `:ro` collision; 60 FPS vs 1 Hz bucket |
| **Missing Implementation / Stub / Fake AI** | **16** | Kubernetes Multi-Site; Kafka consumer; FTP server; real SCA (`generate_sbom_and_scan_sca.sh`); ORR 18 checks (`deployment_gate.py`); real Random Forest (`local_decision_tree_engine.py`); real LLM-as-a-Judge (`llm_judge_evaluator.py`); real Baum-Welch EM; true Redlock; RAG chunking & IR benchmarks; HA streaming Postgres replication; `ai_verifier.py` pre-checks |
| **Verified Negative Findings / False Positives** | **4** | 1. `/api/rbac/*` di `portal/dashboard/auth/auth.go` **terverifikasi memanggil RBAC**, duplikat lama di `rbac_handlers.go` sudah dihapus; <br>2. Python `closure_engine.py` memblokir `emergency_skip -> RESOLVED` (memaksa `ESCALATED`); <br>3. `portal/agent_key.go` fail-closed saat `SecurityManager` gagal (terverifikasi); <br>4. `o-jarvis-hologram-3d.js` sudah mem-pause loop `rAF` saat tab hidden / non-aktif. |
| **Unverified Controls (`UNKNOWN`)** | **4** | Performa IR RAG (Recall@k / MRR / NDCG — tidak ada benchmark terlabel); ketahanan beban nyata `netdata_master` vs ingest HTTP pada skala ribuan endpoint; perilaku biner terkompilasi Windows `.exe` `05_SIAP_DISTRIBUSI` terhadap source Go terkini (biner prebuilt tidak di-disassemble); konfigurasi firewall host/network eksternal di luar container & repo. |


---

## 5. Addendum Postur Risiko Pasca-Remediasi (`2026-11-23`, Tip `72c6524`)

*(Skor di Bagian 2–4 adalah **Baseline Pra-Remediasi `29/100`** sebelum perbaikan.)*

Setelah eksekusi remediasi terisolasi (`P0 → P4`, 99+ berkas, commit tip `72c6524`) dan verifikasi telemetri live server-side (`RT-01`–`RT-10`):

- **Kontrol Kritis yang Sudah Tertutup & Terverifikasi Live (Server-Side):**
  - RCE pre-auth `:18800` (`EXECUTE_COMMAND` / `auditor_probe`) → **CLOSED & LIVE VERIFIED** (`FORBIDDEN`/`UNAUTHORIZED`).
  - Dummy Telegram admin IDs `123456789`/`987654321` di `osi-postgres` → **CLOSED & LIVE VERIFIED** (`0` rows).
  - Eksposur `0.0.0.0` pada `osi-portainer`, `nats-node2`, `pgadmin_container`, `n8n_workflow_engine` → **CLOSED & LIVE VERIFIED** (`13/13` port internal pada `127.0.0.1`).
  - Bypass auth `/api/jarvis/voice/*`, `/uploads/`, `/webhook/`, missing RBAC 20 endpoint Go, `SaveAIFile` prod lock, `server_auditor.go` `execution_token`, Nginx strict CSP/HSTS tanpa `unsafe-eval`, dan Rule #6 `api_router.py` (`202`/`403`) → **CLOSED & LIVE VERIFIED**.
  - `LLMJudgeEvaluator` shell/AST verifier, `SemanticCacheManager` host/IP/tenant isolation, `RAGEngine` status filter, `RandomForestClassifier`, `StoreAndForward` ACK, `DistributedLock` fail-closed, `LDAP` TLS/StartTLS fail-closed (kedua paket), dan `deployment_gate.py` ORR nyata → **FIXED IN CODE & TESTED**.
- **Risiko Residual Terbuka (Menunggu Rollout Lanjutan):**
  1. Distribusi biner `build/bin/osi-agent` & `build/bin/agent.exe` ke PC endpoint klien (`P0-2`, `P0-5`).
  2. Aktivasi TLS internal penuh (`PostgreSQL sslmode=verify-full`, NATS/Kafka mTLS) dan eksekusi migrasi opsional `migration_p4_row_level_security.sql` (`P4-1`).
  3. Migrasi penuh JWT frontend ke cookie `HttpOnly` serta penghapusan kontainer `root` pada sisa image legacy `docker-compose.yml`.
