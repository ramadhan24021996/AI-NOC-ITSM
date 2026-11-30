"""Enterprise Multi-Provider LLM Router facade (Phase 2/3)."""

import logging
import threading
from typing import Any, Dict, Optional

from .llm_keys import (
    MAX_TOKENS_PER_INCIDENT,
    OPENAI_COMPATIBLE_PROVIDERS,
    TOKEN_BUDGET_TTL_SEC,
    TOKEN_ESTIMATE_RATIO,
    IncidentScorer,
    KeyPoolManager,
    PromptNormalizer,
    decrypt_key,
    genai,
    load_ai_config,
    load_keys_for_provider,
    parse_keys,
)
from .llm_providers_mixin import LLMProvidersMixin
from .llm_routing_mixin import LLMRoutingMixin

logger = logging.getLogger("LLM_ENTERPRISE_ROUTER")

_SHARED_INIT_LOCK = threading.RLock()
_SHARED_COGNITIVE: Dict[str, Any] = {}
_ROUTER_SINGLETON: Optional["LLMRouter"] = None


class LLMRouter(LLMProvidersMixin, LLMRoutingMixin):
    def __init__(self, db_conn=None):
        self.db = db_conn
        self._redis = None
        self.normalizer = PromptNormalizer()
        self.scorer = IncidentScorer()

        with _SHARED_INIT_LOCK:
            if "key_manager" not in _SHARED_COGNITIVE:
                km = KeyPoolManager()
                config = load_ai_config()
                all_providers = ["gemini", "groq", "deepseek", "openrouter", "mistral", "together", "openai", "anthropic", "ollama"]
                provider_keys_map = {}
                for p in all_providers:
                    if p == "ollama":
                        provider_keys_map[p] = [""]
                    else:
                        provider_keys_map[p] = load_keys_for_provider(p, config)
                for p, klist in provider_keys_map.items():
                    km.register_provider_keys(p, klist)
                _SHARED_COGNITIVE["key_manager"] = km
                _SHARED_COGNITIVE["config"] = config
                _SHARED_COGNITIVE["provider_keys_map"] = provider_keys_map

            self.key_manager = _SHARED_COGNITIVE["key_manager"]
            config = _SHARED_COGNITIVE["config"]
            provider_keys_map = _SHARED_COGNITIVE["provider_keys_map"]

        self.keys = {p: (klist[0] if klist else "") for p, klist in provider_keys_map.items()}
        
        self.urls = {
            "groq": config.get("groq", {}).get("api_url", "https://api.groq.com/openai/v1/chat/completions"),
            "deepseek": config.get("deepseek", {}).get("api_url", "https://api.deepseek.com/beta/chat/completions"),
            "openrouter": config.get("openrouter", {}).get("api_url", "https://openrouter.ai/api/v1/chat/completions"),
        }
        
        # Identifikasi ketersediaan provider
        self.availability = {
            "gemini": bool(provider_keys_map["gemini"]),
            "groq": bool(provider_keys_map["groq"]),
            "deepseek": bool(provider_keys_map["deepseek"]),
            "openrouter": bool(provider_keys_map["openrouter"]),
            "mistral": bool(provider_keys_map["mistral"]),
            "together": bool(provider_keys_map["together"]),
            "openai": bool(provider_keys_map["openai"]),
            "anthropic": bool(provider_keys_map["anthropic"]),
            "ollama": True,
        }
        
        # Resilience: Circuit Breakers for each provider (shared across instances)
        from shared.circuit_breaker import CircuitBreaker
        with _SHARED_INIT_LOCK:
            if "circuit_breakers" not in _SHARED_COGNITIVE:
                _SHARED_COGNITIVE["circuit_breakers"] = {
                    "gemini": CircuitBreaker(failure_threshold=3, recovery_timeout_sec=30),
                    "groq": CircuitBreaker(failure_threshold=3, recovery_timeout_sec=30),
                    "deepseek": CircuitBreaker(failure_threshold=3, recovery_timeout_sec=30),
                    "openrouter": CircuitBreaker(failure_threshold=3, recovery_timeout_sec=30),
                }
            self.circuit_breakers = _SHARED_COGNITIVE["circuit_breakers"]
        
        self.gemini_client = None
        if self.availability["gemini"] and genai is not None:
            try:
                active_gem_key = self.key_manager.get_active_key("gemini") or self.keys["gemini"]
                self.gemini_client = genai.Client(api_key=active_gem_key)
            except Exception as e:
                self.availability["gemini"] = False
                logger.error(f"Failed to configure Gemini SDK: {e}")

        # Cognitive Enhancements Engine Initialization (Once per process)
        with _SHARED_INIT_LOCK:
            if "cognitive_initialized" not in _SHARED_COGNITIVE:
                _SHARED_COGNITIVE["cognitive_initialized"] = True
                try:
                    from learning.ai_memory_graph import AIMemoryGraph
                    from knowledge.knowledge_auto_builder import KnowledgeAutoBuilder
                    from learning.model_evaluator_pipeline import ModelEvaluatorPipeline
                    _SHARED_COGNITIVE["memory_graph"] = AIMemoryGraph()
                    _SHARED_COGNITIVE["auto_builder"] = KnowledgeAutoBuilder()
                    _SHARED_COGNITIVE["model_evaluator"] = ModelEvaluatorPipeline()
                    logger.info("AI Memory Graph, Knowledge Auto-Builder, and Model Evaluator initialized (singleton).")
                except Exception as e:
                    _SHARED_COGNITIVE["memory_graph"] = None
                    _SHARED_COGNITIVE["auto_builder"] = None
                    _SHARED_COGNITIVE["model_evaluator"] = None
                    logger.warning(f"Cognitive enhancements engines fallback initialization: {e}")

        self.memory_graph = _SHARED_COGNITIVE.get("memory_graph")
        self.auto_builder = _SHARED_COGNITIVE.get("auto_builder")
        self.model_evaluator = _SHARED_COGNITIVE.get("model_evaluator")

    async def execute_with_retry(self, severity_score: int, prompt: str, max_retries: int = 2, incident_id: str = ""):
        return await super().execute_with_retry(severity_score, prompt, max_retries=max_retries, incident_id=incident_id)

    def execute_groq(self, prompt: str, model_name: str = "llama-3.1-8b-instant", timeout: int = 5000) -> dict:
        return super().execute_groq(prompt, model_name=model_name, timeout=timeout)

    def execute_deepseek(self, prompt: str, model_name: str = "deepseek-reasoner", timeout: int = 10000) -> dict:
        return super().execute_deepseek(prompt, model_name=model_name, timeout=timeout)


def get_router() -> LLMRouter:
    global _ROUTER_SINGLETON
    if _ROUTER_SINGLETON is None:
        with _SHARED_INIT_LOCK:
            if _ROUTER_SINGLETON is None:
                _ROUTER_SINGLETON = LLMRouter()
    return _ROUTER_SINGLETON
