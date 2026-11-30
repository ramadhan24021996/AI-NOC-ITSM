"""
SERVER.jarvis.cognition.llm_command_translator — Production LLM Voice Command Translator
===========================================================================================
Production-grade Semantic Voice-to-Intent Translator using LLM Structured Function Calling / JSON Mode.
Translates spoken operator instructions (Indonesian / English) into structured Action DTOs:

Zero Mock | Zero Dummy | Zero Unfinished Stubs | Zero Placeholder

Pipeline (v2.2 — Gap #2 + #3 Fix):
  Raw Voice Transcript
    → Phonetic Auto-Correction (JarvisPhoneticCorrector)
    → Data Privacy Auto-Redaction Guard (PrivacyAutoRedactor)
    → Multi-Turn Context Injection (Gap #3: last_device, last_incident)
    → LLM Structured Intent Translation (Groq / Ollama / Gemini via LLMRouter)
    → Deterministic Local Rule Fallback Engine + JarvisDeviceNERExtractor (Gap #2)
    → Structured Action DTO (intent, action_name, target_device, parameters, risk_score, explanation_id)
"""
import logging
import json
import re
import time
import asyncio
import concurrent.futures
from dataclasses import dataclass, field
from typing import Dict, Any, Optional, List

from security.privacy_redactor import PrivacyAutoRedactor
from jarvis.cognition.phonetic_corrector import JarvisPhoneticCorrector
from jarvis.cognition.device_ner_extractor import JarvisDeviceNERExtractor
from jarvis.cognition.menu_knowledge_registry import MENU_KNOWLEDGE_REGISTRY, search_menu_by_query

logger = logging.getLogger("jarvis.cognition.command_translator")

from .translator_rule_fallback import TranslatorRuleFallbackMixin, VoiceActionDTO

SYSTEM_TRANSLATOR_PROMPT = """
Anda adalah JARVIS Semantic Voice Command Translator untuk Sistem NOC Enterprise.
Tugas Anda: Terjemahkan ucapan suara operator (Bahasa Indonesia / Inggris) menjadi JSON Action DTO terstruktur.

Kategori Intent:
 - "EXPLAIN_MENU": Pertanyaan penjelasan fungsi/fitur 26 menu (contoh: "fungsi ground truth rca apa", "penjelasan pchealth").
 - "QUERY_LIVE_DATA": Inspeksi data live real-time (contoh: "cek cpu pc-01", "berapa insiden critical", "status printer gudang").
 - "EXECUTE_ACTION": Aksi operasional menu (contoh: "restart spooler pc-02", "ganti llm ke gemini", "approve hitl #42", "sync obsidian").
 - "REMEDIATE": Tindakan perbaikan sistem (contoh: "flush dns", "recycling socket", "kill process").
 - "REMOTE": Membuka sesi remote (contoh: "remot kasir 1 via rustdesk", "buka vnc").
 - "HITL": Konfirmasi otorisasi (contoh: "approve INC-001", "reject INC-002").
 - "CHAT": Komunikasi live chat / eskalasi pesan.

ATURAN KETAT:
1. Kembalikan HANYA format JSON valid tanpa markdown, tanpa penjelasan di luar JSON.
2. Hitung risk_score (0.00 - 1.00). Jika > 0.70 atau aksi merusak/reboot/flush/kill, tetapkan requires_hitl = true.
3. Berikan explanation_id dalam Bahasa Indonesia santai, akrab, dan conversational (tidak baku, contoh: "Nih bos, data printer udah siap...", "Sip bro, langsung diproses!").

Format JSON Response:
{
  "intent": "QUERY|REMEDIATE|REMOTE|BROWSER|HITL|CHAT",
  "action_name": "<NOC_ACTION_NAME>",
  "target_device": "<DEVICE_OR_SITE_NAME_OR_EMPTY>",
  "incident_id": "<INCIDENT_ID_OR_EMPTY>",
  "parameters": {},
  "risk_level": "LOW|MEDIUM|HIGH|CRITICAL",
  "risk_score": 0.15,
  "requires_hitl": false,
  "explanation_id": "<PENJELASAN_BAHASA_INDONESIA_SANTAI_UNTUK_TTS>"
}
"""


