"""Deterministic Indonesian/English keyword rule-fallback translator mixin."""

import logging
import re
from dataclasses import dataclass, field
from typing import Any, Dict, Optional

from jarvis.cognition.device_ner_extractor import JarvisDeviceNERExtractor
from jarvis.cognition.menu_knowledge_registry import MENU_KNOWLEDGE_REGISTRY, search_menu_by_query

logger = logging.getLogger("jarvis.cognition.command_translator")


@dataclass
class VoiceActionDTO:
    """Structured DTO for translated voice action commands."""
    intent: str                            # QUERY | REMEDIATE | REMOTE | BROWSER | HITL | CHAT | EXPLAIN_MENU | QUERY_LIVE_DATA | EXECUTE_ACTION
    action_name: str                       # Standardized action identifier
    target_device: str = ""               # Target device/site name
    incident_id: str = ""                 # Target incident ID (e.g. INC-001)
    target_panel: str = ""                # UI Panel ID for frontend auto-navigation (e.g. pchealth, rca, printer)
    parameters: Dict[str, Any] = field(default_factory=dict)
    risk_level: str = "LOW"               # LOW | MEDIUM | HIGH | CRITICAL
    risk_score: float = 0.1
    requires_hitl: bool = False
    explanation_id: str = ""              # Text response for TTS engine
    raw_transcript: str = ""
    sanitized_transcript: str = ""
    translation_latency_ms: int = 0
    source: str = "LLM"                   # "LLM" | "RULE_FALLBACK"


