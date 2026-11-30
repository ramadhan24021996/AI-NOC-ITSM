"""
Post-Mortem Vault Exporter Engine.
Formats incident resolution summaries into valid Obsidian Markdown documents (.md)
with YAML Frontmatter and bi-directional backlinks to SOPs and Infrastructure Topologies.
"""

import json
import os
import re
import logging
import time
from pathlib import Path
from typing import Dict, Any, Optional, List

logger = logging.getLogger("PostMortemVaultExporter")

_SECRET_REDACT_RE = re.compile(
    r"(?i)(password|passwd|secret|token|api[_-]?key|bearer)\s*[:=]\s*[^\s,;\"']+"
)


def _sanitize_yaml_scalar(value: Any) -> str:
    clean = str(value or "").replace("\r", " ").replace("\n", " ").replace("---", "-")
    return json.dumps(clean.strip())


def _redact_sensitive_text(text: str) -> str:
    return _SECRET_REDACT_RE.sub(r"\1=[REDACTED]", str(text or ""))


class PostMortemVaultExporter:
    """
    Exports incident post-mortems and root cause analyses to Obsidian Vault.
    Guarantees production-ready file writing with safe directory creation.
    """

    def __init__(self, vault_dir: Optional[str] = None):
        from shared.runtime_paths import get_repo_root
        default_vault = os.path.join(
            get_repo_root(), "08_dokumentasi_dan_sop", "daftar_sop_resmi", "obsidian_vault"
        )
        self.vault_dir = vault_dir or os.getenv("OBSIDIAN_VAULT_DIR", default_vault)
        self.incidents_dir = os.path.join(self.vault_dir, "incidents")
        os.makedirs(self.incidents_dir, exist_ok=True)

    def export_postmortem_to_vault(
        self,
        incident_id: str,
        title: str,
        root_cause: str,
        bound_sop_id: Optional[str] = None,
        severity: str = "HIGH",
        affected_service: str = "core-service",
        tags: Optional[List[str]] = None,
        backlinks: Optional[List[str]] = None
    ) -> Dict[str, Any]:
        """
        Formats and persists an incident post-mortem into Obsidian Vault.
        """
        date_str = time.strftime("%Y-%m-%d")
        safe_inc_id = re.sub(r"[^A-Za-z0-9._-]", "_", str(incident_id or "INC_UNKNOWN")).lstrip(".")
        if not safe_inc_id or ".." in safe_inc_id:
            safe_inc_id = f"INC_{int(time.time())}"
        filename = f"{safe_inc_id}.md"
        target_path = Path(self.incidents_dir) / filename
        incidents_root = Path(self.incidents_dir).resolve()
        if target_path.is_symlink() or not target_path.resolve().is_relative_to(incidents_root):
            return {"status": "ERROR", "incident_id": safe_inc_id, "error": "Unsafe export path rejected"}
        file_path = str(target_path)

        tag_list = tags or ["incident", "postmortem", affected_service]
        link_list = list(backlinks or [])
        if bound_sop_id and bound_sop_id not in link_list:
            link_list.append(bound_sop_id)

        safe_title_md = _redact_sensitive_text(str(title or "")).replace("\r", " ").replace("\n", " ")
        safe_root_cause = _redact_sensitive_text(str(root_cause or ""))

        # Build injection-safe YAML Frontmatter (JSON-quoted scalars, newlines stripped)
        frontmatter = (
            "---\n"
            f"incident_id: {_sanitize_yaml_scalar(safe_inc_id)}\n"
            f"title: {_sanitize_yaml_scalar(safe_title_md)}\n"
            f"severity: {_sanitize_yaml_scalar(severity)}\n"
            f"affected_service: {_sanitize_yaml_scalar(affected_service)}\n"
            f"date: {_sanitize_yaml_scalar(date_str)}\n"
            "tags:\n"
        )
        for t in tag_list:
            frontmatter += f"  - {_sanitize_yaml_scalar(t)}\n"
        frontmatter += "---\n\n"

        # Build Markdown Body with Backlinks
        body = f"# Incident Report: {safe_title_md}\n\n"
        body += f"**Incident ID:** `{safe_inc_id}`  \n"
        body += f"**Severity:** `{_redact_sensitive_text(str(severity))}`  \n"
        body += f"**Affected Service:** `{_redact_sensitive_text(str(affected_service))}`  \n"
        body += f"**Date:** {date_str}  \n\n"

        body += "## Root Cause Analysis\n"
        body += f"{safe_root_cause}\n\n"

        body += "## Remediation & Related SOPs\n"
        if bound_sop_id:
            body += f"Executed bound pre-approved SOP: [[{bound_sop_id}]]\n\n"

        if link_list:
            body += "## Associated Topologies & Documents\n"
            for link in link_list:
                body += f"- [[{link}]]\n"
            body += "\n"

        full_content = frontmatter + body

        try:
            with open(file_path, "w", encoding="utf-8") as f:
                f.write(full_content)
            logger.info("[POSTMORTEM EXPORTER] Successfully exported Post-Mortem '%s' to '%s'", safe_inc_id, file_path)
            return {
                "status": "SUCCESS",
                "incident_id": safe_inc_id,
                "file_path": file_path,
                "file_name": filename,
                "backlinks": link_list,
                "timestamp": time.time()
            }
        except Exception as e:
            logger.error("[POSTMORTEM EXPORTER] Failed to write post-mortem file '%s': %s", file_path, e)
            return {
                "status": "FAILED",
                "reason": str(e)
            }


if __name__ == "__main__":
    logging.basicConfig(level=logging.INFO)
    exporter = PostMortemVaultExporter()
    res = exporter.export_postmortem_to_vault(
        incident_id="INC-2026-TEST01",
        title="NATS Message Broker Packet Loss",
        root_cause="High consumer lag caused by network socket buffer overflow.",
        bound_sop_id="SOP_003",
        affected_service="nats-cluster"
    )
    print("Export Result:", res)