class LLMVoiceCommandTranslator(TranslatorRuleFallbackMixin):
    """
    Semantic Voice Command Translator using LLM Structured Function Calling / JSON Mode.
    Production-grade: connects with LLMRouter, PrivacyAutoRedactor & JarvisPhoneticCorrector.
    Zero mock, zero dummy, zero placeholder.
    """

    def __init__(self, llm_router: Optional[Any] = None):
        self.llm_router = llm_router
        self.redactor = PrivacyAutoRedactor()
        self._try_connect_llm_router()

    def _try_connect_llm_router(self):
        """Lazy-connect to LLMRouter if not explicitly passed."""
        if self.llm_router is None:
            try:
                from engines.llm_router import LLMRouter  # type: ignore
                self.llm_router = LLMRouter()
                logger.info("[LLMVoiceCommandTranslator] LLMRouter connected successfully.")
            except Exception as e:
                logger.info(f"[LLMVoiceCommandTranslator] LLMRouter connection notice: {e}. Fallback active.")

    def sanitize_only(self, raw_transcript: str) -> str:
        """
        [WS-J3] Fast deterministic phonetic normalization + privacy auto-redaction (<1ms, zero LLM call).
        Used by JarvisPresentationRuntime hot-path where IntentRouter / AgenticDispatcher handles classification.
        """
        if not raw_transcript or not raw_transcript.strip():
            return ""
        clean_text = JarvisPhoneticCorrector.normalize_transcript(raw_transcript)
        return self.redactor.redact_text(clean_text)

    def translate(
        self,
        raw_transcript: str,
        session_context: Optional[Dict[str, Any]] = None,
    ) -> VoiceActionDTO:
        """
        Translates raw spoken voice transcript into a structured VoiceActionDTO.

        Args:
            raw_transcript: Spoken text from WebSpeech API or FasterWhisper STT.
            session_context: Optional multi-turn context dict (Gap #3 Fix).
                Keys: 'last_device', 'last_incident', 'last_action', 'last_intent'.
                Diisi oleh ConversationManager setelah setiap turn berhasil.

        Returns:
            VoiceActionDTO with intent, parameters, risk_score, and TTS explanation.
        """
        t0 = time.time()
        ctx = session_context or {}

        if not raw_transcript or not raw_transcript.strip():
            return VoiceActionDTO(
                intent="QUERY",
                action_name="GET_SYSTEM_HEALTH",
                explanation_id="Sistem analisis siap menerima instruksi operator.",
                raw_transcript="",
                sanitized_transcript="",
                source="EMPTY_INPUT"
            )

        # 1. Phonetic Auto-Correction
        clean_text = JarvisPhoneticCorrector.normalize_transcript(raw_transcript)

        # 2. Privacy Data Auto-Redaction
        sanitized_text = self.redactor.redact_text(clean_text)

        logger.info(
            f"[LLMVoiceCommandTranslator] Translating: '{sanitized_text}' "
            f"| Context: device='{ctx.get('last_device','')}' incident='{ctx.get('last_incident','')}'"
        )

        # 3. LLM Translation Call via LLMRouter (with injected context)
        if self.llm_router:
            try:
                llm_response_str = self._invoke_llm(sanitized_text, ctx)
                if llm_response_str:
                    json_match = re.search(r"\{.*\}", llm_response_str, re.DOTALL)
                    if json_match:
                        data = json.loads(json_match.group(0))
                        if data and "intent" in data:
                            # Gap #3: jika LLM tidak mengisi target_device, pakai context
                            target_dev = str(data.get("target_device", ""))
                            if not target_dev and ctx.get("last_device"):
                                target_dev = ctx["last_device"]
                                logger.info(f"[LLMVoiceCommandTranslator] Context resolve: device='{target_dev}' from session")

                            # Gap #3: jika LLM tidak mengisi incident_id, pakai context
                            inc_id = str(data.get("incident_id", ""))
                            if not inc_id and ctx.get("last_incident"):
                                inc_id = ctx["last_incident"]

                            latency = int((time.time() - t0) * 1000)
                            return VoiceActionDTO(
                                intent=str(data.get("intent", "QUERY")).upper(),
                                action_name=str(data.get("action_name", "CUSTOM_ACTION")),
                                target_device=target_dev,
                                incident_id=inc_id,
                                parameters=data.get("parameters", {}) if isinstance(data.get("parameters"), dict) else {},
                                risk_level=str(data.get("risk_level", "LOW")).upper(),
                                risk_score=float(data.get("risk_score", 0.1)),
                                requires_hitl=bool(data.get("requires_hitl", False)),
                                explanation_id=str(data.get("explanation_id", "Perintah berhasil diproses.")),
                                raw_transcript=raw_transcript,
                                sanitized_transcript=sanitized_text,
                                translation_latency_ms=latency,
                                source="LLM"
                            )
            except Exception as e:
                logger.warning(f"[LLMVoiceCommandTranslator] LLM invocation error: {e}. Active rule engine fallback.")

        # 4. Active Deterministic Rule-Based Engine (dengan context injection)
        latency = int((time.time() - t0) * 1000)
        dto = self._rule_fallback(sanitized_text, ctx)
        dto.raw_transcript = raw_transcript
        dto.sanitized_transcript = sanitized_text
        dto.translation_latency_ms = latency
        return dto

    def _build_context_note(self, ctx: Dict[str, Any]) -> str:
        """Gap #3: Buat catatan konteks percakapan untuk diinjeksi ke prompt LLM."""
        parts = []
        if ctx.get("last_device"):
            parts.append(f"Perangkat terakhir yang dibahas: '{ctx['last_device']}'")
        if ctx.get("last_incident"):
            parts.append(f"Insiden terakhir yang dibahas: '{ctx['last_incident']}'")
        if ctx.get("last_action"):
            parts.append(f"Aksi terakhir yang dieksekusi: '{ctx['last_action']}'")
        if not parts:
            return ""
        return (
            "\n\n[KONTEKS PERCAKAPAN SEBELUMNYA]\n"
            + "\n".join(f"- {p}" for p in parts)
            + "\nGunakan konteks di atas jika ucapan baru tidak menyebutkan perangkat/insiden secara eksplisit."
        )

    def _invoke_llm(self, text: str, ctx: Optional[Dict[str, Any]] = None) -> Optional[str]:
        """Invoke LLMRouter via available method (generate, route, or sync)."""
        context_note = self._build_context_note(ctx or {})
        system_prompt = SYSTEM_TRANSLATOR_PROMPT + context_note
        prompt = f"{system_prompt}\n\nSpoken Transcript: \"{text}\"\nJSON Action DTO:"

        if hasattr(self.llm_router, "generate"):
            res = self.llm_router.generate(system_prompt=system_prompt, prompt=prompt, temperature=0.1, max_tokens=300)
            return res.get("response", str(res)) if isinstance(res, dict) else str(res)

        elif hasattr(self.llm_router, "route"):
            try:
                loop = asyncio.get_running_loop()
                with concurrent.futures.ThreadPoolExecutor() as pool:
                    fut = pool.submit(asyncio.run, self.llm_router.route(prompt))
                    res_dict = fut.result(timeout=10)
            except RuntimeError:
                res_dict = asyncio.run(self.llm_router.route(prompt))

            if isinstance(res_dict, dict):
                return res_dict.get("response", json.dumps(res_dict))
            return str(res_dict)

        return None
