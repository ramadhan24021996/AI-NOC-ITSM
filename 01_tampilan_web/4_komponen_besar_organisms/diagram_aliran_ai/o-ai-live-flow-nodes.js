/* organisms/o-ai-live-flow-nodes.js — 10-Layer Node Definitions */
Object.assign(window.AiLiveFlow, {
  _buildFlowNodes() {
    return [
      // Layer 0: Client & User Layer (Level 0)
      { id: 'L0_User', title: 'System Administrator NOC', layerName: 'Client Layer', color: '#3b82f6', level: 0, desc: 'Interface operator NOC untuk monitoring, triase, dan eksekusi HITL.' },
      { id: 'L0_Ext', title: 'Chrome Extension Assistant', layerName: 'Client Layer', color: '#3b82f6', level: 0, desc: 'Plugin browser OSI untuk inspeksi insiden otomatis.' },
      { id: 'L0_Telegram', title: 'Telegram Bot Gateway', layerName: 'Client Layer', color: '#3b82f6', level: 0, desc: 'Kanal notifikasi eskalasi insiden kritis P1 & approval remote.' },

      // Layer 1: Web Portal Presentation Layer (Level 1)
      { id: 'L1_UI', title: 'System Portal Web UI', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Framework Web UI Dark Glassmorphism 60 FPS.' },
      { id: 'L1_Dash', title: 'Dashboard Utama (60 FPS)', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Visualisasi metrik sistem, KPI, dan telemetri langsung.' },
      { id: 'L1_HITL', title: 'Incident Triage & HITL Queue', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Antrean persetujuan eksekusi remedi manusia (Zero Risk).' },
      { id: 'L1_Telem', title: 'Telemetry Monitoring Feed', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Feed telemetri real-time perangkat & jaringan.' },
      { id: 'L1_AICog', title: 'AI Ops Cognition & RAG UI', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Tampilan penalaran AI, RAG candidate, dan narasi manusia.' },
      { id: 'L1_KBRag', title: 'Knowledge Base RAG Search', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Pencarian dokumen SOP dan pengetahuan historis RAG.' },
      { id: 'L1_GovUI', title: 'Model Config & Governance', layerName: 'Presentation Layer', color: '#0284c7', level: 1, desc: 'Manajemen kebijakan RBAC, ambang batas, dan model AI.' },

      // Layer 2: API Gateway Controller Layer (Level 2)
      { id: 'L2_Nginx', title: 'Nginx Reverse Proxy Ingress (osi-nginx)', layerName: 'Gateway Layer', color: '#0d9488', level: 2, desc: 'Reverse proxy TLS/HTTP, rate-limiting & WebSocket ingress menuju Go Portal.' },
      { id: 'L2_REST', title: 'HTTP REST API Gateway (:8080)', layerName: 'Gateway Layer', color: '#0d9488', level: 2, desc: 'Pengendali endpoint REST API Gin Go utama.' },
      { id: 'L2_WS', title: 'WebSocket Stream Server (:8080)', layerName: 'Gateway Layer', color: '#0d9488', level: 2, desc: 'Stream push telemetri downsampled 60 FPS.' },

      // Layer 3: Go Core Backend Services (Level 3)
      { id: 'L3_GoCore', title: 'Go Dashboard Server Core', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'Server backend Go utama dengan performa tinggi & auth RBAC.' },
      { id: 'L3_Ingestion', title: 'Go Telemetry Ingestion Server (:18800)', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'osi-ingestion-server penerima telemetri agen & syslog secara paralel ke NATS/PostgreSQL.' },
      { id: 'L3_Scheduler', title: 'Scheduler & Cron Service', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'osi-scheduler-service penjadwal audit periodik, maintenance SLA, & trigger job.' },
      { id: 'L3_Launch', title: 'Launcher Service Manager', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'Pengelola siklus hidup daemon dan agen lokal.' },
      { id: 'L3_Relay', title: 'Secure Encrypted Relay', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'Protokol eksekusi remote terenkripsi AES-256 GCM (osi-secure-relay).' },

      // Layer 4: Python AI Core Engine (Level 4)
      { id: 'L4_JarvisVoice', title: 'Jarvis Voice & Duplex Server', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'osi-jarvis-voice-server: server audio duplex WebSocket, STT/TTS, & kontrol suara NOC.' },
      { id: 'L4_PAI', title: 'Python AI Supervisor Cognition', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Supervisor AI mandiri pengelola alur kognisi insiden.' },
      { id: 'L4_Router', title: 'Multi-LLM Router (2-Step Hybrid Intent)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Verifikasi 2-langkah (TF-IDF + Local Semantic) menghemat 95% kuota token LLM.' },
      { id: 'L4_RAG', title: 'RAG 2.0 Vector Search & Reranker', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pencarian vektor histori terpresisi Top-10 (<120ms).' },
      { id: 'L4_DAG', title: 'Causal DAG Root Cause Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pelacak graf akar masalah berbasis statistik kausalitas.' },
      { id: 'L4_DBNEngine', title: 'Dynamic Bayesian Network (DBN Engine)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Engine deteksi anomali deret waktu berbasis DBN t-1 -> t & 4 Hidden States.' },
      { id: 'L4_DecisionNetwork', title: 'Decision Network (MEU Engine)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Kalkulator Maximum Expected Utility (MEU) yang menyeimbangkan sukses, downtime, & risiko bisnis.' },
      { id: 'L4_ClosedLoop', title: 'Closed-Loop Decision Orchestrator', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Orkestrator siklus keputusan otonom 7-tahap dengan latensi <0.8ms.' },
      { id: 'L4_ArchiveFTS', title: 'Cold Data FTS Archive Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Engine pencarian log historis FTS terindeks tsvector untuk data > 6 bulan (2+ tahun).' },
      { id: 'L4_EscalationChain', title: '3-Level Human Escalation Chain', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Matriks eskalasi 3-tingkat (UI -> Telegram -> SMS/Force Plan A) saat HITL timeout.' },
      { id: 'L4_Backpressure', title: 'Anti-Surge Backpressure Control', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Proteksi Semaphore (Max 10) & NATS Throttling saat lonjakan 500+ telemetri simultan.' },
      { id: 'L4_LocalRules', title: 'Offline Random Forest Fallback', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Model Decision Tree (rules.pkl) trained 298+ insiden untuk fallback saat LLM/Internet down.' },
      { id: 'L4_MemoryGraph', title: 'AI Memory Graph (Causal Sequence)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Graf memori kausalITAS berarah menyimpan rantai sekuensial kejadian (Device->Anomaly->Action->Result).' },
      { id: 'L4_KnowledgeAutoBuilder', title: 'Knowledge Auto-Builder Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Otomatisasi pembuat SOP Markdown & pgvector embeddings secara closed-loop setelah insiden solved.' },
      { id: 'L4_ModelEvaluator', title: 'Dynamic Model Evaluation Scorecard', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Scorecard evaluasi real-time 5 matriks (Latency, Accuracy, Hallucination, Cost, Success Rate) untuk dynamic LLM routing.' },
      { id: 'L4_GOV', title: 'Policy Engine HITL Safeguard', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Penegak aturan keamanan mitigasi tanpa resiko.' },
      { id: 'L4_Observer', title: 'Active Observer Daemon 24/7', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pengamat AI mandiri 24/7 mendeteksi anomali perilaku.' },
      { id: 'L4_Chaos', title: 'Autonomous Chaos Injection Worker', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pekerja uji ketahanan AIRE & auto rollback.' },
      { id: 'L4_SandboxPromoter', title: 'AI Sandbox Promotion Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Engine promosi karantina otomatis 6-tahap (SANDBOX_DRAFT -> APPROVED_GOLDEN) dengan verifikasi dry-run & threat scanner.' },
      { id: 'L4_SOPClarity', title: 'SOP Clarity Synthesizer (5-Section)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Sintesis log insiden mentah menjadi SOP 5-seksi terstruktur (Gejala, Deep RCA, Remedi 3-Tahap, Script, Metrik Pemulihan).' },
      { id: 'L4_PrecisionAnalyzer', title: 'Precision Remediation & 4-Factor RCA Analyzer', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Penganalisis presisi remedi berbasis skor 4-faktor (93.3% Match Rate).' },

      // Layer 5: Persistence & Event Broker Layer (Level 5)
      { id: 'L5_NATS', title: 'NATS JetStream 2-Node Active-Active HA Cluster', layerName: 'Event Broker', color: '#ea580c', level: 5, desc: 'Cluster 2-Node Active-Active (osi-nats, nats-node1 :4222 | nats-node2 :4223) dengan auto-failover & Stream Mirroring.' },
      { id: 'L5_Redis', title: 'Redis Cache & Redlock Cluster (:6379)', layerName: 'Storage', color: '#dc2626', level: 5, desc: 'osi-redis: in-memory cache terdistribusi, session cache, & Redlock distributed locks.' },
      { id: 'L5_SQL_Inc', title: 'PostgreSQL Database (osi_system :5432)', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Database Relasional utama PostgreSQL penampung insiden, telemetri, dan audit trail.' },
      { id: 'L5_SQL_SO', title: 'sprint_o.db (State Machine)', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Database state machine siklus hidup insiden.' },
      { id: 'L5_SQL_RAG', title: 'PostgreSQL pgvector Store (RAG 2.0)', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Database Vektor PostgreSQL penampung embeddings dokumen RAG dan SOP.' },
      { id: 'L5_SQL_Cog', title: 'cognitive_memory.db (Memory DB)', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Memori kognitif pembelajaran mandiri AI.' },
      { id: 'L5_FTP', title: 'FTP / Local Artifact Share', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Penyimpanan artifak laporan dan log mentah.' },

      // Layer 6: Automation & Container Infrastructure (Level 6)
      { id: 'L6_Docker', title: 'Docker Microservices Engine', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Engine kontainerisasi seluruh service AI Ops.' },
      { id: 'L6_Netdata', title: 'Netdata Monitoring Engine (:19999)', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Engine pemantauan performa real-time CPU, RAM, Disk, & Bandwidth.' },
      { id: 'L6_N8N', title: 'n8n Workflow Automation Engine', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Engine otomatisasi alur kerja terintegrasi n8n Engine v3.0.' },
      { id: 'L6_EMTrainer', title: 'Baum-Welch EM Trainer & Replay Gatekeeper', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Batch MLOps trainer & gatekeeper replay 50.000 insiden sebelum promosi model.' },
      { id: 'L6_SCA', title: 'SCA Security & SBOM Scanner', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Otomatisasi pemindaian CVE & pembuat manifest SBOM SPDX untuk Go & Python.' },
      { id: 'L6_CasaOS', title: 'pgAdmin / DBeaver DB Management (:5050)', layerName: 'Infrastructure', color: '#475569', level: 6, desc: 'Manajemen antarmuka GUI & client database PostgreSQL.' },

      // Layer 7: Monitoring Endpoint Agents (Level 7)
      { id: 'L7_WinAgent', title: 'Windows Agent Service (Go)', layerName: 'Agents', color: '#22c55e', level: 7, desc: 'Agen pemantau telemetri perangkat Windows.' },
      { id: 'L7_LinuxAgent', title: 'Linux Agent Service (Go)', layerName: 'Agents', color: '#22c55e', level: 7, desc: 'Agen pemantau telemetri perangkat Linux.' },
      { id: 'L7_Idempotency', title: 'Agent Idempotency Key Guard', layerName: 'Agents', color: '#22c55e', level: 7, desc: 'Cache 5-menit TTL SQLite WAL pencegah eksekusi ganda (Retry Storm Mitigation).' },

      // Layer 8: External Enterprise Integration (Level 8)
      { id: 'L8_LDAP', title: 'LDAP / Active Directory', layerName: 'Enterprise Ext', color: '#dc2626', level: 8, desc: 'Integrasi otentikasi identitas pengguna enterprise.' },
      { id: 'L8_Kafka', title: 'Apache Kafka Enterprise Cluster', layerName: 'Enterprise Ext', color: '#dc2626', level: 8, desc: 'Cluster event stream tingkat enterprise.' },
      { id: 'L8_DNS', title: 'Enterprise DNS / DHCP Server', layerName: 'Enterprise Ext', color: '#dc2626', level: 8, desc: 'Layanan nama domain & alokasi IP lokal.' },
      { id: 'L8_K8S', title: 'Kubernetes Multi-Site Cluster', layerName: 'Enterprise Ext', color: '#dc2626', level: 8, desc: 'Orkestrasi kluster multi-site enterprise.' },

      // Layer 9: Dashboard Analysis & Operations Control Flow (Level 9)
      { id: 'L9_Overview', title: 'Executive Overview & KPI Analytics', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Analisis kinerja keuangan, KPI insiden, dan tren bulanan (Panel Overview, Timeline, Storage).' },
      { id: 'L9_FleetMon', title: 'Fleet & Real-Time Diagnostics Hub', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Pemantauan kesehatan perangkat, server, PC kasir, & printer (Panel Fleet, Server, PC Health).' },
      { id: 'L9_IncidentRCA', title: 'Incident Triage & Causal RCA Portal', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Triase insiden live, graf kausalitas RCA, & korelasi matriks (Panel Incident, RCA, Graphs).' },
      { id: 'L9_GovSafeguard', title: 'HITL Approval & Governance Safeguards', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Antrean persetujuan manual, audit tata kelola AI, & rollback history (Panel Approval Queue & Security).' },
      { id: 'L9_AICognition', title: 'AI Cognition & RAG Knowledge Hub', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Konfigurasi multi-LLM, benchmark training, RAG vector learning, & SOP Registry (Panel AI & SOP).' },
      { id: 'L9_LogStream', title: 'Smart Stream & Log Inspection Center', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Viewer log real-time, NATS subjects explorer, & validation logs (Panel Smart Stream & Logs).' },
      { id: 'L9_NocRelay', title: 'NOC Operator Chat & Telegram Relay', layerName: 'Dashboard Analysis', color: '#06b6d4', level: 9, desc: 'Komunikasi interaktif operator NOC, Telegram bot relay, & manajemen RBAC (Panel Chat & RBAC).' },

      // Layer 3 Extended: Go Core API Sub-Modules
      { id: 'L3_ChatEngine', title: 'Chat Engine / AI Chat API', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'Engine chat AI real-time berbasis WebSocket & streaming token LLM.' },
      { id: 'L3_PredictiveAPI', title: 'Predictive Analytics API', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'API prediksi anomali & tren insiden berbasis ML terpadu.' },
      { id: 'L3_CogMemAPI', title: 'Cognitive Memory API', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'API pembacaan & penulisan memori kognitif AI jangka panjang.' },
      { id: 'L3_SprintOAPI', title: 'Sprint-O State Machine API', layerName: 'Backend Core', color: '#0d9488', level: 3, desc: 'Antarmuka REST untuk mesin state lifecycle insiden Sprint-O.' },

      // Layer 4 Extended: Python AI Engines (dari file nyata di codebase)
      { id: 'L4_BlastRadius', title: 'Blast Radius Impact Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Kalkulasi dampak ledakan insiden ke komponen infrastruktur sekitar.' },
      { id: 'L4_Consensus', title: 'Consensus Engine (Multi-Agent)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Mesin konsensus voting multi-agen AI untuk keputusan remediasi.' },
      { id: 'L4_Critic', title: 'Critic / Self-Evaluation Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Evaluasi mandiri kualitas narasi & keputusan AI per siklus.' },
      { id: 'L4_Counterfactual', title: 'Counterfactual Analysis Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Analisis skenario "what-if" untuk validasi akar masalah kausal.' },
      { id: 'L4_Escalation', title: 'Escalation Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Mesin eskalasi insiden otomatis berbasis prioritas & SLA.' },
      { id: 'L4_IntentClassifier', title: 'Intent Classifier Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Klasifikasi intent pengguna & telemetri untuk routing LLM presisi.' },
      { id: 'L4_Trust', title: 'Trust & Reputation Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Skor kepercayaan & reputasi agen & sumber telemetri.' },
      { id: 'L4_Closure', title: 'Incident Closure Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Validasi & penutupan otomatis insiden setelah remediasi berhasil.' },
      { id: 'L4_Replay', title: 'Incident Replay Engine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pemutaran ulang timeline insiden historis untuk pelatihan & RCA.' },
      { id: 'L4_StateMachine', title: 'Incident State Machine', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Mesin status lifecycle insiden: Open→Triaged→Remediated→Closed.' },
      { id: 'L4_SafetyLayer', title: 'AI Safety & Guardrail Layer', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Lapisan keamanan AI: filter injeksi, batas aksi, dan guardrail HITL.' },
      { id: 'L4_PresenceDaemon', title: 'Presence Daemon (Heartbeat)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Daemon pemantau kehadiran & heartbeat seluruh agen endpoint.' },
      { id: 'L4_CircuitBreaker', title: 'Circuit Breaker (Resilience)', layerName: 'AI Core', color: '#7c3aed', level: 4, desc: 'Pola circuit breaker otomatis untuk mencegah cascade failure.' },

      // Layer 4 Multi-Agent Sub-System
      { id: 'L4_MultiAgentOrch', title: 'Multi-Agent Orchestrator', layerName: 'AI Core', color: '#6d28d9', level: 4, desc: 'Orkestrasi distribusi tugas ke multi-agen AI spesialis secara paralel.' },
      { id: 'L4_AgentRegistry', title: 'Agent Registry Service', layerName: 'AI Core', color: '#6d28d9', level: 4, desc: 'Registri dinamis seluruh agen AI aktif beserta kapabilitas & statusnya.' },

      // Layer 4 Explicit AI Planning Engine (Otak Perencana AI Ops)
      { id: 'L4_Planner', title: 'AI Planning Engine', layerName: 'AI Core', color: '#a855f7', level: 4, desc: 'Otak perencana AI: formulasi skenario tindakan (Plan A, B, C), estimasi risiko, durasi, & probabilitas sukses.' },

      // Layer 4 Explicit AI Execution Engine (Pengawal Eksekusi Otonom & Auto-Rollback)
      { id: 'L4_Executor', title: 'AI Execution Engine', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Pengawal eksekusi otonom: eksekusi bertahap, pemantauan kesehatan real-time, & auto-rollback terproteksi.' },

      // Layer 4 Explicit AI Verification Engine (Double-Gate Quality Verification: Pre & Post Execution)
      { id: 'L4_Verifier', title: 'Execution Verification Engine', layerName: 'AI Core', color: '#06b6d4', level: 4, desc: 'Gerbang kualitas ganda (Pre & Post Execution): validasi kebijakan & batas risiko sebelum eksekusi & pembuktian pemulihan metrik pasca-eksekusi.' },

      // Layer 4 Feedback Collector & RLHF Loop Engine (Penerapan No. 3 / Feedback Collector)
      { id: 'L4_FeedbackCollector', title: 'Feedback Collector & RLHF Loop', layerName: 'AI Core', color: '#f59e0b', level: 4, desc: 'Pengumpul umpan balik HITL teknisi NOC untuk fine-tuning dataset RLHF/DPO.' },

      // Layer 4 Model Serving Gateway & Model Registry (Penerapan No. 4 / Automatic Cloud Failover)
      { id: 'L4_ModelRegistry', title: 'Model Serving Gateway & Registry', layerName: 'AI Core', color: '#ec4899', level: 4, desc: 'Gateway inference terpusat & katalog model AI dengan automatic failover ke Cloud LLM.' },

      // Layer 4 Explicit Observability & Telemetry Stack (Prometheus Metrics & OpenTelemetry Spans)
      { id: 'L4_Observability', title: 'Observability & Telemetry Stack', layerName: 'AI Core', color: '#0284c7', level: 4, desc: 'Pengumpul metrik Prometheus (Golden Signals) & OpenTelemetry distributed tracing spans.' },

      // Layer 4 Explicit Feature Store & Prompt Registry (Rank #1 & #2 Enterprise Expansion)
      { id: 'L4_FeatureStore', title: 'Feature Store Engine', layerName: 'AI Core', color: '#8b5cf6', level: 4, desc: 'Centralized real-time feature store for sub-millisecond anomaly feature retrieval (< 1ms).' },
      { id: 'L4_PromptRegistry', title: 'Prompt Registry & Versioning', layerName: 'AI Core', color: '#8b5cf6', level: 4, desc: 'Centralized LLM prompt registry, versioning (v1, v2), A/B testing, and hot rollback.' },

      // Layer 4 Explicit Dedicated Rollback Manager (Pengelola Rollback Terpisah & Isolation Engine)
      { id: 'L4_RollbackManager', title: 'Rollback Manager Engine', layerName: 'AI Core', color: '#ef4444', level: 4, desc: 'Pengelola rollback terpisah: pemulihan otomatis berbasis checkpoint, isolasi state awal, & intervensi degradasi tertunda.' },

      // Layer 4 Explicit AI Reflector Engine (Refleksi Kognitif & Postmortem)
      { id: 'L4_Reflector', title: 'AI Reflector & Postmortem Engine', layerName: 'AI Core', color: '#f59e0b', level: 4, desc: 'Engine refleksi paska-insiden: evaluasi kualitas keputusan, postmortem otomatis, & kalibrasi Cognitive Memory untuk pembelajaran masa depan.' },

      // Layer 4 Explicit Zero-Trust Secret Manager Vault (Kredensial Terenkripsi & Ephemeral Token)
      { id: 'L4_SecretManager', title: 'Zero-Trust Secret Manager Vault', layerName: 'AI Core', color: '#e11d48', level: 4, desc: 'Vault enkripsi kredensial terpusat (AES-256): penerbitan token ephemeral short-lived, sanitasi log otomatis, & rotasi JWT/Agent.' },

      // Layer 4 Zero-Hallucination Pre-Approved SOP Registry Engine
      { id: 'L4_SOPRegistry', title: 'Zero-Hallucination SOP Registry', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Registri SOP resmi bertanda-tangan digital NOC SysAdmin yang mengunci LLM intent agar 0% risiko halusinasi perintah.' },

      // Layer 4 Dual-Stage Grounding & Hallucination Verifier Engine
      { id: 'L4_GroundingVerifier', title: 'Dual-Stage Grounding Verifier', layerName: 'AI Core', color: '#06b6d4', level: 4, desc: 'Verifikasi ganda bebas halusinasi: Stage 1 RAG 2.0 Grounding Check & Stage 2 Enforce HITL Queue jika skor keyakinan AI < 95%.' },

      // Layer 4 Multi-Agent Critic Auditor Engine (Dua Otak AI Saling Memeriksa)
      { id: 'L4_CriticAuditor', title: 'Multi-Agent Critic Auditor', layerName: 'AI Core', color: '#a855f7', level: 4, desc: 'Agen auditor penilai risiko: menguji & mencari celah halusinasi pada skenario Planner. Wajib 100% konsensus (Score 1.0) atau dialihkan ke HITL.' },

      // Layer 4 Executive Client Summary Generator (Rangkuman Bahasa Indonesia Awam)
      { id: 'L4_ExecSummary', title: 'Executive Client Summary Generator', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Penerjemah log teknis rumit ke Bahasa Indonesia awam yang ringkas & jelas untuk klien & manajemen eksekutif.' },

      // Layer 4 Visual Causal DAG Recommendation Cards (Plan A/B/C Interaktif)
      { id: 'L4_CausalCards', title: 'Visual Causal DAG Cards (Plan A/B/C)', layerName: 'AI Core', color: '#f59e0b', level: 4, desc: 'Kartu rekomendasi interaktif berwarna: 🟢 Hijau (Aman Otomatis), 🟡 Kuning (One-Click HITL), 🔴 Merah (Kritikal Fisik Server).' },

      // Layer 4 Advanced Specialized Cognitive & Compliance Nodes
      { id: 'L4_SymptomCluster', title: 'Symptom Cluster & Novelty Engine', layerName: 'AI Core', color: '#8b5cf6', level: 4, desc: 'Divergent anomaly clustering & novelty distance score calculation (NOVEL_UNSEEN_ANOMALY).' },
      { id: 'L4_RemediationMatrix', title: 'Remediation Divergence Matrix', layerName: 'AI Core', color: '#a855f7', level: 4, desc: 'Dynamic issue-remediation mapping engine (6 distinct action taxonomies).' },
      { id: 'L4_ContinuousReinforcement', title: 'Continuous Feedback Reinforcement', layerName: 'AI Core', color: '#f59e0b', level: 4, desc: 'Meta-learning & sliding window performance decay engine (Negative Reinforcement Weighting).' },
      { id: 'L4_RegulatoryGuard', title: 'Regulatory Compliance Guard', layerName: 'AI Core', color: '#e11d48', level: 4, desc: 'Enterprise compliance & audit guard (ISO 27001, PCI-DSS POS, UU PDP Data Redaction).' },

      // Layer 4 Enterprise Governance & Security Nodes (26-Node Complete Expansion)
      { id: 'L4_PDP_Governance', title: 'Policy Decision Point (PDP)', layerName: 'AI Core', color: '#e11d48', level: 4, desc: 'Enterprise PDP Governance Framework v2.1.0 (7 Sub-modules: Context, Risk, Profiles, Multi-Step Workflow).' },
      { id: 'L4_GoldenRules', title: '5 Golden Rules Enforcer', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Enforces 5 Golden Rules: Action Catalog #1 Priority, Double-Gate, Rollback & Health Check, Audit Trail, Replay Validation.' },
      { id: 'L4_TrustCalibrator', title: 'Model Trust Calibrator (ECE)', layerName: 'AI Core', color: '#06b6d4', level: 4, desc: 'Real-time ECE calculation & Platt Scaling alignment alert when ECE > 0.15.' },
      { id: 'L4_AdversarialGuard', title: 'Adversarial Prompt Guard', layerName: 'AI Core', color: '#dc2626', level: 4, desc: 'Regex & pattern scanner for prompt injections and malicious shell commands.' },

      // Layer 4 Explicit Observability & Telemetry Stack (Prometheus Metrics & OpenTelemetry Spans)

      // Layer 4 & Layer 6 Extensions: Obsidian Vault & Modular n8n Workflows (v4.1 & v4.2)
      { id: 'L4_ObsidianVault', title: 'Obsidian Vault & Dynamic SOP Parser', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Engine pemindaian & parsing file Markdown Obsidian Vault (.md) dengan pembacaan YAML Frontmatter & bi-directional backlinks.' },
      { id: 'L4_ObsidianSyncDaemon', title: 'Obsidian Hot-Reload Sync Daemon', layerName: 'AI Core', color: '#10b981', level: 4, desc: 'Daemon pemantau perubahan file Vault secara real-time (Hot-Reload dengan nol downtime).' },
      { id: 'L4_PostMortemExporter', title: 'Auto Post-Mortem Vault Exporter', layerName: 'AI Core', color: '#f59e0b', level: 4, desc: 'Pemformat & penerbit laporan Post-Mortem otomatis berformat Obsidian Markdown ke 08_dokumentasi_dan_sop/daftar_sop_resmi/obsidian_vault/incidents/.' },
      { id: 'L6_N8N_v4_1', title: 'n8n Workflow v4.1 (Obsidian Vault Sync)', layerName: 'Infrastructure', color: '#ff6d5a', level: 6, desc: 'Modular n8n Workflow v4.1 khusus pemicu hot-reload katalog SOP dan pemantau kesehatan SOP.' },
      { id: 'L6_N8N_v4_2', title: 'n8n Workflow v4.2 (Auto Post-Mortem Publisher)', layerName: 'Infrastructure', color: '#ff6d5a', level: 6, desc: 'Modular n8n Workflow v4.2 khusus publikasi laporan Post-Mortem Markdown ke Obsidian Vault & broadcast penutupan tiket.' },

      // Layer 5 Extended: Additional Storage
      { id: 'L5_OfflineCache', title: 'Offline Cache DB (SQLite)', layerName: 'Storage', color: '#d97706', level: 5, desc: 'Cache lokal untuk operasi offline saat koneksi terputus.' },

      // ── 4 New Enterprise Agentic AI Architecture Nodes ──────────────────────────
      { id: 'L4_DistributedLock', title: 'Synchronized Memory & Distributed Lock', layerName: 'AI Core', color: '#a855f7', level: 4, desc: 'Manajer lock terdistribusi (Redlock SETNX + Lua Script) yang mengisolasi transaksi pembacaan/penulisan memori kognitif antar-kontainer (osi-python-ai-core, osi-ai-consensus, osi-ai-critic).' },
      { id: 'L4_SemanticCache',   title: 'Semantic Vector Cache Layer (<20ms)',    layerName: 'AI Core', color: '#06b6d4', level: 4, desc: 'Tempat penyimpanan cache vektor TF-IDF sparse embedding untuk respon penalaran insiden serupa (<20ms latensi, -80% biaya LLM Cloud).' },
      { id: 'L4_SOPCanary',        title: 'SOP Canary Deployment & A/B Testing',     layerName: 'AI Core', color: '#eab308', level: 4, desc: 'Engine peluncuran SOP bertahap (10% -> 50% -> 100% Auto-Promotion) dengan perlindungan Instant Safety Rollback jika terdeteksi kegagalan/efek samping.' },
      { id: 'L4_LLMJudge',         title: 'Continuous LLM-as-a-Judge Pipeline',     layerName: 'AI Core', color: '#22c55e', level: 4, desc: 'Pipa evaluasi kualitas penalaran AI otomatis berkelanjutan terhadap 100+ dataset insiden historis (Faithfulness >98%, Hallucination 0%, RCA Precision >95%).' },

      // Sandbox Knowledge Pipeline Nodes (Stage 0 - Stage 5) — Menjelajah area canvas bawah yang kosong
      { id: 'SB_Stage0', title: 'Sandbox Stage 0: Intake', layerName: 'Sandbox Pipeline', color: '#3b82f6', level: 10, desc: 'Penerimaan dokumen SOP, Excel, telemetri & log insiden baru (Status: NEW).' },
      { id: 'SB_Stage1', title: 'Sandbox Stage 1: Staging Area', layerName: 'Sandbox Pipeline', color: '#a855f7', level: 10, desc: 'Area karantina isolasi dengan generasi UUID & verifikasi metadata (SANDBOX_DRAFT).' },
      { id: 'SB_Stage2', title: 'Sandbox Stage 2 & 3: Threat Scan', layerName: 'Sandbox Pipeline', color: '#06b6d4', level: 10, desc: 'Pengujian Simulasi Dry-Run & pemindaian ancaman keamanan prompt/script (VALIDATING).' },
      { id: 'SB_HITL',   title: 'Sandbox HITL Risk Gate', layerName: 'Sandbox Pipeline', color: '#eab308', level: 10, desc: 'Gerbang persetujuan 1-Click NOC Administrator untuk pengetahuan berdampak tinggi (PENDING_HITL_REVIEW).' },
      { id: 'SB_Stage4', title: 'Sandbox Stage 4: Golden Prod', layerName: 'Sandbox Pipeline', color: '#22c55e', level: 10, desc: 'Promosi ke basis pengetahuan produksi setelah lolos pengujian regresi 100% (GOLDEN_PRODUCTION).' },
      { id: 'SB_Stage5', title: 'Sandbox Stage 5: Continuous Learn', layerName: 'Sandbox Pipeline', color: '#14b8a6', level: 10, desc: 'Pembelajaran berkelanjutan, rekristalisasi SOP & recalibration pembobotan model (MONITORING/RETRAIN).' }
    ];
  }
});
