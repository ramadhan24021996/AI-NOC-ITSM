"""
SERVER.jarvis.knowledge.sop_vault_reader — JARVIS SOP Vault Reader
====================================================================
Production module untuk JARVIS membaca dan mencari Canonical SOP via suara.

Fitur:
  ✅ READ_SOP     — Bacakan isi SOP canonical untuk intent tertentu
  ✅ SEARCH_SOP   — Cari SOP berdasarkan kata kunci bebas
  ✅ GET_SOPS     — Daftar semua canonical SOP yang aktif
  ✅ Voice-optimized summary — Output singkat ≤120 kata untuk TTS
  ✅ Vault Sync   — Sinkronisasi antara canonical dir, obsidian_vault, docs/SOP_VAULT

Contoh perintah yang didukung:
  "Jarvis, bacakan SOP restart spooler"
  "Jarvis, cari SOP untuk DNS flush"
  "Jarvis, daftar semua SOP aktif"
  "Jarvis, tampilkan SOP printer"
  "Jarvis, cara penanganan spooler"
"""
from __future__ import annotations

import glob
import logging
import os
import re
import shutil
import time
from datetime import datetime, timezone
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger("jarvis.knowledge.sop_vault_reader")

from .sop_vault_mappings import (
    _CANONICAL_DIR,
    _DOCS_VAULT_DIR,
    _INTENT_FRIENDLY_NAME,
    _KEYWORD_INTENT_MAP,
    _OBSIDIAN_DIR,
    _PROJECT_ROOT,
    _SERVER_DIR,
    _THIS_DIR,
    SOPVaultSyncMixin,
)


