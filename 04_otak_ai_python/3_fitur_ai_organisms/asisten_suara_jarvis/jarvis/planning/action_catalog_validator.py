"""SERVER.jarvis.planning.action_catalog_validator — JARVIS Action Catalog Validator."""

import logging
import os
import sys
from typing import Any, Dict, List, Optional, Tuple

from .action_catalog_entries import JARVIS_EXTENDED_CATALOG, _RISK_ORDER

logger = logging.getLogger("jarvis.planning.action_catalog_validator")


class JarvisActionCatalogValidator:
    """
    P15 — JARVIS Action Catalog Validator.
    Safety gate layer yang memvalidasi semua aksi REMEDIATE sebelum eksekusi.

    Alur:
      REMEDIATE command
        → validate(action_name)
        → APPROVED: eksekusi langsung (LOW/MEDIUM no-hitl)
        → HITL_REQUIRED: masuk HITL queue
        → REJECTED: aksi tidak dikenal, BLOCKED

    Contoh:
        validator = JarvisActionCatalogValidator()
        result = validator.validate("restart spooler")
        if result["verdict"] == "APPROVED":
            execute(result["action_id"])
        elif result["verdict"] == "HITL_REQUIRED":
            hitl.enqueue(...)
        else:
            print(result["reason"])
    """

    def __init__(self):
        self._catalog = JARVIS_EXTENDED_CATALOG.copy()
        self._extended_with_core_catalog()
        logger.info(
            f"[ActionCatalogValidator] Initialized with {len(self._catalog)} actions."
        )

    def _extended_with_core_catalog(self) -> None:
        """Extend dengan PreApprovedActionCatalog dari python_ai_core jika tersedia."""
        try:
            from planning.preapproved_action_catalog import PreApprovedActionCatalog  # type: ignore
            for action_id, action_data in PreApprovedActionCatalog.CATALOG.items():
                if action_id not in self._catalog:
                    # Wrap existing catalog entry
                    self._catalog[action_id] = {
                        "name": action_data.get("name", action_id),
                        "category": action_data.get("category", "GENERAL"),
                        "risk_level": "LOW",
                        "requires_hitl": not action_data.get("is_preapproved", False),
                        "noc_keywords": [],
                        "blast_radius_estimate": 1,
                        "rollback": None,
                    }
            logger.info(
                f"[ActionCatalogValidator] Extended with core catalog: "
                f"{len(self._catalog)} total actions."
            )
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)  # Graceful — JARVIS catalog saja sudah cukup

    def validate(self, action_text: str) -> Dict[str, Any]:
        """
        Validasi apakah aksi diizinkan dan tentukan approval requirement.

        Args:
            action_text: Teks aksi dalam Bahasa Indonesia atau English,
                         atau ACT_ID langsung.

        Returns:
            Dict berisi:
              - verdict: APPROVED | HITL_REQUIRED | REJECTED
              - action_id: ID catalog jika ditemukan
              - action_name: Nama aksi
              - risk_level: LOW | MEDIUM | HIGH | CRITICAL
              - blast_radius_estimate: int
              - reason: Penjelasan keputusan
              - rollback: Rollback procedure
        """
        # Try direct ACT_ID match
        action_id, action_data = self._find_by_id(action_text)

        # Try keyword match jika tidak match langsung
        if not action_data:
            action_id, action_data = self._find_by_keyword(action_text)

        # REJECTED: tidak ada di catalog
        if not action_data:
            return {
                "verdict": "REJECTED",
                "action_id": None,
                "action_name": action_text,
                "risk_level": "UNKNOWN",
                "blast_radius_estimate": -1,
                "reason": (
                    f"🚫 Aksi '{action_text}' TIDAK DIKENAL dalam Pre-Approved Catalog.\n"
                    f"Jarvis tidak mengeksekusi aksi di luar catalog. "
                    f"Gunakan aksi yang sudah tersedia:\n"
                    + "\n".join(f"  • {a['name']}" for a in list(self._catalog.values())[:5])
                    + f"\n  ... dan {max(0, len(self._catalog)-5)} lainnya."
                ),
                "rollback": None,
            }

        risk_level = action_data.get("risk_level", "LOW")
        requires_hitl = action_data.get("requires_hitl", False)
        blast_radius = action_data.get("blast_radius_estimate", 0)

        # HITL jika risk HIGH/CRITICAL atau action memang requires_hitl
        if requires_hitl or _RISK_ORDER.get(risk_level, 0) >= 2:
            return {
                "verdict": "HITL_REQUIRED",
                "action_id": action_id,
                "action_name": action_data["name"],
                "risk_level": risk_level,
                "blast_radius_estimate": blast_radius,
                "reason": (
                    f"⚠️ Aksi '{action_data['name']}' memerlukan HITL approval.\n"
                    f"Risk Level: {risk_level} | Blast Radius: ~{blast_radius} node."
                ),
                "rollback": action_data.get("rollback"),
            }

        return {
            "verdict": "APPROVED",
            "action_id": action_id,
            "action_name": action_data["name"],
            "risk_level": risk_level,
            "blast_radius_estimate": blast_radius,
            "reason": f"✅ Aksi '{action_data['name']}' diizinkan. Risk: {risk_level}.",
            "rollback": action_data.get("rollback"),
        }

    def _find_by_id(self, action_id: str) -> Tuple[str, Optional[Dict]]:
        """Find action by exact ACT_ID."""
        action_id_upper = action_id.upper().replace(" ", "_")
        if action_id_upper in self._catalog:
            return action_id_upper, self._catalog[action_id_upper]
        return "", None

    def _find_by_keyword(self, text: str) -> Tuple[str, Optional[Dict]]:
        """Find action by keyword match (longest match first)."""
        text_lower = text.lower()
        best_match: Optional[str] = None
        best_len = 0
        for action_id, data in self._catalog.items():
            for kw in data.get("noc_keywords", []):
                if kw in text_lower and len(kw) > best_len:
                    best_match = action_id
                    best_len = len(kw)
        if best_match:
            return best_match, self._catalog[best_match]
        return "", None

    def list_catalog(self, category: str = "", risk_filter: str = "") -> str:
        """Format daftar catalog untuk ditampilkan oleh JARVIS."""
        filtered = {
            aid: data for aid, data in self._catalog.items()
            if (not category or data.get("category") == category.upper())
            and (not risk_filter or data.get("risk_level") == risk_filter.upper())
        }

        lines = [
            f"📋 Pre-Approved Action Catalog "
            f"({'semua' if not category else category} | "
            f"{len(filtered)} aksi):\n"
        ]
        for aid, data in sorted(filtered.items()):
            hitl = "🔒 HITL" if data.get("requires_hitl") else "✅ AUTO"
            risk = data.get("risk_level", "?")
            lines.append(f"  [{hitl}] {data['name']} ({risk})")
        return "\n".join(lines)

    def catalog_size(self) -> int:
        return len(self._catalog)

    def get_categories(self) -> List[str]:
        return sorted(set(d.get("category", "?") for d in self._catalog.values()))
