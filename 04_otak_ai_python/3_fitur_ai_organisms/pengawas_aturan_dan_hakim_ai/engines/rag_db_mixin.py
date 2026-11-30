"""Database connection pooling and lifecycle mixin for RAGEngine."""

import logging
import os
import threading
import time

import psycopg2
from psycopg2.pool import ThreadedConnectionPool

logger = logging.getLogger("RAG_ENGINE")

_POOL_LOCK = threading.Lock()
_POOL_MIN = 2
_POOL_MAX = 15
_POOL_TIMEOUT = 15
_POOL_MAX_AGE = 1800


class RAGConnectionMixin:
    """Manages PostgreSQL ThreadedConnectionPool and context manager lifecycle."""

    def _build_dsn_kwargs(self):
        return dict(
            host=self.db_host,
            port=int(self.db_port),
            database=self.db_name,
            user=self.user,
            password=self.password,
            # TCP keepalives — koneksi idle tidak zombie setelah 60 detik
            keepalives=1,
            keepalives_idle=60,
            keepalives_interval=10,
            keepalives_count=5,
            # Connection timeout
            connect_timeout=10,
            # Auto-kill koneksi yang stuck idle-in-transaction > 30 detik
            options='-c idle_in_transaction_session_timeout=30000',
        )

    def _init_pool(self):
        rag_cls = type(self)
        """Inisialisasi pool hanya sekali (singleton). Thread-safe. Auto-recycles every 30min."""
        with _POOL_LOCK:
            # Auto-recycle pool if too old (stale connection prevention)
            pool_age = time.time() - (rag_cls._pool_init_time or 0)
            if rag_cls._pool and not rag_cls._pool.closed and pool_age > _POOL_MAX_AGE:
                logger.info(f"[RAG POOL] Recycling pool after {int(pool_age)}s (max_age={_POOL_MAX_AGE}s)")
                try:
                    rag_cls._pool.closeall()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                rag_cls._pool = None

            if rag_cls._pool is None or rag_cls._pool.closed:
                try:
                    rag_cls._pool = ThreadedConnectionPool(
                        _POOL_MIN, _POOL_MAX,
                        **self._build_dsn_kwargs()
                    )
                    rag_cls._pool_init_time = time.time()
                    logger.info(f"[RAG POOL] Initialized (min={_POOL_MIN}, max={_POOL_MAX}) → DB {self.db_name}@{self.db_host}")
                except Exception as e:
                    logger.error(f"[RAG POOL] Failed to initialize pool: {e}")
                    rag_cls._pool = None

    def _get_fresh_conn(self):
        """Ambil koneksi baru langsung (bypass pool) — digunakan saat pool exhausted."""
        try:
            conn = psycopg2.connect(**self._build_dsn_kwargs())  # type: ignore
            conn.autocommit = False
            return conn
        except Exception as e:
            logger.error(f"[RAG POOL] Direct connection also failed: {e}")
            return None

    def connect(self):
        rag_cls = type(self)
        """Borrow a connection from the pool. Auto-reconnect jika pool exhausted."""
        # Pastikan pool sudah ada
        if rag_cls._pool is None or rag_cls._pool.closed:
            self._init_pool()

        if rag_cls._pool and not rag_cls._pool.closed:
            try:
                self.conn = rag_cls._pool.getconn()
                # Validasi koneksi: cek apakah masih hidup
                if self.conn:
                    try:
                        self.conn.isolation_level  # trigger connection check
                        if self.conn.closed:
                            raise Exception("Connection already closed")
                    except Exception:
                        # Koneksi zombie — kembalikan dan minta yang baru
                        try:
                            rag_cls._pool.putconn(self.conn, close=True)
                        except Exception:
                            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                        self.conn = rag_cls._pool.getconn()
                self._conn_from_pool = True
            except Exception as e:
                logger.warning(f"[RAG POOL] Pool get failed ({e}), using direct connection fallback.")
                self.conn = self._get_fresh_conn()
                self._conn_from_pool = False
        else:
            logger.warning("[RAG POOL] Pool not available, using direct connection.")
            self.conn = self._get_fresh_conn()
            self._conn_from_pool = False

    def close(self):
        rag_cls = type(self)
        """Return the connection to the pool. WAJIB dipanggil setelah selesai."""
        if self.conn:
            if self._conn_from_pool and rag_cls._pool and not rag_cls._pool.closed:
                try:
                    # Reset any open transaction sebelum dikembalikan ke pool
                    if not self.conn.closed:
                        try:
                            self.conn.rollback()
                        except Exception:
                            logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                    rag_cls._pool.putconn(self.conn)
                    logger.debug("[RAG POOL] Connection returned to pool.")
                except Exception as e:
                    logger.warning(f"[RAG POOL] Failed to return conn to pool ({e}), closing directly.")
                    try:
                        self.conn.close()
                    except Exception:
                        logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            else:
                # Direct connection (fallback) — tutup langsung, jangan kembalikan ke pool
                try:
                    if not self.conn.closed:
                        self.conn.rollback()
                    self.conn.close()
                except Exception:
                    logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
            self.conn = None
            self._conn_from_pool = False

    def __enter__(self):
        """Context manager: auto-connect."""
        self.connect()
        return self

    def __exit__(self, exc_type, exc_val, exc_tb):
        """Context manager: auto-return connection to pool."""
        self.close()
        return False  # biarkan exception propagate

