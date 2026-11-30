"""
SERVER.jarvis.command.intent_router — JARVIS Command Intent Router
==================================================================
P1 Implementation: 6-kategori intent classification untuk semua perintah NOC.

Intent Categories:
  - QUERY      : Permintaan informasi tanpa side-effect
  - REMEDIATE  : Aksi remediasi yang melewati Safety Gate
  - HITL       : Human-in-the-Loop approval/rejection/escalation
  - REMOTE     : Buka/tutup sesi remote access (VNC/RDP/SSH)
  - CHAT       : Manajemen live chat dengan client/device
  - ISSUE      : Lihat/filter/manage issue tracking

Keyword extraction menggunakan Bahasa Indonesia + English hybrid matching.
"""
import re
import logging
from enum import Enum
from typing import Tuple, List, Dict, Optional
from dataclasses import dataclass, field

logger = logging.getLogger("jarvis.command.intent_router")


class JarvisIntent(str, Enum):
    QUERY      = "query"
    REMEDIATE  = "remediate"
    HITL       = "hitl"
    REMOTE     = "remote"
    CHAT       = "chat"
    ISSUE      = "issue"
    UNKNOWN    = "unknown"


@dataclass
class IntentResult:
    """Hasil klasifikasi intent dari satu perintah user."""
    intent: JarvisIntent
    confidence: float
    matched_keywords: List[str] = field(default_factory=list)
    extracted_entities: Dict[str, str] = field(default_factory=dict)
    # Entity shortcuts
    target_device: Optional[str] = None
    target_site: Optional[str] = None
    target_incident: Optional[str] = None
    target_layer: Optional[int] = None
    remote_tool: Optional[str] = None
    chat_session: Optional[str] = None


from .intent_patterns import (
    _CHAT_KEYWORDS,
    _DEVICE_PATTERN,
    _HITL_KEYWORDS,
    _INCIDENT_PATTERN,
    _ISSUE_KEYWORDS,
    _QUERY_KEYWORDS,
    _REMEDIATE_KEYWORDS,
    _REMOTE_KEYWORDS,
    _REMOTE_TOOL_PATTERN,
    _SITE_PATTERN,
)


