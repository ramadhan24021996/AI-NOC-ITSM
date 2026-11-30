"""Persistence, versioning, and Redis cache storage mixin for DynamicKnowledgeGraph."""

import json
import logging
import threading
import time
from datetime import datetime, timezone
from typing import Any, Dict, Optional

import networkx as nx
import psycopg2
from psycopg2.extras import RealDictCursor, execute_values

from .kg_models import (
    DEFAULT_WEIGHT_CONFIG,
    GraphEdge,
    GraphNode,
    GraphVersion,
    SEMANTIC_EDGE_RULES,
    _get_db,
    _get_redis_client,
)

logger = logging.getLogger("KNOWLEDGE_GRAPH")


class KGStorageMixin:
    """Handles graph node/edge mutation, PostgreSQL persistence, and Redis caching."""

    def __init__(self, weight_config: Optional[Dict[str, float]] = None):
        self.graph = nx.DiGraph()
        self.version_history: List[GraphVersion] = []
        self._current_version_id = 1
        self._last_sync = datetime.now(timezone.utc)
        self._lock = threading.RLock()
        self.weight_config = {**DEFAULT_WEIGHT_CONFIG, **(weight_config or {})}
        
        # Initialize database tables and sync initial topology
        self.init_db()
        self.load_from_db()

    def init_db(self):
        """Ensures PostgreSQL schema migration has run."""
        try:
            conn = _get_db()
            with conn:
                with conn.cursor() as cur:
                    cur.execute("""
                        CREATE TABLE IF NOT EXISTS knowledge_graph_nodes (
                            node_id VARCHAR(255) PRIMARY KEY,
                            node_type VARCHAR(64) NOT NULL DEFAULT 'Unknown',
                            criticality INT NOT NULL DEFAULT 1,
                            status VARCHAR(32) NOT NULL DEFAULT 'HEALTHY',
                            site_id VARCHAR(128) DEFAULT 'GLOBAL',
                            ip_address VARCHAR(64),
                            properties JSONB DEFAULT '{}'::jsonb,
                            last_status_change TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
                            last_incident TIMESTAMPTZ,
                            last_recovery TIMESTAMPTZ,
                            last_metric_update TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
                            created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
                            updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
                        );
                        CREATE TABLE IF NOT EXISTS knowledge_graph_edges (
                            id BIGSERIAL PRIMARY KEY,
                            source_id VARCHAR(255) NOT NULL,
                            target_id VARCHAR(255) NOT NULL,
                            relationship VARCHAR(64) NOT NULL DEFAULT 'DEPENDS_ON',
                            confidence FLOAT NOT NULL DEFAULT 1.0,
                            weight FLOAT NOT NULL DEFAULT 1.0,
                            source_engine VARCHAR(64) DEFAULT 'CMDB',
                            properties JSONB DEFAULT '{}'::jsonb,
                            created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
                            updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
                        );
                    """)
            conn.close()
            logger.info("[KG DB] Database tables verified.")
        except Exception as exc:
            logger.error("[KG DB] Database initialization warning: %s", exc)

    def load_from_db(self):
        """Populates in-memory NetworkX graph from PostgreSQL."""
        with self._lock:
            try:
                conn = _get_db()
                with conn.cursor(cursor_factory=RealDictCursor) as cur:
                    cur.execute("SELECT * FROM knowledge_graph_nodes")
                    node_rows = cur.fetchall()
                    for r in node_rows:
                        props = r.get("properties") or {}
                        if isinstance(props, str):
                            try:
                                props = json.loads(props)
                            except Exception:
                                props = {}
                        node = GraphNode(
                            node_id=r["node_id"],
                            node_type=r.get("node_type", "Unknown"),
                            criticality=r.get("criticality", 1),
                            status=r.get("status", "HEALTHY"),
                            site_id=r.get("site_id", "GLOBAL"),
                            ip_address=r.get("ip_address", ""),
                            properties=props,
                            last_status_change=r.get("last_status_change") or datetime.now(timezone.utc),
                            last_incident=r.get("last_incident"),
                            last_recovery=r.get("last_recovery"),
                            last_metric_update=r.get("last_metric_update") or datetime.now(timezone.utc)
                        )
                        self.graph.add_node(node.node_id, **node.__dict__)

                    cur.execute("SELECT * FROM knowledge_graph_edges")
                    edge_rows = cur.fetchall()
                    for r in edge_rows:
                        props = r.get("properties") or {}
                        if isinstance(props, str):
                            try:
                                props = json.loads(props)
                            except Exception:
                                props = {}
                        self.graph.add_edge(
                            r["source_id"],
                            r["target_id"],
                            relationship=r.get("relationship", "DEPENDS_ON"),
                            confidence=float(r.get("confidence", 1.0)),
                            weight=float(r.get("weight", 1.0)),
                            source_engine=r.get("source_engine", "CMDB"),
                            properties=props
                        )
                conn.close()
                logger.info("[KG DB] Loaded %d nodes and %d edges from PostgreSQL.",
                            self.graph.number_of_nodes(), self.graph.number_of_edges())
            except Exception as exc:
                logger.warning("[KG DB] Unable to load graph from PostgreSQL (using in-memory): %s", exc)

    def sync_to_db(self):
        """Persists current in-memory topology to PostgreSQL."""
        with self._lock:
            try:
                conn = _get_db()
                with conn:
                    with conn.cursor() as cur:
                        node_tuples = []
                        for n_id, data in self.graph.nodes(data=True):
                            node_tuples.append((
                                n_id,
                                data.get("node_type", "Unknown"),
                                data.get("criticality", 1),
                                data.get("status", "HEALTHY"),
                                data.get("site_id", "GLOBAL"),
                                data.get("ip_address", ""),
                                json.dumps(data.get("properties", {}))
                            ))
                        if node_tuples:
                            psycopg2.extras.execute_values(cur, """
                                INSERT INTO knowledge_graph_nodes
                                    (node_id, node_type, criticality, status, site_id, ip_address, properties)
                                VALUES %s
                                ON CONFLICT (node_id) DO UPDATE SET
                                    node_type = EXCLUDED.node_type,
                                    criticality = EXCLUDED.criticality,
                                    status = EXCLUDED.status,
                                    site_id = EXCLUDED.site_id,
                                    ip_address = EXCLUDED.ip_address,
                                    properties = EXCLUDED.properties,
                                    updated_at = NOW()
                            """, node_tuples, template="(%s, %s, %s, %s, %s, %s, %s::jsonb)")

                        edge_tuples = []
                        for src, tgt, edata in self.graph.edges(data=True):
                            edge_tuples.append((
                                src, tgt,
                                edata.get("relationship", "DEPENDS_ON"),
                                edata.get("confidence", 1.0),
                                edata.get("weight", 1.0),
                                edata.get("source_engine", "CMDB"),
                                json.dumps(edata.get("properties", {}))
                            ))
                        if edge_tuples:
                            psycopg2.extras.execute_values(cur, """
                                INSERT INTO knowledge_graph_edges
                                    (source_id, target_id, relationship, confidence, weight, source_engine, properties)
                                VALUES %s
                                ON CONFLICT (source_id, target_id, relationship) DO UPDATE SET
                                    confidence = EXCLUDED.confidence,
                                    weight = EXCLUDED.weight,
                                    source_engine = EXCLUDED.source_engine,
                                    properties = EXCLUDED.properties,
                                    updated_at = NOW()
                            """, edge_tuples, template="(%s, %s, %s, %s, %s, %s, %s::jsonb)")
                conn.close()
            except Exception as exc:
                logger.error("[KG DB SYNC] Failed to sync to PostgreSQL: %s", exc)

    def _sync_to_redis_cache(self, key: str, payload: Any, ttl_sec: int = 300):
        r = _get_redis_client()
        if r:
            try:
                r.setex(key, ttl_sec, json.dumps(payload, default=str))
            except Exception as exc:
                logger.debug("[KG REDIS] Redis set cache error: %s", exc)

    def _get_from_redis_cache(self, key: str) -> Optional[Any]:
        r = _get_redis_client()
        if r:
            try:
                val = r.get(key)
                if val:
                    return json.loads(val)
            except Exception as exc:
                logger.debug("[KG REDIS] Redis get cache error: %s", exc)
        return None

    def invalidate_cache(self):
        r = _get_redis_client()
        if r:
            try:
                keys = []
                for p in ["cache:*knowledge_graph*", "cache:root_causes:*", "cache:blast_radius:*"]:
                    for k in r.scan_iter(match=p, count=100):
                        keys.append(k)
                        if len(keys) >= 200:
                            break
                if keys:
                    r.delete(*keys)
            except Exception as exc:
                logger.debug("[KG REDIS] Redis invalidate cache error: %s", exc)

    def create_new_version(self):
        with self._lock:
            disconnected = list(nx.isolates(self.graph))
            total_nodes = self.graph.number_of_nodes()
            coverage = ((total_nodes - len(disconnected)) / total_nodes * 100) if total_nodes > 0 else 0.0

            gv = GraphVersion(
                version_id=self._current_version_id,
                timestamp=datetime.now(timezone.utc),
                nodes_count=total_nodes,
                edges_count=self.graph.number_of_edges(),
                disconnected_nodes=len(disconnected),
                coverage_score=coverage
            )
            self.version_history.append(gv)
            self._current_version_id += 1
            self._last_sync = datetime.now(timezone.utc)
            self.sync_to_db()
            self.invalidate_cache()

    def add_node(self, node: GraphNode, invalidate: bool = True):
        with self._lock:
            self.graph.add_node(node.node_id, **node.__dict__)
            if invalidate:
                self.invalidate_cache()

    def add_edge(self, edge: GraphEdge, invalidate: bool = True):
        with self._lock:
            if edge.target_id.lower() == "unknown":
                unknown_id = f"unknown_dep_of_{edge.source_id}"
                unknown_node = GraphNode(
                    node_id=unknown_id,
                    node_type="Unknown",
                    properties={"flag": "Need Topology Discovery"}
                )
                self.add_node(unknown_node, invalidate=False)
                edge.target_id = unknown_id
                edge.confidence *= 0.5

            self.graph.add_edge(
                edge.source_id,
                edge.target_id,
                relationship=edge.relationship,
                confidence=edge.confidence,
                weight=edge.weight,
                source_engine=edge.source_engine,
                properties=edge.properties
            )
            if invalidate:
                self.invalidate_cache()

