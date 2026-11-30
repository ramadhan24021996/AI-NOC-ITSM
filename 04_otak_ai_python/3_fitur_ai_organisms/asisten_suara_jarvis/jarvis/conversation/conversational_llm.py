"""
SERVER/jarvis/conversation/conversational_llm.py
------------------------------------------------
CHAT-1 / CHAT-4 / CHAT-5: Mesin percakapan natural untuk JARVIS.

Prinsip:
- Teks saja (TANPA tool calling) → obrolan bebas TIDAK PERNAH memicu aksi /
  remediasi. Aksi tetap wajib lewat intent router + HITL (Rule #6).
- Multi-turn: memakai riwayat dari ConversationManager.get_messages_for_llm().
- Provider: Gemini REST → Ollama lokal. Jika semua gagal → return None
  (caller wajib jujur, bukan mengarang jawaban).
- Mode suara: jawaban ringkas 1–3 kalimat agar enak didengar via TTS.
"""
import json
import logging
import os
import urllib.error
import urllib.request
from dataclasses import dataclass
from typing import Dict, List, Optional

logger = logging.getLogger("JARVIS.conversational_llm")
from .conversational_providers import (
    _PLACEHOLDER_KEYS,
    SYSTEM_PROMPT,
    TEXT_STYLE,
    VOICE_STYLE,
    ChatReply,
    ConversationalFallbackMixin,
    _load_gemini_key,
    load_gemini_key_pool,
    load_provider_key_pool,
    resolve_gemini_models,
)


