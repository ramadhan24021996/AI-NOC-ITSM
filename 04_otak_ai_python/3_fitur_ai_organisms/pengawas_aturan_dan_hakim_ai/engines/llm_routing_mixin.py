"""Token budget, Redis cache, retry routing, offline fallback, and embedding mixin."""

import asyncio
import importlib
import json
import logging
import os
import sys
import time
from typing import Any, Dict, List, Optional

from .llm_keys import MAX_TOKENS_PER_INCIDENT, TOKEN_BUDGET_TTL_SEC, TOKEN_ESTIMATE_RATIO

logger = logging.getLogger("LLM_ENTERPRISE_ROUTER")

try:
    genai: Any = importlib.import_module("google.genai")
except Exception:
    genai = None


def _get_genai():
    facade = sys.modules.get(f"{__package__}.llm_router") if __package__ else None
    return getattr(facade, "genai", genai) if facade else genai


class LLMRoutingMixin:
    """Manages routing plan, retry failover, token budgeting, and Gemini embeddings."""

    def _get_redis(self):
        if self._redis is None:
            try:
                import redis as redis_lib
                r = redis_lib.Redis(
                    password=os.getenv('REDIS_PASSWORD'),
                    host=os.getenv("REDIS_HOST", "redis"),
                    port=int(os.getenv("REDIS_PORT", "6379")),
                    decode_responses=True,
                    socket_connect_timeout=2,
                    protocol=2
                )
                r.ping()
                self._redis = r
            except Exception as e:
                logger.warning("[LLM BUDGET] Redis unavailable: %s", e)
        return self._redis

    def _estimate_tokens(self, text: str) -> int:
        return max(1, len(text) // TOKEN_ESTIMATE_RATIO)

    def _check_budget(self, incident_id: str, estimated_tokens: int) -> bool:
        if not incident_id:
            return True
        r = self._get_redis()
        if not r:
            return True
        try:
            key  = f"llm:budget:{incident_id}"
            used = int(r.get(key) or 0)
            if used + estimated_tokens > MAX_TOKENS_PER_INCIDENT:
                logger.warning("[LLM BUDGET] Circuit OPEN | incident=%s used=%d estimated=%d limit=%d", incident_id, used, estimated_tokens, MAX_TOKENS_PER_INCIDENT)
                return False
            r.incrby(key, estimated_tokens)
            r.expire(key, TOKEN_BUDGET_TTL_SEC)
            return True
        except Exception:
            return True

    def _log_call(self, incident_id: str, model: str, prompt: str, response: str, latency_ms: int, status: str, exact_p_tokens: int = 0, exact_c_tokens: int = 0):
        if not self.db:
            return
        try:
            p_tokens = exact_p_tokens if exact_p_tokens > 0 else self._estimate_tokens(prompt)
            r_tokens = exact_c_tokens if exact_c_tokens > 0 else self._estimate_tokens(response)
            with self.db.cursor() as cur:
                cur.execute(
                    "INSERT INTO llm_call_logs (incident_id, model, prompt_tokens, response_tokens, latency_ms, status, created_at) VALUES (%s, %s, %s, %s, %s, %s, NOW())",
                    (incident_id, model, p_tokens, r_tokens, latency_ms, status),
                )
            self.db.commit()
        except Exception as e:
            logger.debug("[LLM LOG] Could not write llm_call_logs: %s", e)

    # ─────────────────────────────────────────────────────────────
    # ROUTING LOGIC
    # ─────────────────────────────────────────────────────────────
    def _plan_route(self, preferred_tier: str) -> list:
        if preferred_tier == "critical":
            return [
                {"provider": "gemini", "model": "gemini-3.1-flash-lite-preview"},
                {"provider": "groq", "model": "llama-3.3-70b-versatile"},
                {"provider": "deepseek", "model": "deepseek-reasoner"},
                {"provider": "openrouter", "model": "openrouter/free"},
                {"provider": "gemini", "model": "gemini-2.5-flash"},
            ]
        elif preferred_tier == "medium":
            return [
                {"provider": "gemini", "model": "gemini-3.1-flash-lite-preview"},
                {"provider": "groq", "model": "llama-3.1-8b-instant"},
                {"provider": "openrouter", "model": "openrouter/free"},
                {"provider": "deepseek", "model": "deepseek-chat"},
            ]
        else:
            return [
                {"provider": "groq", "model": "llama-3.1-8b-instant"},
                {"provider": "openrouter", "model": "openrouter/free"},
                {"provider": "gemini", "model": "gemini-3.1-flash-lite-preview"},
            ]

    async def execute_with_retry(self, severity_score: int, prompt: str, max_retries: int = 2, incident_id: str = ""):
        # 1. Normalizer Pipeline
        clean_prompt = self.normalizer.normalize(prompt)
        
        # Inject Tahap 8: Learning Plane Curriculum Rules
        if self.db:
            try:
                with self.db.cursor() as cur:
                    cur.execute("""
                        SELECT new_diagnostic_rule 
                        FROM ai_learning_curriculum 
                        WHERE status = 'LEARNED' 
                        ORDER BY created_at DESC 
                        LIMIT 5
                    """)
                    rules = cur.fetchall()
                    if rules:
                        curriculum_context = "\n[CRITICAL AI DIAGNOSTIC LESSONS LEARNED FROM PAST MISTAKES]:\n"
                        for (rule,) in rules:
                            curriculum_context += f"- {rule}\n"
                        clean_prompt = curriculum_context + "\n" + clean_prompt
            except Exception as e:
                logging.getLogger(__name__).debug(f'Learning Plane fetch error: {e}')
                
        estimated_tokens = self._estimate_tokens(clean_prompt)
        
        # 2. Incident Scorer & Budget Calculator
        budget = self.scorer.score(severity_score)
        
        # Token circuit breaker
        if not self._check_budget(incident_id, estimated_tokens):
            logger.warning(f"[LLM ROUTER] Token budget exhausted for incident={incident_id}. Using rule engine.")
            return self.rule_engine_fallback(clean_prompt)
            
        # Semantic Cache Layer
        try:
            from core.cache_manager import get_cache_manager
            cache_mgr = get_cache_manager()
            cached_val = cache_mgr.get_llm_cache(clean_prompt)
            if cached_val:
                logger.info("[LLM ROUTER] Prompt hit semantic cache.")
                return cached_val
        except ImportError:
            cache_mgr = None

        # 3. Intelligent Provider Routing
        route_plan = self._plan_route(budget["preferred_tier"])
        last_error = None
        
        for attempt in range(1, max_retries + 1):
            for provider_info in route_plan:
                provider_name = provider_info["provider"]
                model_name = provider_info["model"]
                
                # Check provider availability
                if not self.availability.get(provider_name):
                    continue

                # Resilience: Circuit Breaker Check
                cb = self.circuit_breakers.get(provider_name)
                if cb:
                    try:
                        cb.check()
                    except Exception:
                        logger.warning(f"[LLM ROUTER] {provider_name} Circuit OPEN. Skipping.")
                        continue
                        
                logger.info(f"[LLM ROUTER] Routing Attempt {attempt}: {provider_name} ({model_name}) | Budget: {budget['latency_budget_ms']}ms")
                t0 = time.monotonic()
                try:
                    res = await self._dispatch_call(provider_name, model_name, clean_prompt, budget["latency_budget_ms"])
                    ms = int((time.monotonic() - t0) * 1000)
                    
                    if res and isinstance(res, dict) and res.get("status") == "SUCCESS":
                        if cb: cb.record_success()
                        self._log_call(incident_id, model_name, clean_prompt, res.get("response", ""), ms, "SUCCESS", res.get("prompt_tokens",0), res.get("completion_tokens",0))
                        if cache_mgr:
                            cache_mgr.set_llm_cache(clean_prompt, res)
                        return res
                    else:
                        if cb: cb.record_failure()
                        err_msg = res.get('error') if (res and isinstance(res, dict)) else 'Unknown error or null response'
                        logger.warning(f"[LLM ROUTER] {provider_name} returned non-success: {err_msg}")
                except Exception as e:
                    if cb: cb.record_failure()
                    last_error = e
                    logger.warning(f"[LLM ROUTER] Provider {provider_name} execution failed: {e}")
                    
            delay = 1.0 * (2 ** (attempt - 1))
            logger.warning(f"[LLM ROUTER] All route plan providers failed on attempt {attempt}. Retrying in {delay}s...")
            await asyncio.sleep(delay)
            
        logger.warning(f"[LLM ROUTER] All LLM providers failed after {max_retries} attempts. Falling back to local Rule Engine.")
        return self.rule_engine_fallback(clean_prompt)
            
    def rule_engine_fallback(self, clean_prompt: str) -> Dict[str, Any]:
        """
        Fallback when all LLM APIs are offline / budget exhausted.
        Uses LocalDecisionTreeEngine (Random Forest / Decision Tree trained on 298+ historical incidents).
        """
        try:
            from learning.local_decision_tree_engine import LocalDecisionTreeEngine
            dt_engine = LocalDecisionTreeEngine()
            intent, conf, reasoning = dt_engine.predict_offline_intent({}, clean_prompt)

            response_text = (
                f"OFFLINE RULE ENGINE FALLBACK (Random Forest Model rules.pkl):\n"
                f"- Diagnosed Intent: {intent} (Confidence: {conf*100:.1f}%)\n"
                f"- Model Reasoning : {reasoning}\n"
                f"- Recommendation  : Execute standard SOP for {intent} with automated rollback guard."
            )
            return {
                "status": "SUCCESS",
                "provider": "offline-rule-engine",
                "model": "RandomForestClassifier_rules.pkl",
                "response": response_text,
                "intent": intent,
                "confidence": conf,
                "prompt_tokens": 0,
                "completion_tokens": len(response_text) // 4
            }
        except Exception as e:
            logger.error(f"[LLM ROUTER] Local Decision Tree Fallback error: {e}")
            return {
                "status": "FALLBACK_FAILED",
                "provider": "offline-rule-engine",
                "response": f"Static Safe Fallback: Execute System Health Check for prompt: {clean_prompt[:50]}",
                "prompt_tokens": 0,
                "completion_tokens": 10
            }

    def route_incident(self, severity_score: int) -> str:
        budget = self.scorer.score(severity_score)
        if budget["preferred_tier"] == "critical":
            return "gemini-2.5-flash"
        return "gemini-3.1-flash-lite-preview"

    def generate(
        self,
        prompt: str,
        system_instruction: str = "",
        max_tokens: int = 1024,
        temperature: float = 0.3,
    ) -> Optional[str]:
        """Synchronous generation helper with multi-key Gemini + Groq failover."""
        full_prompt = f"{system_instruction}\n\n{prompt}".strip() if system_instruction else prompt
        if self.availability.get("gemini"):
            res = self._execute_gemini("gemini-3.1-flash-lite-preview", full_prompt)
            if res.get("status") == "SUCCESS" and res.get("response"):
                return str(res["response"]).strip()
        if self.availability.get("groq"):
            res = self.execute_groq(full_prompt, "llama-3.1-8b-instant")
            if res.get("status") == "SUCCESS" and res.get("response"):
                return str(res["response"]).strip()
        if self.availability.get("openrouter"):
            res = self._execute_openai_compatible(
                "openrouter",
                self.urls["openrouter"],
                self.keys.get("openrouter", ""),
                "openrouter/free",
                full_prompt,
                8000,
            )
            if res.get("status") == "SUCCESS" and res.get("response"):
                return str(res["response"]).strip()
        return None

    def embed_text_768(self, text: str) -> Optional[List[float]]:
        """
        Generates a 768-dim L2-normalized embedding vector using decrypted Gemini API keys
        with automatic multi-key rotation on HTTP 429 / quota exhaustion.
        Returns None if all Gemini keys/models are unavailable so callers can use local TF-IDF fallback.
        """
        if not self.availability.get("gemini") or genai is None or not text:
            return None

        import math
        gem_keys = self.key_manager.pools.get("gemini", []) or ([self.keys["gemini"]] if self.keys.get("gemini") else [])
        for _ in range(max(1, len(gem_keys))):
            active_key = self.key_manager.get_active_key("gemini") or (gem_keys[0] if gem_keys else "")
            if not active_key:
                break
            try:
                client = _get_genai().Client(api_key=active_key)
                res = client.models.embed_content(model="gemini-embedding-001", contents=text)
                if res and res.embeddings:
                    vals = list(res.embeddings[0].values)
                    if len(vals) > 768:
                        sub = vals[:768]
                        norm = math.sqrt(sum(x * x for x in sub)) or 1.0
                        return [x / norm for x in sub]
                    elif len(vals) < 768:
                        padded = vals + [0.0] * (768 - len(vals))
                        norm = math.sqrt(sum(x * x for x in padded)) or 1.0
                        return [x / norm for x in padded]
                    return vals
            except Exception as e:
                err_str = str(e)
                if "429" in err_str or "RESOURCE_EXHAUSTED" in err_str or "quota" in err_str.lower():
                    self.key_manager.mark_key_rate_limited("gemini", active_key, cooldown_sec=60.0)
                    continue
                logger.debug(f"[LLM ROUTER] Gemini embedding error: {err_str}")
                break
        return None
