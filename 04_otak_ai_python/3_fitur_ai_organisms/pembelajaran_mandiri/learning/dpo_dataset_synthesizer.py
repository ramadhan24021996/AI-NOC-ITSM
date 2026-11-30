"""
AUTONOMOUS DPO DATASET SYNTHESIZER (AUTO-LoRA FINE-TUNING PIPELINE)
Compiles NOC operator approval/rejection feedback history from Feedback Collector
into standard JSONL DPO (Direct Preference Optimization) format:
  { "prompt": "<incident context>", "chosen": "<approved AI response>", "rejected": "<rejected AI response>" }

Designed for monthly auto-export to fine-tune local LoRA models (Llama-3 / Qwen)
to eliminate 99% Cloud API costs while improving AI accuracy over time.
"""

import logging
import sqlite3
import psycopg2.extras
import os
import json
import time
import hashlib
from typing import Dict, Any, List, Optional
from datetime import datetime, timedelta, timezone

UTC = timezone.utc

from shared.db_pool import PGConnection

logger = logging.getLogger("DPO_DATASET_SYNTHESIZER")

DB_HOST = os.environ.get("DB_HOST", "127.0.0.1")
DB_PORT = os.environ.get("DB_PORT", "5433" if DB_HOST == "127.0.0.1" else "5432")
DB_NAME = os.environ.get("DB_NAME", "osi_system")
DB_USER = os.environ.get("DB_USER", "postgres")
DB_PASSWORD = os.environ.get("DB_PASSWORD", os.environ.get("POSTGRES_PASSWORD", ""))
MIN_DPO_VOLUME_THRESHOLD = 50


from .dpo_sync_mixin import DPOSyncMixin


