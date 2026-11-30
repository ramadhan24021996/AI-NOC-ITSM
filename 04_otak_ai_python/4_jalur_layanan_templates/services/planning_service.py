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

from planning.goal_engine import GoalEngine
from planning.decision_engine import DecisionEngine
from shared.nats_helper import connect_nats_with_retry

logging.basicConfig(level=logging.INFO, format='%(asctime)s - %(name)s - %(levelname)s - %(message)s')
logger = logging.getLogger("PLANNING_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")

async def daemon():
    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="PLANNING_SERVICE",
    )

    goal_engine = GoalEngine()
    decision_engine = DecisionEngine()

    async def request_handler(msg):
        reply = msg.reply
        try:
            data = json.loads(msg.data.decode())
            action = data.get("action")
            confidence = data.get("confidence")
            risk = data.get("risk")
            severity = data.get("severity")
            policy_effect = data.get("policy_effect")
            force_hitl = bool(data.get("force_hitl", False))
            trust_score = data.get("trust_score", 0.0)
            cpu_load_pct = data.get("cpu_load_pct", 0.0)

            goal_alignment = goal_engine.evaluate_alignment(action, confidence, risk)

            decision_res = decision_engine.decide(
                action=action,
                confidence=confidence,
                risk=risk,
                severity=severity,
                policy_effect=policy_effect,
                trust_score=trust_score if trust_score is not None else 0.0,
                cpu_load_pct=cpu_load_pct if cpu_load_pct is not None else 0.0,
                goal_alignment=goal_alignment,
                force_hitl=force_hitl,
            )

            response = {"status": "success", "decision": decision_res, "goal_alignment": goal_alignment}
        except Exception as e:
            logger.error(f"Error processing planning request: {e}")
            response = {"status": "error", "error": str(e)}

        if reply:
            await nc.publish(reply, json.dumps(response).encode())

    await nc.subscribe("ai.engine.planning", queue="planning-service-group", cb=request_handler)
    logger.info("Planning Service is active and listening on 'ai.engine.planning' (group: planning-service-group).")

    while True:
        await asyncio.sleep(3600)

async def main():
    await daemon()

if __name__ == '__main__':
    asyncio.run(main())
