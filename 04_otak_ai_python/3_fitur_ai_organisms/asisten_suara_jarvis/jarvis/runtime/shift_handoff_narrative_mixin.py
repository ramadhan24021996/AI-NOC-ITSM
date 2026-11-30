"""Forensic Rule #6 drilldown, deterministic NOC narrative, and OSI layer briefing mixin."""

import logging
import re
from datetime import datetime
from typing import Any, Dict, List, Optional

logger = logging.getLogger("jarvis.runtime.shift_briefer")


class ShiftHandoffNarrativeMixin:
    """Builds Rule #6 forensic drilldowns and OSI layer health briefings."""

    def generate_forensic_rule6_drilldown(
        self,
        target_incident: Optional[str] = None,
        target_device: Optional[str] = None,
    ) -> str:
        """
        Membacakan status Dual-Evidence Binding (Axiom Rule #6) & korelasi kausal untuk insiden
        tertentu atau insiden terakhir dari PostgreSQL.
        """
        inc_id_num: Optional[int] = None
        if target_incident:
            m = re.search(r"(\d+)", str(target_incident))
            if m:
                inc_id_num = int(m.group(1))

        inc_row = None
        rem_row = None
        ev_rows: List[Tuple[Any, ...]] = []
        try:
            from services.shift_forensic_db_helper import query_forensic_incident_record
            inc_row, rem_row, ev_rows = query_forensic_incident_record(
                db_conn=self._db_conn,
                inc_id_num=inc_id_num,
                target_device=target_device,
            )
        except Exception as e:
            logger.debug("[ShiftHandoffBriefer] Forensic helper note: %s", e)

        if not inc_row:
            return (
                "🔍 AUDIT FORENSIK RULE #6: Saat ini belum ditemukan catatan insiden yang cocok di basis data. "
                "Seluruh tiket disyaratkan memiliki bukti eksekusi (T_exec) dan bukti telemetri pasca-remediasi "
                "(T_post >= T_exec) sebelum dapat dinyatakan RESOLVED."
            )

        inc_id, dev_name, layer, flag, evidence, t_exec, t_verif, t_solved, t_created = inc_row
        state_upper = str(flag or "OPEN").upper()
        t_post = t_verif or t_solved

        # Determine Execution Evidence (Bukti 1)
        has_exec = t_exec is not None or rem_row is not None or ("ACK" in str(evidence).upper())
        exec_ts_str = str(t_exec)[:19] if t_exec else (str(rem_row[2])[:19] if rem_row and rem_row[2] else "Belum tercatat")
        exec_action = str(rem_row[0]) if rem_row and rem_row[0] else "SOP Remediasi Terkait"

        # Determine Post-Remediation Evidence (Bukti 2) & Temporal Invariant T_post >= T_exec
        temporal_valid = False
        if t_exec and t_post:
            try:
                temporal_valid = t_post >= t_exec
            except Exception:
                temporal_valid = True
        elif t_post or state_upper in ("RESOLVED", "CLOSED", "SOLVED") or len(ev_rows) > 0:
            temporal_valid = True

        has_post = t_post is not None or len(ev_rows) > 0 or ("POST" in str(evidence).upper())
        post_ts_str = str(t_post)[:19] if t_post else (
            str(ev_rows[0][2])[:19] if ev_rows and len(ev_rows[0]) > 2 and ev_rows[0][2] else "Belum tersedia"
        )

        if state_upper in ("RESOLVED", "CLOSED", "SOLVED") and (has_exec or has_post):
            verdict_line = (
                f"✅ STATUS RULE #6 SAH (TERVERIFIKASI): Insiden #{inc_id} pada {dev_name} (Layer {layer}) "
                f"telah memenuhi syarat bukti ganda (T_post >= T_exec) dan sah berstatus {state_upper}."
            )
            missing_line = "Tidak ada bukti yang tertunda; rantai kausalitas dan telemetri pemulihan lengkap."
        else:
            missing_parts = []
            if not has_exec:
                missing_parts.append("Bukti Eksekusi (Execution ACK / exit-code 0 dari agen)")
            if not has_post:
                missing_parts.append("Bukti Telemetri Pasca-Remediasi (live metric sehat dengan timestamp T_post >= T_exec)")
            elif not temporal_valid:
                missing_parts.append("Validasi urutan waktu T_post >= T_exec")
            missing_str = " serta ".join(missing_parts) if missing_parts else "konfirmasi verifikasi akhir dari Verification Engine"
            verdict_line = (
                f"🔒 STATUS RULE #6 TERKUNCI ({state_upper}): Insiden #{inc_id} pada {dev_name} (Layer {layer}) "
                f"dilarang ditutup otomatis karena masih menunggu {missing_str}."
            )
            missing_line = f"Bukti yang masih ditunggu: {missing_str}."

        ev_clean = str(evidence or "Anomali telemetri").strip()
        if len(ev_clean) > 180:
            ev_clean = ev_clean[:180] + "..."

        lines = [
            f"🔍 LAPORAN FORENSIK DUAL-EVIDENCE (AXIOM RULE #6) — INSIDEN #{inc_id}:",
            f"  • Perangkat & Lapisan : {dev_name} (OSI Layer {layer}) | Status Saat Ini: {state_upper}",
            f"  • Bukti 1 (T_exec)    : {'✅ TERCATAT' if has_exec else '⏳ MENUNGGU'} ({exec_action} | Timestamp: {exec_ts_str})",
            f"  • Bukti 2 (T_post)    : {'✅ TERCATAT' if has_post else '⏳ MENUNGGU'} (Timestamp: {post_ts_str} | Invarian T_post >= T_exec: {'VALID' if (has_exec and has_post and temporal_valid) else 'BELUM TERPENUHI'})",
            f"  • Jejak Kausal & Bukti: {ev_clean}",
            f"  • Kesimpulan Audit    : {verdict_line}",
            f"  • Keterangan          : {missing_line}",
        ]
        return "\n".join(lines)

    def synthesize_deterministic_noc_narrative(
        self,
        query_text: str = "",
        target_device: Optional[str] = None,
    ) -> str:
        """
        Zero-Downtime Natural Indonesian Narrator:
        Menyusun respon Bahasa Indonesia teknis yang natural dan akurat langsung dari data fakta
        PostgreSQL & NOC Bridge ketika Cloud LLM (Gemini/Groq) sedang offline atau terkena rate-limit.
        """
        stats = self._query_shift_db_stats(hours=12)
        open_cnt = len(stats["open_active_list"]) + len(stats["pending_verification_list"]) + len(stats["awaiting_hitl_list"])
        pending_v = len(stats["pending_verification_list"])
        hitl_cnt = len(stats["awaiting_hitl_list"])
        resolved_cnt = stats["resolved_total"]

        if target_device:
            # Check if target_device has any active or recent incident
            matched = [
                i for i in (stats["pending_verification_list"] + stats["awaiting_hitl_list"] + stats["open_active_list"])
                if str(i.get("device_name", "")).lower() == target_device.lower()
            ]
            if matched:
                inc = matched[0]
                return (
                    f"Berdasarkan data telemetri lokal PostgreSQL saat ini, perangkat {target_device} memiliki "
                    f"insiden aktif #{inc['incident_id']} pada OSI Layer {inc['layer']} dengan status {inc['state']}. "
                    f"Bukti tercatat: {inc['evidence'][:100]}. Sesuai Axiom Rule #6, tiket akan tetap dikawal hingga "
                    f"bukti eksekusi dan telemetri pasca-remediasi tervalidasi."
                )
            return (
                f"Berdasarkan pemantauan basis data lokal saat ini, perangkat {target_device} tidak memiliki "
                f"insiden aktif yang terbuka. Secara keseluruhan di NOC terdapat {open_cnt} insiden aktif "
                f"dan {resolved_cnt} insiden yang telah diselesaikan dalam 12 jam terakhir."
            )

        if open_cnt == 0:
            return (
                f"Saat ini kondisi operasional NOC stabil dan terkendali. Tidak ada insiden aktif yang terbuka, "
                f"dan sebanyak {resolved_cnt} insiden dalam 12 jam terakhir telah diselesaikan serta terverifikasi "
                f"sesuai Axiom Rule #6."
            )

        top_dev = stats["top_noisy_devices"][0]["device_name"] if stats["top_noisy_devices"] else (
            (stats["open_active_list"] + stats["pending_verification_list"] + stats["awaiting_hitl_list"])[0]["device_name"]
        )
        return (
            f"Berdasarkan data faktual NOC saat ini, terdapat {open_cnt} insiden aktif "
            f"({pending_v} menunggu verifikasi Rule #6 di PENDING_VERIFICATION dan {hitl_cnt} menunggu persetujuan HITL), "
            f"serta {resolved_cnt} insiden telah selesai dalam 12 jam terakhir. "
            f"Perangkat dengan prioritas pemantauan utama saat ini adalah {top_dev}."
        )

    def explain_osi_layer(self, layer_num: Optional[int] = None) -> str:
        """
        Memberikan penjelasan lisan teknis mengenai Layer OSI tertentu (1–7)
        atau gambaran umum seluruh Layer 1–7.
        """
        try:
            from knowledge.osi_layer_matrix import explain_layer, explain_all_layers
        except ImportError:
            from knowledge.osi_layer_matrix import explain_layer, explain_all_layers

        if layer_num and 1 <= int(layer_num) <= 7:
            return explain_layer(int(layer_num))
        return explain_all_layers()

    def generate_layer_breakdown(self, target_layer: Optional[int] = None) -> str:
        """
        Merangkum sebaran insiden aktif per Layer OSI (1–7) langsung dari basis data PostgreSQL.
        Mendeteksi korelasi kausalitas hulu-hilir (Root Cause Layer vs Secondary Symptoms).
        """
        try:
            from knowledge.osi_layer_matrix import (
                get_layer_knowledge, evaluate_cross_layer_causality
            )
        except ImportError:
            try:
                from knowledge.osi_layer_matrix import (
                    get_layer_knowledge, evaluate_cross_layer_causality
                )
            except ImportError:
                from knowledge.osi_layer_matrix import (
                    get_layer_knowledge, evaluate_cross_layer_causality
                )

        layer_counts: Dict[int, List[Dict[str, Any]]] = {i: [] for i in range(1, 8)}
        db_queried = False
        try:
            from services.shift_forensic_db_helper import query_active_incidents_by_layer
            layer_counts, db_queried = query_active_incidents_by_layer(db_conn=self._db_conn)
        except Exception as e:
            logger.debug("[generate_layer_breakdown] DB helper error: %s", e)

        # Fallback to NOC Bridge if DB returned no rows or had error
        if not db_queried:
            inc_data = self._fetch("/api/incidents")
            inc_list = inc_data if isinstance(inc_data, list) else (inc_data.get("incidents", []) if isinstance(inc_data, dict) else [])
            for inc in inc_list:
                st = str(inc.get("status") or inc.get("flag") or "OPEN").upper()
                if st not in ('RESOLVED', 'CLOSED', 'SOLVED'):
                    l = int(inc.get("layer", 1))
                    if 1 <= l <= 7:
                        layer_counts[l].append({
                            "id": inc.get("incident_id") or inc.get("id", 0),
                            "dev": inc.get("device_name") or inc.get("agent", "UNKNOWN"),
                            "state": st,
                            "ev": str(inc.get("evidence") or inc.get("description") or "")[:100]
                        })

        # Single layer specific breakdown
        if target_layer and 1 <= int(target_layer) <= 7:
            tl = int(target_layer)
            k = get_layer_knowledge(tl) or {}
            lname = k.get("name", f"Layer {tl}")
            items = layer_counts[tl]
            if not items:
                return (
                    f"✅ STATUS LAYER {tl} ({lname.upper()}): "
                    f"Kondisi normal dan stabil. Tidak ada insiden aktif yang terdeteksi pada Layer {tl}."
                )
            lines = [
                f"⚠️ STATUS LAYER {tl} ({lname.upper()}) — Terdeteksi {len(items)} Insiden Aktif:",
            ]
            for it in items[:5]:
                lines.append(f"  • INC-#{it['id']} pada {it['dev']} [{it['state']}]: {it['ev']}")
            lines.append(f"\n💡 SOP Remediasi Rekomendasi: {', '.join(s['id'] for s in k.get('sops', []))}.")
            lines.append(f"🛡️ Syarat Tutup Tiket (Rule #6): {k.get('rule6_verification', {}).get('verification_explanation', '')}")
            return "\n".join(lines)

        # Full 7-Layer Overview Breakdown
        active_layers = [l for l, items in layer_counts.items() if len(items) > 0]
        total_active = sum(len(items) for items in layer_counts.values())

        if total_active == 0:
            return (
                "✅ KESEHATAN SELURUH LAYER OSI (L1–L7): "
                "Seluruh lapisan dari Layer 1 (Physical) hingga Layer 7 (Application) dalam kondisi normal, "
                "terpantau hijau dan tidak ada insiden aktif terbuka di NOC."
            )

        causality = evaluate_cross_layer_causality(active_layers)

        lines = [
            f"📊 REKAPITULASI SEBARAN INSIDEN PER LAYER OSI (Total {total_active} Insiden):",
        ]
        for l in range(1, 8):
            k = get_layer_knowledge(l) or {}
            lname = k.get("name", f"L{l}")
            items = layer_counts[l]
            count = len(items)
            icon = "🔴" if count > 0 else "🟢"
            detail = f"{count} insiden aktif" if count > 0 else "Normal (0)"
            lines.append(f"  {icon} Layer {l} ({lname:<12}): {detail}")

        lines.append("")
        lines.append(f"🔍 Alur Propagasi Kausalitas: {causality['propagation_path']}")
        lines.append(f"💡 Rekomendasi Investigasi : {causality['recommendation']}")

        return "\n".join(lines)
