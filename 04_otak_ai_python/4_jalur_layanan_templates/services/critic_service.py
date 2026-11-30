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

from engines.critic_engine import AdversarialCriticEngine
from shared.nats_helper import connect_nats_with_retry

logging.basicConfig(level=logging.INFO, format='%(asctime)s - %(name)s - %(levelname)s - %(message)s')
logger = logging.getLogger("CRITIC_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")

async def main():
    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="CRITIC_SERVICE",
    )

    engine = AdversarialCriticEngine()

    async def request_handler(msg):
        reply = msg.reply
        try:
            data = json.loads(msg.data.decode())
            logger.info(f"Processing critic evaluation for action: {data.get('action')}")

            result = await engine.evaluate_action(
                action=data.get("action"),
                severity=data.get("severity"),
                confidence=data.get("confidence"),
                incident_details=data.get("incident_details"),
                embedding=data.get("embedding")
            )
            response = {"status": "success", "result": result}
        except Exception as e:
            logger.error(f"Error processing critic request: {e}")
            response = {"status": "error", "error": str(e)}

        if reply:
            await nc.publish(reply, json.dumps(response).encode())

    # Subscribe to target subject with queue group
    await nc.subscribe("ai.engine.critic", queue="critic-service-group", cb=request_handler)
    logger.info("Critic Service is active and listening on 'ai.engine.critic' (group: critic-service-group).")

    while True:
        await asyncio.sleep(3600)

if __name__ == '__main__':
    asyncio.run(main())
