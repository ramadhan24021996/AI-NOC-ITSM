"""Reranking, experience/world/skill querying, freshness report, and SOP updates mixin."""

import json
import logging
import os
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

logger = logging.getLogger("KNOWLEDGE_FABRIC")


def compute_sop_decay_weight(initial_weight: float, total_success: int, last_success_ts: Optional[datetime]) -> float:
    """
    Learning Gate Decay Formula (Anti-Forgetting):
      Weight = Initial + (Total_Success * 0.05) - (Age_in_Days * 0.001)
    Minimum threshold is bounded to 0.1 to avoid negative values.
    """
    if last_success_ts is None:
        age_in_days = 0.0
    else:
        try:
            ts = last_success_ts if last_success_ts.tzinfo is not None else last_success_ts.replace(tzinfo=timezone.utc)
            delta = datetime.now(timezone.utc) - ts
            age_in_days = max(0.0, delta.total_seconds() / 86400.0)
        except Exception:
            age_in_days = 0.0

    computed = initial_weight + (total_success * 0.05) - (age_in_days * 0.001)
    return max(0.1, round(computed, 4))




class KnowledgeFabricOpsMixin:
    """Provides multi-domain knowledge queries, gap analysis, and freshness tracking."""

    def rerank_contextual_candidates(self, query: str, candidates: List[Dict]) -> List[Dict]:
        """
        Cross-Encoder / Contextual Re-ranking Layer:
        Refines candidate scores based on n-gram token overlap, keyword matching, and context relevance.
        """
        if not candidates or not query:
            return candidates

        query_tokens = set(query.lower().split())
        for c in candidates:
            doc_text = f"{c.get('title', '')} {c.get('symptoms', '')} {c.get('root_cause', '')} {c.get('resolution', '')}".lower()
            doc_tokens = set(doc_text.split())
            if query_tokens:
                overlap = len(query_tokens.intersection(doc_tokens)) / float(len(query_tokens))
            else:
                overlap = 0.0
            
            # Boost score with contextual token overlap ratio
            base_score = c.get("final_score", 0.0)
            c["contextual_boost"] = round(overlap * 0.15, 4)
            c["final_score"] = round(base_score + c["contextual_boost"], 4)
        
        candidates.sort(key=lambda x: -x["final_score"])
        return candidates

    # ─── 2. Experience Graph (Past Incident Lessons) ──────────────────────────
    def query_experience(self, incident_type: Optional[str] = None, limit: int = 5) -> List[Dict]:
        """Retrieve lessons learned from past incidents in golden_resolutions / golden_solutions."""
        if not self._conn:
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": "db_not_connected"}]
        try:
            with self._conn.cursor() as cur:
                # Use golden_resolutions which is confirmed in DB (\dt shows it)
                if incident_type:
                    cur.execute("""
                        SELECT incident_layer, symptoms, resolution_steps, confidence_score, created_at
                        FROM golden_resolutions
                        WHERE symptoms ILIKE %s
                        ORDER BY confidence_score DESC
                        LIMIT %s
                    """, (f"%{incident_type}%", limit))
                else:
                    cur.execute("""
                        SELECT incident_layer, symptoms, resolution_steps, confidence_score, created_at
                        FROM golden_resolutions
                        ORDER BY confidence_score DESC
                        LIMIT %s
                    """, (limit,))
                rows = cur.fetchall()
                return [
                    {"layer": r[0], "symptoms": r[1], "resolution": r[2],
                     "confidence": float(r[3] or 0), "timestamp": str(r[4])}
                    for r in rows
                ]
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] query_experience error: %s", e)
            try:
                self._conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug('_ = None suppressed')
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": f"query_experience: {e}"}]

    # ─── 3. World Model (Infrastructure Topology) ─────────────────────────────
    def query_world(self, device_name: Optional[str] = None, site_id: Optional[str] = None) -> Dict[str, Any]:
        """Returns the infrastructure topology context. Delegates to WorldModel."""
        if not self._conn:
            return {"status": "DEGRADED", "source": "database", "confidence": 0, "error": "db_not_connected"}
        try:
            from knowledge.world_model import WorldModel
            wm = WorldModel(self._conn)
            result = {}
            if device_name:
                result["device_context"] = wm.get_device_context(device_name)
                result["blast_radius"]   = wm.get_blast_radius(device_name)
            if site_id:
                result["topology"] = wm.get_site_topology(site_id)
            return result
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] query_world error: %s", e)
            return {"status": "DEGRADED", "source": "database", "confidence": 0, "error": f"query_world: {e}"}

    # ─── 4. Capability Query (Skill Graph) ────────────────────────────────────
    def query_skill(self, layer_num: Optional[int] = None, symptom_text: Optional[str] = None) -> List[Dict]:
        """Returns matching skills from skill_graph table (if it exists)."""
        if not self._conn:
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": "db_not_connected"}]
        try:
            with self._conn.cursor() as cur:
                # Check if skill_graph exists
                cur.execute("""
                    SELECT EXISTS (
                        SELECT 1 FROM information_schema.tables
                        WHERE table_name = 'skill_graph'
                    )
                """)
                if not cur.fetchone()[0]:
                    return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": "skill_graph_table_missing"}]

                if layer_num is not None:
                    cur.execute("""
                        SELECT skill_id, skill_name, required_layers, tools,
                               success_rate, experience_count, status
                        FROM skill_graph
                        WHERE status IN ('GOLDEN', 'CERTIFIED')
                          AND %s = ANY(required_layers)
                        ORDER BY success_rate DESC, experience_count DESC
                        LIMIT 5
                    """, (layer_num,))
                else:
                    cur.execute("""
                        SELECT skill_id, skill_name, required_layers, tools,
                               success_rate, experience_count, status
                        FROM skill_graph
                        WHERE status IN ('GOLDEN', 'CERTIFIED')
                        ORDER BY success_rate DESC, experience_count DESC
                        LIMIT 5
                    """)
                rows = cur.fetchall()
                return [
                    {"skill_id": r[0], "skill_name": r[1], "layers": r[2],
                     "tools": r[3], "success_rate": r[4], "experience": r[5], "status": r[6]}
                    for r in rows
                ]
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] query_skill error: %s", e)
            try:
                self._conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug('_ = None suppressed')
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": f"query_skill: {e}"}]

    # ─── 5. Knowledge Gap Detection ───────────────────────────────────────────
    def find_knowledge_gaps(self) -> List[str]:
        """Cross-reference fleet OS types against knowledge_vectors GOLDEN titles."""
        if not self._conn:
            return ["ERROR: db_not_connected"]
        try:
            with self._conn.cursor() as cur:
                cur.execute("""
                    SELECT DISTINCT LOWER(os_version)
                    FROM fleet_devices
                    WHERE os_version IS NOT NULL AND os_version != ''
                    LIMIT 50
                """)
                fleet_topics = {row[0] for row in cur.fetchall() if row[0]}

                cur.execute("SELECT LOWER(title) FROM knowledge_vectors WHERE status = 'GOLDEN'")
                covered = {row[0] for row in cur.fetchall()}

            gaps = [t for t in fleet_topics if t and not any(t in c for c in covered if c)]
            logger.info("[KNOWLEDGE_FABRIC] Found %d knowledge gaps.", len(gaps))
            return gaps
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] find_knowledge_gaps error: %s", e)
            return [f"ERROR: {e}"]

    # ─── 6. Knowledge Freshness Summary ───────────────────────────────────────
    def get_freshness_report(self) -> Dict[str, Any]:
        """Return aggregated freshness statistics for the knowledge base."""
        if not self._conn:
            return {"status": "DEGRADED", "source": "database", "confidence": 0, "error": "db_not_connected"}
        try:
            with self._conn.cursor() as cur:
                cur.execute("""
                    SELECT status, COUNT(*) as total,
                           AVG(freshness_score) as avg_freshness,
                           MIN(last_validated) as oldest_validation
                    FROM knowledge_vectors
                    GROUP BY status
                """)
                rows = cur.fetchall()
                return {
                    "by_status": [
                        {"status": r[0], "total": r[1],
                         "avg_freshness": round(float(r[2] or 0), 3),
                         "oldest_validation": str(r[3])}
                        for r in rows
                    ]
                }
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] freshness report error: %s", e)
            return {"status": "DEGRADED", "source": "database", "confidence": 0, "error": str(e)}

    # ─── 7. Vendor Documentation Auto-Update ──────────────────────────────────
    def update_vendor_documentation(self, filepath: str = "local_knowledge_base.json") -> Dict[str, Any]:
        """
        Auto-update feature for Vendor Documentation.
        Reads a local knowledge base JSON and upserts into knowledge_vectors
        with status = 'VENDOR_DOC'.
        """
        if not self._conn:
            return {"status": "DEGRADED", "error": "db_not_connected"}
        
        if not os.path.exists(filepath):
            return {"status": "ERROR", "error": f"File {filepath} not found for auto-update"}
            
        try:
            with open(filepath, 'r') as f:
                vendor_docs = json.load(f)
                
            updated_count = 0
            with self._conn.cursor() as cur:
                for doc in vendor_docs.get("documents", []):
                    # Persist VENDOR_DOC record; compute/attach real vector embeddings in the RAG sync pipeline rather than fabricated zero vectors.
                    cur.execute("""
                        INSERT INTO knowledge_vectors (incident_id, title, symptoms, resolution, status, tags, freshness_score)
                        VALUES (%s, %s, %s, %s, 'VENDOR_DOC', %s, 1.0)
                        ON CONFLICT (incident_id) DO UPDATE SET 
                            title = EXCLUDED.title,
                            symptoms = EXCLUDED.symptoms,
                            resolution = EXCLUDED.resolution,
                            tags = EXCLUDED.tags,
                            freshness_score = 1.0,
                            last_validated = NOW()
                    """, (
                        doc.get("id", f"vendor_{updated_count}"),
                        doc.get("title", "Vendor Document"),
                        doc.get("content", ""),
                        doc.get("solution", ""),
                        doc.get("tags", [])
                    ))
                    updated_count += 1
            self._conn.commit()
            logger.info(f"[KNOWLEDGE_FABRIC] Successfully auto-updated {updated_count} vendor documents.")
            return {"status": "SUCCESS", "updated_count": updated_count}
        except Exception as e:
            logger.error(f"[KNOWLEDGE_FABRIC] Vendor documentation auto-update failed: {e}")
            try:
                self._conn.rollback()
            except:
                logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            return {"status": "ERROR", "error": str(e)}

    def record_sop_success(self, sop_id: str, sop_name: str = "") -> dict:
        """
        Record a successful SOP execution in sop_metadata for Learning Gate decay tracking.
        Updates total_success and last_success_timestamp.
        """
        if not self._conn:
            return {"status": "DEGRADED", "error": "db_not_connected"}
        try:
            with self._conn.cursor() as cur:
                cur.execute("""
                    INSERT INTO sop_metadata (sop_id, sop_name, initial_weight, total_success, total_failure, last_success_timestamp, created_at, updated_at)
                    VALUES (%s, %s, 1.0, 1, 0, NOW(), NOW(), NOW())
                    ON CONFLICT (sop_id) DO UPDATE SET
                        total_success = sop_metadata.total_success + 1,
                        last_success_timestamp = NOW(),
                        updated_at = NOW()
                    RETURNING sop_id, sop_name, initial_weight, total_success, total_failure, last_success_timestamp;
                """, (sop_id, sop_name))
                row = cur.fetchone()
                self._conn.commit()
                if row:
                    decayed = compute_sop_decay_weight(row[2], row[3], row[5])
                    logger.info("[LEARNING_GATE] SOP %s success recorded. Total_Success=%d, Decayed_Weight=%.4f", sop_id, row[3], decayed)
                    return {
                        "status": "success",
                        "sop_id": row[0],
                        "total_success": row[3],
                        "last_success_timestamp": str(row[5]),
                        "decayed_weight": decayed
                    }
        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] record_sop_success failed: %s", e)
            if self._conn:
                try:
                    self._conn.rollback()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            return {"status": "ERROR", "error": str(e)}
        return {"status": "ERROR", "error": "record_sop_success execution failed"}
