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

from shared import db_pool
from shared.nats_helper import connect_nats_with_retry

logging.basicConfig(level=logging.INFO, format='%(asctime)s - %(name)s - %(levelname)s - %(message)s')
logger = logging.getLogger("DLQ_SERVICE")

NATS_URL = os.environ.get("NATS_URL", "nats://nats:4222")

def get_db_connection():
    try:
        return db_pool.get_db_connection()
    except Exception as e:
        logger.error(f"Failed to connect to database: {e}")
        return None

def _persist_dlq_sync(subject: str, data: dict):
    conn = get_db_connection()
    if not conn:
        return
    try:
        with conn.cursor() as cur:
            reason = data.get("error_reason") or f"DLQ event on {subject}"
            site_id = data.get("site_id") or "global"
            cur.execute("""
                INSERT INTO dlq_hybrid (payload, reason, status, site_id, created_at)
                VALUES (%s, %s, %s, %s, NOW())
            """, (json.dumps(data), reason, "PENDING", site_id))
            conn.commit()
    except Exception as db_err:
        logger.error(f"Failed to insert into dlq_hybrid: {db_err}")
        try:
            conn.rollback()
        except Exception:
            pass
    finally:
        try:
            conn.close()
        except Exception:
            pass

async def daemon():
    nc = await connect_nats_with_retry(
        NATS_URL,
        logger,
        service_name="DLQ_SERVICE",
    )

    async def dlq_handler(msg):
        subject = msg.subject
        try:
            data = json.loads(msg.data.decode())
            logger.warning(f"Received DLQ message on {subject}: {data}")
            await asyncio.to_thread(_persist_dlq_sync, subject, data)
        except Exception as e:
            logger.error(f"Error processing DLQ message: {e}")

    await nc.subscribe("dlq.site.*", cb=dlq_handler)
    logger.info("DLQ Service is active and listening on 'dlq.site.*'.")

    while True:
        await asyncio.sleep(3600)

async def main():
    await daemon()

if __name__ == '__main__':
    asyncio.run(main())
