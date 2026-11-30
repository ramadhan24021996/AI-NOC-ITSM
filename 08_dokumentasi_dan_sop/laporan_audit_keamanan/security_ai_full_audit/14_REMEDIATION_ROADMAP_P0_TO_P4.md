# Peta Jalan Remediasi Terprioritas (`P0` – `P4`) — Reversibilitas, Blast Radius & Gate Verifikasi

**Tanggal Audit:** 2026-11-23  
**Prinsip Tata Kelola Eksekusi:** Setiap perbaikan perubahan konfigurasi, database, atau autentikasi wajib dinilai reversibilitas dan blast radius-nya serta dilakukan melalui change control terpisah disertai regresi `go test` + `pytest`. **Tidak ada perubahan destruktif yang dieksekusi selama audit ini.**

---

## Fase P0 — Emergency Containment (0–72 Jam) — *Wajib Sebelum Akses Jaringan*

| Tugas P0 | File / Infrastruktur Target | Aksi Spesifik | Reversibilitas & Blast Radius | Kriteria Lulus (Verifikasi) |
|---|---|---|---|---|
| **P0-1** | `SERVER/go_core/ingestion/ingestion_server.go:674-720,883-945` | Hapus `handleBypassCommand` pre-auth & wajibkan `verifyToken` + validasi payload sebelum `SYNC_KB` / `EXECUTE_COMMAND`; hapus pengecualian `"agent": "auditor_probe"`. | **Mudah direversi** (kode); **Blast Radius:** bisa memutus script internal lama yg mengandalkan `auditor_probe`/`EXECUTE_COMMAND` tanpa token | Koneksi TCP `:18800` dengan `auditor_probe` atau `EXECUTE_COMMAND` tanpa HMAC sah ditolak (`Unauthorized`). |
| **P0-2** | `CLIENT_DISTRIBUSI_GO/linux_agent/main.go:1623-1661` | Port `verifyCommandHMAC` (`security_validation.go`) ke Linux Agent: hapus bypass `127.0.0.1`/`::1`, tolak HMAC legacy `cmd:ts`, wajibkan skew `±300s` & `execution_id`; validasi allowlist `{target}`. | **Mudah direversi**; **Blast Radius:** perintah format legacy `cmd:ts` ke agen Linux akan ditolak (sesuai kebijakan keamanan) | Uji signature legacy `cmd:ts` & request lokal `127.0.0.1` tanpa HMAC ke `:10000` menghasilkan `401/Forbidden`. |
| **P0-3** | Live PostgreSQL `telegram_chat_mappings`; `telegram_bot_listener.go:500-597,635-660`; `telegram_bot_adapter.py:193` | **DB Hygiene (dengan persetujuan admin DB):** Hapus baris dummy `telegram_user_id IN (123456789, 987654321)`. Pada kode: cek `isAdminAuthorized` untuk semua callback (`reject_`, `chat_user_`, dll.); pindahkan `validateTelegramOperator` sebelum `downloadAndUploadTelegramFile`; set Python `JarvisTelegramGateway` fail-closed jika `TELEGRAM_ALLOWED_IDS` kosong. | **Reversibel** (backup row sebelum `DELETE`); **Blast Radius:** memblokir chat Telegram tak terdaftar | Callback tak terotorisasi & `TELEGRAM_ALLOWED_IDS=""` ditolak (`UNAUTHORIZED`); `SELECT * FROM telegram_chat_mappings` bersih dari dummy ID. |
| **P0-4** | `portal/dashboard/api/{ai_handlers.go,printer_hardware_discovery.go,fleet_crud.go,fleet_ota.go,sop_handlers.go}`; `portal/dashboard/incident/incident.go` | Tambah `middleware.CheckPermission` / `requireGovernancePermission` pada `Get/Download/Save/ValidateAIFile` (`SaveAIFile` sebaiknya nonaktif di produksi), `RunPrinterHardwareDiagnosticTest` (ketatkan path regex `/dev/(usb/)?lp[0-9]+` & validasi host), `DirectApproveTimeline`, `RemediateIncident`, `ExecuteSOP`, `DeleteSite`, `SaveDevice`, `TriggerOTAUpdate`, `/api/n8n/*`, serta tutup `/api/jarvis/voice/*` bypass di `middleware.go:275` & `jarvis_voice_server.py:185`. | **Mudah direversi**; **Blast Radius:** akun `viewer` & panggilan voice anonim akan menerima HTTP `401/403` | Integration test RBAC memverifikasi user `viewer` mendapat `403 Forbidden` pada semua endpoint di atas; panggilan voice tanpa JWT valid mendapat `401`. |
| **P0-5** | `portal/server_auditor.go:511-567,621`; `LAUNCHER_SERVICE_GO/main.go:83-105` & `helpers_windows.go:230-331`; `CLIENT_DISTRIBUSI_GO/agent/main.go:1117,1347` | Fail-closed di `server_auditor.go` saat `execution_token == nil` & hapus literal fallback key; fail-closed di `LAUNCHER_SERVICE_GO` saat `LAUNCHER_SESSION_TOKEN == ""` + hapus `payload.ExePath`; ganti `SHOW_NOTIFICATION` Windows dari PowerShell interpolasi ke API toast aman / JSON payload, dan blokir `SCH_TASK` arbitrer. | **Mudah direversi**; **Blast Radius:** Launcher & auditor tanpa env token menolak start/request | Unit test memverifikasi `execution_token` kosong ditolak & `SHOW_NOTIFICATION` kebal injeksi `'; calc.exe #`. |
| **P0-6** | Network / Compose Runtime: `nats-node2`, `osi-portainer`, `n8n_workflow_engine`, `pgadmin_container`, `nginx_ha.conf:109,122`, `SERVER/python_ai_core/routers/api_router.py:284-337` | Hentikan/unbind eksposur `0.0.0.0` pada `nats-node2` (`:4223`), `pgadmin_container` (`:5051`), `n8n` (`:5678`), dan `osi-portainer` (`:9000/:9444`); hapus bypass proxy Nginx `/uploads/` & `/webhook/`; perbaiki key `all_verified` + wajibkan `PolicyEngine` & `ExecutionOrchestrator` pada `/api/v1/remediations/execute`. | **Reversibel (compose up / nginx reload)**; **Blast Radius:** akses admin GUI Portainer/pgAdmin/n8n wajib lewat `127.0.0.1` SSH tunnel/VPN | `ss -tln` mengonfirmasi port internal tidak terikat `0.0.0.0`; `curl` ke `/uploads/` tanpa JWT mengembalikan `401`; `_handle_execute_remediation` return HTTP non-200 saat Rule #6 gagal. |

