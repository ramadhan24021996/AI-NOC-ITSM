"""Root pytest configuration for Atomic Design unified test suite."""
from __future__ import annotations

import os
import sys

_ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), ".."))
_MOLECULES = os.path.join(_ROOT, "04_otak_ai_python", "2_penghubung_ai_molecules")
_UNIT_DIR = os.path.join(os.path.dirname(__file__), "tes_unit_fungsi")
_OPS_SCRIPTS = os.path.join(_ROOT, "06_alat_bantu_operasional", "skrip_deploy_dan_pengecekan")

for _p in (_ROOT, _MOLECULES, _UNIT_DIR, _OPS_SCRIPTS):
    if os.path.isdir(_p) and _p not in sys.path:
        sys.path.insert(0, _p)

from shared.runtime_paths import ensure_python_paths

ensure_python_paths()
