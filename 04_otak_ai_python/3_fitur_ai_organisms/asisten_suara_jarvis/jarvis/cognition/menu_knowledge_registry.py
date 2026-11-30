"""Registri Pengetahuan Terstruktur untuk Menu Panel NOC & Sub-Modulnya."""

import re
from typing import Any, Dict, Optional

from .menu_knowledge_core import MENU_KNOWLEDGE_CORE
from .menu_knowledge_ops import MENU_KNOWLEDGE_OPS

MENU_KNOWLEDGE_REGISTRY: Dict[str, Dict[str, Any]] = {
    **MENU_KNOWLEDGE_CORE,
    **MENU_KNOWLEDGE_OPS,
}


def get_menu_info(panel_id: str) -> Optional[Dict[str, Any]]:
    """Mengambil informasi detail registri pengetahuan untuk panel menu tertentu."""
    return MENU_KNOWLEDGE_REGISTRY.get(panel_id)


def search_menu_by_query(query: str) -> Optional[str]:
    """Mencari ID panel menu berdasarkan kata kunci pertanyaan pengguna."""
    q = query.lower()
    q_normalized = re.sub(r'[^a-z0-9]', '', q)
    
    # Priority 1: Match panel_id or title normalized
    for panel_id, info in MENU_KNOWLEDGE_REGISTRY.items():
        panel_norm = re.sub(r'[^a-z0-9]', '', panel_id)
        title_norm = re.sub(r'[^a-z0-9]', '', info["title"].lower())
        if panel_norm in q_normalized or title_norm in q_normalized:
            return panel_id

    # Priority 2: Match submodules
    for panel_id, info in MENU_KNOWLEDGE_REGISTRY.items():
        for sub in info.get("submodules", []):
            sub_norm = re.sub(r'[^a-z0-9]', '', sub.lower())
            if sub_norm in q_normalized:
                return panel_id

    return None