---

## Fase P1 — Core Auth, XSS, Transport & Crypto Hardening (Minggu 1–2)

1. **Auth, Session, MFA & LDAP:**
   - Batasi toleransi expired JWT `24h` hanya ke `/api/auth/refresh` (`middleware.go:212`).
   - Tolak semua status non-kosong di `blacklist:jti:<jti>` (termasuk `"superseded"`) saat refresh dan masukkan token lama ke blacklist (`auth.go:551`).
   - Wajibkan MFA enrollment ketika `EnforceMFA=true` dan `MFASecret==""`, serta berlakukan cek MFA/policy pada API keys.
   - Hapus fallback `LDAP_OPERATOR_PASSWORD` tanpa pemeriksaan user (`ldap.go:31`) dan wajibkan `ldaps://` / StartTLS; seragamkan env `ENTERPRISE_LDAP_*`.
   - Pisahkan Redis auth blacklist (`noeviction` + AOF) dari Redis cache `allkeys-lru`.
2. **Frontend XSS, Cookie, CSP & SRI (`L1`):**
   - Hilangkan `InnerHTML` mentah di `m-notify.js`, `m-modal.js`, `api-interceptor.service.js`, `o-remote.js`, `security-policies.js`, `schema-validation.js`, `learning-gate.js`, `m-jarvis-cards.js`, `sop.js`, `activity.js`, `browser-monitoring.js`, `show-device-diagnostics.js`, dan seluruh modul DAG.
   - Bundle `dompurify` (>= 3.1.x) secara lokal dalam `/static/vendor/` **tanpa** fallback fail-open noop stub di `a-dom-purify.js`, tambahkan hash SRI untuk CDN jika dipakai, hapus `'unsafe-inline' 'unsafe-eval'` dari CSP Nginx & Go middleware.
   - Migrasi JWT dari `localStorage`/`sessionStorage` ke cookie `HttpOnly; Secure; SameSite=Strict` + CSRF double-submit token terpisah; batasi `deviceIngestExact` menggunakan device token/HMAC; ubah default client RBAC agar fail-closed (`[]`, bukan `['all']`/`superadmin`).
