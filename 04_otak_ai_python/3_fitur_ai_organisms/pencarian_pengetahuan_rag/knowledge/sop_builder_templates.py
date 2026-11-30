"""Command catalog lookup, content hashing, and Markdown rendering for SOP Auto-Builder."""

from __future__ import annotations

import hashlib
import logging
import re
from typing import Dict

logger = logging.getLogger("KNOWLEDGE_AUTO_BUILDER")


# ─── Constants ────────────────────────────────────────────────────────────────
_CANONICAL_DIR_NAME   = "sop_canonical"        # subfolder untuk canonical SOPs
_MAX_HISTORY_ENTRIES  = 10                      # maks incident history per SOP
_SOP_VERSION_FILE     = ".sop_versions.json"   # index file versi per intent
_LEGACY_PREFIX        = "sop_auto_"            # prefix file lama (untuk migrasi)


# ─── Bash Command Lookup (dari PreApprovedActionCatalog) ──────────────────────
_KNOWN_COMMANDS: Dict[str, str] = {
    "ACT_RESTART_SPOOLER":          "net stop spooler && net start spooler",
    "ACT_RESTART_PRINTER_SERVICE":  "net stop spooler && net start spooler",
    "ACT_CLEAR_PRINT_QUEUE":        'Stop-Service Spooler -Force; Remove-Item "$env:SystemRoot\\System32\\spool\\PRINTERS\\*" -Recurse -Force; Start-Service Spooler',
    "ACT_CLEAR_QUEUE":              'Stop-Service Spooler -Force; Remove-Item "$env:SystemRoot\\System32\\spool\\PRINTERS\\*" -Recurse -Force; Start-Service Spooler',
    "ACT_CLEAR_CACHE":              "ipconfig /flushdns && arp -d *",
    "ACT_FLUSH_DNS":                "ipconfig /flushdns",
    "ACT_ENABLE_PORT":              "netsh advfirewall firewall set rule name=all new enable=yes",
    "ACT_RESTART_SERVICE":          "Restart-Service -Name <SERVICE_NAME> -Force",
    "ACT_TRIGGER_OTA":              "wuauclt.exe /detectnow /updatenow",
    "ACT_RUN_SANDBOX_TEST":         "Invoke-WebRequest -Uri http://sandbox.internal/test -UseBasicParsing",
    "ACT_TRIGGER_N8N_WORKFLOW":     "curl -X POST http://n8n.internal/webhook/trigger",
    "ACT_N8N_VAULT_SYNC":           "curl -X POST http://n8n.internal/webhook/vault-sync",
    "ACT_N8N_PUBLISH_POSTMORTEM":   "curl -X POST http://n8n.internal/webhook/postmortem",
    "ACT_IMPORT_KNOWLEDGE":         "python3 /opt/osi/scripts/import_knowledge.py",
    "ACT_REGISTER_DEVICE":          "python3 /opt/osi/scripts/register_device.py",
    "ACT_REANALYZE_RCA":            "python3 /opt/osi/scripts/reanalyze_rca.py",
    "ACT_CREATE_SOP":               "python3 /opt/osi/scripts/create_sop.py",
    "ACT_EXECUTE_SOP":              "python3 /opt/osi/scripts/execute_sop.py",
}


def _resolve_bash_command(intent: str, solution_text: str) -> str:
    """
    Lookup bash command yang valid dari catalog.
    Jika tidak ada di catalog, coba parse dari solution text.
    Fallback: teks solution asli dikomentar agar tidak dieksekusi secara buta.
    """
    # Normalize intent key
    intent_upper = intent.upper().strip()

    # 1. Exact match dari catalog
    if intent_upper in _KNOWN_COMMANDS:
        return _KNOWN_COMMANDS[intent_upper]

    # 2. Partial match
    for key, cmd in _KNOWN_COMMANDS.items():
        if key in intent_upper or intent_upper in key:
            return cmd

    # 3. Coba lookup dari PreApprovedActionCatalog jika bisa diimport
    try:
        from planning.preapproved_action_catalog import PreApprovedActionCatalog
        result = PreApprovedActionCatalog.resolve_action(intent)
        if result.get("is_approved") and result.get("metadata"):
            cmd_template = result["metadata"].get("command_template", "")
            if cmd_template:
                return cmd_template
    except Exception:
        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    # 4. Fallback: wrap EVERY line of solution as a bash comment to prevent newline command breakout
    safe = str(solution_text or "").replace("`", "'").replace("$", "\\$").replace("\r\n", "\n").replace("\r", "\n")
    commented_lines = "\n".join(f"# {line.strip()}" for line in safe.split("\n") if line.strip())
    if not commented_lines:
        commented_lines = "# (empty solution)"
    return f"# [MANUAL REVIEW REQUIRED — command belum divalidasi]\n{commented_lines}"


def _compute_content_hash(intent: str, root_cause: str, solution: str) -> str:
    """SHA256 dari kombinasi intent+root_cause+solution untuk deduplication."""
    content = f"{intent.lower().strip()}|{root_cause.lower().strip()}|{solution.lower().strip()}"
    return hashlib.sha256(content.encode("utf-8")).hexdigest()


def render_canonical_sop_markdown(
    intent: str,
    version: str,
    sop_id: str,
    device_id: str,
    root_cause: str,
    solution: str,
    bash_command: str,
    execution_time_ms: float,
    now_iso: str,
    history: list,
    content_hash: str,
    previous_version: str = "",
) -> str:
    """Render canonical Markdown SOP document with YAML frontmatter and history log."""
    history_lines = "\n".join(
        f"| `{h['incident_id']}` | `{h['device_id']}` | v{h['version']} | {h['resolved_at']} |"
        for h in history
    )
    if not history_lines:
        history_lines = f"| — | `{device_id}` | v{version} | {now_iso} |"

    tags = ", ".join([
        f"intent:{intent.lower()}",
        "source:closed_loop_auto",
        "tier:canonical_sop",
        f"device:{device_id.lower()}",
    ])
    prev_meta = f'\nprevious_version: "{previous_version}"' if previous_version else ""

    return f"""---
sop_id: {sop_id}
intent: {intent}
version: "{version}"{prev_meta}
tags: [{tags}]
last_device: {device_id}
execution_time_ms: {round(execution_time_ms, 2)}
content_hash: {content_hash}
updated_at: {now_iso}
status: CANONICAL_GOLDEN_SOP
---

# Canonical SOP: {intent} (v{version})

> **Satu SOP Canonical per Intent** — Dokumen ini diperbarui secara otomatis & idempoten oleh
> `KnowledgeAutoBuilder v2.0` setiap kali incident baru dengan resolusi yang lebih baru/lebih baik tervalidasi Rule #6.

## Root Cause (Akar Masalah)
{root_cause}

## Standard Operating Procedure (Langkah Pemulihan)
{solution}

## Validated Remediation Command
```bash
{bash_command}
```

## Histori Incident yang Diselesaikan SOP Ini (Terbaru di Atas, Maks 10)
| Incident ID | Device ID | Versi | Diselesaikan (UTC) |
|---|---|---|---|
{history_lines}

---
*Generated by Enterprise AIOps Knowledge Auto-Builder Engine v2.0*  
*Content Hash: `{content_hash[:16]}...`*
"""
