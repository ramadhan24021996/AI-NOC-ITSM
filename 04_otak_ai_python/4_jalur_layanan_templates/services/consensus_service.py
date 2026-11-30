import asyncio
import json
import logging
import os
import sys

# Add parent directory to sys.path to allow imports of peer modules
from pathlib import Path as _Path
_MOL_DIR = next(
    (str(_p / '2_penghubung_ai_molecules') for _p in _Path(__file__).resolve().parents if (_p / '2_penghubung_ai_molecules').is_dir()),
    '/app/2_penghubung_ai_molecules',
)
if _MOL_DIR not in sys.path:
    sys.path.insert(0, _MOL_DIR)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()

from engines.consensus_engine import ConsensusEngine
from shared.nats_helper import connect_nats_with_retry

logging.basicConfig(level=logging.INFO, format='%(asctime)s - %(name)s - %(levelname)s - %(message)s')
logger = logging.getLogger("CONSENSUS_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")

async def main():
    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="CONSENSUS_SERVICE",
    )

    engine = ConsensusEngine()

    async def request_handler(msg):
        reply = msg.reply
        try:
            data = json.loads(msg.data.decode())
            logger.info(f"Processing consensus request for site: {data.get('site_id')}")
            incident_details = data.get("incident_details")
            if not incident_details and data.get("flag"):
                incident_details = f"ID: {data.get('incident_id')} | Type: {data.get('flag')} | Symptoms: {data.get('evidence', '')}"

            historical_context = data.get("historical_context")
            if not historical_context and data.get("rag_context"):
                historical_context = data.get("rag_context")

            severity_score = data.get("severity_score", 30)
            if data.get("policy_data") and isinstance(data.get("policy_data"), dict):
                severity_score = int(data.get("policy_data").get("min_confidence", 50))

            verdict = await engine.get_consensus_verdict(
                incident_details=incident_details,
                historical_context=historical_context or [],
                severity_score=severity_score,
                pattern=data.get("pattern", "WEIGHTED CONFIDENCE")
            )
            response = {"status": "success", "verdict": verdict}
        except Exception as e:
            logger.error(f"Error processing consensus request: {e}")
            response = {"status": "error", "error": str(e)}

        if reply:
            await nc.publish(reply, json.dumps(response).encode())

    # Subscribe to target subject with queue group
    await nc.subscribe("ai.engine.consensus", queue="consensus-service-group", cb=request_handler)
    logger.info("Consensus Service is active and listening on 'ai.engine.consensus' (group: consensus-service-group).")

    # Keep running
    while True:
        await asyncio.sleep(3600)

if __name__ == '__main__':
    asyncio.run(main())