class DPODatasetSynthesizer(DPOSyncMixin):
    def __init__(self, db_path: Optional[str] = None, output_dir: Optional[str] = None):
        from shared.runtime_paths import get_dpo_dir, get_memory_db_path
        if db_path is None:
            db_path = get_memory_db_path()
        if output_dir is None:
            output_dir = get_dpo_dir()
        self.db_path = db_path
        self.output_dir = output_dir
        os.makedirs(self.output_dir, exist_ok=True)
        self._init_sqlite_cache()

    def _get_pg_connection(self):
        """Returns a PostgreSQL connection to the authoritative osi_system database."""
        conn = PGConnection().__enter__()
        return conn

    def _get_sqlite_connection(self):
        """Returns a local SQLite connection for fallback/cache."""
        conn = sqlite3.connect(self.db_path)
        conn.row_factory = sqlite3.Row
        return conn

    def _close(self, conn):
        try:
            if conn is not None and hasattr(conn, "close"):
                conn.close()
        except Exception:
            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

    def _init_sqlite_cache(self):
        """Initializes local SQLite cache table for offline fallback."""
        conn = self._get_sqlite_connection()
        try:
            os.makedirs(os.path.dirname(self.db_path), exist_ok=True)
            cursor = conn.cursor()
            cursor.execute("""
                CREATE TABLE IF NOT EXISTS dpo_feedback_records (
                    record_id   TEXT PRIMARY KEY,
                    incident_id TEXT NOT NULL,
                    intent      TEXT NOT NULL,
                    device_id   TEXT NOT NULL,
                    prompt      TEXT NOT NULL,
                    chosen      TEXT NOT NULL,
                    rejected    TEXT NOT NULL,
                    operator_id TEXT DEFAULT 'NOC_OPS',
                    feedback_ts TEXT NOT NULL
                )
            """)
            conn.commit()
            logger.info("[DPO SYNTH] SQLite local cache schema ready.")
        except Exception as e:
            logger.error(f"[DPO SYNTH] Failed to init SQLite cache: {e}")
        finally:
            self._close(conn)

    def record_operator_decision(
        self,
        incident_id: str,
        action_proposed: str,
        decision: str,
        prompt_context: str,
        operator_id: str = "NOC_OPS",
        intent: str = "INCIDENT_REMEDIATION",
        device_id: str = "UNKNOWN_DEVICE",
        alternative_recommendation: Optional[str] = None
    ) -> bool:
        """
        Records NOC operator approval or rejection decision as a DPO preference pair in PostgreSQL.
        """
        decision_upper = (decision or "").strip().upper()
        if decision_upper in ("APPROVED", "APPROVE"):
            chosen = action_proposed
            rejected = alternative_recommendation or "Abaikan saran AI dan eskalasi manual"
        else:
            chosen = alternative_recommendation or "Verifikasi manual sebelum mengeksekusi perintah berisiko"
            rejected = action_proposed

        return self.record_feedback(
            incident_id=incident_id,
            intent=intent,
            device_id=device_id,
            prompt=prompt_context,
            chosen_response=chosen,
            rejected_response=rejected,
            operator_id=operator_id
        )

    def synthesize_daily_dataset(self) -> Dict[str, Any]:
        """
        Compiles DPO feedback records for today from PostgreSQL into a JSONL dataset file.
        """
        today_str = datetime.now(UTC).strftime("%Y-%m-%d")
        output_file = os.path.join(self.output_dir, f"dpo_dataset_{today_str}.jsonl")

        pg_conn = None
        try:
            pg_conn = self._get_pg_connection()
            with pg_conn.cursor(cursor_factory=psycopg2.extras.DictCursor) as cur:
                cur.execute("""
                    SELECT prompt, chosen, rejected, domain, device_name, created_at, record_id
                    FROM dpo_training_pairs
                    WHERE created_at >= %s::date
                    ORDER BY created_at ASC;
                """, (today_str,))
                rows = cur.fetchall()
        except Exception as e:
            logger.error(f"[DPO SYNTH] Error reading daily DPO pairs from PostgreSQL: {e}")
            return {"status": "ERROR", "message": str(e)}
        finally:
            self._close(pg_conn)

        if not rows:
            return {
                "status": "NO_DATA",
                "message": f"No DPO feedback records found in PostgreSQL for today ({today_str}).",
                "output_file": None,
                "record_count": 0
            }

        written = 0
        try:
            with open(output_file, "w", encoding="utf-8") as f:
                for row in rows:
                    entry = {
                        "prompt": row["prompt"],
                        "chosen": row["chosen"],
                        "rejected": row["rejected"],
                        "metadata": {
                            "domain": row["domain"],
                            "device_name": row["device_name"],
                            "record_id": row["record_id"],
                            "created_at": str(row["created_at"])
                        }
                    }
                    f.write(json.dumps(entry, ensure_ascii=False) + "\n")
                    written += 1

            size_kb = round(os.path.getsize(output_file) / 1024, 2)
            logger.info(f"[DPO SYNTH] Exported {written} daily DPO pairs from PostgreSQL to {output_file} ({size_kb} KB)")

            return {
                "status": "SUCCESS",
                "output_file": output_file,
                "record_count": written,
                "size_kb": size_kb,
                "date": today_str,
                "lora_ready": True
            }
        except Exception as e:
            logger.error(f"[DPO SYNTH] Failed to synthesize daily dataset: {e}")
            return {"status": "ERROR", "message": str(e)}

    def synthesize_monthly_dataset(self, months_back: int = 1) -> Dict[str, Any]:
        """
        Compiles DPO feedback records from the past N months from PostgreSQL into a JSONL dataset file.
        """
        cutoff = datetime.now(UTC) - timedelta(days=30 * months_back)
        month_label = datetime.now(UTC).strftime("%Y-%m")
        output_file = os.path.join(self.output_dir, f"dpo_dataset_{month_label}.jsonl")

        pg_conn = None
        try:
            pg_conn = self._get_pg_connection()
            with pg_conn.cursor(cursor_factory=psycopg2.extras.DictCursor) as cur:
                cur.execute("""
                    SELECT prompt, chosen, rejected, domain, device_name, created_at, record_id
                    FROM dpo_training_pairs
                    WHERE created_at >= %s
                    ORDER BY created_at ASC;
                """, (cutoff,))
                rows = cur.fetchall()
        except Exception as e:
            logger.error(f"[DPO SYNTH] Error reading monthly DPO pairs from PostgreSQL: {e}")
            return {"status": "ERROR", "message": str(e)}
        finally:
            self._close(pg_conn)

        if len(rows) < MIN_DPO_VOLUME_THRESHOLD:
            logger.warning(f"[DPO EXPORT REJECTED] Total pairs ({len(rows)}) < MIN_DPO_VOLUME_THRESHOLD ({MIN_DPO_VOLUME_THRESHOLD}). Rejecting model optimization claim.")
            return {
                "status": "INSUFFICIENT_VOLUME",
                "message": f"DPO pair count ({len(rows)}) < MIN_DPO_VOLUME_THRESHOLD ({MIN_DPO_VOLUME_THRESHOLD}). Rejecting model optimization claim.",
                "output_file": None,
                "record_count": len(rows),
                "min_required": MIN_DPO_VOLUME_THRESHOLD,
                "lora_ready": False
            }

        written = 0
        try:
            with open(output_file, "w", encoding="utf-8") as f:
                for row in rows:
                    entry = {
                        "prompt": row["prompt"],
                        "chosen": row["chosen"],
                        "rejected": row["rejected"],
                        "metadata": {
                            "domain": row["domain"],
                            "device_name": row["device_name"],
                            "record_id": row["record_id"],
                            "created_at": str(row["created_at"])
                        }
                    }
                    f.write(json.dumps(entry, ensure_ascii=False) + "\n")
                    written += 1

            size_kb = round(os.path.getsize(output_file) / 1024, 2)
            logger.info(f"[DPO SYNTH] Exported {written} DPO pairs from PostgreSQL to {output_file} ({size_kb} KB)")

            return {
                "status": "SUCCESS",
                "output_file": output_file,
                "record_count": written,
                "size_kb": size_kb,
                "period": f"Last {months_back * 30} days",
                "lora_ready": True,
                "compatible_trainers": ["HuggingFace TRL DPOTrainer", "Axolotl", "LLaMA-Factory"]
            }
        except Exception as e:
            logger.error(f"[DPO SYNTH] Failed to synthesize dataset: {e}")
            return {"status": "ERROR", "message": str(e)}

    def get_statistics(self) -> Dict[str, Any]:
        """Returns aggregate statistics of all DPO feedback records in PostgreSQL."""
        pg_conn = None
        try:
            pg_conn = self._get_pg_connection()
            with pg_conn.cursor() as cur:
                cur.execute("SELECT COUNT(*) FROM dpo_training_pairs;")
                total = cur.fetchone()[0]

                cur.execute("SELECT domain, COUNT(*) FROM dpo_training_pairs GROUP BY domain ORDER BY count DESC LIMIT 5;")
                top_domains = [{"domain": r[0], "count": r[1]} for r in cur.fetchall()]

                return {
                    "authoritative_store": "PostgreSQL (osi_system.dpo_training_pairs)",
                    "total_feedback_pairs": total,
                    "top_domains": top_domains
                }
        except Exception as e:
            logger.error(f"[DPO SYNTH] Error getting statistics from PostgreSQL: {e}")
            return {"total_feedback_pairs": 0, "error": str(e)}
        finally:
            self._close(pg_conn)
