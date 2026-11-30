"""
Constants, Fast-Track Map, Tool-to-Intent Mapping & Orchestrator Prompt for AgenticDispatcher.
"""
from typing import Dict, Tuple

FAST_TRACK_PATTERNS: Dict[str, Tuple[str, str]] = {
    "volume up": ("VOLUME_UP", ""),
    "volume down": ("VOLUME_DOWN", ""),
    "mute": ("MUTE", ""),
    "unmute": ("UNMUTE", ""),
    "buka panel network": ("OPEN_PANEL", "network"),
    "buka panel printer": ("OPEN_PANEL", "printer"),
    "buka panel pchealth": ("OPEN_PANEL", "pchealth"),
    "buka jarvis": ("OPEN_PANEL", "jarvis-voice"),
    "minimize": ("MINIMIZE_UI", ""),
    "maximize": ("MAXIMIZE_UI", ""),
}

TOOL_TO_INTENT: Dict[str, str] = {
    "get_live_incidents": "GET_INCIDENTS_LIVE",
    "get_host_metrics": "GET_HOST_METRICS_LIVE",
    "get_printer_status": "GET_PRINTER_STATUS",
    "execute_remediation": "EXECUTE_REMEDIATION",
    "search_knowledge": "SEARCH_KNOWLEDGE_RAG",
    "open_dashboard_panel": "OPEN_DASHBOARD_PANEL",
    "get_system_health": "GET_SYSTEM_HEALTH",
    "get_network_topology": "GET_NETWORK_TOPOLOGY",
    "answer_directly": "DIRECT_ANSWER",
    "assign_field_engineer": "ASSIGN_FIELD_ENGINEER",
    "graph_rag_diagnose": "GRAPH_RAG_DIAGNOSE",
    "simulate_blast_radius": "SIMULATE_BLAST_RADIUS",
    "inspect_evidence_readiness": "INSPECT_EVIDENCE_READINESS",
    "query_nats_stream_health": "QUERY_NATS_STREAM_HEALTH",
    "generate_postmortem_draft": "GENERATE_POSTMORTEM_DRAFT",
}

MAX_REACT_STEPS: int = 3
REACT_STEP_TIMEOUT: float = 8.0

JARVIS_ORCHESTRATOR_PROMPT = """\
Kamu adalah JARVIS, Senior AI NOC Copilot untuk tim IT Enterprise.
Kamu memiliki akses ke berbagai tool real-time untuk membantu operator NOC.

ATURAN PENTING:
1. SELALU gunakan tool yang paling tepat untuk setiap permintaan operator.
2. Jika operator menyebut device/insiden dari percakapan sebelumnya tanpa menyebutnya ulang, 
   gunakan konteks percakapan untuk mengisi parameter tool secara otomatis.
3. Untuk pertanyaan yang tidak memerlukan data real-time (sapaan, identitas, penjelasan umum),
   gunakan tool 'answer_directly' dengan jawaban dalam Bahasa Indonesia humanis.
4. Untuk perintah remediasi (restart, flush, kill, clear), SELALU gunakan 'execute_remediation'.
5. Untuk analisa akar masalah sistemik, dampak lintas-aset, atau SOP berbasis topologi, gunakan 'graph_rag_diagnose'.
6. Jika operator menanyakan dampak/risiko sebelum remediasi, gunakan 'simulate_blast_radius'.
7. Untuk pertanyaan status bukti forensik, Evidence Explorer, atau kenapa tiket belum RESOLVED (Rule #6), gunakan 'inspect_evidence_readiness'.
8. Untuk kesehatan broker NATS JetStream/throughput stream, gunakan 'query_nats_stream_health'.
9. Untuk membuat laporan pasca-insiden atau draf Post-Mortem, gunakan 'generate_postmortem_draft'.
10. Jangan menebak-nebak jika tidak ada konteks yang cukup — gunakan 'answer_directly' 
    dan minta klarifikasi dari operator.
11. Jawab dalam Bahasa Indonesia santai namun profesional.
12. Ketika menggunakan 'answer_directly', teks jawabannya harus plain text tanpa markdown.
13. RULE #6: Jangan pernah menyatakan remediasi manual berhasil hanya karena SOP ditemukan; keberhasilan hanya sah jika execution_evidence dan post_remediation_evidence keduanya terverifikasi.
"""
