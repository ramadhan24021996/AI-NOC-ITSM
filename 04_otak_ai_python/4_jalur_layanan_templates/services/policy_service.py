import asyncio
import json
import logging
import os
import sys

from pathlib import Path as _Path
_MOL_DIR = next(
    (str(_p / '2_penghubung_ai_molecules') for _p in _Path(__file__).resolve().parents if (_p / '2_penghubung_ai_molecules').is_dir()),
    '/app/2_penghubung_ai_molecules',
)
if _MOL_DIR not in sys.path:
    sys.path.insert(0, _MOL_DIR)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

from engines.policy_engine import PolicyEngine
from shared import db_pool
from shared.nats_helper import connect_nats_with_retry

logging.basicConfig(level=logging.INFO, format='%(asctime)s - %(name)s - %(levelname)s - %(message)s')
logger = logging.getLogger("POLICY_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")

def get_db_conn():
    try:
        return db_pool.get_db_connection()
    except Exception as e:
        logger.error(f"Failed to connect to database in policy service: {e}")
        return None

def _evaluate_sync(engine: PolicyEngine, data: dict) -> str:
    conn = get_db_conn()
    try:
        return engine.evaluate_policy(
            conn=conn,
            confidence=data.get("confidence"),
            risk=data.get("risk"),
            severity=data.get("severity"),
            action_type=data.get("action_type", ""),
            incident_id=data.get("incident_id"),
            trust_score=data.get("trust_score"),
            blast_radius=data.get("blast_radius"),
            site_criticality=data.get("site_criticality"),
            agent_name=data.get("agent_name"),
        )
    finally:
        if conn is not None:
            try:
                conn.close()
            except Exception:
                pass

async def main():
    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="POLICY_SERVICE",
    )

    engine = PolicyEngine()

    async def request_handler(msg):
        reply = msg.reply
        try:
            data = json.loads(msg.data.decode())
            logger.info(f"Processing policy evaluation for incident ID: {data.get('incident_id')}")
            effect = await asyncio.to_thread(_evaluate_sync, engine, data)
            response = {"status": "success", "effect": effect}
        except Exception as e:
            logger.error(f"Error processing policy request: {e}")
            response = {"status": "error", "error": str(e)}

        if reply:
            await nc.publish(reply, json.dumps(response).encode())

    # Subscribe to target subject with queue group
    await nc.subscribe("ai.engine.policy", queue="policy-service-group", cb=request_handler)
    logger.info("Policy Service is active and listening on 'ai.engine.policy' (group: policy-service-group).")

    while True:
        await asyncio.sleep(3600)

if __name__ == '__main__':
    asyncio.run(main())
