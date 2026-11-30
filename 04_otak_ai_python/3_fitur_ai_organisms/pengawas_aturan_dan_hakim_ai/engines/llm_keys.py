import logging
import asyncio
import os
import json
import time
import urllib.request
import importlib
import re
from typing import Optional, Dict, Any, List
from cryptography.fernet import Fernet

logger = logging.getLogger("LLM_ENTERPRISE_ROUTER")

try:
    genai: Any = importlib.import_module("google.genai")
except Exception as _genai_err:
    logger.debug("Optional package google.genai not loaded: %s", _genai_err)
    genai = None

# ── 9 Provider Registry ───────────────────────────────────────────────────────
OPENAI_COMPATIBLE_PROVIDERS = {
    "groq":        "https://api.groq.com/openai/v1/chat/completions",
    "deepseek":    "https://api.deepseek.com/v1/chat/completions",
    "openrouter":  "https://openrouter.ai/api/v1/chat/completions",
    "mistral":     "https://api.mistral.ai/v1/chat/completions",
    "together":    "https://api.together.xyz/v1/chat/completions",
    "openai":      "https://api.openai.com/v1/chat/completions",
    "huggingface": "https://api-inference.huggingface.co/v1/chat/completions",
    "anthropic":   None,  # Dedicated Anthropic API
    "ollama":      "http://localhost:11434/v1/chat/completions",  # Local — no key required
}

# ── Token Circuit Breaker Config ──────────────────────────────────────────────
MAX_TOKENS_PER_INCIDENT = int(os.getenv("LLM_MAX_TOKENS_PER_INCIDENT", "50000"))
TOKEN_ESTIMATE_RATIO    = 4   # 1 token ≈ 4 karakter (heuristik universal)
TOKEN_BUDGET_TTL_SEC    = 3600  # reset budget setelah 1 jam

def decrypt_key(encrypted_val: Optional[str]) -> str:
    if not encrypted_val:
        return ""
    if encrypted_val.startswith("gAAAAA"):
        sec_key = os.getenv("OSI_SECURITY_KEY")
        if not sec_key:
            logger.error("OSI_SECURITY_KEY environment variable not set. Cannot decrypt Fernet-encrypted API key (fail closed).")
            return ""
        try:
            f = Fernet(sec_key.strip("'\"").encode())
            return f.decrypt(encrypted_val.encode()).decode()
        except Exception as e:
            logger.error(f"Failed to decrypt Fernet token: {e}. Failing closed.")
            return ""
    return encrypted_val

def parse_keys(raw_val: Any) -> List[str]:
    """Menguraikan satu key string, list key, atau multiple values untuk failover otomatis (Multi-Key Rotation Pool)"""
    keys = []
    if isinstance(raw_val, list):
        for item in raw_val:
            if isinstance(item, list):
                keys.extend(parse_keys(item))
            else:
                k = decrypt_key(str(item).strip().strip("'\""))
                if k and k not in keys:
                    keys.append(k)
    elif isinstance(raw_val, str) and raw_val.strip():
        for part in re.split(r'[;,\n]+', raw_val):
            part_clean = part.strip().strip("'\"")
            if part_clean:
                k = decrypt_key(part_clean)
                if k and k not in keys:
                    keys.append(k)
    return keys

def load_keys_for_provider(provider: str, config: dict) -> List[str]:
    keys = []
    p_upper = provider.upper()
    cfg_p = config.get(provider, {})
    if isinstance(cfg_p, dict):
        if "api_keys" in cfg_p:
            keys.extend(parse_keys(cfg_p.get("api_keys")))
        if "api_key" in cfg_p:
            keys.extend(parse_keys(cfg_p.get("api_key")))

    env_keys_plural = os.getenv(f"{p_upper}_API_KEYS")
    if env_keys_plural:
        keys.extend(parse_keys(env_keys_plural))

    env_key_singular = os.getenv(f"{p_upper}_API_KEY")
    if env_key_singular:
        keys.extend(parse_keys(env_key_singular))

    for idx in range(1, 50):
        env_num = os.getenv(f"{p_upper}_API_KEY_{idx}")
        if env_num:
            keys.extend(parse_keys(env_num))

    unique_keys = []
    for k in keys:
        if k and k not in unique_keys:
            unique_keys.append(k)
    return unique_keys

