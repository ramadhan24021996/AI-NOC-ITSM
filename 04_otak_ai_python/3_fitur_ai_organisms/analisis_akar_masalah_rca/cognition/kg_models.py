"""Data models, infrastructure connectors, and semantic edge rules for Knowledge Graph."""

import logging
import os
import sys
import time
from dataclasses import dataclass, field
from datetime import datetime, timezone
from typing import Any, Dict, Optional

import psycopg2

try:
    import redis
    HAS_REDIS = True
except ImportError:
    redis = None
    HAS_REDIS = False

logger = logging.getLogger("KNOWLEDGE_GRAPH")

DB_HOST = os.getenv("DB_HOST", "postgres")
DB_PORT = int(os.getenv("DB_PORT", 5432))
DB_NAME = os.getenv("DB_NAME", "osi_system")
DB_USER = os.getenv("DB_USER", "postgres")
DB_PASSWORD = os.getenv("DB_PASSWORD", "")

REDIS_HOST = os.getenv("REDIS_HOST", "redis")
REDIS_PORT = int(os.getenv("REDIS_PORT", 6379))
REDIS_DB = int(os.getenv("REDIS_DB", 0))
REDIS_PASSWORD = os.getenv("REDIS_PASSWORD") or os.getenv("OSI_SECURITY_KEY", None)

DEFAULT_WEIGHT_CONFIG = {
    "edge_confidence_weight": 0.20,
    "node_criticality_weight": 0.15,
    "telemetry_anomaly_weight": 0.25,
    "historical_failure_weight": 0.10,
    "incident_severity_weight": 0.10,
    "telemetry_freshness_weight": 0.10,
    "business_impact_weight": 0.05,
    "sla_priority_weight": 0.05,
    "time_decay_half_life_min": 60.0,
}

DB_OFFLINE_RETRY_INTERVAL = int(os.getenv("DB_OFFLINE_RETRY_INTERVAL_SEC", "30"))
_DB_OFFLINE_CACHE_TS = 0.0
_REDIS_CONN = None


def _kg_facade():
    if __package__:
        return sys.modules.get(f"{__package__}.knowledge_graph")
    return sys.modules.get("cognition.knowledge_graph") or sys.modules.get("knowledge_graph")


def _get_db():
    global _DB_OFFLINE_CACHE_TS
    facade = _kg_facade()
    cached_ts = getattr(facade, "_DB_OFFLINE_CACHE_TS", _DB_OFFLINE_CACHE_TS) if facade else _DB_OFFLINE_CACHE_TS
    now = time.time()
    if cached_ts > 0 and (now - cached_ts) < DB_OFFLINE_RETRY_INTERVAL:
        retry_in = int(DB_OFFLINE_RETRY_INTERVAL - (now - cached_ts))
        raise psycopg2.OperationalError(f"PostgreSQL DB flagged offline (cooldown active, retry in {retry_in}s)")

    def _mark_offline(ts: float):
        global _DB_OFFLINE_CACHE_TS
        _DB_OFFLINE_CACHE_TS = ts
        if facade is not None:
            facade._DB_OFFLINE_CACHE_TS = ts

    try:
        import socket
        if DB_HOST not in ("127.0.0.1", "localhost", "::1"):
            try:
                socket.gethostbyname(DB_HOST)
            except socket.gaierror:
                _mark_offline(time.time())
                raise psycopg2.OperationalError(f"could not translate host name '{DB_HOST}' to address")
        conn = psycopg2.connect(
            host=DB_HOST, port=DB_PORT, database=DB_NAME,
            user=DB_USER, password=DB_PASSWORD, connect_timeout=1
        )
        _mark_offline(0.0)
        return conn
    except Exception as err:
        _mark_offline(time.time())
        raise err


def _get_redis_client():
    global _REDIS_CONN
    facade = _kg_facade()
    redis_enabled = getattr(facade, "HAS_REDIS", HAS_REDIS) if facade else HAS_REDIS
    if not redis_enabled or redis is None:
        return None
    if _REDIS_CONN is not None:
        return _REDIS_CONN
    try:
        r = redis.Redis(host=REDIS_HOST, port=REDIS_PORT, db=REDIS_DB, password=REDIS_PASSWORD, socket_timeout=1.5)
        r.ping()
        _REDIS_CONN = r
        return _REDIS_CONN
    except Exception as exc:
        logger.debug("[KG REDIS] Redis not available: %s", exc)
        _REDIS_CONN = None
        return None



@dataclass
class GraphNode:
    node_id: str
    node_type: str = "Unknown"  # Server, VM, Switch, Firewall, Storage, Database, Application, Network, Unknown
    properties: Dict[str, Any] = field(default_factory=dict)
    criticality: int = 1        # 1 to 5
    status: str = "HEALTHY"     # HEALTHY, DEGRADED, CRITICAL, UNKNOWN
    site_id: str = "GLOBAL"
    ip_address: str = ""
    last_status_change: datetime = field(default_factory=lambda: datetime.now(timezone.utc))
    last_incident: Optional[datetime] = None
    last_recovery: Optional[datetime] = None
    last_metric_update: datetime = field(default_factory=lambda: datetime.now(timezone.utc))
    historical_failure_count: int = 0
    reliability_score: float = 1.0  # 0.0 to 1.0


