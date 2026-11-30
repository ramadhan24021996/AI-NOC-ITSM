"""
Enterprise AI OS — Sprint N: Active Cognitive Intelligence Engine
OSI AI Ops

Modul ini mengubah AI dari mode pasif (Reactive) menjadi Proaktif (Active).
AI secara terus-menerus memonitor sistem, menghitung baseline, mendeteksi anomali,
memprediksi kegagalan (Prediction), dan mengeluarkan "Early Warning" sebelum
masalah menjadi Incident (Zero Outage Goal). Melibatkan seluruh fase:
Observation, Correlation, RCA, Prediction, Learning, dll.

Integration: AntiSurgeBackpressureController (Sprint Q)
  - Mencegah surge pada message pipeline via Token Bucket Algorithm
  - P1/CRITICAL bypass throttle
  - Stats dipublish ke dashboard.backpressure
"""

import asyncio
import json
import logging
import os
import psycopg2
from datetime import datetime, timezone
from typing import Dict, Any, List

# ── Sprint Q: Anti-Surge Backpressure Integration ────────────────────────────
from cognition.backpressure_controller import get_backpressure_controller

logger = logging.getLogger("ACTIVE_COGNITION")

DB_HOST = os.environ.get("DB_HOST", "postgres")
DB_PORT = os.environ.get("DB_PORT", "5432")
DB_NAME = os.environ.get("DB_NAME", "osi_system")
DB_USER = os.environ.get("DB_USER", "postgres")
DB_PASSWORD = os.environ.get("DB_PASSWORD", "")

def get_db_connection():
    try:
        from shared.db_pool import get_db_connection as _pool_get_conn
        conn = _pool_get_conn()
        conn.autocommit = True
        return conn
    except Exception:
        try:
            conn = psycopg2.connect(
                host=DB_HOST,
                port=DB_PORT,
                dbname=DB_NAME,
                user=DB_USER,
                password=DB_PASSWORD
            )
            conn.autocommit = True
            return conn
        except Exception as e:
            logger.error(f"Failed to connect to DB: {e}")
            return None
from .active_cognitive_analysis_mixin import ActiveCognitiveAnalysisMixin
from .active_cognitive_learning_mixin import ActiveCognitiveLearningMixin


class ActiveCognitiveEngine(ActiveCognitiveAnalysisMixin, ActiveCognitiveLearningMixin):
    def __init__(self, nc_conn, db_conn=None):
        self.nc = nc_conn
        self.db = db_conn
        self.active_correlations = {}
        # ── Sprint Q: Anti-Surge Backpressure Controller ─────────────────
        self.backpressure = get_backpressure_controller(nc=nc_conn, max_rps=500)
        logger.info("[ACTIVE_COGNITION] Backpressure controller attached.")

    def _borrow_db(self):
        if self.db is not None and getattr(self.db, "closed", 0) == 0:
            return self.db, False
        self.db = None
        conn = get_db_connection()
        return conn, (conn is not None)

    async def start_active_observation(self):
        """
        ACTIVE OBSERVATION LOOP (Passive Mode)
        Mendengarkan telemetry secara real-time via event-driven stream.
        """
        logger.info("[ACTIVE_COGNITION] Starting Sprint N Active Observation Engine...")
        
        # Start Active Polling (Active Mode)
        asyncio.create_task(self._active_polling_loop())
        
        # ── Sprint Q: Start Backpressure Monitor Loop ────────────────────
        asyncio.create_task(self.backpressure.start_monitor_loop())
        logger.info("[ACTIVE_COGNITION] Backpressure monitor loop started.")
        
        if not self.nc:
            logger.error("NATS connection missing.")
            return

        js = self.nc.jetstream()
        
        async def message_handler(msg):
            nacked = False
            try:
                # ── Sprint Q: Backpressure Gate ──────────────────────────
                # Extract priority dari data jika tersedia
                _priority = None
                try:
                    _raw = json.loads(msg.data.decode())
                    _priority = _raw.get("priority") or _raw.get("severity")
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

                allowed = await self.backpressure.check_and_throttle(
                    subject=msg.subject,
                    priority=_priority,
                )
                if not allowed:
                    # Throttled: NAK agar NATS retry setelah backoff (JANGAN timpa dengan ack di finally!)
                    await msg.nak()
                    nacked = True
                    return
                # ── End Backpressure Gate ────────────────────────────────
                await self._process_stream(msg)
            except Exception as e:
                logger.error(f"[ACTIVE_COGNITION] Error processing stream: {e}")
                try:
                    await msg.nak()
                    nacked = True
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed nak exception", exc_info=True)
            finally:
                if not nacked:
                    try:
                        await msg.ack()
                    except Exception:
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)  # Already acked/nacked

        try:
            sub = await js.subscribe("telemetry.>", durable="sprint_n_active_watcher", cb=message_handler)
            logger.info("[ACTIVE_COGNITION] Subscribed to telemetry.> stream via JetStream Callback.")
        except Exception as e:
            logger.error(f"[ACTIVE_COGNITION] Subscription failed: {e}")

    async def _active_polling_loop(self):
        """
        ACTIVE OBSERVATION (Active Mode)
        Berjalan setiap 5 menit untuk bertanya kepada diri sendiri (Curiosity/Investigation)
        """
        while True:
            logger.info("[ACTIVE POLLING] Waking up for 5-minute active investigation cycle...")
            
            # 1. Tanya diri sendiri: Apa ada trend aneh?
            await self._investigate_trends()
            
            # 2. Tanya diri sendiri: Apa ada service restart berulang?
            await self._investigate_restarts()
            
            # 3. Hitung Enterprise Health Score
            await self._calculate_enterprise_health()
            
            await asyncio.sleep(300) # 5 menit


async def daemon_main():
    """Entrypoint for the Active Cognitive daemon."""
    import nats
    logger.info("Initializing Sprint N Active Cognitive Engine Daemon...")
    nats_url = os.environ.get("NATS_URL", "nats://nats:4222")
    try:
        nc = await nats.connect(nats_url, max_reconnect_attempts=5)
        db = get_db_connection()
        engine = ActiveCognitiveEngine(nc_conn=nc, db_conn=db)
        await engine.start_active_observation()
    except Exception as e:
        logger.error(f"Active Cognitive Engine failed to start: {e}")