class KeyPoolManager:
    def __init__(self):
        self.pools: Dict[str, List[str]] = {}
        self.indexes: Dict[str, int] = {}
        self.cooldowns: Dict[str, Dict[str, float]] = {}

    def register_provider_keys(self, provider: str, keys: List[str]):
        self.pools[provider] = keys
        self.indexes[provider] = 0
        if provider not in self.cooldowns:
            self.cooldowns[provider] = {}
        if keys:
            logger.info(f"🔑 [KEY POOL] Registered {len(keys)} key(s) for provider '{provider}'.")

    def get_active_key(self, provider: str) -> Optional[str]:
        keys = self.pools.get(provider, [])
        if not keys:
            return "" if provider == "ollama" else None
        now = time.time()
        start_idx = self.indexes.get(provider, 0)
        n = len(keys)
        for i in range(n):
            idx = (start_idx + i) % n
            key = keys[idx]
            unblock = self.cooldowns[provider].get(key, 0)
            if now >= unblock:
                self.indexes[provider] = idx
                return key
        return None

    def mark_key_rate_limited(self, provider: str, key: str, cooldown_sec: float = 60.0):
        if not key: return
        unblock_time = time.time() + cooldown_sec
        if provider not in self.cooldowns:
            self.cooldowns[provider] = {}
        self.cooldowns[provider][key] = unblock_time
        logger.warning(f"🔑 [KEY POOL] Key for '{provider}' rate-limited/quota exhausted. Cooldown for {cooldown_sec}s. Switching to next key.")
        keys = self.pools.get(provider, [])
        if keys:
            self.indexes[provider] = (self.indexes.get(provider, 0) + 1) % len(keys)

def load_ai_config():
    from shared.runtime_paths import get_config_dir
    config_paths = [
        "/etc/osi_config/ai_config.json",
        "/app/ai_config.json",
        os.path.join(get_config_dir(), "ai_config.json"),
        "./ai_config.json",
    ]
    for path in config_paths:
        if os.path.exists(path):
            try:
                with open(path, "r") as f:
                    return json.load(f)
            except Exception as e:
                logger.warning(f"Error loading config {path}: {e}")
    return dict()

# ── Feature 1: Prompt Normalizer ──────────────────────────────────────────────
class PromptNormalizer:
    """Membersihkan prompt dari data yang tidak perlu sebelum dikirim ke LLM"""
    @staticmethod
    def normalize(prompt: str) -> str:
        if not prompt: 
            return ""
        clean = prompt.strip()
        # Hapus spasi kosong berlebihan
        clean = re.sub(r'\n{3,}', '\n\n', clean)
        # Redaksi sederhana jika ada secret key tidak sengaja masuk log
        clean = re.sub(r'(?i)bearer\s+[a-zA-Z0-9_\-\.]+', 'bearer [REDACTED]', clean)
        clean = re.sub(r'(?i)(api[_\-]?key)["\':\s]+[a-zA-Z0-9_\-]+', r'\1" : "[REDACTED]"', clean)
        return clean

# ── Feature 2: Incident Scorer ────────────────────────────────────────────────
class IncidentScorer:
    """
    Menghitung Budget (Token & Cost & Latency) berdasarkan tingkat keparahan insiden.
    """
    @staticmethod
    def score(severity_score: int) -> dict:
        budget = {
            "token_budget": 8000,
            "latency_budget_ms": 5000,
            "cost_budget_usd": 0.002,
            "preferred_tier": "low"
        }
        
        if severity_score >= 85: # CRITICAL
            budget["token_budget"] = 128000
            budget["latency_budget_ms"] = 15000
            budget["cost_budget_usd"] = 0.05
            budget["preferred_tier"] = "critical"
        elif severity_score >= 60: # HIGH / MEDIUM
            budget["token_budget"] = 32000
            budget["latency_budget_ms"] = 10000
            budget["cost_budget_usd"] = 0.01
            budget["preferred_tier"] = "medium"
            
        return budget

