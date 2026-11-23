# Cetak Biru Arsitektur AI Masa Depan — Enterprise Zero-Trust & Self-Evolving AIOps (Bagian 17)

> **Status Baseline Pra-Remediasi (`2026-11-23`):** Dokumen ini dipertahankan utuh sebagai potret temuan audit pra-remediasi. Untuk status perbaikan pasca-remediasi (`aa1c5c5..72c6524`) dan bukti verifikasi live runtime (Rule #6), rujuk `01_EXECUTIVE_SUMMARY.md` (§4), `10_SECURITY_RISK_SCORECARD_0_TO_100.md` (§5), `13_EVIDENCE_INDEX_AND_TEST_BASELINE.md` (§4), `14_REMEDIATION_ROADMAP_P0_TO_P4.md`, dan `15_SECURITY_HARDENING_CHECKLIST.md`.

**Tanggal Audit:** 2026-11-23  
**Tujuan:** Merancang arsitektur evolusi untuk menaikkan skor keamanan dari **`29/100`** menjadi **`>= 85/100`** serta kematangan AI dari **`2.12/5`** menjadi **`>= 4.2/5`** tanpa menghilangkan layanan operasional inti.

---

## 1. Pilar Evolusi Arsitektur (L0–L9)

1. **Zero-Trust Identity & Service Mesh (`L0/L2/L3/L7/L8`):**
   - **Per-Device Cryptographic Identity:** Hapus kunci simetris statis global (`OSI_SECURITY_KEY` / `securityKey` bersama). Terapkan enrollmen agen berbasis sertifikat X.509 / Ed25519 keypair per-device (disimpan di TPM/Windows DPAPI atau Linux `/etc/osi-agent/identity.key` permission `0600`) dengan rotasi otomatis.
   - **Broker & Transport Encryption:** Wajibkan mTLS / TLS 1.3 di **seluruh** kanal: Portal HTTPS, Gateway `:9443`, NATS JetStream client & route TLS + NKey/JWT auth, PostgreSQL `sslmode=verify-full` + peran DB prinsip paling-sedikit-hak (*least-privilege* terpisah per service + Row-Level Security `RLS`), dan Redis ACL terpisah (Instance/DB khusus `noeviction` + AOF untuk token blacklist/locks vs LRU cache).
   - **Operator Authentication:** Pindahkan JWT Web Portal ke cookie `HttpOnly; Secure; SameSite=Strict` + CSRF token acak independen; wajibkan TOTP MFA untuk peran `operator`/`admin`/`superadmin`; integrasikan AD/LDAP melalui `ldaps://` / StartTLS + verifikasi atribut grup `memberOf`.
2. **Centralized Policy-as-Code & Rule #6 Enforcement Plane (`L4/L6`):**
   - Konsolidasikan seluruh titik masuk eksekusi (UI, Jarvis Voice, Telegram, Chat WS, REST `/api/v1/*`, n8n) melalui **satu Envoy / OPA Policy Decision Point (PDP)** sebelum menyentuh NATS `remediation.execute`.
   - Jadikan `incident_states` + `approval_queue` terikat kriptografis: token persetujuan HMAC-SHA256 / Ed25519 terikat erat ke `(approval_id, incident_id, target_asset, command_hash, actor_id, expires_at)` dan disimpan idempoten atomik (`INSERT ... ON CONFLICT DO NOTHING` / `UPDATE ... WHERE status='PENDING' FOR UPDATE`).
3. **Ephemeral Micro-VM / Container Sandbox + Verified Canary (`7.5, 7.21, 7.27`):**
   - Ganti dry-run berbasis teks (`SandboxPromotionEngine`) dengan eksekusi biner/skrip pada kontainer epiferal gVisor/Firecracker atau Digital Twin tanpa jaringan eksternal.
   - Ganti `AutonomousChaosWorker` in-memory dengan engine fault injection berlabel lingkungan (`ENVIRONMENT=staging` wajib diverifikasi kriptografis) yang mencatat hasilnya pada tabel eksperimen terpisah (**dilarang menulis ke metrik keandalan SOP produksi**).
   - Pisahkan arm `control` vs `canary` secara tegas pada `SOPCanaryDeploymentEngine` beserta uji signifikansi statistik (Wilson/binomial confidence bound).
4. **Genuine Neuro-Symbolic AI & RAG 4.0 Multi-Tenant (`7.4, 7.8, 7.9, 7.15, 7.26, 7.28`):**
   - **RAG 4.0 Terisolasi:** Semantic/structural Markdown chunker (`512–800` token), metadata ACL wajib (`tenant_id`, `site_id`, `min_role`, `status IN ('APPROVED','GOLDEN')`), Cross-Encoder lokal (`sentence-transformers`) atau Reranker LLM terkalibrasi, sanitasi karantina isi dokumen terhadap prompt injection, serta pembuktian sitasi berbasis ID vektor tervalidasi.
   - **True ML & Calibration:** Implementasikan training `RandomForestClassifier` / LightGBM nyata dari data historis (`scikit-learn` sudah ada di `venv`!) sebagai fallback offline dengan evaluasi Brier/ECE otomatis; implementasikan algoritma Forward-Backward Baum-Welch sejati atau ganti dengan PyTorch/PGM time-series kalibrator; bangun **LLM-as-a-Judge** asinkron sejati dengan panel Golden Dataset (`>= 100` skenario berlabel + evaluasi AST shell keamanan terpisah).
   - **High-Speed Semantic Cache:** Gunakan indeks vektor terpartisi `tenant_id:site_id` (RediSearch HNSW atau `pgvector` HNSW index) dengan pelestarian token identifier (`PC-\d+`, IPv4/UUID regex entity guard) & TTL `0s` bagi intent status live.
5. **Cloud-Native HA, Kubernetes Multi-Site & Supply-Chain Attestation (`L5/L6/L8`):**
   - Hapus stack 2-node NATS usang; operasikan NATS JetStream **3/5 node** persisten dengan Raft quorum & TLS. Operasikan PostgreSQL Primary + **Streaming Replication (`wal_level=replica`)** + PgBouncer.
   - Hilangkan write ke SQLite lokal dalam kontainer AI (`:ro`); pusatkan `cognitive_memory`, spool, dan evaluator di PostgreSQL + NATS JetStream.
   - Migrasikan layanan stateful/stateless ke **Kubernetes / K3s Multi-Site** dengan NetworkPolicies deny-by-default, PodSecurity `restricted` (`runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `drop: [ALL]`), External Secrets Operator, dan CI pipeline nyata (`govulncheck`, `pip-audit`, `trivy`, `syft` SPDX SBOM, & cosign image signing).

---

## 2. Diagram Target Arsitektur Enterprise (v4 Zero-Trust & Multi-Site)

```mermaid
flowchart TB
    subgraph L0["Layer 0: Hardened Operators"]
        OP["Web NOC Browser (HttpOnly Cookie + MFA)"]
        TG["Telegram Admin Gateway (DB Allowlist + Secret Webhook + Binding)"]
        EXT["Signed Browser Ext (Strict Origin + X-OSI-Token)"]
    end

    subgraph L2["Layer 2: Zero-Trust Edge & Policy Mesh"]
        EDGE["TLS 1.3 WAF Gateway + Strict CSP + SRI"]
        PDP["OPA / Centralized RBAC + Policy Decision Point (Fail-Closed)"]
    end

    subgraph L3["Layer 3: Hardened Go Services (Non-Root, mTLS)"]
        PORTAL["Go Portal Stateless Replicas"]
        ING["Go Ingestion (Per-Device mTLS/Ed25519 + Bounded Queues + Rate Limit)"]
        SCHED["Leader-Elected Scheduler (NATS QueueGroup + Advisory Lock)"]
    end

    subgraph L4["Layer 4: Genuine Neuro-Symbolic AI Core"]
        SUP["AI Supervisor (Injection Quarantine + Async ACK)"]
        RAG["RAG 4.0 (Semantic Chunking + Tenant/Site ACL + CrossEncoder)"]
        CAUSAL["Causal & DBN / True ML Offline Predictor"]
        JUDGE["Real LLM-as-a-Judge + Deterministic AST Guard"]
        SBX["Ephemeral MicroVM / Container Sandbox"]
    end

    subgraph L5["Layer 5: HA Persistence & Encrypted Brokers"]
        NATS["NATS JetStream 3-Node HA (TLS + NKey + Persistent PVCs)"]
        PG["PostgreSQL Primary + Streaming Replica (TLS + PgBouncer + RLS)"]
        RED["Redis Sentinel (Auth/Blacklist noeviction + AOF) & Vector Cache HNSW"]
    end

    subgraph L7["Layer 7: Least-Privilege Fleet Agents"]
        AGENT["Win/Linux Agents (Non-Root where possible, Signed ECDSA Full-Manifest OTA, Atomic SQLite Idempotency)"]
    end

    OP --> EDGE
    EXT --> AGENT
    TG --> PDP
    EDGE --> PDP --> PORTAL
    PORTAL --> PG
    PORTAL --> RED
    PORTAL --> NATS
    AGENT <-->|mTLS + Ed25519| ING
    ING --> NATS
    NATS <--> SUP
    SUP --> RAG & CAUSAL & JUDGE
    JUDGE --> SBX
    SCHED --> NATS
    PORTAL & AI & ING --> PG
```
