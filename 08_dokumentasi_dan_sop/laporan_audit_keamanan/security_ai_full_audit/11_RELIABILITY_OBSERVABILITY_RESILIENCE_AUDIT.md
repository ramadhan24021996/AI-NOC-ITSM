# Audit Reliabilitas, Observabilitas & Ketahanan Sistem (Reliability, Observability & Resilience)

> **Status Baseline Pra-Remediasi (`2026-11-23`):** Dokumen ini dipertahankan utuh sebagai potret temuan audit pra-remediasi. Untuk status perbaikan pasca-remediasi (`aa1c5c5..72c6524`) dan bukti verifikasi live runtime (Rule #6), rujuk `01_EXECUTIVE_SUMMARY.md` (§4), `10_SECURITY_RISK_SCORECARD_0_TO_100.md` (§5), `13_EVIDENCE_INDEX_AND_TEST_BASELINE.md` (§4), `14_REMEDIATION_ROADMAP_P0_TO_P4.md`, dan `15_SECURITY_HARDENING_CHECKLIST.md`.

**Tanggal Audit:** 2026-11-23  
**Mode:** Read-Only Evidence-Based Audit  

---

## 1. Single Points of Failure (SPOFs) & Ketimpangan Arsitektur HA

| Komponen | Klaim Arsitektur | Realitas Implementasi / Runtime Teramati | Dampak Kegagalan |
|---|---|---|---|
| **NATS JetStream Broker** | 3-Node NATS JetStream HA Cluster | Runtime `osi-nats` (`v2.9.25`) adalah **1 standalone node** (`routes=0, cluster={}`). Compose kluster `config/nats_cluster/docker-compose.nats-cluster.yml` hanya berisi **2 node** (kuorum Raft = 2 -> jatuh jika 1 node mati!), route menunjuk loopback `127.0.0.1`, & tanpa mount volume persisten (`/tmp`). `docker-compose.ha.yml` (3 node) juga tanpa volume `/data/nats`. | Kematian node `osi-nats` memutus 18 koneksi aktif, event remediasi, triage AI, chat thread, dan eskalasi. |
| **PostgreSQL Primary & Replica** | Master-Replica Streaming Replication | Runtime hanya 1 `osi-postgres` (single superuser `postgres`, `ssl = off`). Pada `docker-compose.ha.yml:31-46`, `postgres-replica` adalah instance baru independen **tanpa** `standby.signal`/`pg_basebackup`/`primary_conninfo`; `database.go:274` membuang `readDSN` (`_ = readDSN`). | Downtime PG total menghentikan Portal, Ingestion, Auth, dan Telegram; konfigurasi HA memicu DB split-brain. |
| **Redis State & Lock Store** | Distributed HA Cache + Redlock Quorum | Hanya 1 kontainer `osi-redis` (`maxmemory_policy=allkeys-lru`, `aof_enabled=0`). `DistributedLockManager` menghubungkan 1 node Redis dan diam-diam jatuh ke `threading.Lock()` lokal. | Kegagalan Redis menonaktifkan rate limiting (`checkRateLimit` fail-open), token blacklist, & menyebabkan lock split-brain. Tekanan memori meng-evict key revokasi JWT (`blacklist:jti:*`). |
| **SQLite Kognitif Terdistribusi** | Synchronized AI Cognitive Memory | `./SERVER/python_ai_core` di-mount **Read-Only (`:ro`)** pada 6 kontainer AI (`docker-compose.yml:318..548`). Layanan mem-fallback ke `/tmp/cognitive_memory.db` lokal per kontainer atau gagal tulis (`Attempt to write a readonly database`). | Kontainer Consensus, Critic, Policy, Daemons, dan AI Core tidak berbagi memori graf yang sama dan kehilangan data lokal saat rebuild. |
| **Portal / Nginx Gateway** | Zero-Downtime Scale & Failover | `container_name` eksplisit di `docker-compose.yml` mencegah `docker compose up --scale dashboard-server=2` (`zero_downtime_deploy.ps1` juga menarget service salah `dashboard_server`). Nginx gagal start/proxy error bila `n8n` dipindah atau down karena route hardcode. | Tidak bisa melakukan horizontal scaling portal tanpa modifikasi compose. |

---

## 2. Race Conditions, Deadlocks & Data Corruption

1. **Agent Idempotency Check-Then-Act TOCTOU (`agent/main.go`, `linux_agent/main.go`, `remediation_subscriber.go`):** Ketiganya memakai pola baca (`RLock`) -> eksekusi -> tulis cache (`Lock`). Permintaan paralel identik mengeksekusi remediasi dua kali. Di NATS subscriber, subscription wildcard & spesifik tumpang-tindih memperbesar peluang eksekusi ganda.
2. **Thread Deadlock di `DistributedLockManager` (`learning/distributed_lock.py:89-151`):** Jika Redis down saat `acquire()` (mengambil `local_lock`) lalu pulih sebelum `release()`, `release()` menjalankan Lua script Redis dan melewatkan `local_lock.release()` -> thread worker macet permanen!
3. **Ingestion NATS Scheduler Broadcast (`ingestion_server.go:4295-4402`):** `StartSchedulerSubscriptions` memakai `natsConn.Subscribe(...)` bukan `QueueSubscribe` dan `handleSLACheck` melakukan non-atomic `SELECT` diikuti `UPDATE` — multi-replika akan mencetak audit ganda, SLA alert ganda, dan menghapus audit bersamaan.
4. **Immutable Audit Log Hash-Chain Fork (`portal/dashboard/core/core.go:153-173`, `telegram_bot_listener.go:269-289`):** Membaca `prev_hash` (`ORDER BY log_id DESC LIMIT 1`) di luar lock transaksi sebelum `INSERT` memungkinkan dua writer konkuren mereferensikan `prev_hash` yang sama -> rantai forensik bercabang!
5. **Global WS Write Mutex & Unprotected Buffer (`server_ws.go:111-115`, `websocket.go:700`):** `StartDashboardChatRedisSubscriber` menahan mutex global saat `conn.WriteJSON()` tanpa deadline (1 slow consumer memblokir semua operator). `websocket.go:700` membaca `len(eventBuffer)` tanpa `eventBufferMu`.
6. **Non-Thread-Safe Shared `psycopg2` Connection (`post_verification_engine.py:180`, `ai_supervisor` workers):** Berbagi satu koneksi `psycopg2` di dalam `asyncio.to_thread` berisiko segfault/korupsi protokol libpq.

---

## 3. Kebocoran Sumber Daya (Memory, Goroutine & Connection Leaks) & Storm Telemetri

1. **Alert & Approval Storm Aktif di Produksi (`osi-postgres` Live):**
   - `fleet_incidents`: **`235.747` baris** (`235.745 OPEN`, terpusat pada storm berulang di `LINUX-PC-TMS` & `LINUX-it-mkt-NUC12WSH-B` antara `2026-07-28..2026-09-17`).
   - `ai_approval_logs`: **`18.052 PENDING`** menumpuk tanpa expiration/cleanup TTL.
   - `incidents`: `230` baris (`0` solved, `0` closed terisi kolom waktunya!).
   - `agent_trust_scores`: `3` baris seluruhnya `0.00` (berimplikasi memicu `FORCE_HITL` terus-menerus jika PolicyEngine aktif membaca trust score, menciptakan antrean backlog).
2. **Ingestion `siteQueues` Goroutine & Channel Bomb (`ingestion_server.go:114-159`):** Menciptakan 4 goroutine permanen + channel 40.000 slot per `SiteID` acak tanpa batas maupun TTL eviksi, serta map per-device tak berbatas.
3. **Unbounded SyncMaps & Buffers:** `chat_engine.go:83` (`processedNatsMessages`), `telegram_bot_listener.go:62`, `stt_provider.py:268-295` (`_stream_buffers`), `dynamic_bayesian_network.py:62` (`_device_beliefs`), `distributed_lock.py` (`_local_locks`), `chaos_injection_worker.py` (`active_experiments`) tumbuh terus tanpa batas LRU/TTL.
4. **Connection & Cursor Leaks:** `sandbox_pipeline_orchestrator.py`, `sop_clarity_synthesizer.py:371-395`, `knowledge_auto_builder.py:235-245`, `cognitive_memory/*`, `Watchdog` agent (`agent/main.go:447`, `linux_agent/main.go`) memicu koneksi baru berulang atau gagal menutup goroutine lama saat restart.
5. **JetStream Redelivery / Ack Conflict:** `incident_triage.py:149-154` (return exception tanpa ack/nak memicu redelivery timeout) dan `active_cognitive_engine.py:134,142` (`msg.nak()` diikuti `finally: msg.ack()`!).
6. **Container Restarts Observed:** Runtime `docker inspect` mencatat **`osi-ingestion-server` (`Restarts=2`)** dan **`osi-scheduler-service` (`Restarts=1`)**.

---

## 4. Silent Data Loss & Misleading Observability (Pemalsuan Sinyal Sukses)

| Lokasi (`file:line`) | Mekanisme Observability / Data Failure | Dampak Operasional |
|---|---|---|
| `telemetry/store_and_forward.py:96-118` | `flush_offline_queue_to_nats()` men-`DELETE` seluruh baris `'QUEUED'` tanpa publish ke NATS lalu return `"zero_data_loss_verified": True` | **Kehilangan data telemetri permanen** disertai laporan verifikasi palsu |
| `supervisor/handlers/incident_triage.py:1481` | Blok `finally:` memanggil `telemetry.record_incident_resolved(...)` tanpa cek hasil | Menghitung insiden gagal atau `AWAITING_APPROVAL` sebagai **resolved** di KPI |
| `supervisor/handlers/incident_triage.py:1387-1391` | `locals().get('elapsed_ms') or locals().get('start_time')` mengembalikan epoch `start_time` lalu di-clamp `150` | Latensi rata-rata keputusan (`ai_reflection_logs = 183.52 ms`) terkorupsi |
| `cognition/active_cognitive_engine.py:615` | `_active_self_evaluation` menaikkan confidence `+5.0` saat self-check ragu/gagal | AI semakin percaya diri ketika seharusnya turun kepercayaan diri |
| `evaluation/cognitive_kpi_engine.py:96..268` & `baseline_builder.py:80` | Sintaks SQL rusak `INTERVAL '%s hours'` menyebabkan error psycopg2 yang ditelan diam-diam + proxy fiktif `mttd=0.15*MTTR`, `fnr=0.5*FPR` | Metrik KPI kognitif & drift detection mati diam-diam atau menyajikan rasio rekaan |
| `portal/dashboard/api/ai_handlers.go:854-860` | `GetKBStats`: jika `cov < 40`, menimpa coverage riil dengan rumus `cov = 45 + (l * 7)` | Grafik cakupan pengetahuan OSI Layer UI selalu tampak penuh meski layer kosong |
| `portal/dashboard/api/fleet_diagnostics.go` & `incident.go` DAGs | Mensintesis metrik/USB/node DAG fallback saat DB miss/error | Operator melihat grafik topologi/diagnostik sehat/terisi meski backend gagal |
| `SERVER/jarvis/voice/voice_health.py:129-133` | Melaporkan `STT available` secara statis padahal `faster_whisper` tidak ada di env | Operator percaya sistem STT lokal siap padahal jatuh ke passthrough teks |
| `portal/templates/.../approval_queue.html:6-7` | Badge HTML statis `Four-Eyes: ACTIVE` & `Maintenance Window: COMPLIANT` | Memberi ilusi kepatuhan kontrol yang tidak dievaluasi secara dinamis |
