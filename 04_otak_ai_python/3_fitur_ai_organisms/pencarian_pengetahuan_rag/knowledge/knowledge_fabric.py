"""
Enterprise AI OS — OSI Cognitive Framework: Framework 2
Layer-aware Knowledge Fabric

Single access point untuk semua graph pengetahuan dengan multi-signal ranking:
  - Semantic Similarity  (0.45) — pgvector cosine distance
  - Layer Match          (0.20) — OSI layer alignment dari LayerProfile
  - Device Match         (0.10) — device/hostname match
  - Vendor Match         (0.10) — vendor/os_version match
  - Freshness            (0.10) — freshness_score dari database
  - Success Rate         (0.05) — success_count / (success_count + failure_count)

Schema verified against production DB:
  knowledge_vectors: incident_id(text PK), title, symptoms, root_cause, resolution,
                     embedding, tags(array), status, freshness_score, usage_count,
                     success_count, failure_count, last_validated, source_doc,
                     layer_primary(int?), layer_related(int[]?)
"""

import json
import logging
import os
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

logger = logging.getLogger("KNOWLEDGE_FABRIC")

# ─── Ranking weights ──────────────────────────────────────────────────────────
WEIGHT_SEMANTIC  = 0.45
WEIGHT_LAYER     = 0.20
WEIGHT_DEVICE    = 0.10
WEIGHT_VENDOR    = 0.10
WEIGHT_FRESHNESS = 0.10
WEIGHT_SUCCESS   = 0.05


from .knowledge_fabric_ops_mixin import KnowledgeFabricOpsMixin, compute_sop_decay_weight


