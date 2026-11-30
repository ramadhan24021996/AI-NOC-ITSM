"""Shared PostgreSQL reachability helper and BaseTestCase for memory tests."""
import os
import sys
import unittest
import uuid

repo_root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
_mol = os.path.join(repo_root, "04_otak_ai_python", "2_penghubung_ai_molecules")
if _mol not in sys.path:
    sys.path.insert(0, _mol)
from shared.runtime_paths import ensure_python_paths
ensure_python_paths()


def is_postgres_available() -> bool:
    try:
        import psycopg2
        if not os.getenv("DB_PASSWORD"):
            env_file = os.path.join(repo_root, ".env")
            if os.path.exists(env_file):
                with open(env_file, "r", encoding="utf-8") as f:
                    for line in f:
                        line = line.strip()
                        if line.startswith("DB_PASSWORD="):
                            os.environ["DB_PASSWORD"] = line.split("=", 1)[1].strip().strip("\"'")
        host = os.getenv("DB_HOST", "127.0.0.1")
        if host == "postgres":
            host = "127.0.0.1"
        port = os.getenv("DB_PORT", "5433" if host == "127.0.0.1" else "5432")
        conn = psycopg2.connect(
            host=host,
            port=port,
            dbname=os.getenv("DB_NAME", "osi_system"),
            user=os.getenv("DB_USER", "postgres"),
            password=os.getenv("DB_PASSWORD", ""),
            connect_timeout=2,
        )
        conn.close()
        os.environ.setdefault("DB_HOST", host)
        os.environ.setdefault("DB_PORT", str(port))
        return True
    except Exception:
        return False



POSTGRES_AVAILABLE = is_postgres_available()


class BaseEnterpriseMemoryTest(unittest.TestCase):
    def setUp(self):
        self.session_id = f"test_session_{uuid.uuid4().hex[:8]}"
        if self._testMethodName != "test_01_short_term_memory" and not POSTGRES_AVAILABLE:
            self.skipTest("PostgreSQL database is not reachable in this offline unit test environment")
