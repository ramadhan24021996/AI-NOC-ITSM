"""Canonical SOP intent mappings and vault sync/status mixin."""

from __future__ import annotations

import glob
import logging
import os
import shutil
import time
from datetime import datetime, timezone
from typing import Any, Dict

from shared.runtime_paths import get_repo_root, get_sops_dir

logger = logging.getLogger("jarvis.knowledge.sop_vault_reader")

_PROJECT_ROOT   = get_repo_root()
_CANONICAL_DIR  = os.path.join(get_sops_dir(), "sop_canonical")
_OBSIDIAN_DIR   = os.path.join(_PROJECT_ROOT, "08_dokumentasi_dan_sop", "daftar_sop_resmi", "obsidian_vault", "sops")
_DOCS_VAULT_DIR = os.path.join(_PROJECT_ROOT, "08_dokumentasi_dan_sop", "daftar_sop_resmi", "SOP_VAULT")


_INTENT_FRIENDLY_NAME: Dict[str, str] = {
    "ACT_RESTART_SPOOLER":          "Restart Windows Print Spooler",
    "ACT_RESTART_PRINTER_SERVICE":  "Restart Printer Service",
    "ACT_CLEAR_PRINT_QUEUE":        "Bersihkan Antrian Cetak",
    "ACT_CLEAR_QUEUE":              "Bersihkan Antrian",
    "ACT_CLEAR_CACHE":              "Bersihkan Cache",
    "ACT_FLUSH_DNS":                "Flush DNS Cache",
    "ACT_ENABLE_PORT":              "Aktifkan Port Jaringan",
    "ACT_RESTART_SERVICE":          "Restart Service",
    "ACT_TRIGGER_OTA":              "Trigger OTA Update",
    "ACT_RUN_SANDBOX_TEST":         "Jalankan Sandbox Test",
    "ACT_TRIGGER_N8N_WORKFLOW":     "Trigger n8n Workflow",
    "ACT_N8N_VAULT_SYNC":           "Sinkronisasi Vault via n8n",
    "ACT_N8N_PUBLISH_POSTMORTEM":   "Publish Postmortem via n8n",
    "ACT_IMPORT_KNOWLEDGE":         "Import Knowledge Base",
    "ACT_REGISTER_DEVICE":          "Daftarkan Device Baru",
    "ACT_REANALYZE_RCA":            "Analisa Ulang Root Cause",
    "ACT_CREATE_SOP":               "Buat SOP Baru",
    "ACT_EXECUTE_SOP":              "Eksekusi SOP",
    "PRINTER_SPOOLER_STALLED":      "Printer Spooler Macet",
    "PRINT_SPOOLER_STALL":          "Print Spooler Stall",
}

# Keyword ke intent mapping untuk pencarian bebas
_KEYWORD_INTENT_MAP: Dict[str, str] = {
    "spooler":        "ACT_RESTART_SPOOLER",
    "print spooler":  "ACT_RESTART_SPOOLER",
    "restart spooler":"ACT_RESTART_SPOOLER",
    "printer service":"ACT_RESTART_PRINTER_SERVICE",
    "antrian cetak":  "ACT_CLEAR_PRINT_QUEUE",
    "print queue":    "ACT_CLEAR_PRINT_QUEUE",
    "queue":          "ACT_CLEAR_QUEUE",
    "antrian":        "ACT_CLEAR_QUEUE",
    "cache":          "ACT_CLEAR_CACHE",
    "dns":            "ACT_FLUSH_DNS",
    "flush dns":      "ACT_FLUSH_DNS",
    "port":           "ACT_ENABLE_PORT",
    "service":        "ACT_RESTART_SERVICE",
    "ota":            "ACT_TRIGGER_OTA",
    "firmware":       "ACT_TRIGGER_OTA",
    "sandbox":        "ACT_RUN_SANDBOX_TEST",
    "n8n":            "ACT_TRIGGER_N8N_WORKFLOW",
    "vault sync":     "ACT_N8N_VAULT_SYNC",
    "postmortem":     "ACT_N8N_PUBLISH_POSTMORTEM",
    "knowledge":      "ACT_IMPORT_KNOWLEDGE",
    "device":         "ACT_REGISTER_DEVICE",
    "rca":            "ACT_REANALYZE_RCA",
}


