"""
Briefings, Greeting, Skill Registry, Core Services, Shift Handover, Rule #6 Forensic & OSI Knowledge Query Handlers.
"""
import logging
import re

logger = logging.getLogger("JARVIS.intent_query_handler")


def handle_briefings_and_osi(self, query_text: str, q: str, intent_result, target_dev: str, action_context, session_id: str):
    # ── GREETING & PERSONA (Fix F1) ───────────────────────────────────────
    _is_pure_greeting = (
        q in [
            "halo jarvis", "hallo jarvis", "hi jarvis", "hai jarvis", "jarvis",
            "halo", "hallo", "hai", "hi", "pagi", "siang", "sore", "malam",
            "selamat pagi", "selamat siang", "selamat sore", "selamat malam",
        ]
        or (
            any(q.startswith(g + " ") for g in ["halo", "hallo", "hai", "hi", "selamat"])
            and len(q.split()) <= 4
            and not any(w in q for w in ["kabar", "apa", "cek", "status", "berapa", "jelaskan", "kenapa", "bagaimana", "tolong", "buka", "restart"])
        )
    )
    if _is_pure_greeting:
        r = self.noc_bridge._get("/api/incidents") if hasattr(self, "noc_bridge") and self.noc_bridge else None
        open_count = 0
        if r and r.success and r.data:
            incidents = r.data if isinstance(r.data, list) else r.data.get("incidents", [])
            open_count = len([i for i in incidents if str(i.get("status", "")).upper() in ["OPEN", "ACTIVE", "NEW"]])
        inc_summary = f" Terdeteksi {open_count} insiden aktif." if open_count > 0 else " Seluruh infrastruktur berjalan terantisipasi dan stabil."
        action_context.action_taken = "GREETING"
        action_context.execution_status = "SUCCESS"
        return f"Halo! JARVIS Copilot di sini, standby 24/7.{inc_summary} Ada yang bisa saya bantu untuk operasional hari ini?", action_context

    # ── [PILAR 1] PLUGGABLE DOMAIN SKILL REGISTRY DISPATCH ─────────────────
    try:
        from jarvis.skills.skill_registry import get_skill_registry
        skill_reg = getattr(self, "skill_registry", None) or get_skill_registry()
        skill_out = skill_reg.dispatch(
            runtime=self, query_text=query_text, intent_result=intent_result,
            action_context=action_context, session_id=session_id,
        )
        if skill_out is not None:
            return skill_out
    except Exception as _sk_err:
        logger.debug("[SkillRegistry] Dispatch error (non-fatal): %s", _sk_err)

    # ── CORE SERVICES STATUS (real health check) ───────────────────────────
    if any(k in q for k in ["cek service", "status service", "cek layanan", "layanan aktif", "service status", "n8n", "nats"]):
        action_context.action_taken = "CORE_SERVICE_CHECK"
        lines = ["⚙️ LAPORAN STATUS CORE SERVICES NOC:"]
        try:
            r = self.noc_bridge._get("/api/system/health")
            if r and r.success and r.data:
                components = r.data.get("components", {})
                if components:
                    for svc, detail in components.items():
                        st = str(detail.get("status", "UNKNOWN")).upper() if isinstance(detail, dict) else str(detail).upper()
                        icon = "✅" if st in ["UP", "OK", "RUNNING", "HEALTHY", "ONLINE"] else "🔴"
                        lines.append(f"  {icon} {svc:<30}: {st}")
                ts = r.data.get("timestamp", "")
                if ts:
                    lines.append(f"\n  🕒 Last check: {str(ts)[:19]}")
                action_context.execution_status = "SUCCESS"
                return "\n".join(lines), action_context
        except Exception as _e:
            logger.debug("[CORE_SERVICE_CHECK] bridge error: %s", _e)
        action_context.execution_status = "PARTIAL"
        lines.append("  (NOC Bridge tidak merespons — cek manual diperlukan)")
        return "\n".join(lines), action_context

    # ── [JARVIS #4] SHIFT HANDOVER EXECUTIVE BRIEFING ─────────────────────
    if any(k in q for k in [
        "pergantian shift", "serah terima shift", "shift handover",
        "shift handoff", "briefing shift", "laporan shift", "rangkuman shift", "oper shift",
    ]):
        action_context.action_taken = "SHIFT_HANDOVER_REPORT"
        try:
            from jarvis.runtime.shift_handoff_briefer import get_shift_briefer
            briefer = getattr(self, "_shift_briefer", None) or get_shift_briefer(noc_bridge=getattr(self, "noc_bridge", None))
            action_context.execution_status = "SUCCESS"
            return briefer.generate_briefing(), action_context
        except Exception as _she:
            logger.error("[SHIFT_HANDOVER_REPORT] failed: %s", _she)
            action_context.execution_status = "FAILED"
            return f"⚠️ Gagal menyusun laporan pergantian shift: {_she}", action_context

    # ── [JARVIS #5] FORENSIC RULE #6 & CAUSAL DRILLDOWN VIA VOICE ─────────
    if any(k in q for k in [
        "bukti resolusi", "bukti rule 6", "bukti rule #6", "dual evidence",
        "pending verification", "jelaskan bukti", "forensik insiden",
        "audit rule 6", "status verifikasi insiden", "kenapa masih pending",
    ]):
        action_context.action_taken = "FORENSIC_RULE6_DRILLDOWN"
        try:
            from jarvis.runtime.shift_handoff_briefer import get_shift_briefer
            briefer = getattr(self, "_shift_briefer", None) or get_shift_briefer(noc_bridge=getattr(self, "noc_bridge", None))
            target_inc = getattr(intent_result, "target_incident", None) or query_text
            action_context.execution_status = "SUCCESS"
            return briefer.generate_forensic_rule6_drilldown(target_incident=target_inc, target_device=target_dev), action_context
        except Exception as _fre:
            logger.error("[FORENSIC_RULE6_DRILLDOWN] failed: %s", _fre)
            action_context.execution_status = "FAILED"
            return f"⚠️ Gagal memeriksa bukti forensik Rule #6: {_fre}", action_context

    # ── [OSI KNOWLEDGE] EXPLAIN OSI LAYER (L1–L7) ─────────────────────────
    osi_symptom_layer_map = {
        "kabel": 1, "transceiver": 1, "sfp": 1, "link down": 1, "no carrier": 1,
        "arp": 2, "vlan": 2, "stp": 2, "mac flapping": 2, "bridge loop": 2,
        "bgp": 3, "ospf": 3, "route flapping": 3, "routing": 3, "packet loss": 3, "blackhole": 3,
        "time_wait": 4, "syn flood": 4, "port exhaustion": 4, "ephemeral port": 4, "tcp": 4,
        "session": 5, "redis session": 5, "nats stream": 5,
        "tls": 6, "ssl": 6, "sertifikat": 6, "handshake": 6,
        "deadlock": 7, "http 502": 7, "http 504": 7,
    }
    matched_symptom_layer = None
    if any(w in q for w in ["mengapa", "kenapa", "apa itu", "jelaskan", "bagaimana", "cara mencegah", "penyebab", "solusi"]):
        for sym_kw, sym_l in osi_symptom_layer_map.items():
            if sym_kw in q:
                matched_symptom_layer = sym_l
                break

    if matched_symptom_layer is not None or any(k in q for k in [
        "apa itu layer", "jelaskan layer", "fungsi layer", "penjelasan layer",
        "apa itu osi", "jelaskan osi", "layer 1 sampai 7", "osi 7 layer", "definisi layer", "fungsi osi",
    ]):
        action_context.action_taken = "EXPLAIN_OSI_LAYER"
        try:
            from jarvis.runtime.shift_handoff_briefer import get_shift_briefer
            briefer = getattr(self, "_shift_briefer", None) or get_shift_briefer(noc_bridge=getattr(self, "noc_bridge", None))
            target_l = getattr(intent_result, "target_layer", None) or matched_symptom_layer
            if any(k in q for k in ["1 sampai 7", "1-7", "1 hingga 7", "semua layer", "seluruh layer", "semua osi", "seluruh osi"]):
                target_l = None
            elif not target_l:
                m = re.search(r"\b(?:layer|lapisan|l)\s*([1-7])\b", q)
                if m:
                    target_l = int(m.group(1))
            ans = briefer.explain_osi_layer(target_l)
            action_context.execution_status = "SUCCESS"
            return ans, action_context
        except Exception as _ele:
            logger.error("[EXPLAIN_OSI_LAYER] failed: %s", _ele)
            action_context.execution_status = "FAILED"
            return f"⚠️ Gagal menjelaskan pengetahuan OSI Layer: {_ele}", action_context

    # ── [OSI KNOWLEDGE] LAYER HEALTH & INCIDENT BREAKDOWN ─────────────────
    if any(k in q for k in [
        "breakdown layer", "sebaran insiden per layer", "insiden per layer",
        "kondisi layer", "kesehatan layer", "layer breakdown", "rincian layer",
        "masalah di layer apa", "status layer", "breakdown osi", "sebaran layer",
        "rekap layer", "insiden di layer", "masalah layer",
    ]):
        action_context.action_taken = "LAYER_HEALTH_BREAKDOWN"
        try:
            from jarvis.runtime.shift_handoff_briefer import get_shift_briefer
            briefer = getattr(self, "_shift_briefer", None) or get_shift_briefer(noc_bridge=getattr(self, "noc_bridge", None))
            target_l = getattr(intent_result, "target_layer", None)
            if not target_l:
                m = re.search(r"\b(?:layer|lapisan|l)\s*([1-7])\b", q)
                if m:
                    target_l = int(m.group(1))
            ans = briefer.generate_layer_breakdown(target_l)
            action_context.execution_status = "SUCCESS"
            return ans, action_context
        except Exception as _lbe:
            logger.error("[LAYER_HEALTH_BREAKDOWN] failed: %s", _lbe)
            action_context.execution_status = "FAILED"
            return f"⚠️ Gagal menyusun sebaran insiden per layer: {_lbe}", action_context

    # ── VISUAL POSTMORTEM & EXECUTIVE REPORT GENERATOR ───────────────────
    if any(k in q for k in [
        "visual postmortem", "postmortem", "post mortem", "laporan eksekutif",
        "export postmortem", "generate postmortem", "timeline insiden", "laporan insiden",
    ]):
        action_context.action_taken = "GENERATE_VISUAL_POSTMORTEM"
        try:
            try:
                from governance.visual_postmortem_engine import VisualPostmortemEngine
            except ImportError:
                from governance.visual_postmortem_engine import VisualPostmortemEngine
            res = VisualPostmortemEngine().generate_visual_report(intent_result.target_incident or target_dev or "latest")
            action_context.execution_status = "SUCCESS"
            voice_resp = res.get("voice_summary", (
                f"📊 Laporan visual postmortem eksekutif untuk insiden #{res.get('incident_id')} "
                f"telah selesai disusun lengkap dengan grafik pemulihan metrik dan diagram alur kausalitas. "
                f"Berkas siap cetak telah disimpan di {res.get('url')}."
            ))
            return voice_resp, action_context
        except Exception as pe:
            logger.error(f"[POSTMORTEM_VOICE] Generation failed: {pe}")
            action_context.execution_status = "FAILED"
            return f"⚠️ Terjadi kendala teknis saat menyusun laporan postmortem: {pe}", action_context

    return None