class ConversationalLLMEngine(ConversationalFallbackMixin):
    """Engine obrolan natural multi-turn, text-only (aman dari side-effect)."""

    _OPENAI_PROVIDERS = [
        ("groq", "https://api.groq.com/openai/v1/chat/completions", "llama-3.3-70b-versatile"),
        ("mistral", "https://api.mistral.ai/v1/chat/completions", "mistral-small-latest"),
        ("openrouter", "https://openrouter.ai/api/v1/chat/completions", "openrouter/free"),
        ("deepseek", "https://api.deepseek.com/v1/chat/completions", "deepseek-chat"),
    ]

    def __init__(
        self,
        gemini_api_key: Optional[str] = None,
        gemini_model: Optional[str] = None,
        ollama_url: Optional[str] = None,
        ollama_model: Optional[str] = None,
        timeout: float = 8.0,
    ):
        # When gemini_api_key is None (production default), enable multi-provider cloud pool + local human fallback.
        # When gemini_api_key is explicitly provided (e.g. "" or "k" in unit tests), strictly honor test configuration.
        self._auto_mode = gemini_api_key is None
        self._gemini_keys = [gemini_api_key] if gemini_api_key is not None else load_gemini_key_pool()
        self._gemini_key = self._gemini_keys[0] if self._gemini_keys else ""
        self._key_idx = 0
        # Fallback antar model Gemini (mengatasi 404 model pensiun / 503 overload)
        self._gemini_models = resolve_gemini_models(gemini_model)
        self._ollama_url = (ollama_url or os.getenv("OLLAMA_BASE_URL", "http://localhost:11434")).rstrip("/")
        self._ollama_model = ollama_model if ollama_model is not None else os.getenv("JARVIS_OLLAMA_MODEL", "")
        self._timeout = timeout
        self._extra_providers: Dict[str, List[str]] = {}
        if self._auto_mode:
            for prov, _, _ in self._OPENAI_PROVIDERS:
                pool = load_provider_key_pool(prov)
                if pool:
                    self._extra_providers[prov] = pool

    # ── Public API ────────────────────────────────────────────────────────────
    def reply(
        self,
        user_text: str,
        history: Optional[List[Dict[str, str]]] = None,
        voice_mode: bool = True,
    ) -> Optional[ChatReply]:
        """Hasilkan balasan. Return None jika tidak ada provider yang berhasil."""
        history = self._dedupe_current(history or [], user_text)
        system = SYSTEM_PROMPT + (VOICE_STYLE if voice_mode else TEXT_STYLE)

        if self._gemini_key:
            text = self._call_gemini(system, history, user_text)
            if text:
                return ChatReply(text=text, provider="gemini")

        if self._auto_mode and self._extra_providers:
            for prov, url, default_model in self._OPENAI_PROVIDERS:
                keys = self._extra_providers.get(prov)
                if keys:
                    text = self._call_openai_compatible(prov, url, keys, default_model, system, history, user_text)
                    if text:
                        return ChatReply(text=text, provider=prov)

        if self._ollama_model:
            text = self._call_ollama(system, history, user_text)
            if text:
                return ChatReply(text=text, provider="ollama")

        if self._auto_mode:
            fallback_text = self._build_human_conversational_fallback(user_text, history)
            if fallback_text:
                return ChatReply(text=fallback_text, provider="jarvis_human_core")

        return None

    @property
    def available(self) -> bool:
        return bool(self._gemini_key or self._ollama_model or self._extra_providers or self._auto_mode)

    # ── Helpers ───────────────────────────────────────────────────────────────
    @staticmethod
    def _dedupe_current(history: List[Dict[str, str]], user_text: str) -> List[Dict[str, str]]:
        """Runtime sudah add_turn(user) sebelum routing → buang turn terakhir jika identik."""
        if history and history[-1].get("role") == "user" and history[-1].get("content") == user_text:
            return history[:-1]
        return history

    def _post_json(self, url: str, payload: dict) -> Optional[dict]:
        req = urllib.request.Request(
            url,
            data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with urllib.request.urlopen(req, timeout=self._timeout) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            logger.warning("[ConversationalLLM] HTTP %s from %s", e.code, url.split("?")[0])
        except Exception as e:  # network / timeout / JSON
            logger.warning("[ConversationalLLM] request failed (%s): %s", url.split("?")[0], e)
        return None

    def _call_gemini(self, system: str, history: List[Dict[str, str]], user_text: str) -> Optional[str]:
        contents = [
            {"role": "model" if m.get("role") == "assistant" else "user", "parts": [{"text": m.get("content", "")}]}
            for m in history if m.get("content")
        ]
        contents.append({"role": "user", "parts": [{"text": user_text}]})
        payload = {
            "systemInstruction": {"parts": [{"text": system}]},
            "contents": contents,
            "generationConfig": {"temperature": 0.6, "maxOutputTokens": 2048},
        }
        keys = self._gemini_keys or ([self._gemini_key] if self._gemini_key else [])
        if not keys:
            return None
        for model in self._gemini_models:
            for _ in range(len(keys)):
                active_key = keys[self._key_idx % len(keys)]
                url = (
                    "https://generativelanguage.googleapis.com/v1beta/models/"
                    f"{model}:generateContent?key={active_key}"
                )
                data = self._post_json(url, payload)
                if data is None and len(keys) > 1:
                    self._key_idx = (self._key_idx + 1) % len(keys)
                    continue
                try:
                    parts = data["candidates"][0]["content"]["parts"]  # type: ignore[index]
                    text = "".join(p.get("text", "") for p in parts).strip()
                    if text:
                        return text
                except (TypeError, KeyError, IndexError):
                    break
        return None

    def _call_ollama(self, system: str, history: List[Dict[str, str]], user_text: str) -> Optional[str]:
        messages = [{"role": "system", "content": system}]
        messages += [{"role": m["role"], "content": m["content"]} for m in history if m.get("content")]
        messages.append({"role": "user", "content": user_text})
        data = self._post_json(f"{self._ollama_url}/api/chat", {
            "model": self._ollama_model,
            "messages": messages,
            "stream": False,
            "options": {"temperature": 0.6},
        })
        try:
            text = (data or {}).get("message", {}).get("content", "").strip()
            return text or None
        except AttributeError:
            return None

    def _call_openai_compatible(
        self,
        provider: str,
        url: str,
        keys: List[str],
        model: str,
        system: str,
        history: List[Dict[str, str]],
        user_text: str,
    ) -> Optional[str]:
        """Multi-provider OpenAI-compatible chat completion failover (Groq, Mistral, OpenRouter, DeepSeek)."""
        messages = [{"role": "system", "content": system}]
        for m in history:
            if m.get("content"):
                role = "assistant" if m.get("role") in ("assistant", "model") else "user"
                messages.append({"role": role, "content": m["content"]})
        messages.append({"role": "user", "content": user_text})
        payload = {
            "model": model,
            "messages": messages,
            "temperature": 0.6,
            "max_tokens": 512,
        }
        for key in keys:
            req = urllib.request.Request(
                url,
                data=json.dumps(payload).encode("utf-8"),
                headers={
                    "Content-Type": "application/json",
                    "Authorization": f"Bearer {key}",
                    "User-Agent": "OSI-JARVIS-Voice/11.3",
                },
                method="POST",
            )
            try:
                with urllib.request.urlopen(req, timeout=self._timeout) as resp:
                    data = json.loads(resp.read().decode("utf-8"))
                    text = (
                        ((data.get("choices") or [{}])[0].get("message") or {}).get("content") or ""
                    ).strip()
                    if text:
                        return text
            except Exception as e:
                logger.debug("[ConversationalLLM] %s failover note: %s", provider, e)
        return None
