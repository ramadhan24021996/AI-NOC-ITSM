"""Shared fail-closed HMAC key loader for endpoint distribution scripts."""

import os
import pathlib


def load_agent_key() -> bytes:
    """Load agent HMAC key from AGENT_HMAC_KEY env or repository .key file."""
    key = os.environ.get("AGENT_HMAC_KEY", "").strip()
    if not key:
        repo_root = pathlib.Path(__file__).resolve().parents[2]
        candidates = [
            repo_root / "03_logika_server_go" / ".key",
            repo_root / ".key",
        ]
        for candidate in candidates:
            if candidate.exists():
                key = candidate.read_text(encoding="utf-8").strip().strip("\"'")
                if key:
                    break
    if not key:
        raise SystemExit("AGENT_HMAC_KEY not set and .key not found; refusing to sign (fail-closed).")
    return key.encode("utf-8")
