"""
SERVER.jarvis.agentic.tool_registry — JARVIS Tool Registry
===========================================================
Mendaftarkan semua tool JARVIS sebagai JSON Schema (format Gemini Function Calling).

FILOSOFI HYBRID DISPATCH:
  Tool di sini adalah WRAPPER ke semua handler yang sudah ada:
    - _handle_query()       → get_live_incidents, get_host_metrics, dll
    - _handle_action()      → execute_remediation
    - _handle_chat()        → answer_directly
    - browser_control       → open_dashboard_panel
    - noc_bridge._get()     → get_network_topology, get_system_health
    - RAG service           → search_knowledge

  Hardcoded regex/rules di setiap handler TETAP BERJALAN — mereka menjadi
  backend yang dipanggil oleh tool ini. LLM hanya memutuskan TOOL mana yang
  paling tepat untuk query user.

Zero deletion. Zero regression.
"""
from __future__ import annotations

import logging
from typing import Any, Dict, List, Optional

logger = logging.getLogger("jarvis.agentic.tool_registry")


from .tool_schemas import JARVIS_TOOLS


class JarvisToolRegistry:
    """
    Registry yang menyimpan dan menyediakan schema semua tool JARVIS
    dalam format yang kompatibel dengan Gemini Function Calling API.
    """

    def __init__(self):
        self._tools: Dict[str, Dict[str, Any]] = {
            t["name"]: t for t in JARVIS_TOOLS
        }
        logger.info(
            "[JarvisToolRegistry] Initialized with %d tools: %s",
            len(self._tools),
            list(self._tools.keys())
        )

    def get_all_schemas(self) -> List[Dict[str, Any]]:
        """Kembalikan semua tool schema untuk dikirim ke Gemini API."""
        return list(self._tools.values())

    def get_tool(self, name: str) -> Optional[Dict[str, Any]]:
        """Ambil satu tool schema berdasarkan nama."""
        return self._tools.get(name)

    def get_tool_names(self) -> List[str]:
        """Daftar nama semua tool yang terdaftar."""
        return list(self._tools.keys())

    def get_gemini_tool_config(self) -> Dict[str, Any]:
        """
        Format tool config untuk Gemini API (google.genai format).
        Sesuai dokumentasi: tools=[{"function_declarations": [...]}]
        """
        return {
            "tools": [
                {
                    "function_declarations": [
                        {
                            "name": t["name"],
                            "description": t["description"],
                            "parameters": t["parameters"]
                        }
                        for t in self._tools.values()
                    ]
                }
            ],
            "tool_config": {
                "function_calling_config": {
                    "mode": "AUTO"   # LLM bebas memilih tool atau menjawab langsung
                }
            }
        }
