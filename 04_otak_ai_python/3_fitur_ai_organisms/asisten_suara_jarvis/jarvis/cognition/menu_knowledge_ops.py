"""AI Models, Governance, Security, Knowledge, and Telemetry menu entries."""

from typing import Any, Dict

MENU_KNOWLEDGE_OPS: Dict[str, Dict[str, Any]] = {
    "ai": {
        "panel_id": "ai",
        "category": "AI Lifecycle & Training",
        "title": "AI Panel Overview",
        "description": "Summary performa AI OS: akurasi rekomendasi RCA, rasio sukses remedi otomatis, penggunaan token LLM, dan efisiensi Semantic Vector Cache.",
        "submodules": ["AI Performance Radar", "Token Cost Meter", "Semantic Cache Efficiency Gauge", "Consensus Score Inspector"],
        "kpis": ["RCA Recommendation Accuracy (%)", "Auto-Remediation Rate (%)", "Semantic Cache Hit Rate (%)", "Total Token Usage"],
        "available_actions": [
            {"action_code": "RESET_AI_CACHE_STATS", "description": "Bersihkan statistik performa cache AI", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/ai/overview"
    },
    "ai_lifecycle_topology": {
        "panel_id": "ai_lifecycle_topology",
        "category": "AI Lifecycle & Training",
        "title": "AI Lifecycle Topology",
        "description": "Visualisasi aliran ekosistem AI dari pengumpulan data telemetri, Intent Classification, Agentic RAG, Planner-Critic Consensus, hingga Governance Guard.",
        "submodules": ["Live Data Pipeline Flow", "NLU Intent Pipeline Node", "Agentic RAG Node", "Governance Guard Node"],
        "kpis": ["Pipeline Throughput (req/s)", "Avg Pipeline Latency (ms)", "Active Agent Workers", "Consensus Pass Rate (%)"],
        "available_actions": [
            {"action_code": "RELOAD_PIPELINE_TOPOLOGY", "description": "Muat ulang topologi node alur kerja AI", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/ai/lifecycle"
    },
    "models": {
        "panel_id": "models",
        "category": "AI Lifecycle & Training",
        "title": "Model Configuration & Router",
        "description": "Pengaturan LLM Provider (Google Gemini 1.5 Pro/Flash, OpenAI GPT-4o, Groq Llama-3, DeepSeek), ambang batas suhu (temperature), max token, dan aturan fallback router.",
        "submodules": ["LLM Provider Selector", "Temperature Slider", "Fallback Router Manager", "Token Rate Limit Configurator"],
        "kpis": ["Active Primary LLM", "Active Fallback LLM", "LLM Temperature Setting", "API Response Time (ms)"],
        "available_actions": [
            {"action_code": "SET_PRIMARY_LLM_MODEL", "description": "Ganti model LLM utama yang digunakan sistem", "requires_hitl": False},
            {"action_code": "UPDATE_LLM_TEMPERATURE", "description": "Ubah batas suhu (temperature) kreativitas LLM", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/ai/models"
    },
    "training": {
        "panel_id": "training",
        "category": "AI Lifecycle & Training",
        "title": "Training Feedback & DPO Pipeline",
        "description": "Antarmuka umpan balik operator NOC (Thumb up/down, koreksi jawaban). Data dikumpulkan untuk sintesis DPO dataset dan fine-tuning model via LoRA pipeline.",
        "submodules": ["Operator Feedback Curation", "DPO Dataset Synthesizer", "LoRA Fine-Tuning Pipeline", "Model Quality Evaluator"],
        "kpis": ["Collected DPO Samples", "Operator Satisfaction (%)", "LoRA Fine-Tuning Status", "Evaluation Benchmark Score"],
        "available_actions": [
            {"action_code": "TRIGGER_DPO_SYNTHESIS", "description": "Jalankan pipeline sintesis DPO dataset", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/ai/feedback/stats"
    },
    "ai_decision_logs": {
        "panel_id": "ai_decision_logs",
        "category": "AI Lifecycle & Training",
        "title": "AI Decision Logs",
        "description": "Log audit transparan mengenai pertimbangan AI sebelum mengambil keputusan, mencakup prompt context, Planner output, Critic validation score, dan skema verifikasi.",
        "submodules": ["Prompt Inspector", "Planner Reasoning Output", "Critic Consensus Score", "Safety Validation Verification"],
        "kpis": ["Total Logged Decisions", "Planner-Critic Match Rate (%)", "Rejected Decisions Count", "Avg Reasoning Time (ms)"],
        "available_actions": [
            {"action_code": "FILTER_DECISION_LOGS", "description": "Filter log keputusan AI berdasarkan ID insiden", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/ai_decision_logs"
    },
    "playbooks": {
        "panel_id": "playbooks",
        "category": "AI Lifecycle & Training",
        "title": "Playbook Studio & SOP Manager",
        "description": "Editor visual dan manager SOP (Standard Operating Procedure). Memungkinkan penyusunan skrip mitigasi otomatis, pengujian canary deployment, dan pemicu insiden.",
        "submodules": ["Visual SOP Editor", "Automated Remediation Script Studio", "Canary Deployment Simulator", "Trigger Rule Manager"],
        "kpis": ["Active SOP Count", "Automated Playbooks", "Avg SOP Confidence", "Canary Deploy Pass Rate (%)"],
        "available_actions": [
            {"action_code": "RUN_SOP_CANARY_TEST", "description": "Jalankan pengujian canary deployment untuk SOP tertentu", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/sops"
    },

    # ── KATEGORI 5: SECURITY, POLICY & GOVERNANCE ──────────────────────────
    "gov": {
        "panel_id": "gov",
        "category": "Security, Policy & Governance",
        "title": "AI Governance Center & HITL Queue",
        "description": "Pusat kendali aturan keamanan AI. Menegakkan 5 Golden Rules (mencegah komando berbahaya seperti rm -rf /) dan mengelola antrean persetujuan Human-in-the-Loop (HITL).",
        "submodules": ["5 Golden Rules Engine", "HITL Approval Queue Board", "Action Permissibility Matrix", "Policy Violation Inspector"],
        "kpis": ["Pending HITL Approvals", "Enforced Golden Rules", "Blocked Dangerous Commands", "SLA Approval Rate (%)"],
        "available_actions": [
            {"action_code": "APPROVE_HITL_ITEM", "description": "Setujui aksi pemulihan insiden di HITL queue", "requires_hitl": True},
            {"action_code": "REJECT_HITL_ITEM", "description": "Tolak persetujuan aksi pemulihan di HITL queue", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/governance/rules"
    },
    "rbac": {
        "panel_id": "rbac",
        "category": "Security, Policy & Governance",
        "title": "RBAC Policies & User Management",
        "description": "Manajemen Hak Akses Berbasis Peran (RBAC) terintegrasi dengan Active Directory/LDAP. Mendukung hirarki role: superadmin, admin, noc_engineering, operator, dan viewer.",
        "submodules": ["Role Hierarchy Matrix", "User Assignment Table", "LDAP Sync Connector", "Permission Granularity Panel"],
        "kpis": ["Active Users Count", "Assigned Superadmins", "Assigned Operators", "LDAP Sync Status"],
        "available_actions": [
            {"action_code": "UPDATE_USER_ROLE", "description": "Ubah peran/role hak akses pengguna", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/rbac/roles"
    },
    "security_policies": {
        "panel_id": "security_policies",
        "category": "Security, Policy & Governance",
        "title": "Security Policies & PII Redactor",
        "description": "Aturan enkripsi payload agent HMAC-HS256, kebijakan redaksi otomatis data sensitif/PII (PII Redactor), dan pembatasan rate limit IP.",
        "submodules": ["HMAC Token Validator", "PII Redaction Rules Engine", "IP Rate Limiter Configurator", "Security Audit Log Stream"],
        "kpis": ["PII Redaction Status", "HMAC Verification Rate (%)", "Blocked IP Addresses", "WAF Block Count"],
        "available_actions": [
            {"action_code": "TOGGLE_PII_REDACTION", "description": "Aktifkan atau nonaktifkan mode PII Redactor", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/security/policies"
    },
    "evidence": {
        "panel_id": "evidence",
        "category": "Security, Policy & Governance",
        "title": "Evidence Explorer & Audit Rule #6",
        "description": "Audit jejak bukti insiden & kesiapan reasoning AI Engine (AI Readiness). Memvalidasi kepatuhan Rule #6 (execution_evidence dan post_remediation_evidence terikat pada incident_id & target_asset), performa collector, serta hash audit SHA-256.",
        "submodules": ["AI Decision Readiness", "Evidence Pipeline (RAW/VALIDATED/PASS/CONFLICT/STALE/NEED MORE/REJECTED)", "Collector Performance Monitor", "Evidence Timeline & Audit Hash", "JSON Bundle Exporter"],
        "kpis": ["Average Evidence Quality (%)", "Average Confidence (%)", "Rule #6 Conflicts", "Missing / Stale Evidence"],
        "available_actions": [
            {"action_code": "GENERATE_EVIDENCE_BUNDLE", "description": "Kompilasi detail jejak bukti & hash audit SHA-256 untuk insiden", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/evidence_explorer"
    },
    "kgraph": {
        "panel_id": "kgraph",
        "category": "Security, Policy & Governance",
        "title": "Knowledge Graph & GraphRAG L1-L7",
        "description": "Visualisasi Graf Pengetahuan Dependensi Sistem Enterprise (GraphRAG L1-L7) berbasis PostgreSQL yang memetakan node infrastruktur, relasi kausal, analisis PageRank & Betweenness Centrality, Root Cause Path Traversal, serta Blast Radius.",
        "submodules": ["Graph Explorer & Live Topology", "Top Centrality & Multi-Factor Graph Ranking", "Root Cause Path Traversal", "Blast Radius & Upstream Dependency Inspector"],
        "kpis": ["Total Graph Nodes", "Total Graph Edges", "Criticality Count", "Topology Coverage (%)"],
        "available_actions": [
            {"action_code": "REINDEX_KNOWLEDGE_GRAPH", "description": "Jalankan sinkronisasi & discovery topologi Knowledge Graph", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/knowledge_graph"
    },
    "knowledge_center": {
        "panel_id": "knowledge_center",
        "category": "Security, Policy & Governance",
        "title": "Knowledge Center (RAG & SOP 2.0)",
        "description": "Pusat pencarian RAG dokumen vendor, runbook KEDB, dan sinkronisasi otomatis Markdown Vault Obsidian untuk pembaruan panduan penanganan masalah.",
        "submodules": ["Agentic RAG Search Bar", "Obsidian Vault Synchronizer", "KEDB Runbook Matcher", "Vendor Manual Store"],
        "kpis": ["Indexed RAG Documents", "Obsidian Sync Status", "KEDB Match Rate (%)", "Last Sync Timestamp"],
        "available_actions": [
            {"action_code": "SYNC_OBSIDIAN_VAULT", "description": "Jalankan sinkronisasi Obsidian SOP Vault sekarang", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/knowledge/rag/status"
    },

    # ── KATEGORI 6: TELEMETRY & STREAM LOGS ────────────────────────────────
    "smart_stream": {
        "panel_id": "smart_stream",
        "category": "Telemetry & Stream Logs",
        "title": "Smart Stream Logs & AI Filter",
        "description": "Viewer log real-time dengan kemampuan AI Noise Reduction & Deduplication. Menyaring ribuan baris log mentah menjadi sinyal insiden berharga.",
        "submodules": ["AI Log Noise Reducer", "Realtime Log Stream Viewer", "Log Keyword Filter Panel", "Log Severity Highlighter"],
        "kpis": ["Incoming Log Rate (logs/s)", "Deduplication Ratio (%)", "Filtered Signal Count", "Active Log Filters"],
        "available_actions": [
            {"action_code": "SET_SMART_LOG_FILTER", "description": "Terapkan filter log kata kunci pada smart stream", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/logs/smart"
    },
    "chat": {
        "panel_id": "chat",
        "category": "Telemetry & Stream Logs",
        "title": "Live Chat & Operator Hub",
        "description": "Hub komunikasi real-time antar Operator NOC dan AI Assistant via WebSocket & Redis Pub/Sub. Mendukung kolaborasi tim dan pesan broadcast.",
        "submodules": ["NOC Operator Chat Room", "Redis Pub/Sub Connector", "Broadcast Message Sender", "Chat Session History"],
        "kpis": ["Connected Operators", "Active Chat Sessions", "Messages Sent Today", "Redis Sub Status"],
        "available_actions": [
            {"action_code": "BROADCAST_OPERATOR_MESSAGE", "description": "Kirim pesan broadcast ke semua operator NOC", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/dashboard_chat/sessions"
    },
    "nats_subjects": {
        "panel_id": "nats_subjects",
        "category": "Telemetry & Stream Logs",
        "title": "NATS Subjects Telemetry",
        "description": "Inspector lalu lintas message broker NATS JetStream. Menampilkan subject rate, consumer ack status, lag pesan, dan kesehatan kluster NATS.",
        "submodules": ["NATS Subject Stream Rate", "Consumer Ack Lag Inspector", "JetStream Stream Purger", "Cluster Connection Health"],
        "kpis": ["Active NATS Subjects", "Total Messages In/Out Rate", "Max Consumer Lag", "JetStream Storage (MB)"],
        "available_actions": [
            {"action_code": "PURGE_NATS_SUBJECT_STREAM", "description": "Bersihkan antrean pesan di subject NATS tertentu", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/nats/subjects"
    }
}
