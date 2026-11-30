"""Canonical filesystem path resolver for the Atomic 04_otak_ai_python runtime."""
from __future__ import annotations

import os
import sys
from functools import lru_cache
from pathlib import Path
from typing import List

_ATOMIC_PACKAGE_SUBDIRS: tuple[str, ...] = (
    "",
    "1_aturan_dan_validasi_atoms",
    "2_penghubung_ai_molecules",
    "3_fitur_ai_organisms",
    "3_fitur_ai_organisms/pencarian_pengetahuan_rag",
    "3_fitur_ai_organisms/analisis_akar_masalah_rca",
    "3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai",
    "3_fitur_ai_organisms/pembelajaran_mandiri",
    "3_fitur_ai_organisms/asisten_suara_jarvis",
    "4_jalur_layanan_templates",
)


@lru_cache(maxsize=1)
def get_ai_root() -> str:
    """Resolve the root directory of 04_otak_ai_python (container /app or repo folder)."""
    env_root = os.environ.get("OSI_AI_ROOT")
    if env_root and os.path.isdir(env_root):
        return os.path.abspath(env_root)

    here = Path(__file__).resolve()
    for parent in here.parents:
        if parent.name == "04_otak_ai_python":
            return str(parent)
        if (parent / "1_aturan_dan_validasi_atoms").is_dir() and (
            parent / "4_jalur_layanan_templates"
        ).is_dir():
            return str(parent)

    if os.path.isdir("/app/4_jalur_layanan_templates") or os.path.isdir("/app/engines"):
        return "/app"
    return str(here.parents[2])


@lru_cache(maxsize=1)
def get_repo_root() -> str:
    """Resolve the project workspace root (above 04_otak_ai_python or /app/workspace)."""
    ai_root = Path(get_ai_root())
    if ai_root.name == "04_otak_ai_python":
        return str(ai_root.parent)
    if os.path.isdir("/app/workspace/04_otak_ai_python"):
        return "/app/workspace"
    if os.path.isdir("/app/workspace"):
        return "/app/workspace"
    return str(ai_root)


def get_sops_dir() -> str:
    """Resolve auto_generated_sops directory inside /app or 04_otak_ai_python."""
    if os.path.isdir("/app/auto_generated_sops"):
        return "/app/auto_generated_sops"
    return os.path.join(get_ai_root(), "auto_generated_sops")


def get_dpo_dir() -> str:
    """Resolve dpo_datasets directory inside /app or 04_otak_ai_python."""
    if os.path.isdir("/app/dpo_datasets"):
        return "/app/dpo_datasets"
    return os.path.join(get_ai_root(), "dpo_datasets")


def _is_sqlite_writable(db_path: str) -> bool:
    """Verify both parent directory (for WAL/journal) and existing DB file are writable."""
    parent = os.path.dirname(os.path.abspath(db_path))
    if not os.access(parent, os.W_OK):
        return False
    if os.path.exists(db_path) and not os.access(db_path, os.W_OK):
        return False
    return True


def get_memory_db_path() -> str:
    """Resolve cognitive_memory.db path honoring COGNITIVE_MEMORY_DB_PATH env override."""
    env_path = os.environ.get("COGNITIVE_MEMORY_DB_PATH")
    if env_path:
        return env_path
    for candidate in (
        "/app/cognitive_memory.db",
        os.path.join(get_ai_root(), "cognitive_memory.db"),
    ):
        if _is_sqlite_writable(candidate):
            return candidate
    return "/tmp/cognitive_memory.db"


def get_spool_db_path() -> str:
    """Resolve cognitive_memory_spool.db path for semantic cache disk spooler."""
    candidate = os.path.join(get_ai_root(), "cognitive_memory_spool.db")
    if _is_sqlite_writable(candidate):
        return candidate
    return "/tmp/cognitive_memory_spool.db"


def get_config_dir() -> str:
    """Resolve mounted /etc/osi_config or 05_infrastruktur_dan_database/config_ai_dan_portal."""
    if os.path.isdir("/etc/osi_config"):
        return "/etc/osi_config"
    repo_cfg = os.path.join(
        get_repo_root(), "05_infrastruktur_dan_database", "config_ai_dan_portal"
    )
    if os.path.isdir(repo_cfg):
        return repo_cfg
    if os.path.isdir("/app"):
        return "/app"
    return get_repo_root()


def get_python_paths() -> List[str]:
    """Return ordered list of sys.path entries required for Atomic AI imports."""
    root = get_ai_root()
    return [os.path.normpath(os.path.join(root, sub)) if sub else root for sub in _ATOMIC_PACKAGE_SUBDIRS]


def ensure_python_paths() -> None:
    """Idempotently add all Atomic AI package roots to sys.path."""
    for path in reversed(get_python_paths()):
        if os.path.isdir(path) and path not in sys.path:
            sys.path.insert(0, path)
