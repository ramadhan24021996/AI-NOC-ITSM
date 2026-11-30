"""LLM-backed dynamic narrative generator with contextual variation."""

import logging
import os
import random
import re
from datetime import datetime, timezone
from typing import List, Optional

from .announcer_models import (
    NARRATOR_SYSTEM_PROMPT,
    VARIATION_SEEDS,
    ProactiveEvent,
)
from .announcer_memory import NarrativeContextMemory

logger = logging.getLogger("jarvis.proactive.announcer")


class LLMDynamicNarrator:
    """
    Generate narasi JARVIS yang dinamis via LLM.

    Pipeline:
      1. Build rich context (event data + history + occurrence + waktu + variation seed)
      2. Call LLM (via LLMRouter jika tersedia, fallback ke intelligent template)
      3. Post-process: bersihkan simbol, normalisasi angka untuk TTS
      4. Validasi: tidak boleh mirip narasi sebelumnya
    """

    def __init__(self):
        self._llm_router = self._init_llm_router()
        logger.info(f"[LLMNarrator] LLM available: {self._llm_router is not None}")

    def _init_llm_router(self):
        """Coba inisialisasi LLM router (Multi-Provider: Gemini, Groq, Mistral, OpenRouter, Ollama)."""
        try:
            from engines.llm_router import LLMRouter
            router = LLMRouter()
            logger.info("[LLMNarrator] Multi-Provider LLMRouter initialized.")
            return router
        except Exception:
            try:
                from llm.llm_router import LLMRouter as LegacyRouter
                return LegacyRouter()
            except Exception as e:
                logger.warning(f"[LLMNarrator] LLMRouter unavailable: {e} — fallback mode.")
                return None

    def generate(
        self,
        events: List[ProactiveEvent],
        context_memory: NarrativeContextMemory,
    ) -> str:
        """
        Generate narasi unik untuk event/batch event.
        Returns: string siap TTS (Bahasa Indonesia, 1-3 kalimat).
        """
        # Pick variation seed secara acak
        variation_seed = random.choice(VARIATION_SEEDS)
        system_prompt = NARRATOR_SYSTEM_PROMPT.format(
            variation_instruction=f"\nSTYLE INSTRUCTION: {variation_seed}"
        )

        # Build user prompt dengan data aktual
        user_prompt = self._build_user_prompt(events, context_memory)

        # Call LLM
        if self._llm_router:
            try:
                result = self._call_llm(system_prompt, user_prompt)
                if result and len(result.strip()) > 10:
                    cleaned = self._post_process(result)
                    logger.info(f"[LLMNarrator] LLM narasi: {cleaned[:80]}...")
                    return cleaned
            except Exception as e:
                logger.warning(f"[LLMNarrator] LLM failed: {e} — fallback")

        # Fallback: intelligent template (masih bervariasi)
        return self._intelligent_fallback(events, context_memory, variation_seed)

    def _build_user_prompt(self, events: List[ProactiveEvent], mem: NarrativeContextMemory) -> str:
        """Bangun prompt yang kaya konteks untuk LLM."""
        now = datetime.now(timezone.utc)
        hour = now.hour + 7  # WIB
        if hour >= 24:
            hour -= 24

        # Time context
        if 5 <= hour < 12:
            time_ctx = "pagi hari (shift pagi aktif)"
        elif 12 <= hour < 18:
            time_ctx = "siang/sore hari (operasional puncak)"
        elif 18 <= hour < 22:
            time_ctx = "malam hari (akhir shift)"
        else:
            time_ctx = "dini hari / tengah malam (di luar jam kerja normal — TINGKATKAN URGENSI)"

        parts = [f"Waktu saat ini: {time_ctx}"]

        # Event data
        if len(events) == 1:
            ev = events[0]
            parts.append(f"EVENT TYPE: {ev.event_type}")
            parts.append(f"SEVERITY: {ev.severity}")
            parts.append(f"JUDUL: {ev.title}")
            parts.append(f"DETAIL TEKNIS: {ev.details}")
            if ev.device:
                parts.append(f"PERANGKAT: {ev.device}")
            if ev.incident_id:
                parts.append(f"ID INSIDEN: {ev.incident_id}")
            if ev.site_id:
                parts.append(f"LOKASI/SITE: {ev.site_id}")
            # Extra fields
            for k, v in ev.extra.items():
                if v and k not in ("timestamp",):
                    parts.append(f"{k.upper()}: {v}")

            occ = mem.get_occurrence_count(ev)
            if occ > 0:
                parts.append(f"INI KEJADIAN KE-{occ+1} UNTUK PERANGKAT/EVENT INI HARI INI.")

        else:
            # Batch event — buat ringkasan
            parts.append(f"BATCH EVENT: {len(events)} event sejenis terjadi bersamaan")
            parts.append(f"TYPE: {events[0].event_type} | SEVERITY: {events[0].severity}")
            devices = list({e.device for e in events if e.device})
            if devices:
                parts.append(f"PERANGKAT TERDAMPAK: {', '.join(devices)}")
            titles = list({e.title for e in events})
            parts.append(f"DETAIL: {' | '.join(titles[:3])}")

        # Konteks narasi sebelumnya
        history_ctx = mem.get_context_for_llm(events[0])
        if history_ctx:
            parts.append("\n" + history_ctx)

        parts.append("\nBuat narasi JARVIS yang natural, unik, dan tidak mengulang:")
        return "\n".join(parts)

    def _call_llm(self, system_prompt: str, user_prompt: str) -> Optional[str]:
        """Call LLM router dengan timeout."""
        import concurrent.futures
        import asyncio

        def _sync_call():
            if hasattr(self._llm_router, "generate"):
                try:
                    res = self._llm_router.generate(
                        prompt=user_prompt,
                        system_instruction=system_prompt,
                        temperature=0.75,
                        max_tokens=150,
                    )
                except TypeError:
                    res = self._llm_router.generate(
                        system_prompt=system_prompt,
                        prompt=user_prompt,
                        temperature=0.75,
                        max_tokens=150,
                    )
                return res.get("response", str(res)) if isinstance(res, dict) else (str(res) if res else None)
            elif hasattr(self._llm_router, "route"):
                full_prompt = f"{system_prompt}\n\n{user_prompt}"
                try:
                    loop = asyncio.get_running_loop()
                    with concurrent.futures.ThreadPoolExecutor() as pool:
                        fut = pool.submit(asyncio.run, self._llm_router.route(full_prompt))
                        res = fut.result(timeout=8)
                except RuntimeError:
                    res = asyncio.run(self._llm_router.route(full_prompt))
                if isinstance(res, dict):
                    return res.get("response", str(res))
                return str(res)
            return None

        with concurrent.futures.ThreadPoolExecutor() as pool:
            fut = pool.submit(_sync_call)
            return fut.result(timeout=10)

    def _post_process(self, text: str) -> str:
        """Bersihkan output LLM agar siap TTS.

        v3.0: Integrasikan SpokenTextNormalizer untuk normalisasi menyeluruh
        (expand akronim, angka, strip sisa markdown yang mungkin masih ada).
        """
        # Hapus karakter yang aneh untuk TTS (bersihkan sisa markdown)
        text = re.sub(r'[*_`#\[\]{}|\\]', '', text)
        # Normalisasi tanda baca
        text = re.sub(r'\s+', ' ', text).strip()
        # Hapus "JARVIS:" prefix jika ada
        text = re.sub(r'^(JARVIS:|Jarvis:)\s*', '', text, flags=re.IGNORECASE)

        # v3.0: Jalankan SpokenTextNormalizer untuk expand akronim, angka, dll.
        try:
            from jarvis.voice.spoken_text_normalizer import SpokenTextNormalizer
            normalizer = SpokenTextNormalizer()
            text = normalizer.normalize(text)
        except ImportError:
            # Fallback: pastikan berakhir dengan tanda baca
            if text and text[-1] not in '.!?':
                text += '.'
        except Exception as e:
            logger.warning("[LLMNarrator] SpokenTextNormalizer error: %s — using cleaned text.", e)
            if text and text[-1] not in '.!?':
                text += '.'

        return text

    def _intelligent_fallback(
        self,
        events: List[ProactiveEvent],
        mem: NarrativeContextMemory,
        variation: str,
    ) -> str:
        """
        Fallback intelligent — masih bervariasi berdasarkan event data aktual.
        Bukan template kaku — hasil berbeda untuk setiap kombinasi data.
        """
        ev = events[0]
        count = mem.get_occurrence_count(ev)

        # Prefix bervariasi berdasarkan severity + count
        CRITICAL_OPENERS = [
            "Darurat!", "Peringatan keras!", "Situasi kritis!", "Tindakan segera!",
            "Alarm sistem!", "Eskalasi segera!"
        ]
        HIGH_OPENERS = [
            "Perhatian Engineer.", "Siaga tinggi.", "Prioritas tinggi.",
            "Perlu respons segera.", "Eskalasi aktif."
        ]
        MEDIUM_OPENERS = [
            "Update sistem.", "Notifikasi operasional.", "Pemantauan aktif.",
            "Catatan sistem.", "Info operasional."
        ]
        LOW_OPENERS = [
            "Informasi.", "Update rutin.", "Status sistem.", "Laporan terkini."
        ]

        sev = ev.severity.upper()
        if sev == "CRITICAL":
            opener = random.choice(CRITICAL_OPENERS)
        elif sev == "HIGH":
            opener = random.choice(HIGH_OPENERS)
        elif sev == "MEDIUM":
            opener = random.choice(MEDIUM_OPENERS)
        else:
            opener = random.choice(LOW_OPENERS)

        # Body berdasarkan event type + data aktual
        device_str = f" di {ev.device}" if ev.device else ""
        incident_str = f" untuk {ev.incident_id}" if ev.incident_id else ""
        count_str = f" Ini kejadian ke-{count+1} hari ini." if count > 0 else ""

        # Tindakan bervariasi
        ACTIONS = {
            "early_warning": [
                "Lakukan pemantauan aktif sekarang.",
                "Pertimbangkan tindakan preventif segera.",
                "Analisis proses yang paling banyak mengonsumsi resource.",
                "Apakah perlu saya buat HITL request untuk tindakan lebih lanjut?",
            ],
            "incident_new": [
                "Silakan tinjau dan tetapkan prioritas penanganan.",
                "Apakah Anda ingin saya eskalasikan ke HITL queue?",
                "Saya siapkan rekomendasi tindakan jika diperlukan.",
                "Periksa runbook terkait untuk langkah penanganan.",
            ],
            "approval_request": [
                "Silakan tinjau dan konfirmasi keputusan HITL langsung pada dashboard portal sesuai Kebijakan K-07.",
                "Tindakan menunggu konfirmasi tombol operator pada dashboard HITL.",
                "Berikan persetujuan melalui panel HITL dashboard sebelum window waktu habis.",
                "Risiko aksi ini sudah teranalisis — silakan finalisasi di dashboard portal.",
            ],
            "remediation_ok": [
                "Eksekusi remediasi tercatat, menunggu verifikasi dual-evidence dan telemetri pasca-remediasi sesuai Aturan Enam.",
                "Pantau telemetri langsung untuk memastikan bukti pasca-remediasi terpenuhi sebelum insiden ditutup.",
                "Status insiden tetap terkunci di Pending Verification hingga bukti eksekusi dan telemetri tervalidasi.",
            ],
            "remediation_fail": [
                "Diperlukan intervensi manual segera.",
                "Eskalasikan ke tim level dua.",
                "Periksa log detail untuk root cause.",
                "Saya rekomendasikan rollback ke kondisi sebelumnya.",
            ],
        }

        action_list = ACTIONS.get(ev.event_type, ["Tindak lanjuti sesuai prosedur SOP."])
        action = random.choice(action_list)

        body = f"{ev.title}{device_str}{incident_str}.{count_str} {ev.details[:80] if ev.details else ''}."
        result = f"{opener} {body} {action}"
        return self._post_process(result)
