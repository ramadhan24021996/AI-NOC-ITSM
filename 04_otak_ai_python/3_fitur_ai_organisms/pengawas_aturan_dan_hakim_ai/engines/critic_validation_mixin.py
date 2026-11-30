"""Shadow execution simulation, input sanitization, and hallucination guards for CriticEngine."""

import logging
import math
import re
from typing import Any, Dict, Optional

logger = logging.getLogger("CRITIC_ENGINE")


class CriticValidationMixin:
    """Provides shadow command checks, prompt sanitization, and confidence tiering."""

    def simulate_shadow_execution(self, action: str, device: str, params: Optional[dict] = None) -> dict:
        """
        Shadow Execution Mode (Dry-Run Execution) in SECURE_RELAY for AI Validation.
        Simulates command execution with dry_run: true flag, checking syntax and predicted exit code
        before real execution. Fails closed on simulator errors.
        """
        logger.info("[SHADOW EXECUTION] Simulating dry-run command validation for action='%s' on device='%s'", action, device)
        db_conn = self._get_db_connection()
        try:
            from verification.dry_run_gate import DryRunGate
            gate = DryRunGate(db_conn=db_conn)
            eval_res = gate.evaluate(action=action or "", device=device or "UNKNOWN", params={"dry_run": True, **(params or {})})
            impact_simulation = eval_res.get("impact_simulation", "Executable syntax valid. Target impact evaluated.")
            return {
                "status": "success",
                "dry_run": True,
                "predicted_exit_code": 0 if eval_res.get("approved") else 1,
                "simulated_output": f"[SHADOW EXECUTION PASSED] Command '{action}' syntax valid. Risk: {eval_res.get('risk_level')}. Impact: {impact_simulation}",
                "impact_simulation": impact_simulation,
                "risk_level": eval_res.get("risk_level"),
                "approved": bool(eval_res.get("approved", False)),
                "reason": eval_res.get("reason"),
            }
        except Exception as err:
            logger.warning("[SHADOW EXECUTION] Dry run simulation failed (fail-closed): %s", err)
            return {
                "status": "error",
                "dry_run": True,
                "predicted_exit_code": 1,
                "simulated_output": f"[SHADOW EXECUTION BLOCKED] Dry-run verification error for '{action}': {err}",
                "impact_simulation": "Dry-run simulation failed — manual verification required.",
                "risk_level": "HIGH",
                "approved": False,
                "reason": f"Dry-run failed: {err}",
            }
        finally:
            if db_conn is not None:
                try:
                    db_conn.close()
                except Exception:
                    pass

    @staticmethod
    def _sanitize_prompt_field(val: Any, max_len: int = 500) -> str:
        text = str(val or "")
        text = re.sub(r"[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]", " ", text)
        return text[:max_len]

    @staticmethod
    def _normalize_confidence(confidence: Any) -> float:
        try:
            conf_val = float(confidence if confidence is not None else 0.0)
        except (TypeError, ValueError):
            return 0.0
        if not math.isfinite(conf_val) or conf_val < 0.0:
            return 0.0
        if conf_val > 1.0:
            conf_val = conf_val / 100.0
        return min(1.0, conf_val)

    def validate_command_hallucination(self, command: Optional[str], os_type: str = "linux") -> dict:
        """
        Deteksi Halusinasi Otomatis & Guardrails Perintah (CLI/Bash/PowerShell/SQL):
        Memverifikasi apakah sintaks perintah yang diusulkan LLM aman dan tidak mengandung
        perintah perusak, obfuscated flags, atau shell injection.
        """
        _ = os_type
        if not command or not str(command).strip():
            return {"is_hallucination": False, "valid": True, "reason": "Empty command payload"}

        cmd_str = str(command).strip()
        from shared.command_guard import find_dangerous_command_pattern, has_unmatched_quotes

        matched_pattern = find_dangerous_command_pattern(cmd_str)
        if matched_pattern:
            logger.warning(f"[GUARDRAILS] Destructive/injection command pattern detected: '{matched_pattern}' in '{cmd_str[:120]}'")
            return {
                "is_hallucination": True,
                "valid": False,
                "risk_level": "CRITICAL",
                "reason": f"PERINGATAN KEAMANAN: Perintah mengandung pola perusak/injeksi berbahaya ('{matched_pattern}'). Ditolak oleh AI Guardrails."
            }

        if has_unmatched_quotes(cmd_str):
            return {
                "is_hallucination": True,
                "valid": False,
                "risk_level": "HIGH",
                "reason": "PERINGATAN SINTAKS: Perintah mengandung petik yang tidak berpasangan (unmatched quotation marks)."
            }

        return {
            "is_hallucination": False,
            "valid": True,
            "risk_level": "LOW",
            "reason": "Sintaks perintah aman & tervalidasi oleh AI Guardrails."
        }

    def evaluate_confidence_tier(
        self,
        confidence: Optional[float],
        is_hallucination: bool = False,
        critic_score: float = 0.0,
        force_hitl: bool = False,
    ) -> dict:
        """
        Dynamic Confidence Threshold Evaluator:
        - Confidence >= 0.92 (tidak ada halusinasi, critic_score <= 50, dan NOT force_hitl): AUTO_EXECUTE
        - Confidence 0.70 - 0.91 (atau critic_score > 50, atau force_hitl): HITL_APPROVAL
        - Confidence < 0.70 (atau terdeteksi halusinasi): GUIDANCE_ONLY
        """
        conf_val = self._normalize_confidence(confidence)

        if is_hallucination or conf_val < 0.70:
            return {
                "execution_mode": "GUIDANCE_ONLY",
                "requires_hitl": True,
                "auto_execute": False,
                "confidence_percent": f"{round(conf_val * 100, 1)}%",
                "tier_name": "TIER_3_GUIDANCE_ONLY",
                "description": "Confidence < 70% atau terdeteksi halusinasi. AI hanya memberikan masukan saran (Guidance Mode)."
            }
        elif not force_hitl and conf_val >= 0.92 and critic_score <= 50:
            return {
                "execution_mode": "AUTO_EXECUTE",
                "requires_hitl": False,
                "auto_execute": True,
                "confidence_percent": f"{round(conf_val * 100, 1)}%",
                "tier_name": "TIER_1_AUTO_EXECUTE",
                "description": "Confidence >= 92%. Eksekusi otomatis remediasi aman (Low-Risk Action)."
            }
        else:
            return {
                "execution_mode": "HITL_APPROVAL",
                "requires_hitl": True,
                "auto_execute": False,
                "confidence_percent": f"{round(conf_val * 100, 1)}%",
                "tier_name": "TIER_2_HITL_APPROVAL",
                "description": "Membutuhkan persetujuan Human-In-The-Loop (HITL) via dashboard."
            }
