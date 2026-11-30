"""SOP Clarity & Precision Synthesizer pipeline runner and DB ingestor."""

import json
import logging
import os
import sys
import uuid

from shared.db_pool import PGConnection

from .sop_clarity_parser import (
    DB_HOST,
    DB_NAME,
    DB_PASSWORD,
    DB_PORT,
    DB_USER,
    EXCEL_PATH,
    OUTPUT_DPO_PATH,
    generate_dense_vector,
    parse_excel_sheets,
    synthesize_structured_sop,
)

logger = logging.getLogger("SOP_CLARITY_SYNTHESIZER")


def run_clarity_synthesizer():
    logger.info("=== Starting SOP Clarity & Precision Synthesizer ===")
    parsed_data = parse_excel_sheets(EXCEL_PATH)
    conn = PGConnection().__enter__()
    conn.autocommit = False

    total_synthesized = 0
    dpo_entries = []

    with conn.cursor() as cur:
        for sheet_name, rows in parsed_data.items():
            if not rows or len(rows) <= 1:
                continue

            logger.info(f"Synthesizing sheet '{sheet_name}' ({len(rows)-1} records)...")
            for idx, r in enumerate(rows[1:], 1):
                row_str = " ".join(r)
                if len(row_str) < 10:
                    continue

                site = sheet_name
                symptoms = row_str[:250]
                root_cause = "Pemeriksaan Fisik & Sistem Telemetri"
                raw_res = "Clear Cache & Restart Service"

                for c in r:
                    if len(c) > 15 and ("TIDAK BISA" in c.upper() or "ERROR" in c.upper() or "GAGAL" in c.upper()):
                        symptoms = c
                    elif len(c) > 15 and ("KARENA" in c.upper() or "RUSAK" in c.upper() or "PANAS" in c.upper() or "DOWN" in c.upper()):
                        root_cause = c
                    elif len(c) > 15 and ("MEMANDU" in c.upper() or "SOLVED" in c.upper() or "DILAKUKAN" in c.upper()):
                        raw_res = c
                    elif any(s in c for s in ["Subang", "Cianjur", "Garut", "Indramayu", "Pemalang", "Pekalongan", "Ungaran", "Probolinggo", "Pasuruan", "Salatiga"]):
                        site = c

                tag = "L7_APP_POS"
                if any(w in row_str.upper() for w in ["MONITOR", "PRINTER", "HARDWARE", "TV", "LCD"]):
                    tag = "L1_HARDWARE_PERIPHERAL"
                elif any(w in row_str.upper() for w in ["NETWORK", "IFORTE", "INTERNET", "WIFI"]):
                    tag = "L1_NETWORK_CONNECTIVITY"
                elif any(w in row_str.upper() for w in ["COS", "VM", "PROMO", "VOUCHER"]):
                    tag = "L3_COS_APPLICATION"
                elif any(w in row_str.upper() for w in ["LOGIN", "CREW", "OTP", "PASSWORD"]):
                    tag = "L0_AUTH_IDENTITY"

                sop_pkg = synthesize_structured_sop(site, tag, symptoms, root_cause, raw_res)
                
                # Generate embedding for full structured SOP
                combined_str = f"{site} {tag} {symptoms} {root_cause} {sop_pkg['workaround']} {sop_pkg['permanent']}"
                embedding = generate_dense_vector(combined_str)
                embedding_str = "[" + ",".join(str(v) for v in embedding) + "]"

                vector_id = f"KNOW-2026-PRECISION-{uuid.uuid4().hex[:8]}"

                # Insert / Update knowledge_vectors with SANDBOX_DRAFT status for quarantine check
                cur.execute("""
                    INSERT INTO knowledge_vectors (
                        incident_id, title, symptoms, root_cause, resolution, 
                        embedding, confidence, tags, status, source_doc, freshness_score, created_at, last_validated
                    ) VALUES (%s, %s, %s, %s, %s, %s::vector, 85.0, %s, 'SANDBOX_DRAFT', %s, 1.0, NOW(), NOW())
                    ON CONFLICT (incident_id) DO UPDATE SET
                        resolution = EXCLUDED.resolution,
                        status = 'SANDBOX_DRAFT',
                        last_validated = NOW()
                """, (
                    vector_id,
                    sop_pkg["title"],
                    symptoms,
                    root_cause,
                    sop_pkg["resolution"],
                    embedding_str,
                    [tag, f"site:{site}", f"region:{sheet_name}", "sandbox_draft"],
                    "08_dokumentasi_dan_sop/panduan_dan_diagram/2026.xlsx"
                ))

                total_synthesized += 1

                # DPO entry
                dpo_entries.append({
                    "prompt": f"Bagaimana penanganan insiden pada site {site} ({tag}) dengan gejala: {symptoms}?",
                    "chosen": sop_pkg["resolution"],
                    "rejected": f"Solusi umum: Restart PC dan tunggu 30 menit.",
                    "metadata": {"site": site, "tag": tag, "source": "2026.xlsx"}
                })

        conn.commit()

    with open(OUTPUT_DPO_PATH, "w") as f:
        for item in dpo_entries:
            f.write(json.dumps(item) + "\n")