class JarvisCommandIntentRouter:
    """
    P1 — JARVIS Command Intent Router (Bahasa Indonesia + English).

    Mengklasifikasikan teks perintah ke 6 kategori intent NOC:
      QUERY | REMEDIATE | HITL | REMOTE | CHAT | ISSUE

    Contoh:
        router = JarvisCommandIntentRouter()
        result = router.classify("Jarvis, restart spooler server-01")
        # result.intent → JarvisIntent.REMEDIATE
        # result.target_device → "server-01"
    """

    def __init__(self):
        # Build keyword → intent lookup table dengan bobot
        self._keyword_map: Dict[str, Tuple[JarvisIntent, float]] = {}
        self._learned_phrases: Dict[str, Tuple[JarvisIntent, float]] = {}
        self._build_keyword_map()
        logger.info("[IntentRouter] JarvisCommandIntentRouter initialized. "
                    f"Total keywords: {len(self._keyword_map)}")

    def learn_phrase(
        self,
        phrase: str,
        intent: JarvisIntent = JarvisIntent.QUERY,
        weight: float = 0.85,
    ) -> None:
        """
        Pilar 6 — Dynamic Phrase Learning:
        Memungkinkan JARVIS mempelajari ungkapan/kalimat baru dari interaksi operator
        tanpa perlu mengubah kode statis.
        """
        norm = (phrase or "").lower().strip()
        if len(norm) < 3:
            return
        self._learned_phrases[norm] = (intent, weight)
        self._keyword_map[norm] = (intent, weight)
        logger.debug("[IntentRouter] Learned dynamic phrase %r -> %s (w=%.2f)", norm, intent.value, weight)

    @staticmethod
    def _ngram_similarity(a: str, b: str, n: int = 3) -> float:
        """Fast character N-gram Jaccard similarity (<0.2ms) for semantic typo/synonym fallback."""
        a_clean = f" {a} "
        b_clean = f" {b} "
        if len(a_clean) < n or len(b_clean) < n:
            return 0.0
        grams_a = {a_clean[i:i + n] for i in range(len(a_clean) - n + 1)}
        grams_b = {b_clean[i:i + n] for i in range(len(b_clean) - n + 1)}
        union = len(grams_a | grams_b)
        return (len(grams_a & grams_b) / union) if union else 0.0

    def _semantic_similarity_fallback(self, normalized: str) -> Optional[Tuple[JarvisIntent, float, str]]:
        """
        Pilar 6 — Hybrid Semantic N-Gram Similarity Fallback:
        Jika pencocokan exact keyword tidak menemukan hasil (misal operator menggunakan variasi
        kalimat baru atau typo fonetik ringan), cari kemiripan terdekat terhadap katalog intent.
        """
        best_sim = 0.0
        best_match: Optional[Tuple[JarvisIntent, float, str]] = None
        for kw, (intent, weight) in self._keyword_map.items():
            if len(kw) < 5:
                continue
            sim = self._ngram_similarity(normalized, kw, n=3)
            if sim > best_sim:
                best_sim = sim
                best_match = (intent, min(0.85, max(0.52, sim * weight)), f"~{kw}")
        if best_match and best_sim >= 0.48:
            return best_match
        return None

    def _build_keyword_map(self) -> None:
        mappings = [
            (_QUERY_KEYWORDS,     JarvisIntent.QUERY,     1.0),
            (_REMEDIATE_KEYWORDS, JarvisIntent.REMEDIATE, 1.5),  # Higher weight — action verbs
            (_HITL_KEYWORDS,      JarvisIntent.HITL,      1.6),  # Highest — approval context
            (_REMOTE_KEYWORDS,    JarvisIntent.REMOTE,    1.4),
            (_CHAT_KEYWORDS,      JarvisIntent.CHAT,      1.0),
            (_ISSUE_KEYWORDS,     JarvisIntent.ISSUE,     1.0),
        ]
        for keywords, intent, weight in mappings:
            for kw in keywords:
                # Longer keywords = more specific = higher base score
                base = 0.3 + (len(kw.split()) * 0.15)
                self._keyword_map[kw.lower()] = (intent, base * weight)

    def classify(self, query_text: str) -> IntentResult:
        """
        Klasifikasikan perintah dan ekstrak entitas.

        Args:
            query_text: Teks perintah setelah wake word sudah di-strip.

        Returns:
            IntentResult dengan intent, confidence, dan entitas yang diekstrak.
        """
        if not query_text or not query_text.strip():
            return IntentResult(intent=JarvisIntent.UNKNOWN, confidence=0.0)

        normalized = query_text.lower().strip()
        scores: Dict[JarvisIntent, float] = {}
        matched: List[str] = []

        # Score each intent berdasarkan keyword match
        for kw, (intent, weight) in self._keyword_map.items():
            if kw in normalized:
                prev = scores.get(intent, 0.0)
                scores[intent] = prev + weight
                matched.append(kw)

        # Pilih intent dengan skor tertinggi (dengan Hybrid Semantic Fallback - Pilar 6)
        if not scores:
            sem_fallback = self._semantic_similarity_fallback(normalized)
            if sem_fallback:
                best_intent, confidence, sem_kw = sem_fallback
                matched.append(sem_kw)
            else:
                best_intent = JarvisIntent.QUERY  # Default ke query (safest)
                confidence = 0.3
        else:
            best_intent_enum = max(scores, key=lambda i: scores[i])
            best_intent = best_intent_enum
            raw_score = scores[best_intent]
            # Normalize: >= 0.7 = high confidence
            confidence = min(0.99, max(0.5, raw_score / 1.5))

        # Extract entities
        entities = self._extract_entities(query_text)

        result = IntentResult(
            intent=best_intent,
            confidence=round(confidence, 3),
            matched_keywords=matched[:10],  # top 10
            extracted_entities=entities,
            target_device=entities.get("device"),
            target_site=entities.get("site"),
            target_incident=entities.get("incident"),
            target_layer=int(entities["layer"]) if "layer" in entities else None,
            remote_tool=entities.get("remote_tool"),
            chat_session=entities.get("device") or entities.get("site"),
        )

        logger.info(
            f"[IntentRouter] Query='{query_text[:60]}' → "
            f"Intent={result.intent.value} (confidence={result.confidence}) "
            f"Matched={matched[:3]}"
        )
        return result

    def _extract_entities(self, text: str) -> Dict[str, str]:
        """Extract device, site, incident ID, remote tool dari teks bebas."""
        entities: Dict[str, str] = {}

        # Direct pattern for "di pc XYZ" / "di printer XYZ" / "analisa incident di printer"
        pc_match = re.search(r'\b(?:di|pada|ke|for)\s+(?:pc|server|device|komputer|node|printer|prt|spooler)\s+([a-z0-9_\-\.]+)', text, re.IGNORECASE)
        if pc_match:
            entities["device"] = pc_match.group(1).upper()
        elif re.search(r'\b(?:analisa|analisis|rca|cek)\s+(?:incident|insiden)\s+(?:di|pada)?\s*(?:printer|spooler|prt)\b', text, re.IGNORECASE):
            entities["device"] = "PRT-HR-01"

        m = _INCIDENT_PATTERN.search(text)
        if m:
            entities["incident"] = m.group(0).upper().replace(" ", "-")

        if "device" not in entities:
            m = _DEVICE_PATTERN.search(text)
            if m:
                entities["device"] = m.group(0)

        # Extract Relative Time Window from NOC slang
        if re.search(r'\b(?:abis|setelah|sehabis)\s+(?:jam\s+)?(?:makan\s+siang|ishoma|lunch)\b', text, re.IGNORECASE):
            entities["time_window"] = "post_lunch_13_00"
        elif re.search(r'\b(?:tadi\s+pagi|pagi\s+ini|morning)\b', text, re.IGNORECASE):
            entities["time_window"] = "morning_08_00"
        elif re.search(r'\b(?:1|se|satu)\s+jam\s+(?:terakhir|lalu|past\s+hour)\b', text, re.IGNORECASE):
            entities["time_window"] = "last_1_hour"
        elif re.search(r'\b(?:kemarin|yesterday|semalam)\b', text, re.IGNORECASE):
            entities["time_window"] = "yesterday"

        # Slang abbreviation mapping for site (e.g. SBY -> Surabaya, JKT -> Jakarta, BDG -> Bandung)
        if "site" not in entities:
            if re.search(r'\b(?:sby|surabaya)\b', text, re.IGNORECASE):
                entities["site"] = "Surabaya"
            elif re.search(r'\b(?:jkt|jakarta|pusat)\b', text, re.IGNORECASE):
                entities["site"] = "Jakarta"
            elif re.search(r'\b(?:bdg|bandung)\b', text, re.IGNORECASE):
                entities["site"] = "Bandung"

        # Extract OSI Layer (Layer 1 to 7 / L1 to L7)
        if re.search(r'\b(?:1\s*(?:sampai|-|hingga|s/d)\s*7|semua\s*layer|seluruh\s*layer)\b', text, re.IGNORECASE):
            # User refers to the entire 1 to 7 spectrum, no single target layer
            pass
        else:
            layer_match = re.search(r'\b(?:layer|lapisan|l)\s*([1-7])\b', text, re.IGNORECASE)
            if layer_match:
                try:
                    entities["layer"] = str(int(layer_match.group(1)))
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

        return entities

    def get_risk_hint(self, intent: JarvisIntent) -> str:
        """Berikan petunjuk risk level berdasarkan intent kategori."""
        risk_map = {
            JarvisIntent.QUERY:     "NONE",
            JarvisIntent.CHAT:      "NONE",
            JarvisIntent.ISSUE:     "NONE",
            JarvisIntent.REMOTE:    "LOW",
            JarvisIntent.HITL:      "MEDIUM",
            JarvisIntent.REMEDIATE: "VARIES",  # Ditentukan oleh AISafetyLayer
        }
        return risk_map.get(intent, "UNKNOWN")

    def describe(self) -> str:
        """Human-readable deskripsi router untuk debugging."""
        return (
            f"JarvisCommandIntentRouter: "
            f"{len(self._keyword_map)} keywords across 6 intent categories "
            f"(QUERY|REMEDIATE|HITL|REMOTE|CHAT|ISSUE)"
        )
