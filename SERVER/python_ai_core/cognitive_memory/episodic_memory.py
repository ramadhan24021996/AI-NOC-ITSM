from typing import Dict, Any, List, Optional
from datetime import datetime

import logging
import os
import json
import psycopg2

logger = logging.getLogger(__name__)

class EpisodicMemory:
    def __init__(self):
        self.db_host = os.environ.get("DB_HOST", "postgres")
        self.db_port = os.environ.get("DB_PORT", "5432")
        self.db_name = os.environ.get("DB_NAME", "osi_system")
        self.db_user = os.environ.get("DB_USER", "postgres")
        self.db_password = os.environ.get("DB_PASSWORD", "")

    def _get_conn(self):
        try:
            return psycopg2.connect(
                host=self.db_host, port=self.db_port, dbname=self.db_name, 
                user=self.db_user, password=self.db_password
            )
        except Exception as e:
            logger.error("[EpisodicMemory] Operation failed: %s", e, exc_info=True)
            return None

    def record_event(self, incident_id: str, timestamp: datetime, description: str, telemetry: Optional[Dict[str, Any]] = None):
        conn = self._get_conn()
        if not conn: return
        payload = {
            "description": description or "",
            "telemetry": telemetry if isinstance(telemetry, dict) else ({"raw": telemetry} if telemetry is not None else {}),
        }
        try:
            with conn.cursor() as cur:
                if timestamp is not None:
                    cur.execute("""
                        INSERT INTO incident_events (incident_id, event_type, payload, created_at)
                        VALUES (%s, %s, %s::jsonb, %s)
                    """, (str(incident_id), "MEMORY_RECORD", json.dumps(payload), timestamp))
                else:
                    cur.execute("""
                        INSERT INTO incident_events (incident_id, event_type, payload, created_at)
                        VALUES (%s, %s, %s::jsonb, CURRENT_TIMESTAMP)
                    """, (str(incident_id), "MEMORY_RECORD", json.dumps(payload)))
            conn.commit()
        except Exception as e:
            logger.error("[EpisodicMemory] Operation failed: %s", e, exc_info=True)
            conn.rollback()
        finally:
            conn.close()

    def get_timeline(self, incident_id: str) -> List[Dict[str, Any]]:
        timeline = []
        conn = self._get_conn()
        if not conn: return timeline
        try:
            with conn.cursor() as cur:
                cur.execute("""
                    SELECT event_type, created_at, payload
                    FROM incident_events
                    WHERE incident_id = %s
                    ORDER BY created_at ASC
                """, (str(incident_id),))

                for row in cur.fetchall():
                    payload_val = row[2]
                    if isinstance(payload_val, str):
                        try:
                            payload_val = json.loads(payload_val)
                        except Exception as e:
                            logger.error("[EpisodicMemory] Operation failed: %s", e, exc_info=True)
                            payload_val = {}
                    if not isinstance(payload_val, dict):
                        payload_val = {"raw": payload_val} if payload_val is not None else {}

                    description = payload_val.get("description") or payload_val.get("detail") or payload_val.get("action") or ""
                    data_val = payload_val.get("telemetry") if "telemetry" in payload_val else payload_val

                    timeline.append({
                        "event_type": row[0],
                        "timestamp": row[1].isoformat() if hasattr(row[1], 'isoformat') else row[1],
                        "description": description,
                        "data": data_val
                    })
        except Exception as e:
            logger.error("[EpisodicMemory] Operation failed: %s", e, exc_info=True)
            logging.getLogger(__name__).debug('_ = None suppressed')
        finally:
            conn.close()
        return timeline