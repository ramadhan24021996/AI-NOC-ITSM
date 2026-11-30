#!/usr/bin/env python3
"""
Phase P4-1 Real Operational Readiness Review (ORR) & CI Security Gate Evaluator.
Replaces the legacy `return True` stub with real fail-closed static, configuration,
Go race-test, and Python security-gate verification checks.
"""
import logging
import os
import re
import subprocess
import sys
from pathlib import Path
from typing import List, Tuple

logging.basicConfig(level=logging.INFO, format='[DEPLOYMENT GATE] %(levelname)s - %(message)s')
ROOT = Path(__file__).resolve().parent.parent.parent


class ORRGateEvaluator:
    def __init__(self, repo_root: Path = ROOT, run_subprocess_tests: bool = True):
        self.root = repo_root
        self.run_subprocess_tests = run_subprocess_tests
        self.orr_checks: List[Tuple[str, str, object]] = [
            ("ORR-1", "Canonical v2 HMAC Envelope & Anti-Replay Implementation", self.check_orr1_canonical_hmac),
            ("ORR-2", "Zero Hardcoded Production Secret Fallbacks", self.check_orr2_no_hardcoded_secrets),
            ("ORR-3", "Nginx Hardening (Block /uploads/ & /webhook/, Strict CSP + HSTS)", self.check_orr3_nginx_hardening),
            ("ORR-4", "Dedicated Auth Redis Non-Eviction & AOF Config", self.check_orr4_redis_auth_config),
            ("ORR-5", "Compose Loopback Binding & Container Privilege Hardening", self.check_orr5_compose_hardening),
            ("ORR-6", "PostgreSQL Multi-Site Row-Level Security (RLS) Migration", self.check_orr6_rls_migration),
            ("ORR-7", "Go Security & Race Test Suite Verification", self.check_orr7_go_security_tests),
            ("ORR-8", "Python P0-P3 Security & AI Safety Test Suite Verification", self.check_orr8_python_security_tests),
        ]

    def _read(self, rel_path: str) -> str:
        p = self.root / rel_path
        if not p.is_file():
            raise FileNotFoundError(f"Missing required artifact: {rel_path}")
        return p.read_text(encoding="utf-8")

    def check_orr1_canonical_hmac(self) -> bool:
        src = self._read("03_logika_server_go/1_aturan_dan_keamanan_atoms/security/command_envelope.go")
        return "CommandProtocolVersionV2" in src and "VerifyCommandHMACV2" in src

    def check_orr2_no_hardcoded_secrets(self) -> bool:
        checked = [
            "03_logika_server_go/4_pintu_api_dan_satpam_templates/server/server_auditor.go",
            "03_logika_server_go/4_pintu_api_dan_satpam_templates/ingestion/ingestion_server.go",
            "03_logika_server_go/4_pintu_api_dan_satpam_templates/ingestion/telegram_service.go",
        ]
        forbidden = ("ENTERPRISE_AIOPS_SECRET_KEY_V1", "OSI_SUPER_SECRET_KEY_2026")
        for rel in checked:
            txt = self._read(rel)
            if any(tok in txt for tok in forbidden):
                logging.error(f"Hardcoded secret fallback found in {rel}")
                return False
        return True

    def check_orr3_nginx_hardening(self) -> bool:
        conf = self._read("05_infrastruktur_dan_database/pengaman_gerbang_nginx/nginx_ha.conf")
        return (
            "location ^~ /uploads/" in conf
            and "location ^~ /webhook/" in conf
            and "Strict-Transport-Security" in conf
            and "unsafe-eval" not in conf
            and "object-src 'none'" in conf
        )

    def check_orr4_redis_auth_config(self) -> bool:
        conf = self._read("05_infrastruktur_dan_database/pengaturan_broker_dan_cache/redis/redis_auth.conf")
        return "maxmemory-policy noeviction" in conf and "appendonly yes" in conf

    def check_orr5_compose_hardening(self) -> bool:
        ha = self._read("05_infrastruktur_dan_database/pengaturan_kontainer_docker/docker-compose.ha.yml")
        nats = self._read("05_infrastruktur_dan_database/pengaturan_broker_dan_cache/nats_cluster/docker-compose.nats-cluster.yml")
        return (
            "127.0.0.1:5432:5432" in ha
            and "127.0.0.1:4222:4222" in ha
            and "127.0.0.1:4223:4223" in nats
            and "no-new-privileges:true" in ha
            and "cap_drop:" in ha
            and 'user: "10001:10001"' in ha
            and "read_only: true" in ha
        )

    def check_orr6_rls_migration(self) -> bool:
        sql = self._read("05_infrastruktur_dan_database/riwayat_migrasi_database/migration_p4_row_level_security.sql")
        return (
            "ENABLE ROW LEVEL SECURITY" in sql
            and "FORCE ROW LEVEL SECURITY" in sql
            and "app.current_site_id" in sql
        )

    def check_orr7_go_security_tests(self) -> bool:
        if not self.run_subprocess_tests:
            return True
        cmd = [
            "go", "test", "-race", "-count=1",
            "./03_logika_server_go/1_aturan_dan_keamanan_atoms/security",
            "./03_logika_server_go/4_pintu_api_dan_satpam_templates/ingestion",
            "./02_program_siap_jalan_apps/bot_notifikasi_telegram",
            "./03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware",
            "./03_logika_server_go/2_koneksi_layanan_molecules/ldap",
        ]
        res = subprocess.run(cmd, cwd=str(self.root), capture_output=True, text=True)
        if res.returncode != 0:
            logging.error(f"Go security tests failed:\n{res.stdout}\n{res.stderr}")
            return False
        return True

    def check_orr8_python_security_tests(self) -> bool:
        if not self.run_subprocess_tests:
            return True
        cmd = [
            "pytest", "-q",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p0_03_telegram_gateway_security.py",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p0_04_jarvis_voice_auth.py",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p0_06_infra_and_rule6_router.py",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p1_02_frontend_xss_csp_rbac.py",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p2_01_brokers_locks_replay_vault.py",
            "07_pengujian_kualitas_tests/tes_unit_fungsi/test_p3_01_real_ml_judge_semantic_cache.py",
        ]
        res = subprocess.run(cmd, cwd=str(self.root), capture_output=True, text=True)
        if res.returncode != 0:
            logging.error(f"Python security tests failed:\n{res.stdout}\n{res.stderr}")
            return False
        return True

    def evaluate_all(self) -> bool:
        failed = False
        for orr_id, desc, func in self.orr_checks:
            try:
                result = func()
                if result:
                    logging.info(f"PASS {orr_id}: {desc}")
                else:
                    logging.error(f"FAIL {orr_id}: {desc}")
                    failed = True
            except Exception as e:
                logging.error(f"ERROR {orr_id}: {desc} - {e}")
                failed = True
        return not failed

    def run_all(self):
        logging.info("Starting Real Enterprise ORR & Security Gate (ORR-1 to ORR-8)")
        if not self.evaluate_all():
            logging.critical("DEPLOYMENT REJECTED: One or more ORR security gates failed.")
            sys.exit(1)
        logging.info("ALL REAL ORR SECURITY GATES PASSED (Code/Config/Tests). Proceed to staged runtime verification.")
        sys.exit(0)


if __name__ == "__main__":
    gate = ORRGateEvaluator()
    gate.run_all()