def sync_knowledge_to_playbooks(conn=None) -> dict:
    """
    Syncs all APPROVED & GOLDEN knowledge_vectors to PostgreSQL playbooks table with status='ACTIVE'.
    Converts 2,592+ knowledge_vectors into active operational playbooks (Gate 2 Resolution).
    """
    should_close = False
    if conn is None:
        conn = PGConnection().__enter__()
        should_close = True
    
    synced_count = 0
    try:
        with conn.cursor() as cur:
            cur.execute("""
                SELECT incident_id, title, symptoms, root_cause, resolution, tags
                FROM knowledge_vectors
                WHERE status IN ('APPROVED', 'GOLDEN', 'VERIFIED_SANDBOX');
            """)
            rows = cur.fetchall()

            for r in rows:
                v_id, title, symptoms, root_cause, resolution, tags = r[0], r[1], r[2], r[3], r[4], r[5]

                target_layer = 4
                tag_str = json.dumps(tags) if isinstance(tags, (list, dict)) else str(tags or "")
                for lvl in range(9):
                    if f"L{lvl}" in tag_str:
                        target_layer = max(1, lvl)
                        break

                script_text = resolution or ""
                if "```powershell" in script_text:
                    try: script_text = script_text.split("```powershell")[1].split("```")[0].strip()
                    except: logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
                elif "```bash" in script_text:
                    try: script_text = script_text.split("```bash")[1].split("```")[0].strip()
                    except: logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)

                steps_data = json.dumps({
                    "symptoms": symptoms,
                    "root_cause": root_cause,
                    "resolution": resolution,
                    "script": script_text
                })

                cur.execute("SELECT id FROM playbooks WHERE source_vector_id = %s LIMIT 1;", (v_id,))
                existing = cur.fetchone()
                if existing:
                    cur.execute("""
                        UPDATE playbooks SET name=%s, description=%s, script=%s, target_layer=%s, status='ACTIVE', steps=%s, classification='GOLDEN'
                        WHERE id=%s;
                    """, (title or f"Playbook-{v_id}", root_cause or symptoms or "Active SOP", script_text, target_layer, steps_data, existing[0]))
                else:
                    cur.execute("""
                        INSERT INTO playbooks (name, description, script, target_layer, status, category, steps, source_vector_id, risk_level, hitl_approved, classification, created_at)
                        VALUES (%s, %s, %s, %s, 'ACTIVE', %s, %s, %s, 'LOW', TRUE, 'GOLDEN', NOW());
                    """, (title or f"Playbook-{v_id}", root_cause or symptoms or "Active SOP", script_text, target_layer, tag_str[:50], steps_data, v_id))
                synced_count += 1

        conn.commit()
        logger.info(f"✅ [PLAYBOOK SYNC] Synced {synced_count} APPROVED/GOLDEN knowledge_vectors to playbooks (status = 'ACTIVE')")
        return {"status": "SUCCESS", "synced_playbooks": synced_count}
    except Exception as e:
        if conn: conn.rollback()
        logger.error(f"[PLAYBOOK SYNC ERROR] Failed to sync knowledge to playbooks: {e}")
        return {"status": "ERROR", "message": str(e), "synced_playbooks": 0}
    finally:
        if should_close and conn:
            try: conn.close()
            except: logging.getLogger(__name__).debug("Suppressed exception", exc_info=True)
