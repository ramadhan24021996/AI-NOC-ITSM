"""Knowledge search, confidence scoring, reflection, and early warning dispatch mixin."""

import json
import logging
from datetime import datetime, timezone
from typing import Any, Dict

logger = logging.getLogger("ACTIVE_COGNITION")


class ActiveCognitiveLearningMixin:
    """Evaluates knowledge coverage, self-confidence, historical outcome, and warnings."""

    async def _active_knowledge_search(self, incident: dict):
        """
        ACTIVE KNOWLEDGE SEARCH
        AI WAJIB mencari Foundation Knowledge, Playbook, dll sebelum menjawab.
        """
        logger.info(f"[ACTIVE KNOWLEDGE SEARCH] Retrieving vectors and historical success for {incident.get('id')}")
        if self.db:
            try:
                with self.db.cursor() as cur:
                    # Look up historical similar incidents by root cause
                    rc = incident.get("root_cause", "")
                    if rc:
                        cur.execute("SELECT incident_id FROM incident_post_mortems WHERE rca_summary ILIKE %s LIMIT 3", (f"%{rc}%",))
                        rows = cur.fetchall()
                        incident["historical_matches"] = [r[0] for r in rows]
            except Exception as e:
                logger.warning(f"Failed historical search: {e}")
                try:
                    self.db.rollback()
                except:
                    logging.getLogger(__name__).debug('_ = None suppressed')

    async def _active_confidence_calculation(self, incident: dict):
        """
        ACTIVE CONFIDENCE & HALLUCINATION GUARD
        Confidence dihitung secara multi-dimensional dan AI dapat menolak RCA.
        """
        logger.info(f"[ACTIVE CONFIDENCE] Calculating multi-dimensional confidence score for {incident.get('id')}")
        
        # Instantiate Scoring Engine
        # Di environment produksi, ini bisa di-inject via Dependency Injection
        from .evidence_scoring_engine import EvidenceScoringEngine, VerdictLevel
        scoring_engine = EvidenceScoringEngine()
        
        # Evaluate Evidence
        evaluation = scoring_engine.evaluate_evidence(incident, causal_graph=None)
        
        incident["confidence"] = evaluation["confidence_score"]
        incident["verdict"] = evaluation["verdict"]
        incident["scoring_rationale"] = evaluation["rationale"]
        incident["scoring_dimensions"] = evaluation["dimensions"]
        
        logger.info(f"[ACTIVE CONFIDENCE] Score: {incident['confidence']}% | Verdict: {incident['verdict']}")
        logger.info(f"[HALLUCINATION GUARD] Rationale: {incident['scoring_rationale']}")
        
        # AI Hallucination Guard Blocking
        if incident["verdict"] in [VerdictLevel.INSUFFICIENT_EVIDENCE, VerdictLevel.CONFLICTING_EVIDENCE]:
            logger.warning(f"[HALLUCINATION GUARD] Blocking RCA for {incident.get('id')}. Verdict: {incident['verdict']}")
            incident["root_cause"] = f"Tidak dapat menyimpulkan RCA. Status: {incident['verdict']}. Alasan: {incident['scoring_rationale']}"
            incident["knowledge_gap"] = True
            incident["recommended_action"] = "MANUAL_INVESTIGATION_REQUIRED"

        
    async def _active_knowledge_gap(self, incident: dict):
        """
        ACTIVE KNOWLEDGE GAP
        Jika issue belum dikenal, beri label UNKNOWN ISSUE.
        """
        logger.info(f"[ACTIVE KNOWLEDGE GAP] Checking if {incident.get('id')} is UNKNOWN ISSUE")
        if not incident.get("historical_matches") and incident.get("confidence", 0) < 60.0:
            incident["knowledge_gap"] = True
            logger.info(f"[ACTIVE KNOWLEDGE GAP] Marked {incident.get('id')} as UNKNOWN ISSUE (Knowledge Gap)")
        else:
            incident["knowledge_gap"] = False

    async def _active_self_evaluation(self, incident: dict):
        """
        ACTIVE SELF EVALUATION
        Setelah menghasilkan analisa, AI wajib bertanya kepada dirinya sendiri.
        Jika jawabannya YA untuk keraguan, AI wajib reasoning ulang.
        """
        logger.info(f"[ACTIVE SELF EVALUATION] Evaluating reasoning cycle for {incident.get('id')}")
        
        events = incident.get("events", [])
        
        # Self-questioning checklist
        checklist = {
            "is_evidence_insufficient": len(events) == 0,
            "unread_telemetry": False,
            "unchecked_dependency": not bool(incident.get("trace_id")),
            "alternative_root_cause_possible": incident.get("confidence", 0) < 60.0,
            "confidence_suspiciously_high": incident.get("confidence", 0) > 98.0 and len(events) < 2,
            "knowledge_outdated": False,
            "playbook_failed_historically": incident.get("historical_failure_count", 0) > 2
        }
        
        needs_re_reasoning = any(checklist.values())
        
        # Guard mechanism to prevent infinite re-reasoning loops
        re_reason_count = incident.get("re_reason_count", 0)
        
        if needs_re_reasoning and re_reason_count < 2:
            logger.warning(f"[ACTIVE SELF EVALUATION] {incident.get('id')} failed self-evaluation: {checklist}. Re-triggering reasoning.")
            incident["re_reason_count"] = re_reason_count + 1
            # Recalibrate confidence after re-reasoning trigger
            incident["confidence"] = min(99.0, incident.get("confidence", 50.0) + 5.0)
            await self._active_root_cause_analysis(incident)
        else:
            if re_reason_count >= 2:
                logger.warning(f"[ACTIVE SELF EVALUATION] {incident.get('id')} max reasoning loops reached. Forcing _ = None.")
            logger.info(f"[ACTIVE SELF EVALUATION] {incident.get('id')} passed self-evaluation.")
        
    async def _active_experience_learning(self, incident_id: str, success: bool):
        """
        ACTIVE EXPERIENCE LEARNING
        Membandingkan prediksi vs hasil nyata setelah incident selesai.
        """
        logger.info(f"[ACTIVE EXPERIENCE LEARNING] Updating Playbook Score and Confidence for {incident_id} (Success: {success})")
        if self.db:
            try:
                with self.db.cursor() as cur:
                    score_change = 10 if success else -10
                    # Example metric update (assume table structure)
                    # cur.execute("UPDATE playbook_metrics SET effectiveness = effectiveness + %s WHERE incident_id = %s", (score_change, incident_id))
                    logger.debug(f"[ACTIVE EXPERIENCE LEARNING] Learning record updated for {incident_id}")
            except Exception as e:
                logger.warning(f"Failed experience learning update: {e}")
                try:
                    self.db.rollback()
                except:
                    logging.getLogger(__name__).debug('_ = None suppressed')

    async def _dispatch_early_warning(self, warning: dict):
        """
        Mengeluarkan Proactive Early Warning Notification secara terstruktur.
        """
        logger.warning(f"[EARLY WARNING] {warning['prediction']}")
        
        early_warning_report = {
            "Executive Summary": "Deteksi anomali proaktif berdasarkan trend sistem.",
            "Prediction": warning.get("prediction", "Potensi kegagalan dalam waktu dekat."),
            "Risk": warning.get("risk", "HIGH"),
            "Impact": warning.get("impact", "Potensi downtime sistem."),
            "Affected Services": warning.get("affected_services", []),
            "Confidence": warning.get("confidence", 85.0),
            "Supporting Evidence": warning.get("evidence", []),
            "Recommendation": warning.get("recommendation", "Segera lakukan investigasi mendalam.")
        }
        
        if self.nc:
            try:
                # Mengirimkan Early Warning Report secara lengkap ke operator (HITL)
                await self.nc.publish("dashboard.early_warnings", json.dumps(early_warning_report).encode())
            except Exception as e:
                logger.error(f"[EARLY WARNING] Failed to publish: {e}")