@dataclass
class GraphEdge:
    source_id: str
    target_id: str
    relationship: str = "DEPENDS_ON"
    confidence: float = 1.0     # 0.0 to 1.0
    weight: float = 1.0
    source_engine: str = "CMDB" # CMDB, LLDP, ARP, SNMP, VMware, K8s, PostgreSQL, Manual
    properties: Dict[str, Any] = field(default_factory=dict)


@dataclass
class GraphVersion:
    version_id: int
    timestamp: datetime
    nodes_count: int
    edges_count: int
    disconnected_nodes: int
    coverage_score: float


# ── PHASE 6: SEMANTIC EDGE RULES ──────────────────────────────────────────────

SEMANTIC_EDGE_RULES = {
    "DEPENDS_ON": {"direction": "upstream", "weight_multiplier": 1.0, "failure_propagation_factor": 0.9, "recovery_propagation_factor": 0.8},
    "HOSTED_ON": {"direction": "upstream", "weight_multiplier": 1.2, "failure_propagation_factor": 0.95, "recovery_propagation_factor": 0.9},
    "CONNECTED_TO": {"direction": "bidirectional", "weight_multiplier": 1.0, "failure_propagation_factor": 0.85, "recovery_propagation_factor": 0.85},
    "CONNECTED_VIA": {"direction": "bidirectional", "weight_multiplier": 1.0, "failure_propagation_factor": 0.85, "recovery_propagation_factor": 0.85},
    "USES": {"direction": "upstream", "weight_multiplier": 1.05, "failure_propagation_factor": 0.88, "recovery_propagation_factor": 0.8},
    "AUTHENTICATED_BY": {"direction": "upstream", "weight_multiplier": 1.15, "failure_propagation_factor": 0.92, "recovery_propagation_factor": 0.85},
    "AUTHENTICATES_TO": {"direction": "upstream", "weight_multiplier": 1.15, "failure_propagation_factor": 0.92, "recovery_propagation_factor": 0.85},
    "ROUTES_TO": {"direction": "upstream", "weight_multiplier": 1.2, "failure_propagation_factor": 0.94, "recovery_propagation_factor": 0.9},
    "BACKED_BY": {"direction": "upstream", "weight_multiplier": 1.1, "failure_propagation_factor": 0.9, "recovery_propagation_factor": 0.85},
    "PROXIED_BY": {"direction": "upstream", "weight_multiplier": 1.15, "failure_propagation_factor": 0.93, "recovery_propagation_factor": 0.88},
    "RESOLVED_BY": {"direction": "upstream", "weight_multiplier": 1.2, "failure_propagation_factor": 0.95, "recovery_propagation_factor": 0.9},
    "ASSIGNED_TO": {"direction": "downstream", "weight_multiplier": 0.9, "failure_propagation_factor": 0.75, "recovery_propagation_factor": 0.8},
    "RUNS_ON": {"direction": "upstream", "weight_multiplier": 1.1, "failure_propagation_factor": 0.9, "recovery_propagation_factor": 0.85},
    "DEPLOYED_ON": {"direction": "upstream", "weight_multiplier": 1.1, "failure_propagation_factor": 0.9, "recovery_propagation_factor": 0.85},
    "PART_OF": {"direction": "upstream", "weight_multiplier": 1.05, "failure_propagation_factor": 0.85, "recovery_propagation_factor": 0.8},
    "BELONGS_TO": {"direction": "upstream", "weight_multiplier": 1.05, "failure_propagation_factor": 0.85, "recovery_propagation_factor": 0.8},
    "COMMUNICATES_WITH": {"direction": "bidirectional", "weight_multiplier": 1.0, "failure_propagation_factor": 0.8, "recovery_propagation_factor": 0.8},
    "CONNECTED_THROUGH": {"direction": "upstream", "weight_multiplier": 1.1, "failure_propagation_factor": 0.88, "recovery_propagation_factor": 0.85},
    "DISCOVERED_FROM": {"direction": "downstream", "weight_multiplier": 0.7, "failure_propagation_factor": 0.5, "recovery_propagation_factor": 0.6},
    "REPORTS_TO": {"direction": "upstream", "weight_multiplier": 0.8, "failure_propagation_factor": 0.6, "recovery_propagation_factor": 0.7},
    "OBSERVED_BY": {"direction": "downstream", "weight_multiplier": 0.6, "failure_propagation_factor": 0.4, "recovery_propagation_factor": 0.5},
    "MONITORED_BY": {"direction": "downstream", "weight_multiplier": 0.6, "failure_propagation_factor": 0.4, "recovery_propagation_factor": 0.5},
    "GENERATED_BY": {"direction": "downstream", "weight_multiplier": 0.7, "failure_propagation_factor": 0.5, "recovery_propagation_factor": 0.6},
    "REPLICATES_TO": {"direction": "downstream", "weight_multiplier": 0.8, "failure_propagation_factor": 0.7, "recovery_propagation_factor": 0.75},
    "FAILOVER_TO": {"direction": "downstream", "weight_multiplier": 0.7, "failure_propagation_factor": 0.6, "recovery_propagation_factor": 0.8},
    "POWERED_BY": {"direction": "upstream", "weight_multiplier": 1.3, "failure_propagation_factor": 1.0, "recovery_propagation_factor": 0.95},
    "MOUNTED_ON": {"direction": "upstream", "weight_multiplier": 1.25, "failure_propagation_factor": 0.95, "recovery_propagation_factor": 0.9},
    "BACKUP_OF": {"direction": "downstream", "weight_multiplier": 0.5, "failure_propagation_factor": 0.3, "recovery_propagation_factor": 0.5}
}



