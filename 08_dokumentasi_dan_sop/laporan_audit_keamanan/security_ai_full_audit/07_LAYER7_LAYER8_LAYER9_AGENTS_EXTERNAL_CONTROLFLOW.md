# Audit Mendalam Lapisan 7, 8 & 9 — Agents, Integrasi Eksternal & Alur Kontrol Dashboard

> **Status Baseline Pra-Remediasi (`2026-11-23`):** Dokumen ini dipertahankan utuh sebagai potret temuan audit pra-remediasi. Untuk status perbaikan pasca-remediasi (`aa1c5c5..72c6524`) dan bukti verifikasi live runtime (Rule #6), rujuk `01_EXECUTIVE_SUMMARY.md` (§4), `10_SECURITY_RISK_SCORECARD_0_TO_100.md` (§5), `13_EVIDENCE_INDEX_AND_TEST_BASELINE.md` (§4), `14_REMEDIATION_ROADMAP_P0_TO_P4.md`, dan `15_SECURITY_HARDENING_CHECKLIST.md`.

**Tanggal Audit:** 2026-11-23  
**Mode:** Read-Only Evidence-Based Audit (Master Directive L7–L9)  
**Skor Keamanan Konservatif (0–100):**
- **L7 — Windows Agent Service (`CLIENT_DISTRIBUSI_GO/agent/*`):** `40 / 100` *(High)*
- **L7 — Linux Agent Service (`CLIENT_DISTRIBUSI_GO/linux_agent/*`):** `20 / 100` *(Critical)*
- **L7 — Agent Idempotency Key Guard (All 3 Paths):** `32 / 100` *(High)*
- **L7 — OTA Updater & Update Mechanism (`updater/*`, `fleet_ota.go`):** `24 / 100` *(Critical)*
- **L8 — External Integrations (LDAP, Kafka, DNS/DHCP, K8s Multi-Site):** `26 / 100` *(Critical — K8s Missing / Unencrypted Brokers)*
- **L9 — Dashboard Control Flow (`docs §2.10` vs `o-ai-live-flow.js`):** `42 / 100` *(Medium)*

---

## 1. Lapisan 7 — Windows & Linux Agents, Idempotency Guard & OTA Updater

### 1.1 Windows Agent Service (`CLIENT_DISTRIBUSI_GO/agent/*` & `collectors/*`)

**Peningkatan Terverifikasi (`security_validation.go:46-86`):** `verifyCommandHMAC` sudah menolak signature legacy `cmd:ts`, memvalidasi timestamp skew `±300s`, mewajibkan `execution_id`, menghitung SHA-256 `params`, menghapus bypass `127.0.0.1`, dan mengisolasi token ekstensi `OSI_EXT_TOKEN`. Namun celah kritis tetap ada:

| ID | Klasifikasi | Severity | CWE | Lokasi (`file:line` & Simbol) | Ringkasan Temuan & Bukti |
|---|---|---|---|---|---|
| **L7-01** | Confirmed vulnerability | Critical | CWE-78, CWE-269, CWE-88 | `CLIENT_DISTRIBUSI_GO/agent/main.go:925-943,1117-1126,1347-1359` | **PowerShell Injection, Arbitrary Scheduled Task Persistence & Unvalidated `{target}`:** <br>1. `SHOW_NOTIFICATION` (`L1347-1359`): Saat port tray `10001` tidak terjangkau, `title` & `message` diinterpolasi ke string single-quoted PowerShell (`$notify.BalloonTipTitle = '%s'`) lalu dieksekusi via `powershell.exe -Command` tanpa escaping tanda kutip tunggal (**RCE via notifikasi**!). <br>2. `SCH_TASK` mode `create` (`L1117-1125`): Menjalankan `schtasks /create /tn <task> /tr "<cmdPath> <args>"` dengan input pemanggil mentah, mem-bypass larangan `CMD`/`POWERSHELL` pada `L1010`. <br>3. Capability Engine (`L925-937`): Menyisipkan `{target}` ke `TRACERT`, `PING`, `NSLOOKUP` tanpa validasi IP/hostname atau penolakan flag `-`/`/`. |
| **L7-02** | Confirmed defect / High risk | High | CWE-306, CWE-319, CWE-400, CWE-1071 | `agent/remediation_subscriber.go:193-236,279-332`; `tier0_self_healing.go:108-115`; `agent/main.go:447-520,2143-2166,3056-3086`; `collectors/*.go`; `browser_ext_server.go:162-176` | **Dead NATS Subscriber (Tanpa HMAC), Cleartext Key, Watchdog Leaks & Dummy Collectors:** <br>- `NewAgentRemediationSubscriber`, `NewTier0SelfHealingEngine`, `NewEdgeAnomalyWatcher`, dan `NatsFailoverPool` merupakan **dead code tak terhubung** di `agent/main.go`; bila diaktifkan, `AgentRemediationSubscriber` menjalankan perintah dari NATS dengan **zero HMAC verification** (`L279-332`), dan `Tier0SelfHealingEngine` memalsukan `Success: true` di non-Windows. <br>- `sendHTTPEvent` mengirim `Authorization: Bearer <securityKey>` melalui **HTTP plaintext `:80`**, sedangkan `sendTelemetry` (`L2143-2152`) **tidak mengirim header Authorization sama sekali** (bergantung endpoint tak terautentikasi di portal). <br>- Watchdog (`L447-520`) me-restart modul tanpa `context.Cancel` (goroutine & listener port leak). `collectors/*.go` hanya mengembalikan nilai statis (`usage_pct: 42.5`, `used_pct: 68.2`). |

### 1.2 Linux Agent Service (`CLIENT_DISTRIBUSI_GO/linux_agent/*`)

| ID | Klasifikasi | Severity | CWE | Lokasi (`file:line` & Simbol) | Ringkasan Temuan & Bukti |
|---|---|---|---|---|---|
| **L7-03** | Confirmed vulnerability | Critical | CWE-269, CWE-287, CWE-294 | `CLIENT_DISTRIBUSI_GO/linux_agent/main.go:1623-1661`; `build_deb.sh:126` (`User=root`) | **Local `root` Privilege Escalation & Ketiadaan Parity `security_validation.go`:** Unit systemd berjalan sebagai `User=root`, sementara handler TCP `:10000` (`L1651-1654`) mengandung **`isLocal := remoteIP == "127.0.0.1" \|\| remoteIP == "::1"` yang membypass penuh verifikasi HMAC**! Setiap user lokal non-root (atau celah SSRF seperti `printer_hardware_discovery.go`) dapat mengirim `UPDATE_AGENT`/`SERVICE_RESTART`/`SHUTDOWN` ke `127.0.0.1:10000` untuk mendapat eksekusi `root` instan. Lebih buruk lagi, Linux Agent masih menerima signature legacy `cmd:timestamp` (`L1639-1649` — bisa dirangkai langsung dengan oracle tak terautentikasi `handleBypassCommand` di `:18800`) dan **tidak memeriksa batas kedaluwarsa timestamp sama sekali**! |
| **L7-04** | Confirmed vulnerability / Defect | High | CWE-88, CWE-377, CWE-319, CWE-665 | `linux_agent/main.go:249,336,1159,1259-1317,1537-1542`; `linux_agent/browser_ext_server.go:181`; `linux_tray_agent.py:83-96` | **Unvalidated `{target}`, `/tmp` TOCTOU Symlink, Port Collision & Cleartext Key:** `SERVICE_RESTART`/`RESTART_SERVICE` (`systemctl restart {target}`), `PING`/`TRACEROUTE`/`NSLOOKUP` tidak memvalidasi `{target}`; berkas sementara diletakkan di jalur `/tmp` yang dapat ditebak (`/tmp/osi_agent_update.bin`, `/tmp/state.bak`, `/tmp/chr_hist_tmp.db`); HTTP listener ekstensi `127.0.0.1:10001` bertabrakan langsung dengan server TCP `linux_tray_agent.py:10001`; paket `.deb` menyertakan `.key` kosong bila `OSI_SECURITY_KEY` unset sehingga crash-loop saat boot. |

### 1.3 Agent Idempotency Key Guard & OTA Updater

| ID | Klasifikasi | Severity | CWE | Lokasi (`file:line` & Simbol) | Ringkasan Temuan & Bukti |
|---|---|---|---|---|---|
| **L7-05** | Confirmed vulnerability / Defect | High | CWE-362, CWE-400, CWE-377 | `agent/main.go:676-709,3258-3283`; `linux_agent/main.go:254-258,1611-1680`; `agent/remediation_subscriber.go:59-60,116-148,218-222,287-304` | **Check-Then-Act TOCTOU Race di Seluruh 3 Jalur Eksekusi Agen:** Ketiga guard memeriksa cache dengan `RLock()`, mengeksekusi perintah, lalu baru menulis `execution_id` **setelah** selesai (`Lock()`) — 2 permintaan konkuren dengan `execution_id` identik sama-sama dieksekusi! Selain itu: Windows menghapus seluruh 2.000 entri sekaligus saat penuh (membuka replay cepat); Linux hanya memakai map RAM unbounded yang hilang tiap restart & tidak mewajibkan `execution_id`; NATS subscriber memakai SQLite di `os.TempDir()`, berlangganan subject tumpang-tindih (`remediation.site.<site>` & `*`), dan membuat UUID acak bila `CommandID` kosong (`L288`). |
| **L7-06** | Confirmed vulnerability | Critical | CWE-494, CWE-319, CWE-294, CWE-377 | `CLIENT_DISTRIBUSI_GO/updater/main.go:48,80,112,197-279`; `portal/dashboard/api/fleet_ota.go:17-37,86-222`; `agent/main.go:385-390,772-840`; `linux_agent/main.go:1249-1319`; `update_linux_agent.sh` | **Dead Signed Updater + Downgrade Attack + Plain HTTP Unsigned `UPDATE_AGENT`:** `runAutoUpdateLoop` (`agent/main.go:385-390`) adalah **no-op** sehingga `updater.exe` (dengan verifikasi ECDSA P-256) tidak pernah dijalankan! Seandainya pun dipanggil, URL manifest HTTP (`:80/api/fleet/update/manifest`) diblokir `AuthMiddleware` (hanya `/api/fleet/update` yang dikecualikan), skemanya tidak cocok dengan `GetUpdateManifest`, dan signature ECDSA `updater/main.go:250` **hanya menandatangani hash `SHA256` — mengabaikan `Version` & `MinOSVersion` (rentan rollback downgrade attack)** tanpa batas ukuran unduhan/timeout. Sementara jalur operasional aktif `UPDATE_AGENT` mengambil biner lewat `http.Get` plaintext, mengabaikan status HTTP != 200, tidak memakai ECDSA signature, serta menyimpan biner + `.bat` di `os.TempDir()` (Windows) atau `/tmp/osi_agent_update.bin` (Linux — window TOCTOU sesudah hashing menuju `root` RCE). |

---

## 2. Lapisan 8 — Integrasi Enterprise Eksternal

| Subsistem | Klasifikasi | Severity | Lokasi (`file:line`) | Temuan Terverifikasi |
|---|---|---|---|---|
| **LDAP / AD** | Confirmed vuln / Defect | **Critical** | `portal/pkg/auth/ldap.go:22-89`; `portal/dashboard/ldap/ldap.go:18-42`; `.env.example:78-82` | `ldap://` tanpa wajib StartTLS/LDAPS (`ENTERPRISE_LDAP_PORT=389`); fallback env plaintext saat `LDAP_URL == ""` **mengizinkan username apa pun sebagai `"operator"`** bila `LDAP_OPERATOR_PASSWORD` cocok; tidak membaca grup `memberOf` AD; mismatch nama env (`ENTERPRISE_LDAP_*` vs `LDAP_*`). *(Mitigasi positif: `ldap.EscapeFilter` mencegah LDAP injection).* |
| **Apache Kafka** | Confirmed defect / Missing | **High** | `docker-compose.yml:646-708`; `SERVER/python_ai_core/services/kafka_incident_consumer.py:19-59`; `telemetry/enterprise_connectors.py:125-137` | Broker & Zookeeper berjalan `PLAINTEXT` tanpa TLS/SASL/ACL (single broker `RF=1`). Lebih jauh, **`kafka_incident_consumer.py` adalah STUB non-fungsional**: hanya mencatat log di `start_listening()`, tidak ada client Kafka di `requirements.txt` atau `go.mod`, default topic `external.incident.trigger` tidak ada di compose (`KAFKA_AUTO_CREATE_TOPICS_ENABLE=false`), dan `get_kafka_metrics()` membalikkan 3-broker fiktif. |
| **Enterprise DNS/DHCP** | Confirmed defect | **Medium** | `telemetry/enterprise_dns_dhcp_connector.py:33-34,82-187`; `telemetry/enterprise_connectors.py:34-100,153-156` | `check_dns_health` & `check_dhcp_server` hanya mengecek koneksi TCP socket port `53` / `8080` (tanpa query DNS nyata, DNSSEC, atau integrasi API PowerDNS/DHCP; `ENTERPRISE_DNS_API_URL`/`KEY` tidak pernah dipakai!). `resolve_hostname()` memakai `socket.gethostbyname()` (mengabaikan `ENTERPRISE_DNS_PRIMARY`/`SECONDARY`). Metrik AD & Hypervisor di `enterprise_connectors.py` mengembalikan JSON statis. |
| **Kubernetes Multi-Site** | **Missing implementation** | **Critical** | Seluruh repo; `telemetry/enterprise_connectors.py:102-123`; `adapters/mcp_adapter.py:191` | **100% TIDAK ADA** — tidak ada manifest K8s, Helm chart, Kustomize, ataupun kubeconfig. `get_kubernetes_metrics()` mengembalikan metrik fiktif (`k8s-prod-cluster`, 5 node, 48 pod). Konfigurasi `k8s_mcp` memakai `npx -y` tak ter-pin yang pasti gagal karena Node.js/`npx` tidak terpasang di container AI. |

---

## 3. Lapisan 9 — Dashboard Analysis & Operations Control Flow

| ID | Klasifikasi | Severity | CWE | Lokasi (`file:line`) | Temuan Divergence Dokumentasi vs Implementasi |
|---|---|---|---|---|---|
| **L9-01** | Confirmed defect / Missing implementation | Medium | CWE-1059, CWE-1071 | `docs/02_ARCHITECTURE/ENTERPRISE_AI_WORKFLOW_DOCUMENTATION_AND_ARCHITECTURE.md` (`§2.10 L419-432`); `portal/static/js/components/organisms/o-ai-live-flow.js:1154-1161,1569-1637` | 1. **Penomoran `12.1–12.6` tidak ada** di docs maupun kode L9. <br>2. Dokumentasi §2.10 mendefinisikan **9 subsistem `L9_*`**, tetapi kanvas topologi (`o-ai-live-flow.js:1155-1161`) hanya membangun **7 node `L9_*`** — **hilangnya `L9_MultiAgent` dan `L9_CogMem`** (sementara `portal/static/js/modules/` disusun ke 6 folder `1_overview`..`6_telemetry_stream`). <br>3. Ke-7 node `L9_*` merupakan **terminal dead-end (0 edge keluar)** sehingga tidak ada closed-loop feedback control ke Layer 2/4; 6 dari 7 node tidak terpetakan di `_serviceToNodes`; graf merujuk node fiktif (`L4_DPOSynthesizer`, `L4_LLMs`). <br>4. Inspector menampilkan payload `SIMULATED (DEMO)` dan fetch di komponen flow membaca localStorage key salah (`noc_token` alih-alih `noc_jwt_token`). |