3. **Transport, Relay & OTA Cryptographic Integrity (`L2/L3/L7`):**
   - Paksa HTTPS redirect port `80 -> 443` + HSTS + TLS 1.3 / cipher AEAD di Nginx.
   - Pasang TLS/mTLS & replay nonce cache (Redis `SETNX` 60s) + limit ukuran body + HTTP timeout 15s + `html.EscapeString` pada `portal/relay/main.go`; hapus hardcoded `[REDACTED_*]` di `ingestion_server.go` & `telegram_service.go`.
   - Aktifkan `updater` ECDSA P-256 dengan signature mencakup full JSON (`version + min_os_version + platform + sha256`), sajikan via HTTPS, hapus staging `/tmp` dan `os.TempDir()`, dan gunakan direktori staging `0700` milik root/SYSTEM.
   - Perketat `CheckSameOrigin` WS (`host:port` ketat + tolak empty Origin pada browser endpoint), tambah `SetReadLimit`, `SetWriteDeadline`, dan worker write queue non-blocking di `server_ws.go`/`chat_engine.go`; selaraskan token `X-OSI-Token` pada `CLIENT_DISTRIBUSI_GO/browser_extension`.

---

## Fase P2 — Reliabilitas, Concurrency, Brokers & Rule #6 Data Integrity (Minggu 2–4)

1. **Data Loss & Broker Correctness:**
   - Perbaiki `store_and_forward.py`: publish ke NATS JetStream + verifikasi ACK sebelum `DELETE`.
   - Perbaiki `active_cognitive_engine.py`: cegah `finally: msg.ack()` menimpa `msg.nak()`.
   - Konversi `StartSchedulerSubscriptions` ke `QueueSubscribe` + Redis/PG advisory lock; jadikan `handleSLACheck` dan `WriteAuditLog` atomik dalam transaksi DB.
   - Perbaiki atomisitas **Idempotency Guard Agen** (tulis kunci `"IN_FLIGHT"` di bawah `Lock()` *sebelum* eksekusi perintah; pakai SQLite WAL terkelola dengan TTL di direktori data agen terlindungi, bukan `/tmp`).
   - Selesaikan tabrakan port `10001` pada Linux (`linux_agent` vs `linux_tray_agent.py`), bounded `siteQueues` + `io.LimitReader` pada `:18800`, serta dedup / cooldown alert storm `fleet_incidents` (235k backlog) + TTL kedaluwarsa `ai_approval_logs` (18k backlog).
2. **Distributed Lock & SQLite Migration:**
   - Hapus silent local-lock fallback pada `distributed_lock.py` (fail-closed atau lease PG `pg_try_advisory_lock`) + perbaiki bug deadlock.
   - Hentikan penulisan ke SQLite di kontainer AI `:ro`: migrasikan seluruh tabel `ai_memory_graph`, `model_eval_scorecard`, `dpo_feedback_records`, `conversation_context`, `causal_memory` ke PostgreSQL.
3. **Bug Fungsional Kritis Pipeline AI & Vault (`L4/L6`):**
   - Perbaiki `replay_engine.py` (indentasi cursor `cur` + blokir NATS rollback di `SIMULATION`/`TRAINING`/`FORENSIC`).
   - Perbaiki `CognitiveKPIEngine`/`BaselineBuilder` query `make_interval(hours => %s)` & `incident.go:7373` JSON parameterization.
   - Perbaiki `ObsidianVaultParser` & sync daemons (tolak symlink, enforce `resolve().is_relative_to()`, hubungkan `nc` & RAG reload callback di `daemon_runner.py`), wajibkan tanda tangan HMAC/Ed25519 asli di `SOPRegistryEngine`, terapkan `PrivacyAutoRedactor` di semua Vault exporter, cegah YAML & bash `\n` injection di `PostMortemVaultExporter` & `KnowledgeAutoBuilder`, dan hapuskan penyisipan `GOLDEN` tanpa `embedding`.
   - Perbaiki `AutoEscalationEngine` (`elif` bertingkat + timezone-aware `datetime`), hapus duplikat `run_clarity_synthesizer` & auto-approve SOP di `sop_clarity_synthesizer.py`, perbaiki bug key `all_verified` & `metric` collector yang memalsukan KPI (`incident_triage.py:1481`, `ai_handlers.go:854`).

---

## Fase P3 — Penggantian AI Simulasi menjadi AI Nyata & Terukur (Bulan 1–3)