class KnowledgeFabric(KnowledgeFabricOpsMixin):
    """
    Unified abstraction layer over all Knowledge Domains.
    All callers use this class — no direct DB access needed.
    """

    def __init__(self, db_conn=None):
        self._conn = db_conn

    # ─── 1. Multi-Signal Ranked Knowledge Query ───────────────────────────────
    def query_knowledge(
        self,
        topic: str,
        embedding: Optional[list] = None,
        limit: int = 5,
        layer_profile: Optional[Dict] = None,    # LayerProfile.to_dict()
        device_name: Optional[str] = None,
        vendor: Optional[str] = None,
    ) -> List[Dict]:
        """
        Multi-signal ranked semantic search across knowledge_vectors (GOLDEN only).

        Ranking formula:
          FinalScore = 0.45*Semantic + 0.20*LayerMatch + 0.10*DeviceMatch
                     + 0.10*VendorMatch + 0.10*Freshness + 0.05*SuccessRate
        """
        if not self._conn:
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": "db_not_connected"}]

        # Extract layer info from profile
        primary_layer    = layer_profile.get("primary_layer") if layer_profile else None
        secondary_layers = layer_profile.get("secondary_layers", []) if layer_profile else []

        try:
            with self._conn.cursor() as cur:
                if embedding and any(v != 0.0 for v in embedding):
                    vec_str = "[" + ",".join(str(v) for v in embedding) + "]"
                    cur.execute("""
                        SELECT incident_id, title, symptoms, root_cause, resolution,
                               tags, freshness_score, success_count, failure_count,
                               1 - (embedding <=> %s::vector) AS semantic_score
                        FROM knowledge_vectors
                        WHERE status = 'GOLDEN'
                        ORDER BY embedding <=> %s::vector
                        LIMIT %s
                    """, (vec_str, vec_str, limit * 4))   # over-fetch for re-ranking
                else:
                    cur.execute("""
                        SELECT incident_id, title, symptoms, root_cause, resolution,
                               tags, freshness_score, success_count, failure_count,
                               1.0 AS semantic_score
                        FROM knowledge_vectors
                        WHERE status = 'GOLDEN'
                          AND (title ILIKE %s OR symptoms ILIKE %s)
                        ORDER BY freshness_score DESC
                        LIMIT %s
                    """, (f"%{topic}%", f"%{topic}%", limit * 4))

                rows = cur.fetchall()

            # ── Re-rank with multi-signal scoring ────────────────────────────
            results = []
            for r in rows:
                incident_id  = r[0]
                title        = r[1] or ""
                symptoms     = r[2] or ""
                root_cause   = r[3] or ""
                resolution   = r[4] or ""
                tags         = r[5] or []
                freshness    = float(r[6] or 0.5)
                success_c    = int(r[7] or 0)
                failure_c    = int(r[8] or 0)
                semantic     = float(r[9] or 0.0)

                # Layer Match Score
                layer_score = 0.0
                if primary_layer is not None and tags:
                    tag_str = " ".join(str(t) for t in tags).upper()
                    if f"L{primary_layer}_" in tag_str:
                        layer_score = 1.0
                    elif any(f"L{sl}_" in tag_str for sl in secondary_layers):
                        layer_score = 0.5

                # Device Match Score
                device_score = 0.0
                if device_name:
                    dn_lower = device_name.lower()
                    if dn_lower in title.lower() or dn_lower in symptoms.lower():
                        device_score = 1.0

                # Vendor Match Score
                vendor_score = 0.0
                if vendor:
                    v_lower = vendor.lower()
                    if v_lower in symptoms.lower() or v_lower in root_cause.lower():
                        vendor_score = 1.0

                # Success Rate Score
                total_uses = success_c + failure_c
                success_rate = success_c / total_uses if total_uses > 0 else 0.5

                # Learning Gate SOP Decay Weight lookup
                decay_weight = 1.0
                try:
                    with self._conn.cursor() as sop_cur:
                        sop_cur.execute(
                            "SELECT initial_weight, total_success, last_success_timestamp FROM sop_metadata WHERE sop_id = %s LIMIT 1",
                            (str(incident_id),)
                        )
                        sop_meta = sop_cur.fetchone()
                        if sop_meta:
                            decay_weight = compute_sop_decay_weight(sop_meta[0], sop_meta[1], sop_meta[2])
                except Exception as meta_err:
                    logger.debug("[KNOWLEDGE_FABRIC] sop_metadata lookup skipped: %s", meta_err)

                # Final weighted score multiplied by Learning Gate decay weight
                final_score = (
                    WEIGHT_SEMANTIC  * semantic  +
                    WEIGHT_LAYER     * layer_score +
                    WEIGHT_DEVICE    * device_score +
                    WEIGHT_VENDOR    * vendor_score +
                    WEIGHT_FRESHNESS * freshness  +
                    WEIGHT_SUCCESS   * success_rate
                ) * decay_weight

                results.append({
                    "id":           incident_id,
                    "title":        title,
                    "content":      symptoms,     # backward compat alias
                    "symptoms":     symptoms,
                    "root_cause":   root_cause,
                    "resolution":   resolution,
                    "tags":         tags,
                    "freshness":    freshness,
                    "decay_weight": round(decay_weight, 4),
                    "similarity":   semantic,
                    "layer_score":  layer_score,
                    "final_score":  round(final_score, 4),
                    "signal_breakdown": {
                        "semantic":     round(semantic, 3),
                        "layer":        round(layer_score, 3),
                        "device":       round(device_score, 3),
                        "vendor":       round(vendor_score, 3),
                        "freshness":    round(freshness, 3),
                        "success":      round(success_rate, 3),
                        "decay_weight": round(decay_weight, 3),
                    }
                })

            # Sort by final_score descending, return top limit
            results.sort(key=lambda x: -x["final_score"])
            ranked_results = self.rerank_contextual_candidates(topic, results)
            return ranked_results[:limit]

        except Exception as e:
            logger.error("[KNOWLEDGE_FABRIC] query_knowledge error: %s", e)
            try:
                self._conn.rollback()
            except Exception:
                logging.getLogger(__name__).debug('_ = None suppressed')
            return [{"status": "DEGRADED", "source": "database", "confidence": 0, "error": f"query_knowledge: {e}"}]


_knowledge_fabric_instance: Optional[KnowledgeFabric] = None


def get_knowledge_fabric(db_conn=None) -> KnowledgeFabric:
    global _knowledge_fabric_instance
    if _knowledge_fabric_instance is None:
        _knowledge_fabric_instance = KnowledgeFabric(db_conn=db_conn)
    return _knowledge_fabric_instance
