"""Forensic incident drilldown and OSI-layer active incident DB queries."""

from __future__ import annotations

import json
import logging
import sys
from typing import Any, Dict, List, Optional

logger = logging.getLogger("python_ai_core.services.shift_forensic_db_helper")


def _resolve_conn():
    facade = sys.modules.get(f"{__package__}.shift_forensic_db_helper") if __package__ else None
    if facade and hasattr(facade, "get_db_conn"):
        return facade.get_db_conn()
    from .shift_forensic_db_helper import get_db_conn
    return get_db_conn()


def query_forensic_incident_record(
    db_conn: Optional[Any] = None,
    inc_id_num: Optional[int] = None,
    target_device: Optional[str] = None,
) -> Tuple[Optional[Any], Optional[Any], List[Tuple[Any, ...]]]:
    """Fetch incident row, remediation log row, and evidence logs for Rule #6 drilldown."""
    conn = db_conn or _resolve_conn()
    owns_conn = db_conn is None and conn is not None

    inc_row = None
    rem_row = None
    ev_rows: List[Tuple[Any, ...]] = []

    if not conn:
        return inc_row, rem_row, ev_rows

    try:
        with conn.cursor() as cur:
            if inc_id_num is not None:
                cur.execute(
                    """
                    SELECT incident_id, device_name, COALESCE(layer, 1), COALESCE(flag, 'OPEN'),
                           COALESCE(evidence, ''), execution_time, verification_time, solved_time, "timestamp"
                    FROM incidents
                    WHERE incident_id = %s
                    LIMIT 1
                    """,
                    (inc_id_num,),
                )
                inc_row = cur.fetchone()
            elif target_device:
                cur.execute(
                    """
                    SELECT incident_id, device_name, COALESCE(layer, 1), COALESCE(flag, 'OPEN'),
                           COALESCE(evidence, ''), execution_time, verification_time, solved_time, "timestamp"
                    FROM incidents
                    WHERE LOWER(device_name) = LOWER(%s)
                    ORDER BY incident_id DESC
                    LIMIT 1
                    """,
                    (target_device,),
                )
                inc_row = cur.fetchone()

            if inc_row is None:
                cur.execute(
                    """
                    SELECT incident_id, device_name, COALESCE(layer, 1), COALESCE(flag, 'OPEN'),
                           COALESCE(evidence, ''), execution_time, verification_time, solved_time, "timestamp"
                    FROM incidents
                    ORDER BY incident_id DESC
                    LIMIT 1
                    """
                )
                inc_row = cur.fetchone()

            if inc_row:
                found_id = int(inc_row[0])
                try:
                    cur.execute(
                        """
                        SELECT action_taken, status, executed_at
                        FROM remediation_logs
                        WHERE incident_id = %s
                        ORDER BY executed_at DESC NULLS LAST
                        LIMIT 1
                        """,
                        (found_id,),
                    )
                    rem_row = cur.fetchone()
                except Exception:
                    conn.rollback()

                try:
                    cur.execute(
                        """
                        SELECT evidence_type, metric_snapshot, created_at
                        FROM ai_evidence_logs
                        WHERE incident_id = %s
                        ORDER BY created_at DESC NULLS LAST
                        LIMIT 3
                        """,
                        (found_id,),
                    )
                    ev_rows = cur.fetchall() or []
                except Exception:
                    conn.rollback()
    except Exception as e:
        try:
            conn.rollback()
        except Exception:
            logger.debug("Suppressed rollback exception", exc_info=True)
        logger.debug("[ShiftForensicDBHelper] Forensic query note: %s", e)
    finally:
        if owns_conn and conn:
            try:
                conn.close()
            except Exception:
                logger.debug("Suppressed close exception", exc_info=True)

    return inc_row, rem_row, ev_rows


def query_active_incidents_by_layer(
    db_conn: Optional[Any] = None,
) -> Tuple[Dict[int, List[Dict[str, Any]]], bool]:
    """Query active incidents grouped by OSI Layer (1-7)."""
    conn = db_conn or _resolve_conn()
    owns_conn = db_conn is None and conn is not None

    layer_counts: Dict[int, List[Dict[str, Any]]] = {i: [] for i in range(1, 8)}
    db_queried = False

    if not conn:
        return layer_counts, db_queried

    try:
        with conn.cursor() as cur:
            cur.execute(
                """
                SELECT incident_id,
                       COALESCE(device_name, 'UNKNOWN') AS dev,
                       COALESCE(layer, 1) AS osi_layer,
                       UPPER(COALESCE(flag, 'OPEN')) AS state,
                       LEFT(COALESCE(evidence, 'Anomali telemetri'), 100) AS ev
                FROM incidents
                WHERE UPPER(COALESCE(flag, 'OPEN')) NOT IN ('RESOLVED', 'CLOSED', 'SOLVED')
                ORDER BY incident_id DESC
                LIMIT 50
                """
            )
            rows = cur.fetchall() or []
            for inc_id, dev, l_num, state, ev in rows:
                l = int(l_num or 1)
                if 1 <= l <= 7:
                    layer_counts[l].append(
                        {
                            "id": int(inc_id),
                            "dev": str(dev),
                            "state": str(state),
                            "ev": str(ev),
                        }
                    )
            db_queried = True
    except Exception as e:
        try:
            conn.rollback()
        except Exception:
            logger.debug("Suppressed rollback exception", exc_info=True)
        logger.debug("[ShiftForensicDBHelper] Layer breakdown query error: %s", e)
    finally:
        if owns_conn and conn:
            try:
                conn.close()
            except Exception:
                logger.debug("Suppressed close exception", exc_info=True)

    return layer_counts, db_queried
