import os
import re
import sys

ROOT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
if ROOT not in sys.path:
    sys.path.insert(0, ROOT)

from routers.api_router import ApiRouter


def test_p06_api_router_rule6_non_200_and_policy_guard():
    router = ApiRouter()

    # 1. Missing required fields -> 400
    code, resp = router._handle_execute_remediation({"incident_id": 0, "action": ""})
    assert code == 400
    assert resp["health_verified"] is False

    # 2. Destructive / shell-injection action -> 403 POLICY_BLOCKED
    for bad_action in ("rm -rf /", "CLEAR_SPOOLER; id", "bash -c whoami", "powershell -enc AAA"):
        code, resp = router._handle_execute_remediation(
            {"incident_id": 9001, "device_name": "POS-01", "action": bad_action}
        )
        assert code == 403
        assert resp["status"] == "POLICY_BLOCKED"
        assert resp["health_verified"] is False

    # 3. Rule #6: Without dual evidence (execution_evidence + post_telemetry), returns non-200 (202 PENDING_VERIFICATION)
    code, resp = router._handle_execute_remediation(
        {"incident_id": 9001, "device_name": "POS-01", "action": "RESTART_SERVICE"}
    )
    assert code == 202
    assert resp["status"] == "PENDING_VERIFICATION"
    assert resp["result"] == "PENDING_VERIFICATION"
    assert resp["health_verified"] is False
    assert resp["rule6_gate"] == "LOCKED_UNTIL_DUAL_EVIDENCE"


def test_p06_nginx_blocks_public_uploads_and_webhook_bypass():
    nginx_conf_path = os.path.join(
        ROOT, "05_infrastruktur_dan_database", "pengaman_gerbang_nginx", "nginx_ha.conf"
    )
    with open(nginx_conf_path, "r", encoding="utf-8") as f:
        conf = f.read()

    # Both HTTP and HTTPS blocks must explicitly deny /uploads/ and /webhook/
    assert conf.count("location ^~ /uploads/") >= 2
    assert "location ^~ /uploads/          { return 403; }" in conf
    assert "location ^~ /webhook/" in conf
    assert "proxy_pass http://n8n_backend;" not in conf or "location ^~ /webhook/ {\n            return 403;" in conf
    # Ingestion regex must no longer include unauthenticated `uploads`
    assert "|uploads|" not in conf


def test_p06_compose_internal_ports_bound_to_loopback():
    nats_compose = os.path.join(
        ROOT,
        "05_infrastruktur_dan_database",
        "pengaturan_broker_dan_cache",
        "nats_cluster",
        "docker-compose.nats-cluster.yml",
    )
    with open(nats_compose, "r", encoding="utf-8") as f:
        nats_txt = f.read()
    for port in ("4222:4222", "6222:6222", "8222:8222", "4223:4223", "6223:6223", "8223:8223"):
        assert f"127.0.0.1:{port}" in nats_txt
        assert not re.search(rf'["\']{port}["\']', nats_txt)

    ha_compose = os.path.join(
        ROOT,
        "05_infrastruktur_dan_database",
        "pengaturan_kontainer_docker",
        "docker-compose.ha.yml",
    )
    with open(ha_compose, "r", encoding="utf-8") as f:
        ha_txt = f.read()
    for port in ("5432:5432", "5433:5432", "4222:4222"):
        assert f"127.0.0.1:{port}" in ha_txt
        assert not re.search(rf'["\']{port}["\']', ha_txt)
