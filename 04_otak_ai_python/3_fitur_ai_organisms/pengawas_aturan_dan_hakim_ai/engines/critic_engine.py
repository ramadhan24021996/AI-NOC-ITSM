"""Adversarial Critic Engine facade uniting evidence gathering, validation, and evaluation."""

import logging
import os

try:
    from .llm_router import get_router
except ImportError:
    from engines.llm_router import get_router

from .critic_eval_mixin import CriticEvalMixin
from .critic_evidence_mixin import CriticEvidenceMixin
from .critic_validation_mixin import CriticValidationMixin

logger = logging.getLogger("CRITIC_ENGINE")


class AdversarialCriticEngine(CriticEvidenceMixin, CriticValidationMixin, CriticEvalMixin):
    def __init__(self):
        self.router = get_router()
        self.db_host = os.getenv("DB_HOST", "127.0.0.1")
        self.db_port = os.getenv("DB_PORT", "5432")
        self.db_name = os.getenv("DB_NAME", "osi_system")
        self.user = os.getenv("DB_USER", "postgres")
        self.password = os.getenv("DB_PASSWORD", "")
