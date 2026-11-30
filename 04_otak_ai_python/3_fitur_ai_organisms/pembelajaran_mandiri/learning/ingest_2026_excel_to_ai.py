"""Ingestion & AI Learning Pipeline runner for 2026.xlsx and CSV imports."""

import csv
import json
import logging
import os
import sys
import uuid
import psycopg2.extras

from shared.db_pool import PGConnection

from .ingest_2026_excel_parser import (
    CSV_DIR,
    DB_HOST,
    DB_NAME,
    DB_PASSWORD,
    DB_PORT,
    DB_USER,
    EXCEL_CANDIDATES,
    EXCEL_PATH,
    OUTPUT_DPO_PATH,
    build_structured_sop_text,
    generate_vector_embedding,
    parse_excel_sheets,
)

logger = logging.getLogger("AI_LEARNING_INGESTOR")


def ingest_to_ai():
    logger.info(f"=== Starting AI Learning Pipeline for 2026 Dataset (Excel: {EXCEL_PATH}) ===")
    parsed_data = parse_excel_sheets(EXCEL_PATH)
    
    conn = PGConnection().__enter__()
    conn.autocommit = False

    total_ingested = 0
    dpo_pairs = []

    os.makedirs(os.path.dirname(OUTPUT_DPO_PATH), exist_ok=True)

    with conn.cursor() as cur:
        # 1. Ingest Excel Sheets
        for sheet_name, rows in parsed_data.items():
            if not rows or len(rows) <= 1:
                continue

            logger.info(f"Processing sheet '{sheet_name}' ({len(rows)-1} rows)...")

            for idx, r in enumerate(rows[1:], 1):
                row_str = " ".join(r)
                if len(row_str) < 10:
                    continue

                # Categorize & Extract fields
                symptoms = row_str[:250]
                root_cause = "Unknown Root Cause"
                resolution = "Troubleshoot & Verification"
                site = sheet_name

                # Refine fields from cells
                for c in r:
                    if len(c) > 15 and ("TIDAK BISA" in c.upper() or "ERROR" in c.upper() or "GAGAL" in c.upper() or "KASUS" in c.upper()):
                        symptoms = c
                    elif len(c) > 15 and ("KARENA" in c.upper() or "RUSAK" in c.upper() or "PANAS" in c.upper() or "DOWN" in c.upper()):
                        root_cause = c
                    elif len(c) > 15 and ("MEMANDU" in c.upper() or "SOLVED" in c.upper() or "DILAKUKAN" in c.upper() or "REMOTE" in c.upper()):
                        resolution = c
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

                sop_resolution = build_structured_sop_text(site, tag, symptoms, root_cause, resolution)
                combined_text = f"{site} {tag} {symptoms} {root_cause} {resolution}"
                embedding = generate_vector_embedding(combined_text)
                embedding_str = "[" + ",".join(str(v) for v in embedding) + "]"

                vector_id = f"KNOW-2026-{uuid.uuid4().hex[:8]}"

                # Insert into knowledge_vectors in SANDBOX_DRAFT status for dry-run verification
                cur.execute("""
                    INSERT INTO knowledge_vectors (
                        incident_id, title, symptoms, root_cause, resolution, 
                        embedding, confidence, tags, status, source_doc, freshness_score, created_at, last_validated
                    ) VALUES (%s, %s, %s, %s, %s, %s::vector, 95.0, %s, 'SANDBOX_DRAFT', %s, 1.0, NOW(), NOW())
                    ON CONFLICT (incident_id) DO UPDATE SET
                        symptoms = EXCLUDED.symptoms,
                        root_cause = EXCLUDED.root_cause,
                        resolution = EXCLUDED.resolution,
                        embedding = EXCLUDED.embedding,
                        status = 'SANDBOX_DRAFT',
                        last_validated = NOW()
                """, (
                    vector_id,
                    f"2026 Insiden {site} — {tag}",
                    symptoms,
                    root_cause,
                    sop_resolution,
                    embedding_str,
                    [tag, f"site:{site}", f"region:{sheet_name}"],
                    "08_dokumentasi_dan_sop/panduan_dan_diagram/2026.xlsx"
                ))
                total_ingested += 1

                dpo_pairs.append({
                    "prompt": f"Analisis insiden pada {site} (Kategori: {tag}): {symptoms}",
                    "chosen": f"Root Cause: {root_cause}\nRecommended Action: {resolution}\nStatus: RESOLVED",
                    "rejected": f"Root Cause: Unknown\nRecommended Action: Restart Device & Wait\nStatus: UNRESOLVED",
                    "metadata": {"site": site, "tag": tag, "source": "2026.xlsx"}
                })

        # 2. Ingest CSV Files in knowledge_imports/
        if os.path.exists(CSV_DIR):
            for csv_file in os.listdir(CSV_DIR):
                if csv_file.endswith(".csv"):
                    csv_path = os.path.join(CSV_DIR, csv_file)
                    logger.info(f"Processing CSV import '{csv_file}'...")
                    with open(csv_path, "r", encoding="utf-8") as cf:
                        reader = csv.DictReader(cf)
                        for row in reader:
                            gejala = row.get("Gejala") or row.get("symptoms") or str(row)
                            rc = row.get("Root Cause") or row.get("root_cause") or "Unknown"
                            solusi = row.get("Solusi Penanganan") or row.get("remediation") or "Troubleshoot"
                            kat = row.get("Kategori") or row.get("category") or "GENERAL"

                            sop_text = build_structured_sop_text("POS_SITE", kat, gejala, rc, solusi)
                            emb = generate_vector_embedding(f"{gejala} {rc} {solusi}")
                            emb_str = "[" + ",".join(str(v) for v in emb) + "]"
                            v_id = f"KNOW-CSV-{uuid.uuid4().hex[:8]}"

                            cur.execute("""
                                INSERT INTO knowledge_vectors (
                                    incident_id, title, symptoms, root_cause, resolution, 
                                    embedding, confidence, tags, status, source_doc, freshness_score, created_at, last_validated
                                ) VALUES (%s, %s, %s, %s, %s, %s::vector, 95.0, %s, 'SANDBOX_DRAFT', %s, 1.0, NOW(), NOW())
                                ON CONFLICT (incident_id) DO UPDATE SET
                                    symptoms = EXCLUDED.symptoms,
                                    root_cause = EXCLUDED.root_cause,
                                    resolution = EXCLUDED.resolution,
                                    status = 'SANDBOX_DRAFT',
                                    last_validated = NOW()
                            """, (
                                v_id,
                                f"CSV Insiden {kat} — {gejala[:30]}",
                                gejala,
                                rc,
                                sop_text,
                                emb_str,
                                [kat, "source:csv"],
                                f"knowledge_imports/{csv_file}"
                            ))
                            total_ingested += 1

        # 3. Synthesize Top Governance SOPs
        sops = [
            ("SOP-2026-HARDWARE-OVERHEAT", "SOP Penanganan Monitor POS Overheat / Sinar Matahari", "Monitor POS 102 overheat / panel rusak terpapar sinar matahari", "Pengecekan remote VC, penyiapan unit pengganti, dan relokasi monitor ke area teduh"),
            ("SOP-2026-SCHEDULE-FREEZE", "SOP Penanganan Web Schedule LCD TV Freeze / No City Select", "Web schedule.sams.id tidak muncul atau tidak bisa klik kota", "Clear cache & data browser, install browser alternatif (Chrome/Brave), atau harcode URL server-side"),
            ("SOP-2026-POS-CREW-LOGIN", "SOP Registrasi & Login Kru Baru POS Kasir", "Kru baru gagal login POS / role akun belum diatur", "MKT registrasi float money & daftarkan role user di COS Sales"),
            ("SOP-2026-NETWORK-IFORTE-DOWN", "SOP Failover Jaringan iForte Down", "Koneksi internet iForte down / PC Office offline", "Switch ke backup SIM/Modem 4G dan flush DNS cache"),
            ("SOP-2026-PROMO-VOUCHER-MISMATCH", "SOP Koreksi Voucher Promo DB Mismatch", "Voucher promo error / harga promo B1G1 Buto Ijo belum update", "Update harga promo dari HQ database dan clear Redis promo cache")
        ]

        for name, title, symp, rem in sops:
            cur.execute("""
                INSERT INTO governance_sops (name, title, description, symptoms, remediation, status, confidence, created_at)
                VALUES (%s, %s, %s, %s, %s, 'APPROVED', 98.0, NOW())
                ON CONFLICT (name) DO UPDATE SET
                    symptoms = EXCLUDED.symptoms,
                    remediation = EXCLUDED.remediation,
                    status = 'APPROVED'
            """, (name, title, title, symp, rem))

        conn.commit()

    # Save DPO JSONL dataset
    with open(OUTPUT_DPO_PATH, "w") as f:
        for item in dpo_pairs:
            f.write(json.dumps(item) + "\n")

    # connection returned to pool automatically

    logger.info(f"✅ Ingestion Complete: Staged {total_ingested} records into SANDBOX_DRAFT.")

    # 4. Trigger Automated Sandbox Promotion Engine Dry-Run Safety Verification & Promotion
    logger.info("🚀 Triggering Automated Sandbox Promotion Engine Verification...")
    from learning.sandbox_promotion_engine import SandboxPromotionEngine

    sandbox_engine = SandboxPromotionEngine()
    promo_result = sandbox_engine.promote_sandbox_vectors()

    logger.info(f"✅ AI Learning & Sandbox Promotion Pipeline Complete:")
    logger.info(f"   Total Ingested:   {total_ingested} records")
    logger.info(f"   Sandbox Promoted: {promo_result['promoted_golden']} vectors")
    logger.info(f"   Sandbox Rejected: {promo_result['rejected_sandbox']} vectors")
    logger.info(f"   DPO Exported:     {len(dpo_pairs)} pairs -> {OUTPUT_DPO_PATH}")

    return total_ingested

if __name__ == "__main__":
    ingest_to_ai()
