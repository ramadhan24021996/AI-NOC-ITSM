"""Temporary pytest hook while SERVER/tests* are consolidated into 07_pengujian_kualitas_tests/."""
from __future__ import annotations

import os
import sys

_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
_MOLECULES = os.path.join(_ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules")
_PY_TESTS = os.path.join(_ROOT, "SERVER", "tests_python_ai_core")
for _p in (_ROOT, _MOLECULES, _PY_TESTS):
    if os.path.isdir(_p) and _p not in sys.path:
        sys.path.insert(0, _p)

from shared.runtime_paths import ensure_python_paths

ensure_python_paths()
