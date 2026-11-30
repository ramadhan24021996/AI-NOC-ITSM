"""Keyword bank and regex entity extractors for JARVIS Command Intent Router."""

import re


_QUERY_KEYWORDS = [
    # Status & monitoring
    "status", "cek", "check", "lihat", "tampilkan", "show", "display",
    "berapa", "how many", "apa", "what", "siapa", "who",
    "monitor", "pantau", "laporan", "lapor", "report", "info",
    "cek status kesehatan sistem", "status kesehatan sistem", "kesehatan sistem",
    "berapa metrik cpu dan ram sekarang", "metrik cpu dan ram", "metrik cpu", "metrik ram",
    # PC & Device status
    "pc online", "pc offline", "device online", "device offline",
    "berapa pc yang sedang online dan offline", "pc online dan offline",
    "berapa pc", "berapa device", "perangkat online", "perangkat offline",
    "status pc", "status device", "status perangkat", "komputer online", "komputer offline",
    # Printer status
    "printer", "printer aktif", "printer online", "printer offline",
    "berapa printer yang sudah terhubung dan aktif", "berapa printer", "printer terhubung",
    "printer aktif", "status printer", "antrean printer", "print queue", "spooler printer",
    # Deep Diagnostics & Cognition
    "deep diagnostics", "diagnostik mendalam", "diagnosa mendalam", "diagnosa lengkap",
    "jalankan diagnosa mendalam", "jalankan diagnosa", "jalankan diagnostik mendalam", "jalankan deep diagnostics",
    "analisa incident", "analisa insiden", "analisis incident", "analisis insiden",
    "rca incident", "rca insiden", "analisa incident di", "analisa insiden di",
    "analisis incident di", "analisis insiden di", "analisa incident di pc", "analisa insiden di pc",
    "analisa incident di printer", "analisa insiden di printer", "analisis incident di printer", "analisa incident printer", "analisa insiden printer",
    "causal graph", "tunjukkan causal graph",
    "blast radius", "berapa blast radius",
    "criticality score", "berapa criticality score", "skor kritikalitas",
    "catalog aksi", "daftar catalog aksi pre-approved", "aksi pre-approved",
    "audit log hari ini", "lihat audit log hari ini",
    "sop belum direview", "berapa sop yang belum direview",
    # Launcher & AI status (QUERY, not REMOTE/REMEDIATE)
    "cek launcher", "status launcher", "launcher service",
    "konfigurasi ai", "update konfigurasi ai", "ai config",
    # System health
    "kesehatan sistem", "health", "sehat", "runtime", "uptime",
    "cpu", "ram", "memory", "disk", "storage",
    "ping", "latency", "latens", "response time",
    # Incident info
    "incident aktif", "insiden", "incident", "anomali", "anomaly",
    "alert", "peringatan", "alarm", "warning",
    # SLA & compliance
    "sla", "compliance", "uptime", "ketersediaan", "availability",
    # Fleet & devices
    "device", "perangkat", "fleet", "site", "lokasi",
    "printer", "router", "switch", "server",
    # Bilingual Code-Switching & NOC Slang Keywords
    "loss packet", "packet loss", "spike", "ngedrop", "nge-drop", "lemot", "ngadat",
    "switch down", "link putus", "rute putus", "kasir macet", "spooler ngadat",
    "kenapa switch", "kenapa router", "kenapa server", "loss packet spike",
    # Knowledge & SOP info (read-only)
    "sop", "prosedur", "knowledge", "pengetahuan", "cari",
    "daftar knowledge", "cari knowledge", "list knowledge",
    # n8n & workflow
    "n8n", "workflow", "hidup", "aktif",
    # Historical & Post-Mortem Reports
    "history", "riwayat", "log", "audit", "post-mortem", "postmortem",
    "buatkan visual postmortem", "buat visual postmortem", "buatkan postmortem", "buat postmortem",
    "visual postmortem", "laporan visual postmortem", "laporan eksekutif insiden", "laporan eksekutif",
    "export postmortem", "generate postmortem", "timeline insiden kasir", "timeline insiden",
    # Shift Handover & Forensic Rule #6 Drilldown
    "pergantian shift", "serah terima shift", "shift handover", "shift handoff",
    "briefing shift", "laporan shift", "rangkuman shift", "oper shift",
    "bukti resolusi", "bukti rule 6", "bukti rule #6", "dual evidence",
    "pending verification", "jelaskan bukti", "forensik insiden", "audit rule 6",
    "status verifikasi insiden", "kenapa masih pending",
    # OSI 7-Layer Knowledge & Layer Breakdown
    "breakdown layer", "sebaran insiden per layer", "insiden per layer", "kondisi layer",
    "kesehatan layer", "layer breakdown", "rincian layer", "masalah di layer apa",
    "status layer", "breakdown osi", "sebaran layer", "rekap layer",
    "apa itu layer", "jelaskan layer", "fungsi layer", "penjelasan layer",
    "apa itu osi layer", "jelaskan osi", "layer 1 sampai 7", "osi 7 layer",
    "layer 1", "layer 2", "layer 3", "layer 4", "layer 5", "layer 6", "layer 7",
    # Browser & Media Control
    "buka dashboard", "buka noc", "buka portal", "dashboard jarvis", "tampilan awal",
    "buka youtube", "youtube", "play musik", "putar musik", "play lagu", "putar lagu",
    "saya ingin musik", "saya ingin lagu", "mau musik", "mau lagu", "dengarkan musik", "dengarkan lagu",
    "setel musik", "setel lagu", "carikan musik", "carikan lagu",
    "stop musik", "stop music", "matikan musik", "hentikan musik", "stop lagu", "matikan lagu",
    "hentikan lagu", "pause musik", "pause music", "jeda musik",
    "jarvis stop", "stop player", "matikan player", "stop media", "berhenti", "jarvis diam",
    "buka chatgpt", "chat gpt", "gpt.ai", "buka gpt ai", "buka gpt",
    "openai", "tanyakan ke chatgpt", "tanyakan ke gpt ai", "tanyakan ke gpt",
    "buka tab", "buka website", "buka site",
    # Voice Feedback, Episodic Memory & Skill Registry (Pilar 1, 2, 4)
    "koreksi analisa", "bukan itu penyebabnya", "penyebab sebenarnya", "masalah sebenarnya",
    "analisa tadi tepat", "solusi tadi berhasil", "catat bahwa", "ingat bahwa",
    "daftar skill", "skill jarvis", "kemampuan modular", "status memori episodik",
]

