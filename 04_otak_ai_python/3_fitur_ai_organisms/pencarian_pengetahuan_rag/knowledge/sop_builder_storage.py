"""Storage, semver indexing, deduplication, and pgvector upsert mixin for KnowledgeAutoBuilder."""

from __future__ import annotations

import json
import logging
import os
import re
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple

from .sop_builder_templates import (
    _CANONICAL_DIR_NAME,
    _LEGACY_PREFIX,
    _MAX_HISTORY_ENTRIES,
    _SOP_VERSION_FILE,
    _compute_content_hash,
    _resolve_bash_command,
    render_canonical_sop_markdown,
)

logger = logging.getLogger("KNOWLEDGE_AUTO_BUILDER")


class KnowledgeStorageMixin:
    """Manages canonical SOP filesystem versioning, deduplication, and pgvector sync."""

    def _init_dedup(self):
        try:
            from knowledge.deduplication_engine import DeduplicationEngine
            return DeduplicationEngine()
        except Exception as e:
            logger.warning("[KnowledgeAutoBuilder] DeduplicationEngine not available: %s", e)
            return None

    # ─── Version Index ─────────────────────────────────────────────────────────
    def _load_version_index(self) -> Dict[str, Any]:
        if not os.path.exists(self._version_index_path):
            return {}
        try:
            with open(self._version_index_path, "r", encoding="utf-8") as f:
                return json.load(f)
        except Exception as e:
            logger.warning("[KnowledgeAutoBuilder] Failed to load version index: %s", e)
            return {}

    def _save_version_index(self) -> None:
        try:
            with open(self._version_index_path, "w", encoding="utf-8") as f:
                json.dump(self._version_index, f, indent=2, ensure_ascii=False)
        except Exception as e:
            logger.warning("[KnowledgeAutoBuilder] Failed to save version index: %s", e)

    def _bump_version(self, intent: str, new_hash: str, is_major_change: bool) -> str:
        """
        Bump semver:
          - MAJOR bump jika root_cause berubah signifikan (hash baru berbeda total)
          - MINOR bump jika hanya solusi yang diperbarui
        """
        existing = self._version_index.get(intent, {})
        old_version_str = existing.get("version", "0.0")
        old_hash = existing.get("hash", "")

        try:
            major, minor = [int(x) for x in old_version_str.split(".")]
        except Exception:
            major, minor = 0, 0

        if old_hash == new_hash:
            # Konten identik — tidak perlu update
            return old_version_str

        if is_major_change:
            major += 1
            minor = 0
        else:
            minor += 1

        new_version = f"{major}.{minor}"
        self._version_index[intent] = {
            "version": new_version,
            "hash": new_hash,
            "updated_at": datetime.now(timezone.utc).isoformat(),
        }
        self._save_version_index()
        return new_version

    # ─── Canonical SOP path ────────────────────────────────────────────────────
    def _canonical_sop_path(self, intent: str) -> str:
        """Canonical path: sop_canonical/SOP_CANONICAL_{INTENT}.md"""
        safe_intent = re.sub(r"[^A-Z0-9_]", "_", intent.upper())
        return os.path.join(self.canonical_dir, f"SOP_CANONICAL_{safe_intent}.md")

    # ─── Load existing incident history dari canonical SOP ────────────────────
    def _load_incident_history(self, canonical_path: str) -> List[str]:
        """Parse incident IDs yang sudah ada di header canonical SOP."""
        if not os.path.exists(canonical_path):
            return []
        history = []
        try:
            with open(canonical_path, "r", encoding="utf-8") as f:
                in_history = False
                for line in f:
                    if "## Incident History" in line:
                        in_history = True
                        continue
                    if in_history and line.startswith("## "):
                        break
                    if in_history and line.strip().startswith("- "):
                        history.append(line.strip()[2:].split(" ")[0])
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
        return history

    # ─── Real pgvector upsert ──────────────────────────────────────────────────
    def _upsert_to_pgvector(self, intent: str, root_cause: str,
                            solution: str, sop_id: str, version: str,
                            incident_id: str) -> str:
        """
        Upsert SOP ke knowledge_vectors table via knowledge_fabric.
        ON CONFLICT (incident_id) DO UPDATE — tidak membuat duplikat.
        """
        try:
            from knowledge.knowledge_fabric import get_knowledge_fabric

            # Coba dapatkan DB connection dari environment
            import os as _os
            try:
                import psycopg2
                conn = psycopg2.connect(
                    host=_os.environ.get("DB_HOST", "127.0.0.1"),
                    port=int(_os.environ.get("DB_PORT", "5432")),
                    dbname=_os.environ.get("DB_NAME", "osi_system"),
                    user=_os.environ.get("DB_USER", "postgres"),
                    password=_os.environ.get("DB_PASSWORD", ""),
                    connect_timeout=5,
                )
                fabric = get_knowledge_fabric(db_conn=conn)
            except Exception:
                fabric = get_knowledge_fabric()  # gunakan singleton yang ada

            # Upsert ke knowledge_vectors via raw SQL (ON CONFLICT DO UPDATE)
            if fabric._conn:
                try:
                    with fabric._conn.cursor() as cur:
                        cur.execute("""
                            INSERT INTO knowledge_vectors
                                (incident_id, title, symptoms, root_cause, resolution,
                                 tags, freshness_score, status)
                            VALUES (%s, %s, %s, %s, %s, %s, 1.0, 'GOLDEN')
                            ON CONFLICT (incident_id) DO UPDATE SET
                                resolution     = EXCLUDED.resolution,
                                freshness_score = 1.0,
                                last_validated  = NOW()
                        """, (
                            sop_id,
                            f"SOP: {intent} v{version}",
                            root_cause[:500],
                            root_cause[:1000],
                            solution[:1000],
                            [intent.lower(), "auto_sop", f"v{version}"],
                        ))
                        fabric._conn.commit()

                    # Record sop_metadata untuk Learning Gate
                    fabric.record_sop_success(sop_id=sop_id, sop_name=f"SOP_{intent}_v{version}")
                    logger.info("[KnowledgeAutoBuilder] Upserted %s v%s to pgvector.", intent, version)
                    return "UPSERTED_TO_PGVECTOR"
                except Exception as db_err:
                    logger.warning("[KnowledgeAutoBuilder] pgvector upsert failed: %s", db_err)
                    try:
                        fabric._conn.rollback()
                    except Exception:
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                    return f"PGVECTOR_ERROR: {db_err}"
            else:
                return "DB_NOT_CONNECTED"
        except Exception as e:
            logger.warning("[KnowledgeAutoBuilder] knowledge_fabric init failed: %s", e)
            return f"FABRIC_ERROR: {e}"


    def _append_incident_to_history(self, canonical_path: str, incident_id: str) -> None:
        """Tambahkan incident_id ke section Incident History tanpa menulis ulang seluruh file."""
        if not os.path.exists(canonical_path):
            return
        try:
            with open(canonical_path, "r", encoding="utf-8") as f:
                content = f.read()

            history_marker = "## 4. Incident History"
            if history_marker not in content or incident_id in content:
                return  # Sudah ada atau tidak ada section history

            # Append incident_id di bawah section header
            idx = content.index(history_marker)
            end_idx = content.find("\n---", idx + len(history_marker))
            if end_idx == -1:
                end_idx = len(content)

            new_entry = f"\n- {incident_id}"
            updated = content[:end_idx] + new_entry + content[end_idx:]

            with open(canonical_path, "w", encoding="utf-8") as f:
                f.write(updated)
        except Exception as e:
            logger.warning("[KnowledgeAutoBuilder] Failed to append incident history: %s", e)
