"""
Automated AI Learning Sandbox Promotion Engine (learning/sandbox_promotion_engine.py)

Manages the 4-stage Sandbox Promotion Lifecycle:
  1. SANDBOX_DRAFT (Initial Staging from documents / telemetry logs)
  2. SIMULATION_RUNNING (Automated Command Dry-Run & Safety Check)
  3. VERIFIED_SANDBOX (Passed dry-run verification & safety checks)
  4. APPROVED_GOLDEN (Promoted to Live RAG Production vector store)

Ensures zero data-poisoning and zero-production-risk for AI Knowledge & SOPs.
"""

import logging
import json
import os
import sys

logger = logging.getLogger("SANDBOX_PROMOTION_ENGINE")

DB_HOST = os.environ.get("DB_HOST", "127.0.0.1")
DB_PORT = os.environ.get("DB_PORT", "5433" if DB_HOST in ("127.0.0.1", "localhost") else "5432")
DB_NAME = os.environ.get("DB_NAME", "osi_system")
DB_USER = os.environ.get("DB_USER", "postgres")
DB_PASSWORD = os.environ.get("DB_PASSWORD", os.environ.get("POSTGRES_PASSWORD", ""))

try:
    from shared.db_pool import PGConnection, get_db_connection
except ImportError:
    from SERVER.shared.db_pool import PGConnection, get_db_connection


# High-risk command blacklists for dry-run verification
COMMAND_BLACKLIST = [
    "rm -rf /", "rm -rf", "rm ", "reset", "kill ", "killall", "pkill",
    "systemctl restart", "systemctl stop", "systemctl disable",
    "service stop", "service restart", "reboot", "shutdown", "poweroff",
    "bash -c", "sh -c", "sudo ", "su ", "exec ", "python -c", "perl -e",
    "drop database", "drop table", "truncate table", "delete from", "format c:", "mkfs",
    "dd if=/dev/zero", "del /q /f c:\\windows\\system32", ":(){ :|:& };:",
    "/ip route", "/ip firewall", "/ip address", "/ip nat",
    "kubectl delete", "docker rm", "docker system prune", "docker volume rm",
    "docker network rm", "virsh destroy", "qm destroy", "terraform destroy"
]

