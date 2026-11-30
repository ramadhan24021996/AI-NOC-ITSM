"""Ensure Atomic Design Python packages under `04_otak_ai_python/` are importable."""
from __future__ import annotations

import os
import sys

_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
_MOLECULES = os.path.join(_ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules")
if _ROOT not in sys.path:
    sys.path.insert(0, _ROOT)
if os.path.isdir(_MOLECULES) and _MOLECULES not in sys.path:
    sys.path.insert(0, _MOLECULES)

from shared.runtime_paths import ensure_python_paths

ensure_python_paths()