1. **AI Intelligence Upgrades:**
   - Bangun pelatihan model nyata **`RandomForestClassifier`** (`scikit-learn` sudah ada!) dalam `LocalDecisionTreeEngine` dengan feature extraction dari payload insiden dan validasi cross-validation.
   - Ganti `LLMJudgeEvaluator` dari substring matching menjadi panggilan terstruktur asinkron via `LLMRouter` terhadap Golden Evaluation Dataset (>=100 skenario) + verifier AST shell independen.
   - Hapus `MockOutputSynthesizer` pada `RegressionTestRunner`/`PromptABTester`; pisah metrik arm kontrol vs canary di `SOPCanaryDeploymentEngine`.
   - Implementasikan EM Forward-Backward nyata (atau kalibrator berbasis logistik/isotonic) pada DBN Trainer dan perbaiki `ReplayValidationPipeline` agar menguji matriks kandidat yang benar.
   - Implementasikan Semantic/Markdown Chunker + `tenant_id/site_id` ACL di `RAGEngine` & `SemanticCacheManager` (ganti N+1 Redis RTT dengan RediSearch HNSW / pgvector HNSW index; lindungi pengenal host `PC-XX` & IPv4; hentikan fallback SHA-256 hash pseudo-vector ke kolom embedding Gemini).
   - Aktifkan Cross-Encoder lokal (`sentence-transformers`) serta pipeline CI **IR Benchmark** nyata (`Recall@5`, `MRR`, `NDCG@10`), dan pasang `faster_whisper`/`kokoro_onnx` bila Voice Engine ditargetkan berjalan offline.

---

## Fase P4 — Enterprise HA, Supply Chain Attestation & Kubernetes Multi-Site (Bulan 3–6)

1. Konfigurasikan **3-node NATS JetStream Cluster** persisten ber-TLS & **PostgreSQL Primary + Streaming Replica** teruji failover + PgBouncer + Redis Sentinel.
2. Terapkan container non-root (`USER 10001`), `readOnlyRootFilesystem`, `cap_drop: [ALL]`, pin seluruh base image dengan `@sha256:` dan seluruh paket Go/Python dengan hash (`pip-compile --generate-hashes`), migrasi `go-redis/v8` ke `redis/go-redis/v9`.
3. Ganti skrip SCA & ORR gate palsu (`generate_sbom_and_scan_sca.sh`, `deployment_gate.py`) dengan integrasi CI nyata (`govulncheck`, `pip-audit`, `trivy`, `syft`, `playwright`/frontend XSS test, dan `cosign`).
4. Implementasikan **Kafka consumer nyata**, DNS/DHCP API connector nyata (PowerDNS/ISC/MS), dan cetak biru **Kubernetes/Helm Multi-Site** beserta Service Mesh mTLS (`Istio`/`Cilium`) dan PostgreSQL Row-Level Security (`RLS`) per site/tenant.


---

## Status Eksekusi Roadmap (`2026-11-23`, Tip Terisolasi `72c6524`)

| Fase | Scope | Commit | Fixed in Code | Tested | Runtime / Live Verified |
|---|---|---|---:|---:|---|
| **P0-1..P0-6** | Pre-auth `:18800`, Linux/Win Agent, Telegram Bot/DB, Portal RBAC/Voice, Auditor/Launcher, Nginx/Compose/Rule #6 | `460c734` | **YES** | **YES** | **YES (Server/DB/Nginx/Ports)**; Endpoint binaries `osi-agent`/`agent.exe` **STAGED** |
| **P1-1..P1-3** | LDAP TLS/StartTLS (kedua paket), MFA API key, Refresh rotation, Auth Redis, DOMPurify/XSS/CSP/HSTS, ECDSA OTA, Relay, WS CSWSH | `feb3a33`..`72c6524` | **YES** | **YES** | **YES (Server/Nginx/JS/Relay/WS)**; Endpoint OTA rollout **STAGED** |
| **P2-1..P2-2** | JetStream ACK, NATS `nak/ack`, DistributedLock fail-closed, Replay guard, Vault/SOP HMAC, Escalation `elif`/UTC, Clarity stub, AutoBuilder bash | `3f66af5`, `2690529` | **YES** | **YES** | **YES (Live AI Stack Restarted)** |
| **P3-1..P3-2** | Real `sklearn` RandomForest, AST/shell `LLMJudgeEvaluator`, Host/IP/Tenant `SemanticCacheManager`, RAG status filter, Canary arm separation | `e7e43a1`, `fad3f1b` | **YES** | **YES** | **YES (Live `osi-python-ai-core` `RT-10`)** |
| **P4-1** | PG Multi-Site RLS SQL, HA Compose non-root/`cap_drop`/`redis-auth`, Real ORR Gate `deployment_gate.py`, Deployment Runbook | `012c8a9`, `8178a6f` | **YES** | **YES** (`ORR-1`–`8`) | **CODE / STAGED** (RLS SQL menunggu koordinasi session `app.current_site_id`) |
