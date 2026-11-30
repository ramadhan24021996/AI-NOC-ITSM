"""
SERVER.jarvis.agentic.agentic_dispatcher — JARVIS Agentic ReAct Dispatcher
===========================================================================
Pilar 1 + 2: LLM Tool Calling + Deep Multi-Turn Memory dalam satu engine.

ARSITEKTUR HYBRID DISPATCH (ZERO DELETION):
┌─────────────────────────────────────────────────────────────────────┐
│                    AGENTIC DISPATCHER                               │
│                                                                     │
│  Query → FastTrack Check → (bypass) → Handler langsung             │
│                  ↓ (bukan fast-track)                               │
│          Build Gemini messages[] dari conversation history          │
│                  ↓                                                  │
│      Gemini Tool Calling (memilih tool dari JarvisToolRegistry)     │
│                  ↓                                                  │
│    Execute via existing handler (regex/rules tetap berjalan)        │
│                  ↓                                                  │
│         ProactiveReasoner → insight 1-2 kalimat                     │
│                  ↓                                                  │
│      Update ConversationMemory (full sliding window 10 turn)        │
│                  ↓                                                  │
│             Fallback ke IntentRouter lama jika Gemini gagal         │
└─────────────────────────────────────────────────────────────────────┘

Layer Keandalan:
  Layer 1 (FastTrack): Deterministik, < 50ms, zero LLM
  Layer 2 (AgenticDispatcher): Gemini Tool Calling, ~500-800ms
  Layer 3 (IntentRouter Fallback): Existing regex rules, instant
  Layer 4 (GatewayFallback): UnifiedGateway RAG, ~1-2s
"""
from __future__ import annotations

import json
import logging
import os
import time
import urllib.request
import urllib.error
import urllib.parse
from typing import Any, Dict, List, Optional, Tuple

from SERVER.jarvis.agentic.tool_registry import JarvisToolRegistry
from SERVER.jarvis.agentic.proactive_reasoner import ProactiveReasoner
from SERVER.contracts.schemas import StructuredActionContext

logger = logging.getLogger("jarvis.agentic.dispatcher")

# ── Fast-Track Patterns (bypass LLM — instant response) ──────────────────────
# Perintah deterministik ini tidak perlu LLM untuk dipahami
FAST_TRACK_PATTERNS: Dict[str, Tuple[str, str]] = {
    # pattern_keyword: (action_taken, panel_id or command)
    "volume up":         ("VOLUME_UP",   ""),
    "volume down":       ("VOLUME_DOWN", ""),
    "mute":              ("MUTE",        ""),
    "unmute":            ("UNMUTE",      ""),
    "buka panel network":("OPEN_PANEL",  "network"),
    "buka panel printer":("OPEN_PANEL",  "printer"),
    "buka panel pchealth":("OPEN_PANEL", "pchealth"),
    "buka jarvis":       ("OPEN_PANEL",  "jarvis-voice"),
    "minimize":          ("MINIMIZE_UI", ""),
    "maximize":          ("MAXIMIZE_UI", ""),
}

# Tool → Intent mapping untuk update action_context
TOOL_TO_INTENT: Dict[str, str] = {
    "get_live_incidents":         "GET_INCIDENTS_LIVE",
    "get_host_metrics":           "GET_HOST_METRICS_LIVE",
    "get_printer_status":         "GET_PRINTER_STATUS",
    "execute_remediation":        "EXECUTE_REMEDIATION",
    "search_knowledge":           "SEARCH_KNOWLEDGE_RAG",
    "open_dashboard_panel":       "OPEN_DASHBOARD_PANEL",
    "get_system_health":          "GET_SYSTEM_HEALTH",
    "get_network_topology":       "GET_NETWORK_TOPOLOGY",
    "answer_directly":            "DIRECT_ANSWER",
    "assign_field_engineer":      "ASSIGN_FIELD_ENGINEER",
    # Phase 2: GraphRAG & Next-Gen AIOps Tools
    "graph_rag_diagnose":         "GRAPH_RAG_DIAGNOSE",
    "simulate_blast_radius":      "SIMULATE_BLAST_RADIUS",
    "inspect_evidence_readiness": "INSPECT_EVIDENCE_READINESS",
    "query_nats_stream_health":   "QUERY_NATS_STREAM_HEALTH",
    "generate_postmortem_draft":  "GENERATE_POSTMORTEM_DRAFT",
}

# ReAct Loop configuration
MAX_REACT_STEPS: int = 3       # Maks iterasi tool calling per query (cegah infinite loop)
REACT_STEP_TIMEOUT: float = 8.0  # Timeout per Gemini call dalam detik

# System prompt untuk Gemini sebagai JARVIS orchestrator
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


