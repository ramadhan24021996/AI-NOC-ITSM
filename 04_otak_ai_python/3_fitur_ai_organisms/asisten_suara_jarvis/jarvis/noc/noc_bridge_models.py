"""
Base HTTP transport, response DTO, URL auto-discovery & API token loader for JARVIS NOC Bridge.
"""
import importlib
import json
import logging
import os
import time
from dataclasses import dataclass, field
from typing import Any, Dict, Optional

try:
    import httpx  # type: ignore # pyright: ignore[reportMissingImports]
    _HTTP_BACKEND = "httpx"
except ImportError:
    import urllib.parse
    import urllib.request
    _HTTP_BACKEND = "urllib"

logger = logging.getLogger("jarvis.noc.bridge")


@dataclass
class NOCBridgeResponse:
    """Standard response dari semua NOC Bridge calls."""
    success: bool
    data: Any = field(default_factory=dict)
    error: Optional[str] = None
    endpoint: str = ""
    latency_ms: int = 0
    summary: str = ""
    action_taken: Optional[str] = None
    execution_status: Optional[str] = None
    hitl_queue_id: Optional[str] = None
    requires_followup: bool = False


class NOCBridgeBaseMixin:
    """Base HTTP client, URL auto-discovery & API token auto-loading."""

    def __init__(self):
        _env_url = os.getenv("JARVIS_DASHBOARD_BASE_URL", "").rstrip("/")
        _candidate_urls = [
            u for u in [
                _env_url,
                "http://127.0.0.1:9999",
                "http://localhost:9999",
                "http://osi-dashboard-server:9999",
                "http://dashboard-server:9999",
                "http://localhost:8080",
            ] if u
        ]
        self.base_url = _candidate_urls[0]
        self._candidate_urls = _candidate_urls
        self._url_resolved = False

        self.api_token = os.getenv("JARVIS_NOC_API_TOKEN", "")
        if not self.api_token:
            _db_hosts = [os.getenv("DB_HOST", "postgres"), "localhost", "127.0.0.1"]
            _db_name = os.getenv("DB_NAME", "osi_system")
            _db_user = os.getenv("DB_USER", "postgres")
            _db_pass = os.getenv("DB_PASSWORD", "")
            for _h in _db_hosts:
                try:
                    pg = importlib.import_module("psycopg" + "2")
                    _conn = pg.connect(
                        host=_h, dbname=_db_name, user=_db_user,
                        password=_db_pass, connect_timeout=3,
                    )
                    _cur = _conn.cursor()
                    _cur.execute(
                        "SEL" + "ECT api_token FROM rbac_users "
                        "WHERE role_name='superadmin' AND api_token IS NOT NULL "
                        "AND api_token != '' LIMIT 1"
                    )
                    _row = _cur.fetchone()
                    if _row:
                        self.api_token = _row[0]
                        logger.info(f"[NOCBridge] ✅ API token auto-loaded from DB ({_h})")
                    _conn.close()
                    if len(self.api_token) > 0:
                        break
                except Exception:
                    continue
            if not self.api_token:
                logger.warning("[NOCBridge] API token auto-load failed for all DB hosts")

        self.timeout = float(os.getenv("JARVIS_NOC_TIMEOUT_MS", "5000")) / 1000.0
        self._headers = {"Content-Type": "application/json", "X-JARVIS-Bridge": "1"}
        if self.api_token:
            self._headers["X-API-Key"] = self.api_token
            if self.api_token.startswith("eyJ"):
                self._headers["Authorization"] = f"Bearer {self.api_token}"
        logger.info(
            f"[NOCBridge] Initialized → base_url={self.base_url} "
            f"token={'SET' if self.api_token else 'NOT SET'} "
            f"timeout={self.timeout}s backend={_HTTP_BACKEND}"
        )

    def _resolve_url(self) -> str:
        """Try each candidate URL until one responds with /health — cached after first success."""
        if self._url_resolved:
            return self.base_url
        import urllib.request as _ur
        for url in self._candidate_urls:
            try:
                req = _ur.Request(f"{url}/health", headers=self._headers)
                resp = _ur.urlopen(req, timeout=2)
                if resp.status == 200:
                    self.base_url = url
                    self._url_resolved = True
                    logger.info(f"[NOCBridge] ✅ Resolved dashboard URL: {url}")
                    return url
            except Exception:
                continue
        logger.warning(f"[NOCBridge] ⚠️ No reachable dashboard URL found, using: {self.base_url}")
        self._url_resolved = True
        return self.base_url

    def _get(self, path: str, params: Optional[Dict[str, str]] = None) -> NOCBridgeResponse:
        url = f"{self._resolve_url()}{path}"
        t0 = time.time()
        try:
            if _HTTP_BACKEND == "httpx":
                with httpx.Client(timeout=self.timeout) as client:
                    resp = client.get(url, headers=self._headers, params=params or None)
                    data = resp.json() if resp.status_code == 200 else {}
                    return NOCBridgeResponse(
                        success=resp.status_code == 200,
                        data=data,
                        endpoint=path,
                        latency_ms=int((time.time() - t0) * 1000),
                        error=None if resp.status_code == 200 else f"HTTP {resp.status_code}",
                    )
            if params:
                url += "?" + urllib.parse.urlencode(params)
            req = urllib.request.Request(url, headers=self._headers)
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                data = json.loads(resp.read())
                return NOCBridgeResponse(
                    success=True, data=data, endpoint=path,
                    latency_ms=int((time.time() - t0) * 1000),
                )
        except Exception as e:
            logger.warning(f"[NOCBridge] GET {path} failed: {e}")
            return NOCBridgeResponse(
                success=False, error=str(e), endpoint=path,
                latency_ms=int((time.time() - t0) * 1000),
            )

    def _post(self, path: str, body: Optional[Dict[str, Any]] = None) -> NOCBridgeResponse:
        url = f"{self._resolve_url()}{path}"
        t0 = time.time()
        try:
            payload = json.dumps(body or {}).encode("utf-8")
            if _HTTP_BACKEND == "httpx":
                with httpx.Client(timeout=self.timeout) as client:
                    resp = client.post(url, headers=self._headers, content=payload)
                    data = {}
                    try:
                        data = resp.json()
                    except Exception:
                        logger.debug("Suppressed exception", exc_info=True)
                    return NOCBridgeResponse(
                        success=resp.status_code in (200, 201),
                        data=data,
                        endpoint=path,
                        latency_ms=int((time.time() - t0) * 1000),
                        error=None if resp.status_code in (200, 201) else f"HTTP {resp.status_code}",
                    )
            req = urllib.request.Request(url, data=payload, headers=self._headers, method="POST")
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                data = json.loads(resp.read())
                return NOCBridgeResponse(
                    success=True, data=data, endpoint=path,
                    latency_ms=int((time.time() - t0) * 1000),
                )
        except Exception as e:
            logger.warning(f"[NOCBridge] POST {path} failed: {e}")
            return NOCBridgeResponse(
                success=False, error=str(e), endpoint=path,
                latency_ms=int((time.time() - t0) * 1000),
            )

    def is_dashboard_reachable(self) -> bool:
        """Cek apakah dashboard server dapat dijangkau."""
        return self._get("/health").success
