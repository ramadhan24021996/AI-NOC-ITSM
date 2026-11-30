"""Canonical thread-safe Circuit Breaker and async retry helpers for Enterprise AI OS."""

import asyncio
import logging
import threading
import time
from functools import wraps
from typing import Any, Callable, Optional, Tuple

logger = logging.getLogger("shared.circuit_breaker")

STATE_CLOSED = "CLOSED"
STATE_OPEN = "OPEN"
STATE_HALF_OPEN = "HALF_OPEN"


class CircuitBreakerError(Exception):
    """Raised when an operation is attempted while the circuit breaker is OPEN."""


CircuitBreakerOpenException = CircuitBreakerError


class CircuitBreaker:
    """Thread-safe Circuit Breaker supporting execute(), check(), allow_request(), and allow_execution()."""

    def __init__(
        self,
        name: Any = "default",
        failure_threshold: int = 5,
        recovery_timeout: Optional[float] = None,
        recovery_timeout_sec: Optional[float] = None,
        cool_off_seconds: Optional[float] = None,
        recovery_time_sec: Optional[float] = None,
    ):
        if isinstance(name, (int, float)) and not isinstance(name, bool):
            failure_threshold = int(name)
            name = "default"
        timeout = next(
            (float(v) for v in (recovery_timeout, recovery_timeout_sec, cool_off_seconds, recovery_time_sec) if v is not None),
            30.0,
        )
        self.name = str(name)
        self.failure_threshold = int(failure_threshold)
        self.recovery_timeout = timeout
        self.recovery_timeout_sec = timeout
        self.cool_off_seconds = timeout
        self.recovery_time_sec = timeout
        self._state = STATE_CLOSED
        self._failure_count = 0
        self._last_failure_time = 0.0
        self.last_state_change = time.time()
        self._lock = threading.RLock()

    @property
    def failures(self) -> int:
        return self._failure_count

    @failures.setter
    def failures(self, value: int) -> None:
        self._failure_count = int(value)

    @property
    def failure_count(self) -> int:
        return self._failure_count

    @failure_count.setter
    def failure_count(self, value: int) -> None:
        self._failure_count = int(value)

    @property
    def last_failure_time(self) -> float:
        return self._last_failure_time

    @last_failure_time.setter
    def last_failure_time(self, value: float) -> None:
        self._last_failure_time = float(value)

    def _evaluate_state(self) -> str:
        with self._lock:
            if self._state == STATE_OPEN:
                elapsed = time.time() - max(self._last_failure_time, self.last_state_change)
                if elapsed >= self.recovery_timeout:
                    self._state = STATE_HALF_OPEN
                    self.last_state_change = time.time()
                    logger.info("[CircuitBreaker:%s] Cooldown expired. Transitioning to HALF_OPEN", self.name)
            return self._state

    @property
    def state(self) -> str:
        return self._evaluate_state()

    @state.setter
    def state(self, value: str) -> None:
        with self._lock:
            self._state = value

    def allow_request(self) -> Tuple[bool, str]:
        current = self._evaluate_state()
        if current == STATE_OPEN:
            return False, "CIRCUIT_BREAKER_OPEN_REJECTED"
        if current == STATE_HALF_OPEN:
            return True, "CIRCUIT_HALF_OPEN_TRIAL"
        return True, "CIRCUIT_CLOSED_ALLOWED"

    def allow_execution(self) -> bool:
        return self.allow_request()[0]

    def check(self) -> None:
        if self._evaluate_state() == STATE_OPEN:
            raise CircuitBreakerError(
                f"Circuit breaker '{self.name}' is OPEN. Fast-failing request (failures={self._failure_count})."
            )

    def record_success(self) -> None:
        with self._lock:
            if self._failure_count > 0 or self._state != STATE_CLOSED:
                logger.info("[CircuitBreaker:%s] Operation succeeded. Circuit reset to CLOSED", self.name)
            self._failure_count = 0
            self._state = STATE_CLOSED
            self.last_state_change = time.time()

    _on_success = record_success

    def record_failure(self) -> None:
        with self._lock:
            now = time.time()
            self._failure_count += 1
            self._last_failure_time = now
            if self._state == STATE_HALF_OPEN or self._failure_count >= self.failure_threshold:
                if self._state != STATE_OPEN:
                    logger.error(
                        "[CircuitBreaker:%s] Failure threshold (%d) reached. Circuit OPEN for %.1fs",
                        self.name,
                        self._failure_count,
                        self.recovery_timeout,
                    )
                self._state = STATE_OPEN
                self.last_state_change = now

    _on_failure = record_failure

    def execute(self, func: Callable, *args, **kwargs) -> Any:
        self.check()
        try:
            result = func(*args, **kwargs)
            self.record_success()
            return result
        except Exception:
            self.record_failure()
            raise


def with_circuit_breaker(cb: CircuitBreaker):
    """Decorator to apply a shared circuit breaker to an async function."""
    def decorator(func: Callable[..., Any]):
        @wraps(func)
        async def wrapper(*args, **kwargs):
            cb.check()
            try:
                result = await func(*args, **kwargs)
                cb.record_success()
                return result
            except Exception:
                cb.record_failure()
                raise
        return wrapper
    return decorator


def retry_with_backoff(
    max_retries: int = 3,
    initial_delay: float = 1.0,
    backoff_factor: float = 2.0,
    exception_types: tuple = (Exception,),
):
    """Decorator for exponential backoff retries on async functions."""
    def decorator(func: Callable[..., Any]):
        @wraps(func)
        async def wrapper(*args, **kwargs):
            delay = initial_delay
            for attempt in range(max_retries + 1):
                try:
                    return await func(*args, **kwargs)
                except exception_types as err:
                    if isinstance(err, CircuitBreakerError) or attempt == max_retries:
                        raise
                    logger.warning("[Retry] Attempt %d failed for %s (%s). Retrying in %.1fs...", attempt + 1, func.__name__, err, delay)
                    await asyncio.sleep(delay)
                    delay *= backoff_factor
        return wrapper
    return decorator