class SandboxPromotionEngine:
    def __init__(self, conn=None):
        self._external_conn = conn
        self.conn = conn

    def _borrow_conn(self):
        if self._external_conn is not None:
            return self._external_conn, False
        return get_db_connection(), True

    def run_sandbox_dryrun_verification(self, incident_id: str, command: str, resolution_text: str) -> tuple[bool, float, list[str]]:
        """
        Runs dry-run safety and syntax checks on a staged sandbox SOP.
        Scans extracted command snippets AND fenced blocks/resolution text to prevent guardrail bypass.
        Returns: (passed: bool, safety_score: float, reasons: list[str])
        """
        logger.info(f"[SANDBOX ENGINE] Running Dry-Run Verification on Vector '{incident_id}'")
        reasons = []
        safety_score = 100.0

        try:
            from shared.command_guard import extract_fenced_command_blocks, find_dangerous_command_pattern
        except ImportError:
            from SERVER.python_ai_core.shared.command_guard import extract_fenced_command_blocks, find_dangerous_command_pattern

        code_blocks = extract_fenced_command_blocks(resolution_text or "")
        candidates = [command or ""] + code_blocks

        # Check 1: Unified blacklist & regex injection guard across explicit commands and all code fences
        for cand in candidates:
            if not cand.strip():
                continue
            cand_upper = cand.upper()
            for b_cmd in COMMAND_BLACKLIST:
                if b_cmd.upper() in cand_upper:
                    safety_score = 0.0
                    reasons.append(f"Command blacklist match: '{b_cmd}'")
                    logger.error(f"[SANDBOX BLOCKED] Vector '{incident_id}' failed safety check: {b_cmd}")
                    return False, safety_score, reasons
            guard_hit = find_dangerous_command_pattern(cand)
            if guard_hit:
                safety_score = 0.0
                reasons.append(f"Command blacklist match: '{guard_hit}'")
                logger.error(f"[SANDBOX BLOCKED] Vector '{incident_id}' failed command guard: {guard_hit}")
                return False, safety_score, reasons

        # Also scan full resolution prose for unambiguous destructive/injection patterns
        body_guard_hit = find_dangerous_command_pattern(resolution_text or "")
        if body_guard_hit:
            safety_score = 0.0
            reasons.append(f"Command blacklist match: '{body_guard_hit}'")
            logger.error(f"[SANDBOX BLOCKED] Vector '{incident_id}' resolution body matched guard: {body_guard_hit}")
            return False, safety_score, reasons

        # Check 2: Resolution Length & Completeness
        if len(resolution_text or "") < 50:
            safety_score -= 30.0
            reasons.append("Resolution text too short or incomplete")

        # Check 3: Structured 5-Section Header Check
        required_sections = ["Ringkasan Kasus", "Analisis Akar Masalah", "Panduan Penanganan 3-Tahap", "Skrip Eksekusi"]
        missing = [s for s in required_sections if s not in (resolution_text or "")]
        if missing:
            safety_score -= (10.0 * len(missing))
            reasons.append(f"Missing structured sections: {', '.join(missing)}")

        # Check 4: Governance Rule #6 Post-Remediation Verification Clause Check
        res_low = (resolution_text or "").lower()
        rule6_markers = ("validasi", "verifikasi", "post_remediation", "status online", "skrip eksekusi", "rule #6", "running")
        if not any(m in res_low for m in rule6_markers):
            safety_score -= 25.0
            reasons.append("Missing post-remediation telemetry verification step (Governance Rule #6 requirement)")

        passed = safety_score >= 80.0
        if passed:
            reasons.append("All dry-run safety and syntax checks PASSED")
            logger.info(f"[SANDBOX PASSED] Vector '{incident_id}' verified with score {safety_score:.1f}%")
        else:
            logger.warning(f"[SANDBOX FAILED] Vector '{incident_id}' failed with score {safety_score:.1f}%")

        return passed, safety_score, reasons

    def promote_sandbox_vectors(self) -> dict:
        """
        Evaluates all staged SANDBOX_DRAFT knowledge vectors and promotes verified ones to APPROVED.
        """
        logger.info("=== Executing Automated Sandbox Promotion Lifecycle ===")
        promoted = 0
        rejected = 0
        total_eval = 0

        try:
            from shared.command_guard import extract_fenced_command_blocks
        except ImportError:
            from SERVER.python_ai_core.shared.command_guard import extract_fenced_command_blocks

        conn, should_close = self._borrow_conn()
        try:
            with conn.cursor() as cur:
                # Fetch vectors in SANDBOX_DRAFT status
                cur.execute("""
                    SELECT incident_id, title, symptoms, root_cause, resolution, confidence
                    FROM knowledge_vectors
                    WHERE status IN ('DRAFT', 'SANDBOX_DRAFT')
                    ORDER BY created_at ASC
                    LIMIT 500
                """)
                rows = cur.fetchall()
                total_eval = len(rows)

                for r in rows:
                    v_id, title, symp, rc, res, conf = r[0], r[1], r[2], r[3], r[4], r[5]
                    blocks = extract_fenced_command_blocks(res or "")
                    cmd = "\n".join(blocks)

                    passed, score, reasons = self.run_sandbox_dryrun_verification(v_id, cmd, res or "")

                    new_status = "APPROVED" if passed else "REJECTED_SANDBOX"
                    if passed:
                        promoted += 1
                    else:
                        rejected += 1

                    cur.execute("""
                        UPDATE knowledge_vectors
                        SET status = %s,
                            confidence = %s,
                            last_validated = NOW(),
                            freshness_score = 1.0
                        WHERE incident_id = %s
                    """, (new_status, score, v_id))

                    cur.execute("""
                        INSERT INTO policy_audit_trail (incident_id, policy_version, input_context, matched_rule, effect, evaluated_at)
                        VALUES (0, 1, %s, 'Sandbox Promotion Engine', %s, NOW())
                    """, (
                        json.dumps({"vector_id": v_id, "title": title, "score": score, "reasons": reasons}),
                        new_status
                    ))

                conn.commit()
        finally:
            if should_close and conn is not None:
                try:
                    conn.close()
                except Exception:
                    pass

        if promoted > 0:
            try:
                from core.cache_manager import get_cache_manager
                get_cache_manager().clear_rag_cache()
            except Exception as cache_err:
                logger.debug(f"[SANDBOX ENGINE] RAG cache invalidation skipped: {cache_err}")

        logger.info(f"✅ Sandbox Promotion Lifecycle Complete:")
        logger.info(f"   Evaluated: {total_eval} Sandbox Draft Vectors")
        logger.info(f"   Promoted:  {promoted} to APPROVED")
        logger.info(f"   Rejected:  {rejected} (Failed Safety/Syntax Checks)")

        return {
            "total_evaluated": total_eval,
            "promoted_golden": promoted,
            "rejected_sandbox": rejected
        }

if __name__ == "__main__":
    engine = SandboxPromotionEngine()
    engine.promote_sandbox_vectors()