_REMEDIATE_KEYWORDS = [
    # Service actions (specific NOC ops — avoid generic 'matikan'/'hentikan' that clash with media stop)
    "restart", "reboot", "start", "kill", "terminate",
    "mulai ulang", "nyalakan",
    "matikan server", "matikan service", "hentikan service",
    "restart spooler", "restart print spooler", "clear print queue", "flush dns",
    # Network actions
    "failover", "failover isp", "pindah isp", "switch over", "backup isp", "link backup",
    "disable port", "enable port", "aktifkan port", "nonaktifkan port",
    "shutdown interface", "no shutdown",
    "clear arp", "bersihkan arp", "flush arp", "clear cache", "bersihkan cache",
    # Configuration actions
    "update", "upgrade", "rollback",
    "deploy", "trigger", "execute", "jalankan", "eksekusi", "eksekusi jalankan", "eksekusi insiden", "eksekusi sekarang",
    "apply", "terapkan",
    # SOP execution & management mutations
    "execute sop", "jalankan sop", "lakukan sop", "eksekusi sop", "terapkan sop",
    "buat sop", "buat prosedur", "hapus sop", "delete sop", "promote sop", "promosi sop",
    "remediate", "perbaiki", "fix", "resolve",
    # Incident mutations (create/close/resolve/escalate are mutations, not queries)
    "buat insiden", "tutup insiden", "selesaikan insiden", "eskalasi insiden",
    "assign insiden", "create incident", "close incident", "resolve incident",
    "reanalyze", "reanalisa",
    # OTA
    "ota", "firmware", "update agent", "trigger ota",
    # DB/service specific
    "vacuum", "analyze db", "restart postgresql", "kill query",
    "restart redis", "flush redis", "restart nats", "reboot server",
    # Queue
    "clear queue", "bersihkan antrian", "kosongkan antrian", "kosongkan queue",
    "bersihkan antrian cetak",
    # RBAC mutations
    "tambah user", "hapus user", "update role",
    # Device management
    "tambah device", "hapus device", "register device",
    # Slang Remediation Actions
    "benerin", "benerin spooler", "beresin", "beresin antrean", "beresin antrian", "fix kasir",
    # n8n / Knowledge mutations
    "publish postmortem", "sync vault", "import knowledge",
]

_HITL_KEYWORDS = [
    # Approval
    "approve", "setujui", "izinkan", "konfirmasi", "confirm",
    "ya lakukan", "yes execute", "proceed",
    # Rejection
    "reject", "tolak", "batalkan", "cancel", "abort",
    "jangan lakukan", "no don't",
    # Escalation
    "escalate", "eskalasi", "naikan", "teruskan ke",
    "kirim ke l2", "kirim ke l3", "forward to",
    # HITL queue management
    "antrian approval", "approval queue", "siapa yang belum approve",
    "aksi menunggu", "pending action",
    # Override
    "override", "paksa", "force execute",
]

