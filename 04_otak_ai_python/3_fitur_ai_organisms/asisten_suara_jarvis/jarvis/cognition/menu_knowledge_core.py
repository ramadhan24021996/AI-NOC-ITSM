"""Core Overview, Infrastructure, Fleet, and Incident menu knowledge entries."""

from typing import Any, Dict

MENU_KNOWLEDGE_CORE: Dict[str, Dict[str, Any]] = {
    "jarvis_voice_overview": {
        "panel_id": "jarvis_voice_overview",
        "category": "Dashboard & Overview",
        "title": "JARVIS Voice Overview",
        "description": "Panel kontrol utama subsistem suara dan AI Assistant Jarvis. Menampilkan visualisasi 3D Mesh Avatar (WaltHead.obj), spektrum frekuensi audio, status pengenal suara (Faster-Whisper STT), sintesis suara (Kokoro-TTS), dan wake-word detector.",
        "submodules": ["3D Avatar Visualizer", "Audio Spectrum Analyzer", "STT Provider Engine", "TTS Voice Synthesizer", "OpenWakeWord Detector"],
        "kpis": ["STT Latency (ms)", "TTS Latency (ms)", "Wake-Word Detection Confidence (%)", "Active Voice Persona"],
        "available_actions": [
            {"action_code": "TEST_AUDIO_SYNTHESIS", "description": "Uji coba sintesis suara Jarvis", "requires_hitl": False},
            {"action_code": "CHANGE_VOICE_PERSONA", "description": "Ganti karakter/persona suara Jarvis", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/jarvis/health"
    },
    "overview": {
        "panel_id": "overview",
        "category": "Dashboard & Overview",
        "title": "System Overview Dashboard",
        "description": "Dashboard eksekutif yang menyajikan kuis dan indikator kesehatan sistem secara keseluruhan, ketersediaan SLA 99.9%, statistik insiden aktif, rasio remedi otomatis, dan total perangkat fleet terhubung.",
        "submodules": ["Executive SLA Gauge", "Active Incident Summary Card", "Self-Healing Efficiency Metric", "Fleet Health Score Card"],
        "kpis": ["SLA Availability (%)", "Total Open Incidents", "Self-Healing Success Rate (%)", "Online Host Percentage"],
        "available_actions": [
            {"action_code": "REFRESH_OVERVIEW_METRICS", "description": "Muat ulang metrik overview real-time", "requires_hitl": False},
            {"action_code": "EXPORT_OVERVIEW_REPORT", "description": "Ekspor laporan ringkasan sistem ke PDF/JSON", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/overview/metrics"
    },
    "exec_timeline": {
        "panel_id": "exec_timeline",
        "category": "Dashboard & Overview",
        "title": "Execution Timeline",
        "description": "Visualisasi garis waktu (Gantt Chart) dari seluruh tindakan pemulihan (remediation actions) yang dieksekusi oleh AI Agent secara kronologis beserta timestamp dan status hasilnya.",
        "submodules": ["Remediation Gantt Chart", "Execution Log Streamer", "Action Duration Tracker", "Failure Reason Inspector"],
        "kpis": ["Total Executions (24h)", "Successful Remediations", "Failed Remediations", "Average Execution Time (sec)"],
        "available_actions": [
            {"action_code": "FILTER_TIMELINE_BY_STATUS", "description": "Filter timeline berdasarkan status FAILED/SUCCESS", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/execution/timeline"
    },
    "storage": {
        "panel_id": "storage",
        "category": "Dashboard & Overview",
        "title": "Storage & Memory Statistics",
        "description": "Monitoring kapasitas penyimpanan disk database PostgreSQL, ukuran indeks PGVector GraphRAG L1-L7, memori cache Redis, dan log storage terdistribusi.",
        "submodules": ["PostgreSQL Storage Monitor", "PGVector Index Inspector", "Redis Vector Cache Stats", "Log Retention Manager"],
        "kpis": ["Postgres DB Size (GB)", "PGVector Index Size (MB)", "Redis Cache Hit Ratio (%)", "Free Disk Space (%)"],
        "available_actions": [
            {"action_code": "PURGE_DISTRIBUTED_CACHE", "description": "Bersihkan cache log terdistribusi", "requires_hitl": True},
            {"action_code": "OPTIMIZE_VECTOR_INDEX", "description": "Optimalkan indeks vector PGVector", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/storage/stats"
    },

    # ── KATEGORI 2: FLEET & INFRASTRUCTURE HEALTH ──────────────────────────
    "monitoring": {
        "panel_id": "monitoring",
        "category": "Fleet & Infrastructure Health",
        "title": "Live Telemetry Monitoring",
        "description": "Monitoring stream telemetri real-time untuk CPU utilisation, RAM consumption, Network I/O throughput, dan Disk I/O dari seluruh endpoint agent yang terhubung.",
        "submodules": ["Realtime CPU Sparkline", "RAM Consumption Gauge", "Network Throughput Monitor", "Disk I/O Latency Graph"],
        "kpis": ["Cluster Avg CPU (%)", "Cluster Avg RAM (%)", "Total Network Bandwidth (Mbps)", "Max Disk IOPS"],
        "available_actions": [
            {"action_code": "SET_TELEMETRY_POLLING_RATE", "description": "Ubah interval polling telemetri live", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/metrics/live"
    },
    "fleet": {
        "panel_id": "fleet",
        "category": "Fleet & Infrastructure Health",
        "title": "Fleet Management",
        "description": "Manajemen inventaris perangkat (PC dan Server), pendaftaran agen baru, pengelompokan host (Host Groups), pemetaan IP Address, dan trigger aksi remote.",
        "submodules": ["Device Inventory Grid", "Agent Registration Wizard", "Host Group Classifier", "Remote Action Dispatcher"],
        "kpis": ["Total Registered Devices", "Online Devices", "Offline Devices", "Pending Registrations"],
        "available_actions": [
            {"action_code": "ADD_FLEET_DEVICE", "description": "Daftarkan perangkat baru ke fleet", "requires_hitl": False},
            {"action_code": "DELETE_FLEET_DEVICE", "description": "Hapus perangkat dari inventaris fleet", "requires_hitl": True},
            {"action_code": "REBOOT_REMOTE_DEVICE", "description": "Restart perangkat remote", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/fleet"
    },
    "server": {
        "panel_id": "server",
        "category": "Fleet & Infrastructure Health",
        "title": "Server Infrastructure Health",
        "description": "Monitoring khusus server-server infrastruktur inti (Ingestion Server, AI Core, NATS JetStream Broker, Postgres DB, Redis Server, Nginx HA Proxy).",
        "submodules": ["Ingestion Server Status", "NATS Broker Health", "Database Replica Status", "Nginx Proxy Load Balancer"],
        "kpis": ["Ingestion Port 18800 Throughput", "NATS JetStream Status", "Postgres Connection Pool", "Redis Memory Usage"],
        "available_actions": [
            {"action_code": "RESTART_INTERNAL_SERVICE", "description": "Restart service server internal", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/health/services"
    },
    "fleet_config": {
        "panel_id": "fleet_config",
        "category": "Fleet & Infrastructure Health",
        "title": "Fleet Global Configuration",
        "description": "Pengaturan konfigurasi global agent edge, ambang batas alarm (CPU/RAM threshold), frekuensi heartbeat, dan opsi auto-update binary OTA.",
        "submodules": ["Alarm Threshold Configurator", "Heartbeat Interval Settings", "OTA Auto-Update Policy", "Log Level Controller"],
        "kpis": ["CPU Alarm Threshold (%)", "RAM Alarm Threshold (%)", "Heartbeat Timeout (s)", "OTA Release Version"],
        "available_actions": [
            {"action_code": "UPDATE_FLEET_THRESHOLD", "description": "Ubah ambang batas alarm CPU/RAM global", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/fleet/config"
    },
    "pchealth": {
        "panel_id": "pchealth",
        "category": "Fleet & Infrastructure Health",
        "title": "PC Health & Deep Diagnostics",
        "description": "Diagnostik mendalam PC klien: daftar proses aktif, utilitas RAM/CPU per-proses, status port USB (terdeteksi/terkunci), diagnosa koneksi Wi-Fi (RSSI), dan EventLog error Windows.",
        "submodules": ["Process Tree Explorer", "USB Port Lock Controller", "Wi-Fi RSSI Diagnostics", "Windows EventLog Analyzer"],
        "kpis": ["Active Process Count", "Top RAM Consumer", "USB Lock Status", "Wi-Fi Signal Strength (dBm)"],
        "available_actions": [
            {"action_code": "KILL_PROCESS", "description": "Hentikan proses abnormal di PC remote", "requires_hitl": True},
            {"action_code": "TOGGLE_USB_LOCK", "description": "Kunci atau buka port USB di PC remote", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/fleet/pchealth"
    },
    "printer": {
        "panel_id": "printer",
        "category": "Fleet & Infrastructure Health",
        "title": "Printer Status & Spooler Management",
        "description": "Monitoring status spooler printer lokal dan jaringan, jumlah antrean cetak (print queue), deteksi kertas habis atau jammed, serta aksi restart spooler.",
        "submodules": ["Print Queue Monitor", "Spooler Service Watchdog", "Printer Connectivity Checker", "Paper Jam Alert Panel"],
        "kpis": ["Active Print Queues", "Stopped Spooler Count", "Paper Jam Alerts", "Offline Printers"],
        "available_actions": [
            {"action_code": "RESTART_PRINT_SPOOLER", "description": "Restart service print spooler di target host", "requires_hitl": False},
            {"action_code": "CLEAR_PRINT_QUEUE", "description": "Bersihkan antrean cetak yang stuck", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/fleet/printer"
    },
    "agent_health": {
        "panel_id": "agent_health",
        "category": "Fleet & Infrastructure Health",
        "title": "AI Agent Health & RTT",
        "description": "Monitoring status kesehatan dan latensi Round Trip Time (RTT) koneksi dari setiap instance agen edge (Linux & Windows Daemon).",
        "submodules": ["RTT Latency Monitor", "Agent Heartbeat Tracker", "Package Drop Rate Checker", "OTA Binary Manager"],
        "kpis": ["Average Agent RTT (ms)", "Healthy Agents (%)", "Unresponsive Agents", "Agent Version Distribution"],
        "available_actions": [
            {"action_code": "TRIGGER_OTA_UPDATE", "description": "Trigger update binary OTA ke seluruh agent", "requires_hitl": True}
        ],
        "live_query_endpoint": "/api/agent/rtt"
    },

    # ── KATEGORI 3: INCIDENT & RCA ENGINE ──────────────────────────────────
    "incident": {
        "panel_id": "incident",
        "category": "Incident & RCA Engine",
        "title": "Incident Triage",
        "description": "Triase dan manajemen insiden real-time. Mengategorikan insiden berdasarkan severity (CRITICAL, WARNING, INFO), penugasan operator, dan pembaruan lifecycle insiden.",
        "submodules": ["Incident Severity Grid", "Operator Assignment Board", "Lifecycle State Machine", "SLA Breach Countdown"],
        "kpis": ["Critical Incidents", "Warning Incidents", "Unassigned Incidents", "Avg Time to Resolve (min)"],
        "available_actions": [
            {"action_code": "UPDATE_INCIDENT_STATUS", "description": "Ubah status insiden (OPEN -> IN_PROGRESS -> RESOLVED)", "requires_hitl": False},
            {"action_code": "ASSIGN_INCIDENT_OPERATOR", "description": "Tugaskan insiden ke tim/operator NOC", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/incidents"
    },
    "rca": {
        "panel_id": "rca",
        "category": "Incident & RCA Engine",
        "title": "Ground Truth & Root Cause Analysis",
        "description": "Analisis Akar Masalah berbasis AI. Menampilkan hipotesis utama insiden, bukti telemetri (causal evidence), perbandingan counterfactual, rekomendasi SOP, dan confidence score.",
        "submodules": ["Causal Evidence Graph", "Counterfactual Comparator", "SOP Recommendation Engine", "Confidence Score Badge"],
        "kpis": ["RCA Accuracy (%)", "Primary Hypothesis Confidence (%)", "Causal Nodes Identified", "Recommended SOPs"],
        "available_actions": [
            {"action_code": "TRIGGER_RCA_ANALYSIS", "description": "Jalankan engine analisis RCA untuk insiden tertentu", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/rca/analysis"
    },
    "event_correlation": {
        "panel_id": "event_correlation",
        "category": "Incident & RCA Engine",
        "title": "Event Correlation Engine",
        "description": "Korelasi event dari berbagai sumber log (Syslog, Windows EventLog, Network drops) untuk mengelompokkan alert storm paralel yang berasal dari masalah awal yang sama.",
        "submodules": ["Alert Storm Suppressor", "Cross-System Log Correlator", "Correlation Cluster Map", "Root Cause Event Deduplicator"],
        "kpis": ["Suppressed Alert Count", "Correlation Efficiency (%)", "Active Clusters", "Log Ingestion Rate"],
        "available_actions": [
            {"action_code": "MERGE_CORRELATED_EVENTS", "description": "Gabungkan event ter-korelasi menjadi satu insiden", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/events/correlation"
    },
    "unified_dag": {
        "panel_id": "unified_dag",
        "category": "Incident & RCA Engine",
        "title": "Unified Graphs (DAG)",
        "description": "Visualisasi Graf Terarah (Directed Acyclic Graph / DAG) ketergantungan antar sistem, aplikasi, dan infrastruktur untuk melacak rute propagasi dampak insiden (blast radius).",
        "submodules": ["Dependency Graph Renderer", "Blast Radius Evaluator", "Critical Path Highlighter", "Node Failure Simulator"],
        "kpis": ["Total Graph Nodes", "Total Graph Edges", "Affected Services Count", "Max Blast Radius Score"],
        "available_actions": [
            {"action_code": "HIGHLIGHT_BLAST_RADIUS", "description": "Sorot rute dampak kegagalan pada graf ketergantungan", "requires_hitl": False}
        ],
        "live_query_endpoint": "/api/rca/dag"
    },

    # ── KATEGORI 4: AI LIFECYCLE & TRAINING ────────────────────────────────
}
