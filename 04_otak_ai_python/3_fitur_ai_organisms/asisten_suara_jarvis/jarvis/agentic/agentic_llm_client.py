"""
Gemini Function-Calling Transport, Key Rotation & Message Builder Mixin for AgenticDispatcher.
"""
from __future__ import annotations

import json
import logging
import os
import time
import urllib.error
import urllib.request
from typing import Any, Dict, List, Optional

from jarvis.agentic.agentic_constants import JARVIS_ORCHESTRATOR_PROMPT

logger = logging.getLogger("jarvis.agentic.dispatcher")


class AgenticLLMMixin:
    """Handles Gemini API key resolution, prompt assembly, tool call transport and key rotation."""

    def _load_gemini_key(self) -> str:
        key = os.getenv("GEMINI_API_KEY", "")
        if not key or key in ("YOUR_GEMINI_API_KEY_HERE", ""):
            for env_path in ["/app/.env", ".env", "../.env"]:
                try:
                    with open(env_path) as f:
                        for line in f:
                            line = line.strip()
                            if line.startswith("GEMINI_API_KEY="):
                                val = line.split("=", 1)[1].strip().strip("\"'")
                                if val and val != "YOUR_GEMINI_API_KEY_HERE":
                                    return val
                except (FileNotFoundError, PermissionError):
                    continue
        return key if key and key != "YOUR_GEMINI_API_KEY_HERE" else ""

    def _build_messages(
        self, query: str, history: List[Dict[str, str]], ctx: Dict[str, Any]
    ) -> List[Dict[str, Any]]:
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

        messages = [
            {"role": "user", "parts": [{"text": system_msg}]},
            {"role": "model", "parts": [{"text": "Siap! Saya JARVIS, siap membantu operasional NOC Anda."}]},
        ]
        for turn in history[-10:]:
            role = "user" if turn.get("role") == "user" else "model"
            messages.append({"role": role, "parts": [{"text": turn.get("content", "")}]})
        messages.append({"role": "user", "parts": [{"text": query}]})
        return messages

    def _call_gemini_with_tools(
        self, messages: List[Dict[str, Any]], tool_schemas: List[Dict[str, Any]]
    ) -> Optional[Dict[str, Any]]:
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
        url = (
            f"https://generativelanguage.googleapis.com/v1beta/models/"
            f"{model}:generateContent?key={self._gemini_api_key}"
        )
        function_declarations = [
            {"name": t["name"], "description": t["description"], "parameters": t["parameters"]}
            for t in tool_schemas
        ]
        payload = {
            "contents": messages,
            "tools": [{"function_declarations": function_declarations}],
            "tool_config": {"function_calling_config": {"mode": "AUTO"}},
            "generationConfig": {"temperature": 0.1, "maxOutputTokens": 2048},
        }
        req = urllib.request.Request(
            url, data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"}, method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=4.5) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            body = ""
            try:
                body = e.read().decode("utf-8")[:200]
            except Exception:
                logger.debug("Suppressed exception", exc_info=True)
            logger.warning("[AgenticDispatcher] Gemini HTTP %s: %s | %s", e.code, e.reason, body)
            if e.code in (429, 503):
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
        try:
            candidates = response.get("candidates", [])
            if not candidates:
                return None
            parts = candidates[0].get("content", {}).get("parts", [])
            for part in parts:
                if "functionCall" in part:
                    fc = part["functionCall"]
                    return {"name": fc.get("name", "answer_directly"), "args": fc.get("args", {})}
        except Exception as e:
            logger.debug("[AgenticDispatcher] Tool call parse error: %s", e)
        return None

    def _extract_text_response(self, response: Dict[str, Any]) -> str:
        try:
            candidates = response.get("candidates", [])
            if candidates:
                parts = candidates[0].get("content", {}).get("parts", [])
                for part in parts:
                    if "text" in part:
                        return part["text"].strip()
        except Exception:
            logger.debug("Suppressed exception", exc_info=True)
        return ""