_REMOTE_KEYWORDS = [
    # Open remote — Gap 7 FIX: explicit "buka X" variants for browser dispatch
    "buka remote", "remote ke", "open remote", "launch remote",
    "akses remote", "remote access", "sambungkan ke",
    "connect to", "masuk ke server",
    # Explicit "buka" + tool name (Gap 7 fix — previously falling to QUERY)
    "buka rustdesk", "buka vnc", "buka rdp", "buka anydesk",
    "buka teamviewer", "buka remote desktop", "buka sesi remote",
    "buka desktop jauh", "open rustdesk", "open vnc",
    # Specific tools
    "vnc", "rdp", "ssh", "anydesk", "teamviewer", "rustdesk", "rust desk",
    "remote desktop", "desktop jauh",
    # Session management
    "tutup remote", "close remote", "disconnect", "putuskan",
    "keluar dari remote", "terminate session", "hentikan sesi",
    "putuskan koneksi", "hentikan sesi remote",
    # Detection (moved cek launcher to QUERY — it's a status check, not a launch)
    "deteksi tool remote", "detect remote", "deteksi remote",
]


_CHAT_KEYWORDS = [
    # Read chat
    "baca chat", "read chat", "lihat chat", "tampilkan chat",
    "chat terbaru", "pesan terbaru", "latest message",
    "chat dari", "pesan dari",
    # Send message
    "kirim pesan", "send message", "balas", "reply",
    "jawab chat", "respond to",
    # AI suggest
    "suggest balasan", "suggest reply", "saran balasan",
    "rekomendasikan balasan", "ai suggest",
    # Session management
    "buka chat", "tutup chat", "close chat",
    "escalate chat", "eskalasi chat",
    "update status chat", "session",
    # Identity & Purpose
    "siapa kamu", "siapa anda", "kamu siapa", "anda siapa", "namamu siapa", "nama kamu",
    "diprogram buat apa", "di program buat apa", "diprogram untuk apa", "di program untuk apa",
    "dibuat untuk apa", "dibuat buat apa", "fungsi kamu", "tugas kamu", "apa tugasmu",
    "kamu bisa apa", "kamu bisa apa saja", "kamu bisa apa aja", "apa yang bisa kamu lakukan",
    "fitur kamu", "kemampuan kamu", "apa fungsi kamu",
    "anda di program buat apa", "anda diprogram buat apa",
    "anda diprogram untuk apa", "anda di program untuk apa",
    "siapa yang buat kamu", "siapa pembuatmu",
    # Conversational & Human Interaction (Small Talk, Empathy, General Discussion)
    "apa kabar", "gimana kabar", "bagaimana kabar", "kabarmu", "kabar kamu",
    "terima kasih", "makasih", "thank you", "thanks", "mantap jiwa",
    "ceritakan", "lelucon", "bercanda", "ngobrol", "curhat",
    "pendapatmu", "menurut kamu", "menurutmu", "saran kamu",
    "capek", "lelah", "ngantuk", "bosan", "semangat kerja",
    # Live stream
    "live chat", "chat live", "stream chat",
]

_ISSUE_KEYWORDS = [
    # List issues
    "issue", "masalah", "problem", "gangguan",
    "issue apa", "masalah apa", "tampilkan issue",
    "lihat issue", "daftar masalah",
    # Filter by severity
    "issue critical", "issue high", "issue medium", "issue low",
    "masalah kritis", "masalah serius",
    # Device-specific issues
    "issue device", "issue server", "masalah perangkat",
    "gangguan di", "problem pada",
    # Priority
    "prioritas", "priority", "urgent", "mendesak",
    "perlu perhatian", "needs attention",
]

# ──────────────────────────────────────────────────────────────────────────────
# Entity Extraction Patterns
# ──────────────────────────────────────────────────────────────────────────────

_INCIDENT_PATTERN = re.compile(
    r"\b(INC[-\s]?\d{3,}|insiden[\s#]+\d+|incident[\s#]+\d+)\b",
    re.IGNORECASE
)
_DEVICE_PATTERN = re.compile(
    r"\b(server[-\s]?\w+|pc[-\s]?\w+|router[-\s]?\w+|switch[-\s]?\w+"
    r"|printer[-\s]?\w+|dc[-\s]?\w+|sg[-\s]?\w+|[a-z]{2,4}-\w{2,})\b",
    re.IGNORECASE
)
_SITE_PATTERN = re.compile(
    r"\b(jakarta|surabaya|bandung|medan|bali|yogya|semarang|"
    r"site[\s]+\w+|lokasi[\s]+\w+)\b",
    re.IGNORECASE
)
_REMOTE_TOOL_PATTERN = re.compile(
    r"\b(vnc|rdp|ssh|anydesk|teamviewer|rustdesk|rust\s*desk)\b",
    re.IGNORECASE
)
