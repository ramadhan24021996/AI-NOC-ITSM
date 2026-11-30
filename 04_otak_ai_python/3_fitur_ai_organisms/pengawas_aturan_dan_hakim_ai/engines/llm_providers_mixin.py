"""Provider dispatch and readiness mixin for LLMRouter."""

import asyncio
import importlib
import json
import logging
import sys
import time
import urllib.request
from typing import Any, Dict, Optional

from .llm_keys import OPENAI_COMPATIBLE_PROVIDERS

logger = logging.getLogger("LLM_ENTERPRISE_ROUTER")

try:
    genai: Any = importlib.import_module("google.genai")
except Exception as _genai_err:
    logger.debug("Optional package google.genai not loaded: %s", _genai_err)
    genai = None


def _get_genai():
    facade = sys.modules.get(f"{__package__}.llm_router") if __package__ else None
    return getattr(facade, "genai", genai) if facade else genai


class LLMProvidersMixin:
    """Executes LLM calls against Gemini and OpenAI-compatible provider endpoints."""

    @property
    def gemini_ready(self) -> bool:
        return self.availability.get("gemini", False)

    @property
    def deepseek_ready(self) -> bool:
        return self.availability.get("deepseek", False)

    @property
    def groq_ready(self) -> bool:
        return self.availability.get("groq", False)

    def execute_groq(self, prompt: str, model_name: str = "llama-3.1-8b-instant", timeout: int = 5000) -> dict:
        url = self.urls.get("groq", "https://api.groq.com/openai/v1/chat/completions")
        key = self.keys.get("groq", "")
        res = self._execute_openai_compatible("groq", url, key, model_name, prompt, timeout)
        if res.get("status") != "SUCCESS" and "404" in str(res.get("error", "")):
            for fallback_model in ("qwen/qwen3.8-27b", "openai/gpt-oss-20b"):
                if fallback_model != model_name:
                    res = self._execute_openai_compatible("groq", url, key, fallback_model, prompt, timeout)
                    if res.get("status") == "SUCCESS":
                        return res
        return res

    def execute_deepseek(self, prompt: str, model_name: str = "deepseek-reasoner", timeout: int = 10000) -> dict:
        url = self.urls.get("deepseek", "https://api.deepseek.com/chat/completions")
        key = self.keys.get("deepseek", "")
        return self._execute_openai_compatible("deepseek", url, key, model_name, prompt, timeout)

    # ─────────────────────────────────────────────────────────────
    # INTERNAL EXECUTORS
    # ─────────────────────────────────────────────────────────────
    def _execute_openai_compatible(self, provider: str, url: str, api_key: str, model_name: str, prompt: str, timeout: int) -> dict:
        if not api_key and provider != "local":
            return {"status": "FAILED", "error": f"{provider} Key not configured"}
            
        headers = {
            "Content-Type": "application/json",
            "User-Agent": "OSI-AI-NOC/11.4",
        }
        if api_key:
            headers["Authorization"] = f"Bearer {api_key}"
            
        data = {
            "model": model_name,
            "messages": [{"role": "user", "content": prompt}],
            "temperature": 0.3
        }
        req = urllib.request.Request(url, data=json.dumps(data).encode("utf-8"), headers=headers, method="POST")
        try:
            with urllib.request.urlopen(req, timeout=timeout/1000.0) as response:
                resp_data = json.loads(response.read().decode("utf-8"))
                text = resp_data["choices"][0]["message"]["content"]
                
                usage = resp_data.get("usage", {})
                return {
                    "status": "SUCCESS", 
                    "model": model_name, 
                    "response": text,
                    "prompt_tokens": int(usage.get("prompt_tokens", 0)),
                    "completion_tokens": int(usage.get("completion_tokens", 0))
                }
        except Exception as e:
            return {"status": "FAILED", "error": f"{provider} request failed: {e}"}

    def _execute_gemini(self, model_name: str, prompt: str) -> dict:
        if not self.availability["gemini"]:
            return {"status": "FAILED", "error": "Gemini not available"}
        # Replace retired Gemini 1.5 model IDs with active Gemini 3.1 / 2.5 models
        if model_name in ("gemini-1.5-flash", "gemini-1.5-pro", "gemini-3.5-flash"):
            model_name = "gemini-3.1-flash-lite-preview"

        gem_keys = self.key_manager.pools.get("gemini", []) or ([self.keys["gemini"]] if self.keys.get("gemini") else [])
        last_err = "No active Gemini key"
        for _ in range(max(1, len(gem_keys))):
            active_key = self.key_manager.get_active_key("gemini") or (gem_keys[0] if gem_keys else "")
            if not active_key:
                break
            try:
                client = _get_genai().Client(api_key=active_key) if genai is not None else self.gemini_client
                if not client:
                    break
                resp = client.models.generate_content(
                    model=model_name,
                    contents=prompt
                )
                p_tok = 0
                c_tok = 0
                if hasattr(resp, "usage_metadata") and resp.usage_metadata:
                    p_tok = getattr(resp.usage_metadata, "prompt_token_count", 0)
                    c_tok = getattr(resp.usage_metadata, "candidates_token_count", 0)
                return {
                    "status": "SUCCESS",
                    "model": model_name,
                    "response": resp.text,
                    "prompt_tokens": p_tok,
                    "completion_tokens": c_tok
                }
            except Exception as e:
                last_err = str(e)
                if "429" in last_err or "RESOURCE_EXHAUSTED" in last_err or "quota" in last_err.lower():
                    self.key_manager.mark_key_rate_limited("gemini", active_key, cooldown_sec=60.0)
                    continue
                break
        return {"status": "FAILED", "error": f"Gemini request failed: {last_err}"}

    async def _dispatch_call(self, provider: str, model_name: str, prompt: str, latency_budget_ms: int) -> dict:
        if provider == "gemini":
            try:
                return await asyncio.wait_for(asyncio.to_thread(self._execute_gemini, model_name, prompt), timeout=latency_budget_ms/1000.0)
            except asyncio.TimeoutError:
                return {"status": "FAILED", "error": "Timeout budget exceeded"}
        elif provider == "groq":
            return await asyncio.to_thread(self.execute_groq, prompt, model_name, latency_budget_ms)
        elif provider in ["deepseek", "openrouter"]:
            return await asyncio.to_thread(
                self._execute_openai_compatible, 
                provider, 
                self.urls[provider], 
                self.keys.get(provider, ""), 
                model_name, 
                prompt, 
                latency_budget_ms
            )
        return {"status": "FAILED", "error": "Unknown provider"}

