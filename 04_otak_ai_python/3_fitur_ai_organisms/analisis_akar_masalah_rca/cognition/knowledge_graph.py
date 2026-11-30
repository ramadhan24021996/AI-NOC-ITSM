"""Sprint Q: Enterprise Dynamic Causal Knowledge Graph Engine facade."""

from .kg_discovery import TopologyDiscoveryEngine
from .kg_evidence_mixin import KGEvidenceMixin
from .kg_models import (
    DB_HOST,
    DB_NAME,
    DB_OFFLINE_RETRY_INTERVAL,
    DB_PASSWORD,
    DB_PORT,
    DB_USER,
    DEFAULT_WEIGHT_CONFIG,
    HAS_REDIS,
    REDIS_DB,
    REDIS_HOST,
    REDIS_PASSWORD,
    REDIS_PORT,
    SEMANTIC_EDGE_RULES,
    GraphEdge,
    GraphNode,
    GraphVersion,
    _DB_OFFLINE_CACHE_TS,
    _get_db,
    _get_redis_client,
    logger,
    redis,
)
from .kg_storage_mixin import KGStorageMixin
from .kg_traversal_mixin import KGTraversalMixin


class DynamicKnowledgeGraph(KGStorageMixin, KGTraversalMixin, KGEvidenceMixin):
    """
    Enterprise Dynamic Causal Knowledge Graph Engine v2.0
    Multi-path probabilistic RCA, Common Cause Analysis, Temporal Inference,
    Semantic Edge Rules, Blast Radius Engine, Counterfactual Validation,
    Feedback Learning, Persistent DB Storage & Redis Caching.
    """


__all__ = [
    "DB_HOST",
    "DB_PORT",
    "DB_NAME",
    "DB_USER",
    "DB_PASSWORD",
    "REDIS_HOST",
    "REDIS_PORT",
    "REDIS_DB",
    "REDIS_PASSWORD",
    "DEFAULT_WEIGHT_CONFIG",
    "SEMANTIC_EDGE_RULES",
    "DB_OFFLINE_RETRY_INTERVAL",
    "_DB_OFFLINE_CACHE_TS",
    "HAS_REDIS",
    "redis",
    "logger",
    "_get_db",
    "_get_redis_client",
    "GraphNode",
    "GraphEdge",
    "GraphVersion",
    "KGStorageMixin",
    "KGTraversalMixin",
    "KGEvidenceMixin",
    "DynamicKnowledgeGraph",
    "TopologyDiscoveryEngine",
]
