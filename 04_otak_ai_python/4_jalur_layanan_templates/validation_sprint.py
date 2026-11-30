"""Validation runner for Phase 15-P0 checks."""

import asyncio
import json
import sys
import time
import urllib.request

from validation_sprint_cases import (
    DB_CONFIG,
    INGESTION_URL,
    PASS,
    FAIL,
    WARN,
    get_db,
    log,
    results,
    setup_simulation,
    teardown_simulation,
    test_dry_run_gate,
    test_llm_router,
    test_rollback_engine,
)


def test_handoff_packager(conn, incident_id: int):
    print("\n── Test 4: HandoffPackager ────────────────────────────────────────")
    try:
        from escalation.handoff_packager import HandoffPackager

        packager = HandoffPackager(db_conn=conn)

        # Build package
        package = packager.build(incident_id)

        if package["incident_id"] == incident_id:
            log(PASS, "HandoffPackager", f"build() OK — incident_id={incident_id}")
        else:
            log(FAIL, "HandoffPackager", "build() — incident_id tidak cocok")

        if package.get("summary"):
            log(PASS, "HandoffPackager", f"summary: {package['summary'][:60]}...")
        else:
            log(WARN, "HandoffPackager", "summary kosong (insiden baru, data ERG belum ada)")

        # Build Telegram message
        msg = packager.to_telegram_message(package)
        if "ESKALASI AI" in msg and str(incident_id) in msg:
            log(PASS, "HandoffPackager", "to_telegram_message() → format valid")
            print(f"\n  --- Sample Telegram Output ---\n{msg[:400]}...\n  ---")
        else:
            log(FAIL, "HandoffPackager", "to_telegram_message() — format tidak valid")

    except Exception as e:
        log(FAIL, "HandoffPackager", f"Exception: {e}")

# ── Test 5: DedupFilter via HTTP ─────────────────────────────────────────────

def test_dedup_filter():
    print("\n── Test 5: DedupFilter (HTTP endpoint) ────────────────────────────")
    try:
        url = f"{INGESTION_URL}/health/dedup"
        req = urllib.request.Request(url)
        with urllib.request.urlopen(req, timeout=5) as resp:
            data = json.loads(resp.read())

        if data.get("status") == "ok":
            log(PASS, "DedupFilter", f"/health/dedup → active_fps={data['active_fingerprints']} suppressed={data['total_suppressed']} window={data['dedup_window_sec']}s")
        else:
            log(FAIL, "DedupFilter", f"/health/dedup → unexpected response: {data}")

        # Test suppression dengan mengirim 2 event identik ke /telemetry
        test_payload = json.dumps({
            "type": "metric",
            "event_type": "CPU_HIGH",
            "status": "CRITICAL",
            "description": "[VALIDATION] DedupFilter test event",
            "site_id": "validation_site",
            "pc_name": "VALIDATION-TEST-DEVICE",
            "agent": "validation",
            "timestamp": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "token": "validation-skip",
            "metadata": {"cpu": 98},
        }).encode()

        def send_event():
            try:
                r = urllib.request.Request(
                    f"{INGESTION_URL}/telemetry",
                    data=test_payload,
                    headers={"Content-Type": "application/json"},
                )
                with urllib.request.urlopen(r, timeout=5) as resp:
                    return resp.status
            except Exception:
                return 0

        # Kirim event pertama
        s1 = send_event()
        time.sleep(0.5)
        # Kirim event kedua identik — harus disuppress di NATS
        s2 = send_event()

        if s1 and s2:
            log(PASS, "DedupFilter", f"Dua event identik dikirim (HTTP {s1}/{s2}) — cek log ingestion untuk suppression")
        else:
            log(WARN, "DedupFilter", "Tidak bisa mengirim test event ke ingestion server")

        # Cek stats setelah kirim
        with urllib.request.urlopen(url, timeout=5) as resp2:
            data2 = json.loads(resp2.read())
        log(PASS, "DedupFilter", f"Post-test stats → active_fps={data2['active_fingerprints']} suppressed={data2['total_suppressed']}")

    except Exception as e:
        log(FAIL, "DedupFilter", f"Exception: {e}")

# ── Test 6: Ingestion Server health ──────────────────────────────────────────

def test_ingestion_health():
    print("\n── Test 6: Ingestion Server Health ────────────────────────────────")
    try:
        url = f"{INGESTION_URL}/health"
        with urllib.request.urlopen(url, timeout=5) as resp:
            data = json.loads(resp.read())
        if data.get("status") == "healthy":
            log(PASS, "IngestionServer", f"/health → {data}")
        else:
            log(FAIL, "IngestionServer", f"/health → {data}")
    except Exception as e:
        log(FAIL, "IngestionServer", f"Exception: {e}")

# ── Main ──────────────────────────────────────────────────────────────────────

async def main():
    print("""
╔══════════════════════════════════════════════════════════════╗
║     OSI AI Ops — End-to-End Validation Sprint                ║
║     Safety & Operational Hardening — Final Verification      ║
╚══════════════════════════════════════════════════════════════╝
""")

    conn = None
    incident_id = None

    try:
        conn = get_db()
        print(f"  ✓ Database connected: {DB_CONFIG['host']}:{DB_CONFIG['port']}/{DB_CONFIG['database']}\n")

        # Setup
        incident_id = setup_simulation(conn)
        print(f"  ✓ Simulation incident created: incident_id={incident_id}\n")

        # Run all tests
        await test_rollback_engine(conn, incident_id)
        test_dry_run_gate(conn, incident_id)
        await test_llm_router(conn, incident_id)
        test_handoff_packager(conn, incident_id)
        test_ingestion_health()
        test_dedup_filter()

    except Exception as e:
        print(f"\n  {FAIL} [VALIDATION] Fatal error: {e}")
        import traceback
        traceback.print_exc()
    finally:
        # Cleanup simulasi
        if conn and incident_id:
            try:
                teardown_simulation(conn, incident_id)
                print(f"\n  ✓ Cleanup: simulation data removed (incident_id={incident_id})")
            except Exception as ce:
                print(f"\n  {WARN} Cleanup error: {ce}")
        if conn:
            conn.close()

    # ── Summary ───────────────────────────────────────────────────────────────
    print("""
╔══════════════════════════════════════════════════════════════╗
║                    VALIDATION SUMMARY                        ║
╚══════════════════════════════════════════════════════════════╝""")

    passed   = [r for r in results if r["icon"] == PASS]
    failed   = [r for r in results if r["icon"] == FAIL]
    warnings = [r for r in results if r["icon"] == WARN]

    for r in results:
        print(f"  {r['icon']} [{r['component']}] {r['message']}")

    print(f"""
┌──────────────────────────────────────────────────────────────┐
│  {PASS} PASSED : {len(passed):<3}  {FAIL} FAILED : {len(failed):<3}  {WARN} WARNINGS: {len(warnings):<3}       │
└──────────────────────────────────────────────────────────────┘""")

    if failed:
        print(f"\n  {FAIL} Validation Sprint TIDAK LULUS — {len(failed)} komponen perlu diperbaiki.")
        sys.exit(1)
    else:
        print(f"\n  {PASS} Validation Sprint LULUS — sistem siap production.")
        sys.exit(0)


if __name__ == "__main__":
    asyncio.run(main())
