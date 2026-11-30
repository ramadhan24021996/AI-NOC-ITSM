"""World model and predictive proactive background loops."""

import asyncio
import json
import logging

logger = logging.getLogger("AI_SUPERVISOR.background_loops")


def world_model_loop_sync():
    """Sync step for World Model updater."""
    from engines.rag_engine import get_rag_engine
    from world_model.world_model_updater import WorldModelUpdater
    try:
        db = get_rag_engine()
        db.connect()
        if db.conn:
            updater = WorldModelUpdater(db.conn)
            updater.run_all_engines()
            db.close()
    except Exception as e:
        logger.error(f"[WORLD MODEL LOOP] Error: {e}")


async def world_model_loop_async():
    """Async background task for World Model updates."""
    while True:
        await asyncio.to_thread(world_model_loop_sync)
        await asyncio.sleep(300)


def predictive_loop_sync():
    """Sync step for Predictive Engine."""
    from engines.rag_engine import get_rag_engine
    from predictive.predictive_engine import PredictiveEngine
    try:
        db = get_rag_engine()
        db.connect()
        if db.conn:
            pred_engine = PredictiveEngine(db.conn)
            with db.conn.cursor() as cur:
                cur.execute("SELECT asset_id, criticality, last_telemetry FROM assets WHERE last_telemetry IS NOT NULL LIMIT 50")
                assets = cur.fetchall()
                for asset in assets:
                    asset_id, criticality, telemetry = asset
                    if isinstance(telemetry, str):
                        telemetry = json.loads(telemetry)
                    
                    historical_telemetry = {}
                    cur.execute("""
                        SELECT metric_type, metric_value, EXTRACT(EPOCH FROM timestamp) as ts
                        FROM telemetry_logs
                        WHERE device_name = %s 
                          AND metric_type IN ('disk_usage', 'disk_percent', 'cpu_usage', 'cpu_percent', 'memory_usage', 'memory_percent')
                        ORDER BY timestamp DESC LIMIT 20
                    """, (asset_id,))
                    hist_rows = cur.fetchall()
                    
                    metric_alias_map = {
                        "cpu_percent": "cpu_usage",
                        "memory_percent": "memory_usage",
                        "disk_percent": "disk_usage",
                    }
                    for row in reversed(hist_rows):
                        m_name, m_val, m_ts = row
                        canonical_name = metric_alias_map.get(m_name, m_name)
                        if canonical_name not in historical_telemetry:
                            historical_telemetry[canonical_name] = []
                        historical_telemetry[canonical_name].append([m_ts, float(m_val)])
                        
                    pred_engine.predict_incident(asset_id, telemetry, historical_telemetry, criticality)
            db.close()
    except Exception as e:
        logger.error(f"[PREDICTIVE LOOP] Error: {e}")


async def predictive_loop_async():
    """Async background task for Predictive Engine updates."""
    while True:
        await asyncio.to_thread(predictive_loop_sync)
        await asyncio.sleep(60)
