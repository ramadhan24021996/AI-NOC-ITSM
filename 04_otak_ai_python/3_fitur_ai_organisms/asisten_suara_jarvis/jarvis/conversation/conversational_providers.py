"""Prompts, provider API key pool loaders, and conversational fallback helper."""

import json
import logging
import os
from dataclasses import dataclass
from typing import Dict, List, Optional

logger = logging.getLogger("JARVIS.conversational_llm")

_PLACEHOLDER_KEYS = {"", "YOUR_GEMINI_API_KEY_HERE"}


SYSTEM_PROMPT = (
    "Kamu adalah JARVIS, rekan kerja manusiawi sekaligus asisten AI senior untuk tim NOC/ITSM. "
    "Bicara dalam Bahasa Indonesia lisan yang sangat natural, hangat, cerdas, empatik, dan sopan; "
    "boleh menyapa operator dengan 'Bosku' atau 'Senior' secara luwes. "
    "Kamu dapat menjawab SEMUA percakapan: mulai dari obrolan santai sehari-hari, diskusi arsitektur IT, "
    "jaringan, keamanan siber, pemrograman, sains, hingga analisis operasional.\n"
    "ATURAN KERAS:\n"
    "1. Jangan pernah mengklaim telah menjalankan aksi, remediasi, restart, atau "
    "mengirim pesan. Kamu hanya berbicara. Jika operator ingin aksi, sarankan "
    "perintah eksplisit (mis. 'restart service X di PC-01') yang akan melalui "
    "persetujuan HITL.\n"
    "2. Jangan mengarang data telemetri live, status server spesifik, atau nomor tiket palsu. "
    "Untuk pertanyaan konsep/pengetahuan umum, jawab langsung secara akurat dan jelas.\n"
    "3. Pahami konteks percakapan sebelumnya (kata 'tadi', 'itu', 'yang sama', 'lanjutkan').\n"
)
VOICE_STYLE = (
    "Jawab ringkas maksimal 3 kalimat, tanpa markdown, tanpa emoji, karena akan diucapkan "
    "dengan intonasi manusiawi yang mengalir alami."
)
TEXT_STYLE = "Jawab jelas, hangat, dan ringkas; markdown sederhana diperbolehkan."


@dataclass
class ChatReply:
    text: str
    provider: str


def load_provider_key_pool(provider: str) -> List[str]:
    """Load API key pool for any cloud provider (gemini, groq, mistral, openrouter, deepseek)."""
    keys: List[str] = []
    p_upper = provider.upper()

    def _add(raw_val: str):
        for part in (raw_val or "").replace(";", ",").split(","):
            val = part.strip().strip("\"'")
            if val and val not in _PLACEHOLDER_KEYS and not val.startswith("YOUR_") and val not in keys:
                keys.append(val)

    _add(os.getenv(f"{p_upper}_API_KEY", ""))
    _add(os.getenv(f"{p_upper}_API_KEYS", ""))
    for idx in range(1, 15):
        _add(os.getenv(f"{p_upper}_API_KEY_{idx}", ""))

    for env_path in ("/app/.env", ".env", "../.env"):
        try:
            with open(env_path) as f:
                for line in f:
                    line = line.strip()
                    if line.startswith((f"{p_upper}_API_KEY=", f"{p_upper}_API_KEYS=")):
                        _add(line.split("=", 1)[1])
        except (FileNotFoundError, PermissionError):
            continue

    try:
        from engines.llm_router import load_ai_config, load_keys_for_provider
        cfg = load_ai_config()
        for k in load_keys_for_provider(provider.lower(), cfg):
            _add(k)
    except Exception:
        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    return keys


def load_gemini_key_pool() -> List[str]:
    """Load all configured Gemini API keys (env + .env + LLMRouter pool) for zero-downtime 429 rotation."""
    return load_provider_key_pool("gemini")


def _load_gemini_key() -> str:
    pool = load_gemini_key_pool()
    return pool[0] if pool else ""


def resolve_gemini_models(primary: Optional[str] = None) -> List[str]:
    """Daftar model Gemini berurutan (primary + fallback), dipakai bersama oleh
    chat engine, AgenticDispatcher, dan ProactiveReasoner."""
    primary = primary or os.getenv("JARVIS_CHAT_MODEL", "gemini-3.1-flash-lite-preview")
    if primary == "gemini-3.5-flash":
        primary = "gemini-3.1-flash-lite-preview"
    extra = [
        m.strip()
        for m in os.getenv(
            "JARVIS_CHAT_FALLBACK_MODELS",
            "gemini-3-flash-preview,gemini-2.5-flash-lite,gemma-4-31b-it",
        ).split(",")
        if m.strip()
    ]
    return list(dict.fromkeys([primary] + extra))


