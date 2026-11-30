"""#11 Vendor-Aware Diagnostics Plugin facade."""

from __future__ import annotations

import logging
import re
from typing import Optional

from .vendor_profiles import _VENDOR_PROFILES, DiagnosticResult, VendorProfile

logger = logging.getLogger("python_ai_core.services.vendor_diagnostics")


class VendorDiagnosticsEngine:
    """
    Vendor-Aware Diagnostics Engine untuk AI NOC.
    Deteksi vendor dari device name/evidence dan berikan SOP + diagnostic tepat.
    """

    def __init__(self):
        self._profiles = _VENDOR_PROFILES
        logger.info("[VendorDiag] Loaded %d vendor profiles", len(self._profiles))

    def detect_vendor(self, device_name: str, evidence: str = "",
                      device_type_hint: str = "") -> Optional[VendorProfile]:
        """
        Deteksi vendor profile dari nama device + evidence + type hint.
        Returns best matching VendorProfile atau None.
        """
        text = f"{device_name} {evidence} {device_type_hint}".lower()

        best_match: Optional[VendorProfile] = None
        best_score = 0

        for profile in self._profiles:
            score = 0

            # Pattern match
            if re.search(profile.model_pattern, text, re.IGNORECASE):
                score += 10

            # Device type hint match
            if device_type_hint and profile.device_type == device_type_hint.upper():
                score += 5

            # Vendor name in text
            if profile.vendor.lower() in text:
                score += 8

            if score > best_score:
                best_score = score
                best_match = profile

        return best_match if best_score >= 8 else None

    def diagnose(self, device_name: str, evidence: str = "",
                 device_type_hint: str = "") -> DiagnosticResult:
        """
        Generate vendor-specific diagnostic result.
        
        Args:
            device_name: Nama device (e.g., "PC-KASIR-3")
            evidence: Evidence dari insiden (e.g., "printer offline, spooler stuck")
            device_type_hint: PRINTER | SWITCH | SERVER | WORKSTATION
        """
        profile = self.detect_vendor(device_name, evidence, device_type_hint)

        if not profile:
            # Fallback generic
            return DiagnosticResult(
                device=device_name,
                vendor="Generic",
                device_type=device_type_hint or "UNKNOWN",
                model_hint="Tidak terdeteksi — cek label fisik device",
                sop_recommended=["SOP-GEN-999"],
                diagnostic_steps=[
                    "Cek koneksi fisik (kabel/wireless)",
                    "Restart device",
                    "Cek event log / syslog",
                ],
                known_issue_matches=[],
                confidence=0.3,
                raw_evidence=evidence,
            )

        # Match known issues berdasarkan evidence
        ev_lower = (evidence + " " + device_name).lower()
        matched_issues = [
            ki for ki in profile.known_issues
            if any(kw in ev_lower for kw in ki["symptom"].lower().split()[:3])
        ]

        # Prioritize diagnostic commands berdasarkan evidence
        steps = list(profile.diagnostic_commands)
        if "queue" in ev_lower or "spooler" in ev_lower:
            steps = [s for s in steps if any(k in s.lower() for k in ["queue", "spooler", "print"])] + steps
        elif "network" in ev_lower or "ping" in ev_lower or "dns" in ev_lower:
            steps = [s for s in steps if any(k in s.lower() for k in ["ping", "ip", "arp", "interface"])] + steps

        # Deduplicate
        seen = set()
        steps_dedup = []
        for s in steps:
            if s not in seen:
                seen.add(s)
                steps_dedup.append(s)

        # Model hint dari nama device
        model_hint = "Tidak diketahui"
        for p in self._profiles:
            m = re.search(p.model_pattern, device_name, re.IGNORECASE)
            if m:
                model_hint = f"Terdeteksi sebagai {p.vendor} {p.device_type.title()}"
                break

        confidence = 0.85 if matched_issues else 0.70

        return DiagnosticResult(
            device=device_name,
            vendor=profile.vendor,
            device_type=profile.device_type,
            model_hint=model_hint,
            sop_recommended=profile.sop_codes[:2],
            diagnostic_steps=steps_dedup[:5],
            known_issue_matches=matched_issues[:2],
            confidence=confidence,
            raw_evidence=evidence,
        )

    def get_all_vendors(self) -> List[str]:
        return list({p.vendor for p in self._profiles})

    def get_sop_for_vendor(self, vendor: str) -> List[str]:
        for p in self._profiles:
            if p.vendor.lower() == vendor.lower():
                return p.sop_codes
        return []


# ─── Singleton ────────────────────────────────────────────────────────────────
_instance: Optional[VendorDiagnosticsEngine] = None

def get_vendor_diagnostics_engine() -> VendorDiagnosticsEngine:
    global _instance
    if _instance is None:
        _instance = VendorDiagnosticsEngine()
    return _instance