class SOPVaultReader(SOPVaultSyncMixin):
    """
    Production SOP Vault Reader untuk JARVIS Voice Commands.
    Membaca dari canonical SOP directory dan menghasilkan respons voice-friendly.
    """

    def __init__(self) -> None:
        os.makedirs(_CANONICAL_DIR, exist_ok=True)
        os.makedirs(_OBSIDIAN_DIR, exist_ok=True)

    # ─── Helper: baca canonical SOP file ──────────────────────────────────────
    def _read_canonical(self, intent: str) -> Optional[str]:
        """Baca isi file canonical SOP untuk intent tertentu."""
        safe = re.sub(r"[^A-Z0-9_]", "_", intent.upper())
        path = os.path.join(_CANONICAL_DIR, f"SOP_CANONICAL_{safe}.md")
        if not os.path.exists(path):
            return None
        try:
            with open(path, "r", encoding="utf-8") as f:
                return f.read()
        except Exception as e:
            logger.warning("[SOPVaultReader] Cannot read %s: %s", path, e)
            return None

    def _extract_voice_summary(self, content: str, intent: str) -> str:
        """
        Ekstrak ringkasan SOP yang optimal untuk TTS (≤ 120 kata).
        Mengambil Root Cause, Resolution Strategy, dan Bash Command.
        """
        lines = content.splitlines()
        root_cause = ""
        solution = ""
        bash_cmd = ""
        version = "?"
        in_bash = False

        for line in lines:
            line_s = line.strip()
            if line_s.startswith("sop_version:"):
                version = line_s.split(":", 1)[-1].strip()
            elif "Root Cause Analysis:" in line_s:
                root_cause = re.sub(r"\*+", "", line_s.split(":", 1)[-1]).strip()
            elif "Resolution Strategy:" in line_s:
                solution = re.sub(r"\*+", "", line_s.split(":", 1)[-1]).strip()
            elif line_s.startswith("```bash") or line_s == "```bash":
                in_bash = True
            elif in_bash and line_s.startswith("```"):
                in_bash = False
            elif in_bash and line_s and not line_s.startswith("#"):
                bash_cmd = line_s
                in_bash = False

        friendly_name = _INTENT_FRIENDLY_NAME.get(intent, intent.replace("_", " ").title())
        cmd_str = f"\n\nPerintah eksekusi: {bash_cmd}" if bash_cmd else ""

        summary = (
            f"📋 SOP {friendly_name} versi {version}.\n\n"
            f"Penyebab: {root_cause or 'Dianalisa otomatis oleh AI NOC.'}\n\n"
            f"Solusi: {solution or 'Ikuti prosedur remediasi standar.'}"
            f"{cmd_str}"
        )
        return summary

    # ─── Fuzzy intent match dari teks bebas ───────────────────────────────────
    def _resolve_intent_from_query(self, query: str) -> Optional[str]:
        """
        Cari intent yang paling relevan dari query teks bebas.
        Contoh: "restart printer spooler" → "ACT_RESTART_SPOOLER"
        """
        query_lower = query.lower()

        # 1. Langsung match dari keyword map (longest match first)
        for kw in sorted(_KEYWORD_INTENT_MAP.keys(), key=len, reverse=True):
            if kw in query_lower:
                return _KEYWORD_INTENT_MAP[kw]

        # 2. Cari dari nama file canonical yang tersedia
        if os.path.isdir(_CANONICAL_DIR):
            for fname in os.listdir(_CANONICAL_DIR):
                if not fname.endswith(".md") or not fname.startswith("SOP_CANONICAL_"):
                    continue
                intent = fname.replace("SOP_CANONICAL_", "").replace(".md", "")
                intent_words = intent.lower().replace("_", " ")
                if any(word in query_lower for word in intent_words.split() if len(word) > 3):
                    return intent

        return None

    # ─── PUBLIC APIs ──────────────────────────────────────────────────────────

    def read_sop(self, query: str) -> str:
        """
        READ_SOP: Bacakan isi SOP canonical berdasarkan query.

        Contoh: "bacakan SOP restart spooler"
        """
        intent = self._resolve_intent_from_query(query)
        if not intent:
            available = self.list_sops_brief()
            return (
                f"❌ Tidak menemukan SOP untuk '{query}'.\n\n"
                f"SOP yang tersedia:\n{available}\n\n"
                "Coba: 'Jarvis, cari SOP DNS' atau 'Jarvis, daftar SOP aktif'"
            )

        content = self._read_canonical(intent)
        if not content:
            return (
                f"⚠️ SOP untuk '{intent}' ditemukan di index tapi file belum ada.\n"
                "Sistem akan membuat SOP saat insiden berikutnya diselesaikan."
            )

        summary = self._extract_voice_summary(content, intent)
        logger.info("[SOPVaultReader] READ_SOP: %s", intent)
        return summary

    def search_sop(self, query: str) -> str:
        """
        SEARCH_SOP: Cari SOP berdasarkan kata kunci, tampilkan daftar yang relevan.

        Contoh: "cari SOP untuk printer"
        """
        query_lower = query.lower()
        results: List[Tuple[str, str, str]] = []  # (intent, friendly_name, version)

        if os.path.isdir(_CANONICAL_DIR):
            for fname in sorted(os.listdir(_CANONICAL_DIR)):
                if not fname.endswith(".md") or not fname.startswith("SOP_CANONICAL_"):
                    continue
                intent = fname.replace("SOP_CANONICAL_", "").replace(".md", "")
                intent_words = intent.lower().replace("_", " ")

                # Match jika query ada di intent words atau friendly name
                friendly = _INTENT_FRIENDLY_NAME.get(intent, intent_words.title())
                if (query_lower in intent_words or
                    query_lower in friendly.lower() or
                    any(w in intent_words for w in query_lower.split() if len(w) > 3)):

                    # Extract version dari content
                    content = self._read_canonical(intent) or ""
                    version = "?"
                    for line in content.splitlines():
                        if line.strip().startswith("sop_version:"):
                            version = line.strip().split(":", 1)[-1].strip()
                            break

                    results.append((intent, friendly, version))

        if not results:
            return (
                f"🔍 Tidak ada SOP yang cocok untuk '{query}'.\n\n"
                f"Gunakan: 'Jarvis, daftar SOP aktif' untuk melihat semua SOP."
            )

        lines = [f"🔍 Hasil pencarian SOP untuk '{query}' ({len(results)} ditemukan):\n"]
        for intent, friendly, version in results[:5]:
            lines.append(f"  • {friendly} (v{version}) — '{intent}'")

        if len(results) > 5:
            lines.append(f"  ... dan {len(results) - 5} SOP lainnya.")

        lines.append("\n💡 Tip: 'Jarvis, bacakan SOP [nama]' untuk detail lengkap.")
        logger.info("[SOPVaultReader] SEARCH_SOP: '%s' → %d results", query, len(results))
        return "\n".join(lines)

    def get_all_sops(self) -> str:
        """
        GET_SOPS: Daftar semua canonical SOP aktif dengan versi.
        """
        sops: List[Tuple[str, str, str, int]] = []  # (intent, friendly, version, size)

        if os.path.isdir(_CANONICAL_DIR):
            for fname in sorted(os.listdir(_CANONICAL_DIR)):
                if not fname.endswith(".md") or not fname.startswith("SOP_CANONICAL_"):
                    continue
                intent = fname.replace("SOP_CANONICAL_", "").replace(".md", "")
                fpath = os.path.join(_CANONICAL_DIR, fname)
                fsize = os.path.getsize(fpath)
                friendly = _INTENT_FRIENDLY_NAME.get(intent, intent.replace("_", " ").title())

                content = self._read_canonical(intent) or ""
                version = "?"
                for line in content.splitlines():
                    if line.strip().startswith("sop_version:"):
                        version = line.strip().split(":", 1)[-1].strip()
                        break
                sops.append((intent, friendly, version, fsize))

        if not sops:
            return (
                "📭 Belum ada canonical SOP tersimpan.\n"
                "SOP akan dibuat otomatis saat incident pertama diselesaikan."
            )

        lines = [f"📚 Canonical SOP Vault — {len(sops)} SOP aktif:\n"]
        for i, (intent, friendly, version, size) in enumerate(sops, 1):
            lines.append(f"  {i:2}. [{version}] {friendly}")

        lines.append(f"\n✅ Total: {len(sops)} SOP | Lokasi: sop_canonical/")
        lines.append("💡 'Jarvis, bacakan SOP [nama]' untuk detail prosedur.")
        logger.info("[SOPVaultReader] GET_SOPS: %d SOPs listed", len(sops))
        return "\n".join(lines)

    def get_handling_procedure(self, query: str) -> str:
        """
        GET_HANDLING_PROCEDURE: Cara penanganan untuk insiden tertentu.
        Alias untuk read_sop dengan framing berbeda.
        """
        intent = self._resolve_intent_from_query(query)
        if not intent:
            return self.search_sop(query)

        content = self._read_canonical(intent)
        if not content:
            return f"⚠️ Belum ada prosedur tercatat untuk '{query}'."

        summary = self._extract_voice_summary(content, intent)
        friendly = _INTENT_FRIENDLY_NAME.get(intent, intent)
        return f"🔧 Prosedur penanganan untuk {friendly}:\n\n{summary}"
