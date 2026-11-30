"""KNOWLEDGE AUTO-BUILDER ENGINE v2.0 (CLOSED-LOOP RAG EXPANSION) facade."""

from __future__ import annotations

import hashlib
import logging
import os
import re
import time
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional

from .sop_builder_storage import KnowledgeStorageMixin
from .sop_builder_templates import (
    _CANONICAL_DIR_NAME,
    _KNOWN_COMMANDS,
    _LEGACY_PREFIX,
    _MAX_HISTORY_ENTRIES,
    _SOP_VERSION_FILE,
    _compute_content_hash,
    _resolve_bash_command,
    render_canonical_sop_markdown,
)

logger = logging.getLogger("KNOWLEDGE_AUTO_BUILDER")


class KnowledgeAutoBuilder(KnowledgeStorageMixin):
    """Production SOP Auto-Builder Engine v2.0."""

    def __init__(self, output_dir: Optional[str] = None):
        if output_dir is None:
            from shared.runtime_paths import get_sops_dir
            output_dir = get_sops_dir()
        self.output_dir = os.path.abspath(output_dir)
        os.makedirs(self.output_dir, exist_ok=True)

        # Canonical SOPs disimpan di subfolder terpisah
        self.canonical_dir = os.path.join(self.output_dir, _CANONICAL_DIR_NAME)
        os.makedirs(self.canonical_dir, exist_ok=True)

        # Index file versi SOP: {"ACT_RESTART_SPOOLER": {"version": "1.3", "hash": "...", "updated_at": "..."}}
        self._version_index_path = os.path.join(self.canonical_dir, _SOP_VERSION_FILE)
        self._version_index: Dict[str, Any] = self._load_version_index()

        # Inisialisasi DeduplicationEngine
        self._dedup = self._init_dedup()

        logger.info("[KnowledgeAutoBuilder v2.0] Initialized. Canonical dir: %s", self.canonical_dir)


    def _build_markdown(
        self,
        intent: str,
        version: str,
        sop_id: str,
        device_id: str,
        root_cause: str,
        solution: str,
        bash_command: str,
        execution_time_ms: float,
        now_iso: str,
        history: List[Dict[str, str]],
        content_hash: str,
        previous_version: str = "",
    ) -> str:
        return render_canonical_sop_markdown(
            intent=intent,
            version=version,
            sop_id=sop_id,
            device_id=device_id,
            root_cause=root_cause,
            solution=solution,
            bash_command=bash_command,
            execution_time_ms=execution_time_ms,
            now_iso=now_iso,
            history=history,
            content_hash=content_hash,
            previous_version=previous_version,
        )

    def auto_build_sop_from_incident(self, incident_data: Dict[str, Any]) -> Dict[str, Any]:
        """
        Main entry point: Build/update canonical SOP dari resolved incident data.

        FIX-1: Canonical naming — satu file per intent type.
        FIX-2: DeduplicationEngine — skip jika konten identik.
        FIX-3: Versioning semver — bump MINOR/MAJOR sesuai perubahan.
        FIX-4: Real pgvector upsert melalui knowledge_fabric.
        FIX-5: Bash command valid dari PreApprovedActionCatalog.
        FIX-6: MTTR passthrough yang benar.

        Returns:
            dict dengan status, version, sop_id, filepath, action (CREATED/UPDATED/SKIPPED)
        """
        # ── Extract data ───────────────────────────────────────────────────────
        incident_id      = incident_data.get("incident_id", f"INC-{int(time.time())}")
        intent           = incident_data.get("intent", "UNKNOWN_INCIDENT").upper().strip()
        device_id        = incident_data.get("device_id", "GLOBAL_SYSTEM")
        root_cause       = incident_data.get("root_cause", "Root cause dianalisa otomatis oleh AI NOC.")
        solution         = incident_data.get("solution", "Prosedur remediation dieksekusi sesuai SOP.")
        execution_time_ms = float(incident_data.get("execution_time_ms", 0.0))  # FIX-6: passthrough benar
        operator_approved = bool(incident_data.get("operator_approved", True))

        # ── FIX-5: Resolve bash command yang valid ─────────────────────────────
        bash_command = _resolve_bash_command(intent, solution)

        # ── FIX-2: Hitung content hash untuk deduplication ────────────────────
        content_hash = _compute_content_hash(intent, root_cause, solution)

        # ── Cek apakah konten identik (DeduplicationEngine equivalent) ────────
        existing_version_info = self._version_index.get(intent, {})
        if existing_version_info.get("hash") == content_hash:
            canonical_path = self._canonical_sop_path(intent)
            sop_id = f"SOP-{intent[:20]}-{content_hash[:8]}"
            logger.info(
                "[KnowledgeAutoBuilder] SKIP — SOP %s identik (hash=%s), tidak perlu update.",
                intent, content_hash[:12]
            )
            # Tambahkan incident_id ke history meski konten sama
            self._append_incident_to_history(canonical_path, incident_id)
            return {
                "status": "SUCCESS",
                "action": "SKIPPED_DUPLICATE",
                "incident_id": incident_id,
                "intent": intent,
                "sop_id": sop_id,
                "version": existing_version_info.get("version", "1.0"),
                "sop_filepath": canonical_path,
                "content_hash": content_hash,
                "rag_upsert_status": "SKIPPED_NO_CHANGE",
                "message": "Konten SOP identik. History incident diperbarui tanpa membuat file baru.",
            }

        # ── FIX-3: Versioning — tentukan MAJOR vs MINOR bump ──────────────────
        old_hash = existing_version_info.get("hash", "")
        # MAJOR jika root_cause berubah signifikan (hash root_cause berbeda)
        old_root_hash = existing_version_info.get("root_cause_hash", "")
        new_root_hash = hashlib.sha256(root_cause.lower().strip().encode()).hexdigest()
        is_major = (old_root_hash != "" and old_root_hash != new_root_hash)

        version = self._bump_version(intent, content_hash, is_major_change=is_major)

        # Update root_cause_hash di index
        if intent in self._version_index:
            self._version_index[intent]["root_cause_hash"] = new_root_hash
        else:
            self._version_index[intent] = {
                "version": version,
                "hash": content_hash,
                "root_cause_hash": new_root_hash,
                "updated_at": datetime.now(timezone.utc).isoformat(),
            }
        self._save_version_index()

        # ── FIX-1: Canonical SOP path (bukan timestamp-based) ─────────────────
        canonical_path = self._canonical_sop_path(intent)
        sop_id = f"SOP-{intent[:20]}-{content_hash[:8]}"

        # Load existing incident history
        incident_history = self._load_incident_history(canonical_path)

        # ── Build markdown content ─────────────────────────────────────────────
        markdown_content = self._build_markdown(
            intent=intent,
            version=version,
            sop_id=sop_id,
            device_id=device_id,
            root_cause=root_cause,
            solution=solution,
            bash_command=bash_command,
            execution_time_ms=execution_time_ms,
            operator_approved=operator_approved,
            incident_history=incident_history,
            incident_id=incident_id,
            content_hash=content_hash,
        )

        # ── Write canonical file ───────────────────────────────────────────────
        action = "UPDATED" if os.path.exists(canonical_path) else "CREATED"
        try:
            with open(canonical_path, "w", encoding="utf-8") as f:
                f.write(markdown_content)
            logger.info(
                "[KnowledgeAutoBuilder] SOP %s — %s v%s → %s",
                action, intent, version, canonical_path
            )
        except Exception as write_err:
            logger.error("[KnowledgeAutoBuilder] Failed to write canonical SOP: %s", write_err)
            return {"status": "ERROR", "message": str(write_err)}

        # ── FIX-4: Real pgvector upsert ────────────────────────────────────────
        rag_status = self._upsert_to_pgvector(
            intent=intent,
            root_cause=root_cause,
            solution=solution,
            sop_id=sop_id,
            version=version,
            incident_id=incident_id,
        )

        return {
            "status": "SUCCESS",
            "action": action,
            "incident_id": incident_id,
            "intent": intent,
            "sop_id": sop_id,
            "version": version,
            "sop_filepath": canonical_path,
            "content_hash": content_hash,
            "bash_command": bash_command,
            "execution_time_ms": execution_time_ms,
            "rag_upsert_status": rag_status,
        }


    def migrate_legacy_files(self, dry_run: bool = False) -> Dict[str, Any]:
        """
        MIGRASI: Konsolidasikan file legacy (sop_auto_{intent}_{incident_id}.md)
        menjadi canonical SOPs.

        Args:
            dry_run: Jika True, hanya cetak rencana tanpa eksekusi.

        Returns:
            dict dengan count legacy, merged, skipped.
        """
        legacy_files = [
            f for f in os.listdir(self.output_dir)
            if f.startswith(_LEGACY_PREFIX) and f.endswith(".md")
               and os.path.isfile(os.path.join(self.output_dir, f))
        ]

        merged = 0
        skipped = 0
        errors = 0

        logger.info("[KnowledgeAutoBuilder] Migrating %d legacy SOP files...", len(legacy_files))

        for filename in legacy_files:
            filepath = os.path.join(self.output_dir, filename)
            try:
                # Extract intent dari filename: sop_auto_act_restart_spooler_inc-resolved-...
                # → "ACT_RESTART_SPOOLER"
                parts = filename.replace(_LEGACY_PREFIX, "").replace(".md", "").split("_inc-")
                intent_raw = parts[0].upper()  # e.g. "ACT_RESTART_SPOOLER"

                canonical_path = self._canonical_sop_path(intent_raw)

                # Jika canonical sudah ada, cukup tambah ke history dan hapus legacy
                if os.path.exists(canonical_path):
                    incident_part = parts[1] if len(parts) > 1 else "MIGRATED"
                    if not dry_run:
                        self._append_incident_to_history(canonical_path, f"MIGRATED-{incident_part}")
                        os.remove(filepath)
                    skipped += 1
                else:
                    # Canonical belum ada — buat dari file legacy ini
                    with open(filepath, "r", encoding="utf-8") as f:
                        content = f.read()

                    # Extract fields dari legacy markdown
                    root_cause = "Migrated from legacy SOP file."
                    solution = "See canonical SOP for updated procedure."
                    incident_id = f"MIGRATED-{int(time.time())}"

                    if not dry_run:
                        result = self.auto_build_sop_from_incident({
                            "incident_id": incident_id,
                            "intent": intent_raw,
                            "root_cause": root_cause,
                            "solution": solution,
                        })
                        if result.get("status") == "SUCCESS":
                            os.remove(filepath)
                            merged += 1
                        else:
                            errors += 1
                    else:
                        merged += 1

            except Exception as e:
                logger.warning("[KnowledgeAutoBuilder] Migration error for %s: %s", filename, e)
                errors += 1

        logger.info(
            "[KnowledgeAutoBuilder] Migration %s — merged=%d skipped=%d errors=%d",
            "DRY-RUN" if dry_run else "DONE", merged, skipped, errors
        )
        return {
            "status": "SUCCESS",
            "mode": "dry_run" if dry_run else "executed",
            "legacy_total": len(legacy_files),
            "merged": merged,
            "skipped_duplicate": skipped,
            "errors": errors,
        }

    def get_canonical_sop_index(self) -> List[Dict[str, Any]]:
        """Return list canonical SOPs dengan versi dan metadata."""
        result = []
        for intent, meta in self._version_index.items():
            path = self._canonical_sop_path(intent)
            result.append({
                "intent": intent,
                "version": meta.get("version", "?"),
                "updated_at": meta.get("updated_at", "?"),
                "file_exists": os.path.exists(path),
                "filepath": path,
            })
        return sorted(result, key=lambda x: x["intent"])