class AgenticDispatcher:
    """
    ReAct Loop Engine: Gemini Tool Calling → Existing Handler Execution.
    
    Dispatcher ini TIDAK menggantikan handler yang ada — ia adalah lapisan
    orchestrator yang memutuskan HANDLER MANA yang dipanggil berdasarkan
    pemahaman natural language dari Gemini.
    """

    def __init__(
        self,
        runtime_instance: Any,  # JarvisPresentationRuntime
        tool_registry: Optional[JarvisToolRegistry] = None,
        proactive_reasoner: Optional[ProactiveReasoner] = None,
    ):
        self.runtime = runtime_instance
        self.registry = tool_registry or JarvisToolRegistry()
        self.reasoner = proactive_reasoner or ProactiveReasoner()
        try:
            from SERVER.jarvis.conversation.conversational_llm import load_gemini_key_pool, resolve_gemini_models
            self._gemini_keys = load_gemini_key_pool()
            self._models = resolve_gemini_models()
        except Exception:
            self._gemini_keys = []
            self._models = ["gemini-3.1-flash-lite-preview", "gemini-3-flash-preview"]
        self._key_idx = 0
        self._gemini_api_key = self._gemini_keys[0] if self._gemini_keys else self._load_gemini_key()
        if self._gemini_api_key and self._gemini_api_key not in self._gemini_keys:
            self._gemini_keys.insert(0, self._gemini_api_key)
        self._model = self._models[0]
        self._enabled = bool(self._gemini_api_key)

        if self._enabled:
            logger.info("[AgenticDispatcher] ✅ Gemini Tool Calling ACTIVE — Hybrid Dispatch enabled.")
        else:
            logger.warning("[AgenticDispatcher] ⚠️ Gemini key not found — fallback-only mode.")

    def _load_gemini_key(self) -> str:
        """Load Gemini API key dari environment atau .env file."""
        key = os.getenv("GEMINI_API_KEY", "")
        if not key or key in ("YOUR_GEMINI_API_KEY_HERE", ""):
            for env_path in ["/app/.env", ".env", "../.env"]:
                try:
                    with open(env_path) as f:
                        for line in f:
                            line = line.strip()
                            if line.startswith("GEMINI_API_KEY="):
                                val = line.split("=", 1)[1].strip().strip('"\'')
                                if val and val != "YOUR_GEMINI_API_KEY_HERE":
                                    return val
                except (FileNotFoundError, PermissionError):
                    continue
        return key if key and key != "YOUR_GEMINI_API_KEY_HERE" else ""

    # ─── Public API ───────────────────────────────────────────────────────────

    def dispatch(
        self,
        query_text: str,
        session_id: str,
        action_context: StructuredActionContext,
        conversation_history: Optional[List[Dict[str, str]]] = None,
        context_dict: Optional[Dict[str, Any]] = None,
    ) -> Tuple[Optional[str], StructuredActionContext]:
        """
        Main dispatch method. Dipanggil dari jarvis_presentation_runtime.py
        sebagai alternatif untuk _dispatch_by_intent() lama.

        Args:
            query_text:           Query operator yang sudah dinormalisasi
            session_id:           ID sesi aktif
            action_context:       StructuredActionContext untuk diisi oleh handler
            conversation_history: List pesan [{role, content}] dari ConversationManager
            context_dict:         Dict konteks sesi (last_device, last_incident, dll)

        Returns:
            Tuple (answer_text | None, action_context).
            answer_text = None adalah sinyal ke runtime untuk menggunakan legacy IntentRouter.
        """
        t0 = time.time()

        # ── Layer 1: Fast-Track Check (< 1ms, zero LLM) ─────────────────────
        ft_result = self._fast_track_check(query_text, action_context)
        if ft_result is not None:
            return ft_result

        # ── Layer 2: Gemini Tool Calling ─────────────────────────────────────
        if self._enabled:
            try:
                eff_ctx = dict(context_dict or {})
                eff_ctx["session_id"] = session_id
                answer, action_context = self._gemini_tool_calling(
                    query_text, conversation_history or [], eff_ctx, action_context
                )
                elapsed_ms = int((time.time() - t0) * 1000)
                logger.info(
                    "[AgenticDispatcher] Agentic dispatch completed in %dms | action: %s",
                    elapsed_ms, action_context.action_taken
                )
                return answer, action_context
            except Exception as e:
                logger.warning(
                    "[AgenticDispatcher] Gemini tool calling failed (%s) — falling through to intent router.",
                    e
                )

        # ── Layer 3: Fallback ke existing IntentRouter (zero regression) ─────
        logger.info("[AgenticDispatcher] Using legacy intent router fallback.")
        return None, action_context  # Sinyal ke runtime untuk gunakan _dispatch_by_intent lama

    # ─── Fast-Track ───────────────────────────────────────────────────────────

    def _fast_track_check(
        self, query: str, action_context: StructuredActionContext
    ) -> Optional[Tuple[str, StructuredActionContext]]:
        """Cek apakah query cocok dengan fast-track pattern deterministik (<25ms, zero LLM quota)."""
        q = query.lower().strip()
        for pattern, (action, param) in FAST_TRACK_PATTERNS.items():
            if pattern in q:
                action_context.action_taken = action
                action_context.execution_status = "SUCCESS"
                if action == "OPEN_PANEL" and hasattr(self.runtime, "browser_control"):
                    try:
                        self.runtime.browser_control.open_panel(param)
                    except Exception:
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                return f"[FAST-TRACK] {action} executed.", action_context

        # [HIGH-LEVEL STABILITY] Zero-LLM Deterministic Telemetry Fast-Track:
        # Untuk pertanyaan operasional NOC standar yang ber-intent tunggal (bukan kalimat majemuk
        # dan bukan pertanyaan analitis 'kenapa'/'mengapa'/'analisis'), langsung panggil tool
        # telemetri real-time tanpa round-trip ke Gemini (~20ms vs ~1500ms, hemat 100% kuota LLM).
        is_compound = any(w in f" {q} " for w in (" dan ", " lalu ", " kemudian ", " serta "))
        is_analytical = any(w in q for w in ("kenapa", "mengapa", "analisis", "akar masalah", "root cause", "jelaskan", "prediksi"))
        if not is_compound and not is_analytical:
            if any(p in q for p in ("kabar sistem", "status sistem", "kesehatan sistem", "system health", "kondisi sistem", "status server semua")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_system_health")
                return self._tool_get_system_health(self.runtime, action_context)
            if any(p in q for p in ("insiden aktif", "daftar insiden", "ada insiden apa", "cek insiden", "status insiden", "berapa insiden", "live incident")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_live_incidents")
                return self._tool_get_incidents({}, query, self.runtime, action_context)
            if any(p in q for p in ("status printer", "cek printer", "kondisi printer", "semua printer", "antrian printer")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_printer_status")
                return self._tool_get_printer("", query, self.runtime, action_context)
            if any(p in q for p in ("topologi jaringan", "network topology", "peta jaringan")):
                logger.info("[AgenticDispatcher] ⚡ Zero-LLM Telemetry Fast-Track -> get_network_topology")
                return self._tool_get_topology(self.runtime, action_context)

        return None

    # ─── Hybrid ReAct Loop (Fast-Track + Deep Reasoning) ─────────────────────

    def _gemini_tool_calling(
        self,
        query: str,
        history: List[Dict[str, str]],
        ctx: Dict[str, Any],
        action_context: StructuredActionContext,
    ) -> Tuple[str, StructuredActionContext]:
        """
        Hybrid ReAct Loop: Reason → Act → Observe → Reason → … → Final Answer

        Alur per iterasi:
          1. Kirim messages[] + tool schema ke Gemini
          2. Jika Gemini pilih tool → eksekusi → append hasil ke messages[] → ulangi
          3. Jika Gemini hasilkan teks → STOP → teks itu adalah jawaban final yang
             sudah mensintesis SEMUA data dari semua tool sebelumnya
          4. Setelah MAX_REACT_STEPS tanpa STOP → gabung semua hasil manual

        Dibanding single-pass:
          + Query kompleks bisa panggil 2-3 tool berurutan
          + Gemini melihat HASIL setiap tool sebelum memutuskan langkah berikut
          + Jawaban final mensintesis SEMUA data yang dikumpulkan
          + Fallback: jika semua step gagal, kembalikan akumulasi hasil tool
        """
        tool_schemas = self.registry.get_all_schemas()
        messages = self._build_messages(query, history, ctx)

        # Tracking lintas iterasi
        collected_results: List[str] = []        # Semua teks hasil tool
        last_tool_name: str = "answer_directly"  # Tool terakhir yang dipanggil
        step = 0

        while step < MAX_REACT_STEPS:
            step += 1
            logger.info(
                "[AgenticDispatcher] 🤔 ReAct Step %d/%d | messages=%d",
                step, MAX_REACT_STEPS, len(messages)
            )

            # ── REASON: Panggil Gemini ────────────────────────────────────────
            gemini_response = self._call_gemini_with_tools(messages, tool_schemas)

            if not gemini_response:
                logger.warning("[AgenticDispatcher] Gemini empty at step %d", step)
                break

            # ── CHECK: Gemini beri jawaban teks langsung? (STOP condition) ────
            direct_text = self._extract_text_response(gemini_response)
            if direct_text:
                logger.info(
                    "[AgenticDispatcher] ✅ ReAct STOP step %d — final answer synthesized from %d tool(s).",
                    step, len(collected_results)
                )
                action_context.action_taken = TOOL_TO_INTENT.get(
                    last_tool_name, "AGENTIC_SYNTHESIS"
                )
                if not action_context.execution_status:
                    action_context.execution_status = "SUCCESS"

                # [WS-J3] Skip synchronous extra LLM call (`reasoner.generate_insight`) when Gemini
                # already synthesized `direct_text` on the voice hot-path to eliminate serial LLM cascading.
                return direct_text, action_context

            # ── ACT: Parse tool call dari response ────────────────────────────
            tool_call = self._parse_tool_call(gemini_response)
            if not tool_call:
                logger.warning("[AgenticDispatcher] No tool call and no text at step %d", step)
                break

            tool_name = tool_call.get("name", "answer_directly")
            tool_args = tool_call.get("args", {})
            last_tool_name = tool_name
            logger.info(
                "[AgenticDispatcher] 🔧 ReAct Act step %d: tool='%s' args=%s",
                step, tool_name, tool_args
            )

            # ── OBSERVE: Eksekusi tool dan kumpulkan hasil ────────────────────
            tool_result_text, action_context = self._execute_tool(
                tool_name, tool_args, query, ctx, action_context
            )
            collected_results.append(f"[Tool: {tool_name}]\n{tool_result_text}")

        # answer_directly adalah terminal — tidak perlu iterasi lanjut
            if tool_name == "answer_directly":
                final = tool_args.get("answer", tool_result_text)
                action_context.execution_status = "SUCCESS"
                return final, action_context

            # [HIGH-LEVEL STABILITY] Single-Pass Terminal Optimization:
            # Apabila tool NOC deterministik sudah mengembalikan jawaban lengkap dalam Bahasa Indonesia
            # dan query operator bukan instruksi gabungan multi-langkah (' dan ', ' lalu ', ' kemudian '),
            # langsung kembalikan hasil pada Step 1 untuk memangkas ~3.000ms latensi & 50% kuota API Gemini.
            is_compound_query = any(w in f" {query.lower()} " for w in (" dan ", " lalu ", " kemudian ", " serta "))
            if step == 1 and tool_result_text and not is_compound_query:
                if not action_context.execution_status:
                    action_context.execution_status = "SUCCESS"
                logger.info(
                    "[AgenticDispatcher] ⚡ Single-Pass Fast Return on step 1 (tool='%s', %d chars)",
                    tool_name, len(tool_result_text)
                )
                return tool_result_text, action_context

            # ── FEED BACK: Append model tool call + function result ke messages ─
            # Gemini API format: model menyatakan functionCall,
            # lalu kita kirim functionResponse sebagai "user" turn
            model_turn = gemini_response.get("candidates", [{}])[0].get("content", {})
            messages.append(model_turn)   # Model menyatakan tool call
            messages.append({             # Kita memberikan hasil observasi
                "role": "user",
                "parts": [{
                    "functionResponse": {
                        "name": tool_name,
                        "response": {"result": tool_result_text[:2000]}  # Cap agar tidak overflow
                    }
                }]
            })

        # ── FALLBACK SYNTHESIS: Loop selesai tanpa STOP text ─────────────────
        # Gemini tidak menghasilkan jawaban teks — gabungkan semua hasil tool
        if collected_results:
            logger.info(
                "[AgenticDispatcher] ReAct exhausted %d steps — manual synthesis from %d results.",
                step, len(collected_results)
            )
            combined = "\n\n".join(collected_results)
            if not action_context.execution_status:
                action_context.execution_status = "SUCCESS"
            if not action_context.action_taken:
                action_context.action_taken = "REACT_SYNTHESIS"

            return combined, action_context

        raise RuntimeError("ReAct loop produced no results after all steps")



    def _build_messages(
        self, query: str, history: List[Dict[str, str]], ctx: Dict[str, Any]
    ) -> List[Dict[str, Any]]:
        """
        Build Gemini messages array dari conversation history + query baru.
        Ini adalah implementasi Deep Multi-Turn Memory (Pilar 2).
        Format: [{"role": "user/model", "parts": [{"text": ...}]}]
        """
        messages = []

        # System instruction dimasukkan sebagai pesan pertama dari model
        # (Gemini tidak punya system role terpisah di API v1beta)
        ctx_note = ""
        if ctx.get("last_device"):
            ctx_note += f"\n[KONTEKS] Perangkat terakhir dibahas: {ctx['last_device']}"
        if ctx.get("last_incident"):
            ctx_note += f"\n[KONTEKS] Insiden terakhir: {ctx['last_incident']}"
        if ctx.get("last_action"):
            ctx_note += f"\n[KONTEKS] Aksi terakhir dieksekusi: {ctx['last_action']}"

        system_msg = JARVIS_ORCHESTRATOR_PROMPT
        if ctx_note:
            system_msg += f"\n\nKONTEKS PERCAKAPAN AKTIF:{ctx_note}"

        # Inject system prompt sebagai user message pertama (Gemini format)
        messages.append({
            "role": "user",
            "parts": [{"text": system_msg}]
        })
        messages.append({
            "role": "model",
            "parts": [{"text": "Siap! Saya JARVIS, siap membantu operasional NOC Anda."}]
        })

        # Inject conversation history (Pilar 2: sliding window 10 turn)
        for turn in history[-10:]:
            role = "user" if turn.get("role") == "user" else "model"
            messages.append({
                "role": role,
                "parts": [{"text": turn.get("content", "")}]
            })

        # Query baru dari operator
        messages.append({
            "role": "user",
            "parts": [{"text": query}]
        })

        return messages

    def _call_gemini_with_tools(
        self, messages: List[Dict[str, Any]], tool_schemas: List[Dict[str, Any]]
    ) -> Optional[Dict[str, Any]]:
        """Panggil Gemini dengan fallback antar model dan fast circuit breaker saat 429/503 [WS-J3/WS-J7]."""
        now = time.time()
        if now < getattr(self, "_quota_circuit_open_until", 0.0):
            return None

        for model in getattr(self, "_models", None) or [self._model]:
            result = self._call_gemini_model(model, messages, tool_schemas)
            if result and result.get("candidates"):
                return result
            if now < getattr(self, "_quota_circuit_open_until", 0.0):
                break
        return None

    def _call_gemini_model(
        self, model: str, messages: List[Dict[str, Any]], tool_schemas: List[Dict[str, Any]]
    ) -> Optional[Dict[str, Any]]:
        """Panggil satu model Gemini REST API dengan tool schemas."""
        url = (
            f"https://generativelanguage.googleapis.com/v1beta/models/"
            f"{model}:generateContent?key={self._gemini_api_key}"
        )

        # Build function declarations
        function_declarations = [
            {
                "name": t["name"],
                "description": t["description"],
                "parameters": t["parameters"]
            }
            for t in tool_schemas
        ]

        payload = {
            "contents": messages,
            "tools": [{"function_declarations": function_declarations}],
            "tool_config": {"function_calling_config": {"mode": "AUTO"}},
            "generationConfig": {
                "temperature": 0.1,
                "maxOutputTokens": 2048,  # ruang untuk thinking tokens model Gemini 3.x
            }
        }

        req = urllib.request.Request(
            url,
            data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST"
        )
        try:
            with urllib.request.urlopen(req, timeout=4.5) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            body = ""
            try:
                body = e.read().decode("utf-8")[:200]
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            logger.warning("[AgenticDispatcher] Gemini HTTP %s: %s | %s", e.code, e.reason, body)
            if e.code in (429, 503):
                # Rotate to next Gemini key in pool if available before opening circuit breaker
                keys = getattr(self, "_gemini_keys", None) or []
                if len(keys) > 1:
                    self._key_idx = (getattr(self, "_key_idx", 0) + 1) % len(keys)
                    self._gemini_api_key = keys[self._key_idx]
                    logger.info("[AgenticDispatcher] 🔑 Rotated Gemini API key to pool index #%d", self._key_idx + 1)
                else:
                    self._quota_circuit_open_until = time.time() + 60.0
            return None
        except Exception as e:
            logger.warning("[AgenticDispatcher] Gemini request failed: %s", e)
            self._quota_circuit_open_until = time.time() + 30.0
            return None

    def _parse_tool_call(self, response: Dict[str, Any]) -> Optional[Dict[str, Any]]:
        """Parse tool call dari Gemini response."""
        try:
            candidates = response.get("candidates", [])
            if not candidates:
                return None
            content = candidates[0].get("content", {})
            parts = content.get("parts", [])
            for part in parts:
                if "functionCall" in part:
                    fc = part["functionCall"]
                    return {
                        "name": fc.get("name", "answer_directly"),
                        "args": fc.get("args", {})
                    }
        except Exception as e:
            logger.debug("[AgenticDispatcher] Tool call parse error: %s", e)
        return None

    def _extract_text_response(self, response: Dict[str, Any]) -> str:
        """Extract teks respons langsung dari Gemini jika tidak ada tool call."""
        try:
            candidates = response.get("candidates", [])
            if candidates:
                parts = candidates[0].get("content", {}).get("parts", [])
                for part in parts:
                    if "text" in part:
                        return part["text"].strip()
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        return ""

    # ─── Tool Executors (memanggil handler yang sudah ada) ────────────────────

    def _execute_tool(
        self,
        tool_name: str,
        args: Dict[str, Any],
        query: str,
        ctx: Dict[str, Any],
        action_context: StructuredActionContext,
    ) -> Tuple[str, StructuredActionContext]:
        """
        Route tool call ke handler yang sudah ada.
        Ini adalah inti dari Hybrid Dispatch — semua logic lama tetap berjalan.
        """
        action_context.action_taken = TOOL_TO_INTENT.get(tool_name, tool_name.upper())

        rt = self.runtime  # JarvisPresentationRuntime instance

        try:
            # ── get_live_incidents ────────────────────────────────────────────
            if tool_name == "get_live_incidents":
                return self._tool_get_incidents(args, query, rt, action_context)

            # ── get_host_metrics ─────────────────────────────────────────────
            elif tool_name == "get_host_metrics":
                device = args.get("device_name", "") or ctx.get("last_device", "")
                return self._tool_get_metrics(device, query, rt, action_context)

            # ── get_printer_status ───────────────────────────────────────────
            elif tool_name == "get_printer_status":
                device = args.get("device_name", "") or ctx.get("last_device", "")
                return self._tool_get_printer(device, query, rt, action_context)

            # ── execute_remediation ──────────────────────────────────────────
            elif tool_name == "execute_remediation":
                action_name = args.get("action_name", "")
                device = args.get("device_name", "") or ctx.get("last_device", "")
                incident_id = args.get("incident_id", "") or ctx.get("last_incident", "")
                active_session_id = ctx.get("session_id") or "agentic-session"
                return self._tool_execute_remediation(
                    action_name, device, incident_id, query, rt, action_context, session_id=active_session_id
                )

            # ── search_knowledge ─────────────────────────────────────────────
            elif tool_name == "search_knowledge":
                search_query = args.get("query", query)
                return self._tool_search_knowledge(
                    search_query, rt, action_context, session_id=ctx.get("session_id") or "agentic-session"
                )

            # ── open_dashboard_panel ─────────────────────────────────────────
            elif tool_name == "open_dashboard_panel":
                panel_id = args.get("panel_id", "overview")
                return self._tool_open_panel(panel_id, rt, action_context)

            # ── get_system_health ────────────────────────────────────────────
            elif tool_name == "get_system_health":
                return self._tool_get_system_health(rt, action_context)

            # ── get_network_topology ─────────────────────────────────────────
            elif tool_name == "get_network_topology":
                return self._tool_get_topology(rt, action_context)

            # ── answer_directly ──────────────────────────────────────────────
            elif tool_name == "answer_directly":
                answer = args.get("answer", "")
                action_context.execution_status = "SUCCESS"
                return answer, action_context

            # ── assign_field_engineer ────────────────────────────────────────
            elif tool_name == "assign_field_engineer":
                return self._tool_assign_engineer(args, query, rt, action_context)

            # ── Phase 2: graph_rag_diagnose ──────────────────────────────────
            elif tool_name == "graph_rag_diagnose":
                return self._tool_graph_rag_diagnose(args, query, ctx, rt, action_context)

            # ── Phase 2: simulate_blast_radius ───────────────────────────────
            elif tool_name == "simulate_blast_radius":
                return self._tool_simulate_blast_radius(args, ctx, rt, action_context)

            # ── Phase 2: inspect_evidence_readiness ──────────────────────────
            elif tool_name == "inspect_evidence_readiness":
                return self._tool_inspect_evidence_readiness(args, ctx, rt, action_context)

            # ── Phase 2: query_nats_stream_health ────────────────────────────
            elif tool_name == "query_nats_stream_health":
                return self._tool_query_nats_stream_health(args, rt, action_context)

            # ── Phase 2: generate_postmortem_draft ───────────────────────────
            elif tool_name == "generate_postmortem_draft":
                return self._tool_generate_postmortem_draft(args, ctx, rt, action_context)

            else:
                logger.warning("[AgenticDispatcher] Unknown tool '%s' — using gateway fallback.", tool_name)
                return self._fallback_gateway(
                    query, rt, action_context, session_id=ctx.get("session_id") or "agentic-fallback"
                )

        except Exception as e:
            logger.error("[AgenticDispatcher] Tool '%s' execution error: %s", tool_name, e)
            action_context.execution_status = "FAILED"
            return f"Maaf Bosku, ada error saat menjalankan {tool_name}: {e}", action_context

    # ─── Individual Tool Implementations ──────────────────────────────────────

    def _tool_get_incidents(self, args, query, rt, action_context):
        """Panggil existing handler untuk live incidents."""
        from SERVER.jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = ""
        persona = rt.persona_reg.get("noc_engineer")
        answer, action_context = rt._handle_query(query, intent_result, persona, action_context)
        # Override action_taken dengan yang lebih spesifik
        if "incident" in (action_context.action_taken or "").lower() or "GET_INCIDENTS" not in (action_context.action_taken or ""):
            action_context.action_taken = "GET_INCIDENTS_LIVE"
        return answer, action_context

    def _tool_get_metrics(self, device, query, rt, action_context):
        """Panggil handler untuk host metrics."""
        from SERVER.jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = device
        persona = rt.persona_reg.get("noc_engineer")
        # Inject device ke query jika belum ada
        enriched_query = f"{query} {device}".strip() if device and device not in query else query
        answer, action_context = rt._handle_query(enriched_query, intent_result, persona, action_context)
        action_context.action_taken = "GET_HOST_METRICS_LIVE"
        return answer, action_context

    def _tool_get_printer(self, device, query, rt, action_context):
        """Panggil handler untuk printer status."""
        from SERVER.jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.QUERY, confidence=0.99)
        intent_result.target_device = device
        persona = rt.persona_reg.get("noc_engineer")
        enriched_query = f"status printer {device}".strip() if device else "status printer"
        answer, action_context = rt._handle_query(enriched_query, intent_result, persona, action_context)
        action_context.action_taken = "GET_PRINTER_STATUS"
        return answer, action_context

    def _tool_execute_remediation(
        self, action_name, device, incident_id, query, rt, action_context, session_id: str = "agentic-session"
    ):
        """Panggil existing remediation handler — tetap melewati HITL safety gate & multi-turn session [WS-J4]."""
        from SERVER.jarvis.command.intent_router import IntentResult, JarvisIntent
        intent_result = IntentResult(intent=JarvisIntent.REMEDIATE, confidence=0.99)
        intent_result.target_device = device
        intent_result.target_incident = incident_id
        # Simpan action_name di extracted_entities (field Dict[str,str] yang valid di IntentResult)
        intent_result.extracted_entities["action_name"] = action_name
        eff_session_id = session_id or "agentic-session"
        session = rt.session_mgr.get_session(eff_session_id) or rt.session_mgr.create_session(eff_session_id, "voice_user")
        # Inject action_name ke query agar handler regex bisa menangkap intent remediation
        enriched_query = f"{action_name} {device} {incident_id}".strip()
        answer, action_context = rt._handle_remediate(enriched_query, intent_result, eff_session_id, session, action_context)

        return answer, action_context

    def _tool_search_knowledge(
        self, search_query, rt, action_context, session_id: str = "agentic-session"
    ):
        """Panggil RAG 2.0 knowledge search (/api/knowledge/rag/search) dengan fallback."""
        action_context.action_taken = "SEARCH_KNOWLEDGE_RAG"
        for path, params in (
            ("/api/knowledge/rag/search", {"q": search_query, "category": "ALL"}),
            ("/api/rag/search", {"q": search_query}),
        ):
            try:
                resp = rt.noc_bridge._get(path, params=params)
                if resp and getattr(resp, "success", False) and resp.data:
                    results = resp.data if isinstance(resp.data, list) else resp.data.get("results", [])
                    if results:
                        lines = ["📚 KNOWLEDGE BASE RESULTS (RAG 2.0):"]
                        for i, r in enumerate(results[:3], 1):
                            title = r.get("title", r.get("name", f"Dokumen {i}"))
                            snippet = str(r.get("snippet", r.get("content", r.get("description", ""))))[:200]
                            lines.append(f"  {i}. {title}\n     {snippet}")
                        action_context.execution_status = "SUCCESS"
                        return "\n".join(lines), action_context
            except Exception:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        # Fallback: cari via gateway
        return self._fallback_gateway(search_query, rt, action_context, session_id=session_id)

    def _tool_open_panel(self, panel_id, rt, action_context):
        """Buka panel dashboard via browser control."""
        action_context.action_taken = "OPEN_DASHBOARD_PANEL"
        action_context.execution_status = "SUCCESS"
        panel_map = {
            "overview": "p-overview", "pchealth": "p-pchealth",
            "network": "p-monitoring", "printer": "p-printer",
            "rca": "p-rca", "incidents": "p-incident", "incident": "p-incident",
            "ai-governance": "p-gov", "gov": "p-gov", "fleet": "p-fleet",
            "training": "p-training", "jarvis-voice": "p-jarvis_voice_overview",
            "kgraph": "p-kgraph", "evidence": "p-evidence",
            "knowledge_center": "p-knowledge_center", "nats_subjects": "p-nats_subjects",
            "smart_stream": "p-smart_stream", "chat": "p-chat",
        }
        panel_selector = panel_map.get(panel_id, f"p-{panel_id}")
        try:
            if hasattr(rt, "browser_control") and rt.browser_control:
                rt.browser_control.click_panel(panel_selector)
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        return f"✅ Panel '{panel_id}' telah dibuka di dashboard.", action_context

    def _tool_get_system_health(self, rt, action_context):
        """Get system health via NOC bridge."""
        action_context.action_taken = "GET_SYSTEM_HEALTH"
        try:
            resp = rt.noc_bridge._get("/api/system/health")
            if resp and resp.success:
                action_context.execution_status = "SUCCESS"
                return resp.summary or "Semua service berjalan normal.", action_context
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        action_context.execution_status = "PARTIAL"
        return "Status sistem: cek manual diperlukan (bridge tidak merespons).", action_context

    def _tool_get_topology(self, rt, action_context):
        """Get network & Knowledge Graph topology."""
        action_context.action_taken = "GET_NETWORK_TOPOLOGY"
        try:
            resp = rt.noc_bridge._get("/api/knowledge_graph")
            if resp and resp.success and isinstance(resp.data, dict):
                metrics = resp.data.get("metrics") or {}
                nodes_cnt = metrics.get("nodes") or len(resp.data.get("nodes") or [])
                edges_cnt = metrics.get("relationships") or len(resp.data.get("edges") or [])
                crit_cnt = metrics.get("critical") or 0
                action_context.execution_status = "SUCCESS"
                return (
                    f"Topologi Knowledge Graph enterprise aktif dengan {nodes_cnt} node aset, "
                    f"{edges_cnt} relasi dependensi, dan {crit_cnt} titik kritis terpantau."
                ), action_context
            resp_legacy = rt.noc_bridge._get("/api/topology")
            if resp_legacy and resp_legacy.success and resp_legacy.data:
                action_context.execution_status = "SUCCESS"
                return resp_legacy.summary or "Topologi jaringan berhasil diambil.", action_context
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        action_context.execution_status = "PARTIAL"
        return "Data topologi tidak tersedia saat ini.", action_context

    def _tool_assign_engineer(self, args, query, rt, action_context):
        """Assign field engineer via Telegram dispatcher."""
        action_context.action_taken = "ASSIGN_FIELD_ENGINEER"
        incident_id = args.get("incident_id", "")
        engineer = args.get("engineer_name", "")
        location = args.get("location", "")
        try:
            if hasattr(rt, "field_dispatcher") and rt.field_dispatcher:
                rt.field_dispatcher.dispatch(
                    incident_id=incident_id,
                    engineer_name=engineer,
                    location=location,
                    query=query
                )
                action_context.execution_status = "SUCCESS"
                return f"✅ Teknisi '{engineer}' ditugaskan ke insiden {incident_id} di {location}.", action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] Field dispatch error: %s", e)
        action_context.execution_status = "FAILED"
        return f"Gagal menugaskan teknisi. Silakan dispatch manual via Telegram.", action_context

    # ─── Phase 2: GraphRAG & Next-Gen AIOps Tool Implementations ─────────────

    @staticmethod
    def _clean_incident_id(raw_id: Any) -> str:
        s = str(raw_id or "").strip()
        if s.upper().startswith("INC-"):
            s = s[4:]
        return s.lstrip("#").strip()

    def _tool_graph_rag_diagnose(self, args, query, ctx, rt, action_context):
        """Phase 2: GraphRAG (2-hop Knowledge Graph + RAG 2.0 SOP/KB search)."""
        action_context.action_taken = "GRAPH_RAG_DIAGNOSE"
        q = str(args.get("query") or query or "").strip()
        target = str(args.get("target_asset") or ctx.get("last_device") or "").strip()
        try:
            from SERVER.jarvis.knowledge.graph_rag_engine import GraphRAGEngine
            engine = GraphRAGEngine(noc_bridge=rt.noc_bridge)
            result = engine.diagnose(query=q, target_asset=target)
            action_context.execution_status = "SUCCESS" if (result.graph_available or result.rag_available) else "PARTIAL"
            return result.format_summary(max_docs=3), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] graph_rag_diagnose error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menjalankan analisis GraphRAG: {e}", action_context

    def _tool_simulate_blast_radius(self, args, ctx, rt, action_context):
        """Phase 2: Simulasi blast radius & counterfactual sebelum remediasi."""
        action_context.action_taken = "SIMULATE_BLAST_RADIUS"
        target = str(args.get("target_asset") or ctx.get("last_device") or "").strip()
        proposed_action = str(args.get("proposed_action") or "").strip()
        inc_id = self._clean_incident_id(args.get("incident_id") or ctx.get("last_incident") or "")

        lines: List[str] = []
        try:
            from SERVER.jarvis.knowledge.graph_rag_engine import GraphRAGEngine
            engine = GraphRAGEngine(noc_bridge=rt.noc_bridge)
            topo = engine.fetch_topology_impact(target_asset=target, query=proposed_action)
            act_note = f" untuk aksi {proposed_action}" if proposed_action else ""
            lines.append(f"Simulasi Blast Radius pada {target or 'sistem'}{act_note}:")

            if topo.graph_available and topo.matched_nodes:
                down = topo.downstream_blast_radius
                up = topo.upstream_dependencies
                risk = "TINGGI" if len(down) >= 4 else ("SEDANG" if len(down) >= 1 else "RENDAH")
                lines.append(
                    f"Tingkat Risiko Dampak: {risk} ({len(down)} aset downstream terdampak, {len(up)} provider upstream)."
                )
                if down:
                    lines.append(f"Aset terdampak langsung (2-hop): {', '.join(down[:6])}.")
                if up:
                    lines.append(f"Dependensi upstream: {', '.join(up[:4])}.")
            elif topo.graph_available:
                lines.append(
                    f"Aset '{target}' belum memiliki edge dependensi eksplisit di Knowledge Graph "
                    f"({topo.total_graph_nodes} node total); risiko propagasi lokal."
                )
            else:
                lines.append("Knowledge Graph sedang tidak dapat diakses untuk kalkulasi blast radius.")

            if inc_id:
                cf_resp = rt.noc_bridge._get(f"/api/incidents/{urllib.parse.quote(inc_id)}/counterfactual")
                if cf_resp and getattr(cf_resp, "success", False) and isinstance(cf_resp.data, dict):
                    cf = cf_resp.data
                    matrix = cf.get("matrix")
                    if isinstance(matrix, list) and matrix:
                        ranked = sorted(
                            [m for m in matrix if isinstance(m, dict)],
                            key=lambda m: float(m.get("score") or 0),
                            reverse=True,
                        )
                        if ranked:
                            best = ranked[0]
                            hitl_txt = "Wajib HITL Approval" if cf.get("force_hitl") else "Dapat Auto-Execute"
                            lines.append(
                                f"Simulasi Counterfactual Insiden #{inc_id}: opsi terbaik {best.get('action')} "
                                f"(recovery {best.get('recovery_score')}%, blast_radius {best.get('blast_radius')}, "
                                f"rollback_risk {best.get('rollback_risk')}, {hitl_txt})."
                            )
                    else:
                        summary = cf.get("summary") or cf.get("recommendation") or cf.get("projected_outcome") or ""
                        if summary:
                            lines.append(f"Simulasi Counterfactual Insiden #{inc_id}: {str(summary)[:220]}.")

            lines.append(
                "Pengingat Rule #6: eksekusi remediasi tetap memerlukan bukti eksekusi dan telemetri verifikasi pasca-tindakan."
            )
            action_context.execution_status = "SUCCESS"
            return "\n".join(lines), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] simulate_blast_radius error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menjalankan simulasi blast radius: {e}", action_context

    def _tool_inspect_evidence_readiness(self, args, ctx, rt, action_context):
        """Phase 2: Cek kesiapan bukti forensik & kepatuhan Rule #6 Dual-Evidence Binding."""
        action_context.action_taken = "INSPECT_EVIDENCE_READINESS"
        inc_id = self._clean_incident_id(args.get("incident_id") or "")
        try:
            path = f"/api/evidence_explorer/{urllib.parse.quote(inc_id)}" if inc_id else "/api/evidence_explorer"
            resp = rt.noc_bridge._get(path)
            if not (resp and getattr(resp, "success", False) and isinstance(resp.data, dict)):
                action_context.execution_status = "PARTIAL"
                return (
                    f"Data Evidence Explorer untuk {'insiden #' + inc_id if inc_id else 'sistem'} "
                    f"tidak ditemukan atau belum tersedia."
                ), action_context

            d = resp.data
            if inc_id:
                inc = d.get("incident") or {}
                ev_list = d.get("evidences") or d.get("timeline") or []
                rule6 = d.get("rule6") if isinstance(d.get("rule6"), dict) else None
                gates = d.get("verification_gates") or d.get("gates") or {}
                st = inc.get("raw_status") or inc.get("status") or d.get("status") or "UNKNOWN"
                dev = inc.get("device_name") or inc.get("pc_name") or "UNKNOWN"
                if rule6 is not None:
                    has_exec = bool(rule6.get("exec_at"))
                    has_post = bool(rule6.get("post_at"))
                    rule6_ok = bool(rule6.get("bound")) and not bool(rule6.get("asset_mismatch"))
                else:
                    has_exec = bool(gates.get("execution_evidence")) if isinstance(gates, dict) else False
                    has_post = bool(gates.get("post_remediation_evidence")) if isinstance(gates, dict) else False
                    rule6_ok = has_exec and has_post
                action_context.execution_status = "SUCCESS"
                return (
                    f"Evidence Explorer Insiden #{inc_id} ({dev}): status tiket {st}, "
                    f"tercatat {len(ev_list)} jejak bukti. "
                    f"Kepatuhan Rule #6 Dual-Evidence: execution_evidence={'ADA' if has_exec else 'BELUM ADA'}, "
                    f"post_remediation_evidence={'ADA' if has_post else 'BELUM ADA'} "
                    f"({'SIAP RESOLVED' if rule6_ok else 'TERKUNCI PENDING_VERIFICATION hingga kedua bukti terpenuhi'})."
                ), action_context
            else:
                rdy = d.get("readiness") or {}
                stats = d.get("stats") or {}
                status_lbl = rdy.get("status") or "UNKNOWN"
                reason = rdy.get("reason") or "—"
                val_pct = stats.get("validated_pct") or "—"
                conflicts = rdy.get("conflicts", 0)
                missing = rdy.get("missing", 0)
                action_context.execution_status = "SUCCESS"
                return (
                    f"Status Evidence Explorer Global: AI Readiness {status_lbl} ({reason}). "
                    f"Bukti tervalidasi {val_pct}, konflik bukti: {conflicts}, bukti kurang: {missing}."
                ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] inspect_evidence_readiness error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal memeriksa Evidence Explorer: {e}", action_context

    def _tool_query_nats_stream_health(self, args, rt, action_context):
        """Phase 2: Cek kesehatan broker NATS JetStream, RTT, streams, dan subjects."""
        action_context.action_taken = "QUERY_NATS_STREAM_HEALTH"
        filt = str(args.get("filter_subject") or "").strip().lower()
        try:
            resp = rt.noc_bridge._get("/api/nats_subjects")
            if not (resp and getattr(resp, "success", False) and isinstance(resp.data, dict)):
                action_context.execution_status = "PARTIAL"
                return "Data telemetri NATS Subjects sedang tidak tersedia.", action_context

            d = resp.data
            status = d.get("nats_status") or "UNKNOWN"
            rtt = d.get("rtt_ms")
            streams = d.get("streams") or []
            subjects = d.get("subjects") or []
            if filt:
                subjects = [
                    s for s in subjects
                    if filt in str(s.get("subject", "")).lower() or filt in str(s.get("stream", "")).lower()
                ]
            total_msgs = sum(int(s.get("messages") or s.get("msg_count") or 0) for s in subjects if isinstance(s, dict))
            top_subjs = [str(s.get("subject", "")) for s in subjects[:4] if isinstance(s, dict) and s.get("subject")]
            rtt_txt = f"{rtt} ms" if rtt is not None else "—"
            filt_txt = f" (filter '{filt}')" if filt else ""
            action_context.execution_status = "SUCCESS"
            return (
                f"Status NATS JetStream Broker: {status} (RTT {rtt_txt}). "
                f"Tersedia {len(streams)} JetStream stream dan {len(subjects)} subject aktif{filt_txt} "
                f"dengan total {total_msgs:,} pesan. "
                f"Subject utama: {', '.join(top_subjs) if top_subjs else 'tidak ada yang cocok'}."
            ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] query_nats_stream_health error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal memeriksa kesehatan NATS JetStream: {e}", action_context

    def _tool_generate_postmortem_draft(self, args, ctx, rt, action_context):
        """Phase 2: Susun draf Post-Mortem & rekomendasi SOP berbasis bukti nyata (patuh Rule #6)."""
        action_context.action_taken = "GENERATE_POSTMORTEM_DRAFT"
        inc_id = self._clean_incident_id(args.get("incident_id") or ctx.get("last_incident") or "")
        if not inc_id:
            action_context.execution_status = "PARTIAL"
            return "Sebutkan ID insiden yang ingin dibuatkan draf Post-Mortem, misalnya insiden 12.", action_context

        try:
            pm_resp = rt.noc_bridge._get(f"/api/incidents/{urllib.parse.quote(inc_id)}/post_mortem")
            ev_resp = rt.noc_bridge._get(f"/api/evidence_explorer/{urllib.parse.quote(inc_id)}")
            pm = pm_resp.data if (pm_resp and getattr(pm_resp, "success", False) and isinstance(pm_resp.data, dict)) else {}
            ev = ev_resp.data if (ev_resp and getattr(ev_resp, "success", False) and isinstance(ev_resp.data, dict)) else {}

            if not pm and not ev:
                action_context.execution_status = "PARTIAL"
                return f"Data insiden #{inc_id} tidak ditemukan untuk pembuatan draf Post-Mortem.", action_context

            inc = ev.get("incident") or pm.get("incident") or {}
            rule6 = ev.get("rule6") if isinstance(ev.get("rule6"), dict) else None
            device = inc.get("device_name") or inc.get("pc_name") or pm.get("device_name") or "UNKNOWN"
            status = inc.get("raw_status") or inc.get("status") or pm.get("status") or "OPEN"
            root_cause = (
                pm.get("root_cause")
                or pm.get("analysis")
                or inc.get("analysis")
                or inc.get("evidence")
                or "Belum ada analisis RCA final"
            )
            actions = pm.get("remediation_steps") or pm.get("actions_taken") or pm.get("steps") or []
            if not actions and isinstance(pm.get("markdown_report"), str):
                for line in pm["markdown_report"].splitlines():
                    if "Action Executed:" in line:
                        actions = [line.split("Action Executed:", 1)[1].replace("**", "").strip()]
                        break
            actions_txt = "; ".join(str(a) for a in actions[:3]) if isinstance(actions, list) and actions else str(actions or "Belum tercatat")

            if rule6 is not None:
                is_verified_closed = (
                    str(status).upper() in ("RESOLVED", "CLOSED")
                    and bool(rule6.get("bound"))
                    and not bool(rule6.get("asset_mismatch"))
                )
            else:
                is_verified_closed = str(status).upper() in ("RESOLVED", "CLOSED")

            verif_note = (
                "Status terverifikasi RESOLVED/CLOSED dengan dual-evidence sah (layak dipromosikan ke RAG Knowledge Base)."
                if is_verified_closed
                else "PERINGATAN Rule #6: Insiden belum berstatus RESOLVED dengan dual-evidence lengkap, "
                     "sehingga draf ini masih berstatus DRAFT dan belum boleh diklaim selesai."
            )
            action_context.execution_status = "SUCCESS"
            return (
                f"Draf Post-Mortem Insiden #{inc_id} ({device} | Status: {status}):\n"
                f"1. Akar Masalah (RCA): {str(root_cause)[:240]}\n"
                f"2. Langkah Remediasi: {actions_txt[:220]}\n"
                f"3. Status Verifikasi: {verif_note}"
            ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] generate_postmortem_draft error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menyusun draf Post-Mortem insiden #{inc_id}: {e}", action_context

    def _fallback_gateway(
        self, query, rt, action_context, session_id: str = "agentic-fallback"
    ):
        """Fallback ke UnifiedGateway jika tidak ada tool yang cocok [WS-J4]."""
        action_context.action_taken = "GATEWAY_FALLBACK"
        eff_session_id = session_id or "agentic-fallback"
        session = rt.session_mgr.get_session(eff_session_id) or rt.session_mgr.create_session(eff_session_id, "voice_user")
        return rt._handle_gateway_fallback(query, eff_session_id, session, action_context)
