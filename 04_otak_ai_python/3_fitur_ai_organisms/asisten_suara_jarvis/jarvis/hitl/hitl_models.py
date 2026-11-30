"""HITL enums, queue/result dataclasses, notification, and queue helper mixin."""

import logging
import time
from dataclasses import dataclass, field
from enum import Enum
from typing import Any, Dict, List, Optional

logger = logging.getLogger("jarvis.hitl.feedback")


class HITLDecision(str, Enum):
    APPROVE  = "APPROVE"
    REJECT   = "REJECT"
    ESCALATE = "ESCALATE"
    DEFER    = "DEFER"
    OVERRIDE = "OVERRIDE"


@dataclass
class HITLQueueItem:
    """Satu aksi yang menunggu approval manusia."""
    queue_id: str
    incident_id: str
    device: str
    candidate_action: str
    risk_level: str
    risk_score: float
    blast_radius: int
    policy_effect: str
    llm_confidence: float
    created_at: float = field(default_factory=time.time)
    status: str = "PENDING"          # PENDING | APPROVED | REJECTED | ESCALATED | EXPIRED
    decided_by: Optional[str] = None
    decided_at: Optional[float] = None
    decision_note: str = ""
    notify_channels: List[str] = field(default_factory=lambda: ["jarvis", "telegram"])


@dataclass
class HITLDecisionResult:
    """Hasil keputusan HITL."""
    queue_id: str
    incident_id: str
    decision: HITLDecision
    executed: bool = False
    message: str = ""
    next_action: str = ""      # EXECUTE | CANCEL | ESCALATE_L2 | ESCALATE_L3


class HITLQueueHelpersMixin:
    """Formatting, expiry cleanup, and callback helper methods for JarvisHITLFeedback."""

    def format_notification(self, item: HITLQueueItem) -> str:
        """Format notifikasi HITL untuk ditampilkan ke operator via JARVIS/Telegram."""
        wait_icon = {"HIGH": "🔴", "MEDIUM": "🟠", "LOW": "🟡"}.get(item.risk_level, "⚠️")
        return (
            f"{wait_icon} [HITL APPROVAL REQUIRED]\n"
            f"┌─ Queue ID  : {item.queue_id}\n"
            f"├─ Insiden   : {item.incident_id}\n"
            f"├─ Device    : {item.device}\n"
            f"├─ Aksi      : {item.candidate_action}\n"
            f"├─ Risk      : {item.risk_level} (Score: {item.risk_score:.2f})\n"
            f"├─ Blast R.  : {item.blast_radius} node terpengaruh\n"
            f"├─ AI Conf.  : {item.llm_confidence:.0%}\n"
            f"└─ Policy    : {item.policy_effect}\n\n"
            f"Ketik: 'Jarvis, approve {item.incident_id}' atau "
            f"'Jarvis, reject {item.incident_id}'"
        )

    def _send_notification(self, message: str, channels: List[str]) -> None:
        """Kirim notifikasi ke channels yang dikonfigurasi."""
        logger.info(f"[HITLFeedback] NOTIFICATION → channels={channels}")
        if self._notify_callback:
            try:
                self._notify_callback(message, channels)
            except Exception as e:
                logger.warning(f"[HITLFeedback] Notify callback failed: {e}")

    def _execute_action(self, item: HITLQueueItem) -> bool:
        """Panggil execution callback jika tersedia."""
        if self._execution_callback:
            try:
                return bool(self._execution_callback(item))
            except Exception as e:
                logger.error(f"[HITLFeedback] Execution callback error: {e}")
                return False
        logger.info(f"[HITLFeedback] No execution callback — action logged: {item.candidate_action}")
        return True

    # ── Queue Management ──────────────────────────────────────────────────────

    def get_pending_items(self) -> List[HITLQueueItem]:
        """Daftar semua aksi yang menunggu approval."""
        self._cleanup_expired()
        return [item for item in self._queue.values() if item.status == "PENDING"]

    def pending_count(self) -> int:
        self._cleanup_expired()
        return sum(1 for item in self._queue.values() if item.status == "PENDING")

    def _cleanup_expired(self) -> None:
        """Hapus item yang sudah expired dari queue."""
        now = time.time()
        expired = [
            qid for qid, item in self._queue.items()
            if now - item.created_at > self._ttl_seconds
        ]
        for qid in expired:
            item = self._queue.pop(qid, None)
            if item:
                inc_key = item.incident_id.upper()
                self._incident_map.pop(inc_key, None)
                logger.info(f"[HITLFeedback] Expired queue item removed: {qid}")

    def format_queue_summary(self) -> str:
        """Format ringkasan queue untuk JARVIS."""
        pending = self.get_pending_items()
        if not pending:
            return "✅ Tidak ada aksi yang menunggu HITL approval."
        lines = [f"⚠️ {len(pending)} aksi menunggu approval:\n"]
        for item in pending:
            age_min = int((time.time() - item.created_at) / 60)
            lines.append(
                f"  • [{item.risk_level}] {item.incident_id}: "
                f"{item.candidate_action} pada {item.device} "
                f"(menunggu {age_min} menit)"
            )
        return "\n".join(lines)
