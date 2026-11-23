# Checklist Verifikasi Hardening Keamanan & Tata Kelola (Sign-Off Produksi)

**Tanggal Audit Baseline:** 2026-11-23  
**Pembaruan Verifikasi Pasca-Remediasi:** 2026-11-23 (Branch Tip `72c6524` + Live Server Probes `RT-01`–`RT-10`)  
**Tujuan:** Daftar periksa teknis objektif yang memisahkan secara jujur antara item **`LIVE VERIFIED`**, **`FIXED IN CODE / TESTED`**, dan item **`[ ]` BELUM DIEKSEKUSI** (sesuai Rule #6).

---

## A. Layer 0 — Client, Telegram & Extension Hardening
- [ ] `CLIENT_DISTRIBUSI_GO/browser_extension/background.js` mengabaikan tab `incognito`, menyensor query parameters sensitif, dan mengirim `X-OSI-Token` (terpisah dari `OSI_SECURITY_KEY`).
- [ ] Host permissions ekstensi dipersempit hanya ke URL NOC sah (tanpa `*://*.corp/*` atau `http://`).
- [x] `telegram_chat_mappings` bersih dari dummy ID (`123456789`, `987654321`) — **`LIVE VERIFIED`** (`DELETE 4 -> 0` di `osi-postgres` dengan backup `33M` + CSV, `RT-04`).
- [x] `handleCallbackQuery` memvalidasi `isAdminAuthorized` / `isTelegramCallbackAuthorized`, anti-replay `callback_query_id`, validasi regex ID, dan `html.EscapeString(originalText)` — **`LIVE VERIFIED`** (`osi-telegram-bot` rebuilt dari `fad3f1b` + `go test -race` PASS).
- [x] `handleMessageUpdate` mengecek otorisasi sender **sebelum** mengunduh/mengunggah attachment, dan `downloadAndUploadTelegramFile` memblokir redirect SSRF, membatasi 10 MiB, serta men-scrub token bot — **`LIVE VERIFIED`** (`osi-telegram-bot` rebuilt + `go test -race` PASS).
- [x] `JarvisTelegramGateway` (`telegram_bot_adapter.py`) **fail-closed** saat `TELEGRAM_ALLOWED_IDS` kosong, memverifikasi `X-Telegram-Bot-Api-Secret-Token`, memisahkan `TELEGRAM_ADMIN_IDS`, menolak `update_id <= 0`, dan mendukung deduplikasi Redis — **`FIXED IN CODE / TESTED / SYNCED`**.
- [x] `/resolve --force` dinonaktifkan (Rule #6 memaksa `PENDING_VERIFICATION`) — **`LIVE VERIFIED`** (`osi-telegram-bot` rebuilt + unit test PASS).

## B. Layer 1 — Web Portal Presentation Security & UI Integrity
- [x] Sanitizer DOM offline fail-closed pada `a-dom-purify.js` (stub noop dihapus) & sanitasi XSS sink pada `m-notify.js`, `m-modal.js`, `o-remote.js`, `security-policies.js`, dan modul DAG — **`LIVE VERIFIED / SYNCED`** (`pytest` + `node --check` PASS).
- [x] Client RBAC di `o-nav-router.js` default fail-closed (`[]`, bukan `['all']`/`superadmin`/auto-push `rbac`) — **`LIVE VERIFIED / SYNCED`**.
- [ ] Migrasi penuh JWT dari `sessionStorage`/`localStorage` ke cookie `HttpOnly; Secure; SameSite=Strict` + penghapusan seluruh inline script/CDN eksternal tanpa SRI.
- [ ] Badge governance (`approval_queue.html`) & klaim UI 60 FPS disinkronkan penuh ke metrik 1 Hz aktual.

## C. Layer 2 & Layer 3 — Nginx, REST API, WebSocket, Ingestion, Launcher & Relay
- [x] Nginx (`:80` & `:9443`) + Go `SecurityHeadersMiddleware` (`72c6524`) menonaktifkan akses anonim ke `/uploads/` & `/webhook/` (`HTTP 403`), menegakkan `X-Frame-Options: DENY`, CSP tunggal ketat tanpa `unsafe-eval` (`proxy_hide_header` aktif), dan HSTS (`:9443`) — **`LIVE VERIFIED`** (`RT-07`, `RT-09`).
- [x] `middleware.go` menghapus pengecualian `/api/jarvis/voice/*`, menegakkan MFA pada `X-API-Key`, dan `auth.go` menolak status `"superseded"` pada refresh dengan single-use rotation — **`LIVE VERIFIED`** (`RT-05`, `go test -race` `14/14` + `8/8` PASS).
- [x] `CheckPermission` / `requireAnyPermission` ditegakkan pada 20 endpoint mutatif (`SaveAIFile` disabled by default di produksi, `Get/Download/ValidateAIFile`, `RunPrinterHardwareDiagnosticTest` + anti-SSRF, `ExecuteSOP`, `RemediateIncident`, `DirectApproveTimeline`, `DeleteSite`, `SaveDevice`, `TriggerOTAUpdate`, `/api/n8n/*`) — **`LIVE VERIFIED`** (`RT-06`, `go test -race` PASS).
- [x] `CheckSameOrigin` WS mencocokkan `host:port` ketat (menghapus port-stripping CSWSH dan menolak empty `Origin` browser `Sec-Fetch-*`) — **`LIVE VERIFIED`** (`osi-dashboard-server` rebuilt + `go test -race` PASS).
- [x] `ingestion_server.go`: `handleBypassCommand`, `auditor_probe`, dan pre-auth `SYNC_KB` dihapus; parsing TCP JSON O(N) berbatas 1 MiB aktif — **`LIVE VERIFIED`** (`RT-01`: `EXECUTE_COMMAND -> FORBIDDEN`, `auditor_probe -> UNAUTHORIZED`).
- [x] `server_auditor.go`: fail-closed saat `execution_token` nil/kosong; rollback & outbound pakai canonical v2 HMAC + `uuid.NewString()`; fallback key literal dihapus — **`LIVE VERIFIED`** (`osi-dashboard-server` rebuilt + `go test -race` PASS).
- [x] `LAUNCHER_SERVICE_GO`: fail-closed saat `LAUNCHER_SESSION_TOKEN` kosong (`503`/`401`), hapus `ExePath` override, validasi ketat `Host/ID/Path` — **`FIXED IN CODE / TESTED`** (`go test -race` PASS; menunggu distribusi binary ke endpoint).
- [x] `portal/relay/main.go`: replay cache, batas body, HTTP timeout, `html.EscapeString`, hapus fallback key — **`LIVE VERIFIED`** (`osi-secure-relay` rebuilt + `go test -race` PASS).

## D. Layer 4 — AI Core, RAG, Governance & Vault Security
- [x] `jarvis_voice_server.py`: verifikasi kriptografis HS256 JWT + mandatory `exp` / `JARVIS_INTERNAL_TOKEN` fail-closed di `_verify_auth()`, tolak spoofing `X-Operator-Role` — **`LIVE VERIFIED`** (`osi-jarvis-voice-server` restarted & healthy + `pytest` PASS).
- [x] `api_router.py`: `POST /api/v1/remediations/execute` memblokir aksi destruktif (`HTTP 403`) dan mengembalikan `HTTP 202 PENDING_VERIFICATION` bila dual-evidence Rule #6 belum terpenuhi — **`LIVE VERIFIED`** (`RT-10a/b` di `osi-python-ai-core`).
- [x] `RAGEngine` & `SemanticCacheManager`: filter `DEPRECATED`/`ARCHIVED`/`REJECTED` pada 3 jalur SQL RAG; isolasi `tenant_id` + `site_id` + host/IPv4 entity fingerprint di `SemanticCacheManager` — **`LIVE VERIFIED`** (`RT-10d` + `pytest` PASS).
- [x] `ObsidianVaultParser`, `SOPRegistryEngine`, `PostMortemVaultExporter`, `KnowledgeAutoBuilder`: tolak symlink & cek `.is_relative_to()`, verifikasi HMAC-SHA256 SOP nyata, sanitasi YAML + redaksi secret, prefix `# ` per baris bash — **`LIVE VERIFIED / SYNCED`** (`pytest` PASS).
- [x] Upgrade `LocalDecisionTreeEngine` (`sklearn.ensemble.RandomForestClassifier`), `LLMJudgeEvaluator` (shell/AST `verify_command_safety`), `SOPCanaryDeploymentEngine` (`arm="control"|"canary"`), `AutoEscalationEngine` (`if/elif` + UTC-aware), `SOPClaritySynthesizer` (hapus stub duplikat) — **`LIVE VERIFIED`** (`RT-10c` + `pytest` PASS).
- [ ] Ganti sisa modul simulasi (`BaumWelchDBNTrainer`, `AutonomousChaosWorker`) dan pasang dependensi lokal opsional (`faster_whisper`, `kokoro_onnx`, `sentence_transformers`) + benchmark IR berlabel.

## E. Layer 5, 6, 7, 8 & 9 — Infra, Brokers, Agents, External & Control Flow
- [x] **Port & Broker Containment (`P0-6`):** `osi-portainer`, `nats-node2`, `pgadmin_container`, `n8n_workflow_engine` seluruhnya terikat ketat ke `127.0.0.1` (`13/13` port internal diverifikasi `ss -tln`, `RT-08`) — **`LIVE VERIFIED`**.
- [x] **Redis Auth, Brokers & Locks:** `docker/redis/redis_auth.conf` (`noeviction`+AOF), `StoreAndForwardEngine` wajib JetStream ACK sebelum `DELETE`, `ActiveCognitiveEngine` fix `nak/ack`, `DistributedLockManager` fail-closed, `ReplaySimulationEngine` blokir rollback simulasi — **`FIXED IN CODE / TESTED / SYNCED`**.
- [x] **HA Compose, RLS SQL & Real ORR Gate (`P4-1`):** `docker-compose.ha.yml` (`no-new-privileges`, `cap_drop: [ALL]`, non-root `10001:10001`, `read_only: true`, `redis-auth`), `migration_p4_row_level_security.sql`, dan `scripts/deployment_gate.py` nyata (`ORR-1`–`ORR-8` PASS) — **`FIXED IN CODE / TESTED`**.
- [x] **Agents & OTA (`P0-2`, `P0-5`, `P1-3`):** Linux Agent canonical v2 HMAC + anti-loopback + persist-before-execute replay store; Windows Agent safe env-var notification + `SCH_TASK` allowlist; ECDSA P-256 OTA verification — **`BUILT & STAGED`** (`build/bin/osi-agent`, `build/bin/agent.exe`; menunggu distribusi ke PC klien endpoint).
- [x] **LDAP & Host Secret Permissions (`P1-1`):** Kedua paket (`portal/dashboard/ldap` & `portal/pkg/auth`) fail-closed TLS/StartTLS tanpa fallback static password & live di `osi-dashboard-server` (`1d5d7d9`/`72c6524`); permission `.env`, `SERVER/.key`, `portal/ai_config.json`, `portal/remote_settings.json` dikunci `0600` — **`LIVE VERIFIED`** (`go test -race` PASS).
- [ ] **PostgreSQL TLS & Live RLS Rollout:** Aktifkan `sslmode=verify-full`, pisahkan user role DB per layanan, eksekusi `migration_p4_row_level_security.sql` setelah koneksi aplikasi mengirim `SET LOCAL app.current_site_id`.
- [ ] **Kubernetes Multi-Site, Kafka SASL+TLS & Live SCA CI:** Manifest K8s/Helm, Kafka consumer nyata, dan migrasi `go-redis/v8` -> `v9`.