class TranslatorRuleFallbackMixin:
    """Maps spoken text to structured NOC VoiceActionDTO actions when LLM is offline."""

    def _rule_fallback(self, text: str, ctx: Optional[Dict[str, Any]] = None) -> VoiceActionDTO:
        """Active Rule Engine for instant intent mapping across 6 NOC categories.

        Gap #2 Fix: JarvisDeviceNERExtractor menggantikan naive word-loop.
        Gap #3 Fix: ctx (session_context) digunakan untuk resolve device/incident jika tidak eksplisit.
        """
        q = text.lower()
        ctx = ctx or {}

        # ── Gap #2: NER-based device extraction (menggantikan naive word-loop) ──
        ner_device, ner_site = JarvisDeviceNERExtractor.extract_all(text)

        # ── Gap #3: Context fallback jika NER tidak menemukan device ──
        if not ner_device and ctx.get("last_device"):
            ner_device = ctx["last_device"]
            logger.info(f"[RuleFallback] Context resolve: device='{ner_device}' from session context")

        # ── Menu Knowledge Lookup ──
        matched_panel = search_menu_by_query(text)

        # Cek jika ucapan adalah pertanyaan penjelasan fungsi menu
        if any(w in q for w in ["jelaskan", "fungsi", "apa kegunaan", "penjelasan", "untuk apa", "apa itu"]) and matched_panel:
            menu_data = MENU_KNOWLEDGE_REGISTRY[matched_panel]
            return VoiceActionDTO(
                intent="EXPLAIN_MENU",
                action_name="EXPLAIN_MENU_FEATURE",
                target_panel=matched_panel,
                parameters={"panel_id": matched_panel, "menu_data": menu_data},
                risk_level="LOW",
                risk_score=0.05,
                requires_hitl=False,
                explanation_id=f"Panel {menu_data['title']} ({menu_data['category']}): {menu_data['description']}",
                source="RULE_FALLBACK"
            )

        # Category 1: HITL Otorisasi & Approvals
        if any(w in q for w in ["approve", "setujui", "izinkan", "proceed"]):

            m = re.search(r"INC[-\s]?\d{3,}", text, re.IGNORECASE)
            inc_id = m.group(0).upper().replace(" ", "-") if m else ctx.get("last_incident", "")
            return VoiceActionDTO(
                intent="HITL",
                action_name="APPROVE_INCIDENT",
                incident_id=inc_id,
                risk_level="HIGH",
                risk_score=0.85,
                requires_hitl=True,
                explanation_id=f"Otorisasi approval untuk {inc_id or 'insiden pending'} disetujui.",
                source="RULE_FALLBACK"
            )
        elif any(w in q for w in ["reject", "tolak", "batalkan", "jangan"]):
            m = re.search(r"INC[-\s]?\d{3,}", text, re.IGNORECASE)
            inc_id = m.group(0).upper().replace(" ", "-") if m else ctx.get("last_incident", "")
            return VoiceActionDTO(
                intent="HITL",
                action_name="REJECT_INCIDENT",
                incident_id=inc_id,
                risk_level="MEDIUM",
                risk_score=0.50,
                requires_hitl=False,
                explanation_id=f"Perintah eksekusi untuk {inc_id or 'insiden pending'} ditolak.",
                source="RULE_FALLBACK"
            )

        # Category 2: Browser & Control
        elif any(w in q for w in ["stop musik", "stop music", "jeda musik", "matikan musik", "pause musik", "hentikan musik", "stop lagu", "matikan lagu", "jarvis stop", "stop player", "matikan player", "stop media", "jarvis diam", "berhenti"]) or q.strip() in ["stop", "jarvis stop"]:
            return VoiceActionDTO(
                intent="BROWSER",
                action_name="STOP_MUSIC_PLAYER",
                parameters={"query": text},
                risk_level="LOW",
                risk_score=0.05,
                requires_hitl=False,
                explanation_id="Sip bos, pemutaran musik dihentikan.",
                source="RULE_FALLBACK"
            )
        elif any(w in q for w in ["youtube", "play musik", "putar musik", "play lagu", "chatgpt"]):
            return VoiceActionDTO(
                intent="BROWSER",
                action_name="OPEN_BROWSER_SITE",
                parameters={"query": text},
                risk_level="LOW",
                risk_score=0.05,
                requires_hitl=False,
                explanation_id=f"Membuka layanan web sesuai instruksi: '{text}'.",
                source="RULE_FALLBACK"
            )

        # Category 3: Remote Desktop & Launcher (Gap #2: NER device extraction)
        elif any(w in q for w in ["remot", "remote", "rustdesk", "vnc", "rdp", "tutup sesi"]):
            tool = "vnc" if "vnc" in q else ("rdp" if "rdp" in q else "rustdesk")
            action = "CLOSE_REMOTE_SESSION" if any(w in q for w in ["tutup", "close", "disconnect"]) else "LAUNCH_REMOTE_SESSION"
            # Gap #2: gunakan NER device (bukan naive word-loop)
            resolved_dev = ner_device or "PC-STORE-01"
            return VoiceActionDTO(
                intent="REMOTE",
                action_name=action,
                target_device=resolved_dev,
                parameters={"tool": tool},
                risk_level="MEDIUM",
                risk_score=0.45,
                requires_hitl=False,
                explanation_id=f"Sesi remote desktop ({tool}) untuk {resolved_dev} diproses.",
                source="RULE_FALLBACK"
            )

        # Category 4: Remediation Actions (Gap #2: NER device extraction)
        elif any(w in q for w in ["restart", "flush", "recycling", "kill", "reboot"]):
            # Gap #2: gunakan NER device (bukan naive word-loop)
            resolved_dev = ner_device
            is_high = any(w in q for w in ["reboot", "kill", "flush cache", "server"])
            return VoiceActionDTO(
                intent="REMEDIATE",
                action_name="EXECUTE_REMEDIATION",
                target_device=resolved_dev,
                parameters={"command": text},
                risk_level="HIGH" if is_high else "MEDIUM",
                risk_score=0.80 if is_high else 0.55,
                requires_hitl=is_high,
                explanation_id=(
                    f"Perintah remediasi '{text}' untuk '{resolved_dev or 'perangkat'}' terdeteksi. "
                    f"{'Membutuhkan persetujuan HITL.' if is_high else 'Siap dieksekusi.'}"
                ),
                source="RULE_FALLBACK"
            )

        # Category 5: Live Chat
        elif any(w in q for w in ["kirim pesan", "balas chat", "eskalasi chat", "baca chat"]):
            return VoiceActionDTO(
                intent="CHAT",
                action_name="HANDLE_LIVE_CHAT",
                parameters={"query": text},
                risk_level="LOW",
                risk_score=0.10,
                requires_hitl=False,
                explanation_id=f"Memproses modul komunikasi chat untuk: '{text}'.",
                source="RULE_FALLBACK"
            )

        # Category 6: Informational Queries
        return VoiceActionDTO(
            intent="QUERY",
            action_name="GET_SYSTEM_HEALTH",
            parameters={"query": text},
            risk_level="LOW",
            risk_score=0.10,
            requires_hitl=False,
            explanation_id=f"Diagnosa sistem NOC aktif untuk ucapan: '{text}'.",
            source="RULE_FALLBACK"
        )