class SOPVaultSyncMixin:
    """Provides cross-location canonical vault synchronization and status reporting."""

    def sync_vault_locations(self) -> Dict[str, Any]:
        """
        VAULT SYNC: Sinkronisasi canonical SOPs ke:
          1. DOCUMENTATION/obsidian_vault/sops/
          2. docs/SOP_VAULT/{INTENT}/SOP.md

        Memastikan single source of truth (canonical) menjadi master.
        """
        synced = 0
        errors = 0
        synced_files: List[str] = []

        if not os.path.isdir(_CANONICAL_DIR):
            return {"status": "ERROR", "message": "Canonical dir tidak ditemukan"}

        for fname in os.listdir(_CANONICAL_DIR):
            if not fname.endswith(".md") or not fname.startswith("SOP_CANONICAL_"):
                continue
            if fname == ".sop_versions.json":
                continue

            src = os.path.join(_CANONICAL_DIR, fname)
            intent = fname.replace("SOP_CANONICAL_", "").replace(".md", "")
            friendly_fname = f"SOP_{intent}.md"

            try:
                # Sync ke obsidian_vault/sops/
                os.makedirs(_OBSIDIAN_DIR, exist_ok=True)
                dst_obsidian = os.path.join(_OBSIDIAN_DIR, friendly_fname)
                shutil.copy2(src, dst_obsidian)

                # Sync ke docs/SOP_VAULT/{INTENT}/SOP.md
                vault_intent_dir = os.path.join(_DOCS_VAULT_DIR, intent)
                os.makedirs(vault_intent_dir, exist_ok=True)
                dst_vault = os.path.join(vault_intent_dir, "SOP.md")
                shutil.copy2(src, dst_vault)

                synced += 1
                synced_files.append(intent)
            except Exception as e:
                logger.warning("[SOPVaultReader] Sync error for %s: %s", intent, e)
                errors += 1

        logger.info("[SOPVaultReader] Vault sync: %d synced, %d errors", synced, errors)
        return {
            "status": "SUCCESS",
            "synced": synced,
            "errors": errors,
            "synced_intents": synced_files,
            "locations": [_CANONICAL_DIR, _OBSIDIAN_DIR, _DOCS_VAULT_DIR],
            "timestamp": datetime.now(timezone.utc).isoformat(),
        }

    def get_vault_status(self) -> str:
        """Ringkasan status vault untuk semua 3 lokasi."""
        canonical_count = len([
            f for f in os.listdir(_CANONICAL_DIR)
            if f.endswith(".md") and f.startswith("SOP_CANONICAL_")
        ]) if os.path.isdir(_CANONICAL_DIR) else 0

        obsidian_count = len([
            f for f in os.listdir(_OBSIDIAN_DIR)
            if f.endswith(".md")
        ]) if os.path.isdir(_OBSIDIAN_DIR) else 0

        vault_count = len([
            d for d in os.listdir(_DOCS_VAULT_DIR)
            if os.path.isdir(os.path.join(_DOCS_VAULT_DIR, d))
        ]) if os.path.isdir(_DOCS_VAULT_DIR) else 0

        in_sync = (canonical_count == obsidian_count == vault_count)
        status_emoji = "✅" if in_sync else "⚠️"

        return (
            f"{status_emoji} SOP Vault Status:\n"
            f"  Canonical  : {canonical_count} SOPs (source of truth)\n"
            f"  Obsidian   : {obsidian_count} SOPs\n"
            f"  docs/VAULT : {vault_count} SOPs\n"
            f"{'  ✅ Semua tersinkronisasi' if in_sync else '  ⚠️ Perlu sync — jalankan: sync vault'}"
        )
