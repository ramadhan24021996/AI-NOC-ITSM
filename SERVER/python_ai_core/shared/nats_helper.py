"""
SERVER.python_ai_core.shared.nats_helper
========================================
Shared resilient NATS connection and credential-masking helpers
for AI microservices and daemon workers.
"""

import asyncio
import logging
import re
from typing import Callable, Optional

import nats


def mask_nats_url(url: str) -> str:
    """Masks username/password/token credentials before logging a NATS URI."""
    return re.sub(r"://[^@]+@", "://***@", str(url or ""))


async def connect_nats_with_retry(
    nats_url: str,
    log: logging.Logger,
    *,
    service_name: str = "NATS_SERVICE",
    initial_delay: float = 2.0,
    max_delay: float = 15.0,
    reconnect_time_wait: int = 2,
    max_reconnect_attempts: int = -1,
    error_cb: Optional[Callable] = None,
):
    """Connects to NATS with exponential backoff to handle startup DNS/broker races."""
    safe_url = mask_nats_url(nats_url)
    delay = max(0.5, float(initial_delay))
    attempt = 0

    async def _default_error_cb(err):
        log.warning("[%s] NATS async connection notice: %s", service_name, err)

    while True:
        attempt += 1
        try:
            nc = await nats.connect(
                nats_url,
                reconnect_time_wait=reconnect_time_wait,
                max_reconnect_attempts=max_reconnect_attempts,
                error_cb=error_cb or _default_error_cb,
            )
            log.info("[%s] Connected to NATS at %s (attempt %d).", service_name, safe_url, attempt)
            return nc
        except Exception as err:
            log.warning(
                "[%s] NATS connect attempt %d failed (%s: %s). Retrying in %.1fs...",
                service_name,
                attempt,
                type(err).__name__,
                err,
                delay,
            )
            await asyncio.sleep(delay)
            delay = min(max_delay, delay * 1.5)