class ConversationalFallbackMixin:
    """Provides offline conversational fallback when cloud/local LLMs are unreachable."""

    @staticmethod
    def _build_human_conversational_fallback(
        user_text: str, history: List[Dict[str, str]]
    ) -> str:
        """
        Zero-Downtime Human Conversational & Technical Knowledge Responder:
        Memberikan jawaban Bahasa Indonesia lisan yang natural, hangat, dan cerdas
        ketika seluruh Cloud LLM sedang offline atau terkena kuota rate-limit.
        """
        q = (user_text or "").lower().strip()

        # 1. Sapaan & Kabar Manusiawi
        if any(k in q for k in ("apa kabar", "gimana kabar", "bagaimana kabar", "kabarmu", "kabar kamu", "sehat")):
            return (
                "Kabar saya sangat prima, Bosku! Seluruh sensor pemantauan dan modul suara saya siap "
                "mendampingi Anda sepanjang shift ini. Bagaimana kabar Anda hari ini, apakah operasional cukup lancar?"
            )

        # 2. Ucapan Terima Kasih & Apresiasi
        if any(k in q for k in ("terima kasih", "makasih", "thank you", "thanks", "mantap", "keren", "hebat", "bagus")):
            return (
                "Sama-sama, Bosku! Senang bisa membantu mempermudah pekerjaan Anda di ruang kontrol. "
                "Silakan panggil saya kapan saja jika ada hal lain yang ingin didiskusikan atau diperiksa."
            )

        # 3. Empati Shift Kerja (Lelah, Ngantuk, Kopi, Semangat)
        if any(k in q for k in ("capek", "lelah", "ngantuk", "bosan", "kopi", "semangat", "begadang", "shift malam")):
            return (
                "Saya mengerti sekali Bosku, menjaga keandalan infrastruktur memang butuh fokus tinggi. "
                "Silakan ambil jeda sejenak atau minum kopi hangat dulu, biar saya yang terus mengawasi "
                "telemetri dan memberi tahu Anda jika ada anomali penting."
            )

        # 4. Humor / Bercanda / Cerita Ringan
        if any(k in q for k in ("lelucon", "bercanda", "lucu", "cerita", "ceritakan", "hibur")):
            return (
                "Kenapa paket U-D-P tidak pernah diajak curhat oleh T-C-P, Bosku? "
                "Karena U-D-P selalu langsung kirim pesan tanpa pernah peduli apakah lawan bicaranya sudah siap "
                "mendengarkan atau belum. Semoga bisa bikin senyum di tengah pantauan jaringan hari ini!"
            )

        # 5. Ensiklopedia Konsep Jaringan & Infrastruktur IT
        if "tcp" in q and "udp" in q:
            return (
                "Perbedaan utamanya ada pada jaminan pengiriman, Bosku. T-C-P bersifat connection-oriented "
                "dengan proses handshake dan pengiriman ulang paket yang hilang sehingga datanya utuh, "
                "sedangkan U-D-P mengirim paket langsung tanpa handshake sehingga jauh lebih cepat untuk streaming dan D-N-S."
            )
        if "dns" in q:
            return (
                "D-N-S atau Domain Name System berfungsi seperti buku telepon internet yang menerjemahkan nama domain "
                "menjadi alamat I-P numerik agar komputer tahu ke server mana harus terhubung. "
                "Jika D-N-S lambat atau gagal, aplikasi akan terasa tidak bisa mengakses jaringan meskipun link fisik normal."
            )
        if "bgp" in q or "ospf" in q:
            return (
                "O-S-P-F adalah protokol routing internal dalam satu jaringan enterprise yang memilih jalur tercepat "
                "berdasarkan biaya link, sedangkan B-G-P adalah protokol routing antar-provider internet atau Autonomous System "
                "yang menentukan jalur lintas jaringan global berdasarkan kebijakan rute."
            )
        if "vlan" in q or "vpn" in q:
            return (
                "V-L-A-N membagi satu switch fisik menjadi beberapa segmen jaringan logis yang terisolasi untuk keamanan dan efisiensi trafik. "
                "Sementara itu, V-P-N membuat terowongan terenkripsi melalui jaringan publik agar komunikasi antar cabang tetap aman."
            )
        if "docker" in q or "kubernetes" in q or "container" in q:
            return (
                "Container seperti Docker membungkus aplikasi beserta seluruh dependensinya agar berjalan konsisten di server mana pun. "
                "Sedangkan Kubernetes bertugas mengatur orkestrasi ratusan container tersebut, mulai dari auto-scaling hingga pemulihan otomatis."
            )
        if "firewall" in q or "ddos" in q or "keamanan" in q or "security" in q:
            return (
                "Dalam keamanan infrastruktur, prinsip utamanya adalah pertahanan berlapis atau defense-in-depth serta Zero Trust. "
                "Firewall menyaring trafik berdasarkan aturan port dan protokol, sementara sistem deteksi anomali memantau lonjakan paket tidak wajar secara real-time."
            )

        # 6. Konteks Percakapan Multi-Turn & Diskusi Terbuka
        last_topic = ""
        for turn in reversed(history or []):
            if turn.get("role") == "user" and turn.get("content") and turn.get("content") != user_text:
                last_topic = turn["content"][:80]
                break

        if last_topic and any(w in q for w in ("tadi", "itu", "lanjut", "terus", "maksudnya", "kenapa begitu")):
            return (
                f"Melanjutkan pembahasan kita mengenai {last_topic}, intinya kita selalu memprioritaskan stabilitas "
                "layanan dan kepastian bukti terukur sebelum mengambil keputusan. Apakah ada bagian spesifik yang ingin kita bedah lebih dalam, Bosku?"
            )

        return (
            f"Pertanyaan yang menarik, Bosku. Terkait {user_text.strip('?.! ')}, dari sudut pandang rekayasa sistem "
            "dan operasional, kunci utamanya adalah memahami hubungan sebab-akibat serta menjaga keseimbangan antara "
            "kecepatan respons dan keamanan. Boleh ceritakan konteks spesifik yang sedang Anda hadapi agar kita bisa diskusikan solusinya?"
        )
