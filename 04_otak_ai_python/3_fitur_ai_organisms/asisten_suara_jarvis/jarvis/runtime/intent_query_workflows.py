"""
Planner, Shift Handoff, Correlation, Dedup, Memory, Diagnostics, Browser & Live Incident Handlers.
"""
import logging
import re

logger = logging.getLogger("JARVIS.intent_query_handler")


def handle_workflows_and_incidents(self, query_text: str, q: str, intent_result, target_dev: str, action_context, session_id: str):
    if any(k in q for k in [
        "siapa kamu", "siapa anda", "kamu siapa", "anda siapa", "namamu siapa",
        "nama kamu", "diprogram", "di program", "dibuat untuk", "dibuat buat",
        "tugasmu", "tugas kamu", "fungsi kamu", "kamu bisa apa", "buat apa", "untuk apa",
    ]):
        action_context.action_taken = "IDENTITY_PROMPT"
        action_context.execution_status = "SUCCESS"
        return (
            "Saya JARVIS v3.2, Copilot NOC dan AI Senior Infrastruktur Anda! "
            "Kemampuan saya: pemantauan real-time, analisis insiden dengan Chain-of-Thought reasoning, "
            "eksekusi multi-step otomatis, alert deduplication cerdas, ingatan lintas-session, "
            "korelasi cascade failure, briefing pergantian shift, dan lebih banyak lagi. "
            "Ada yang bisa saya bantu, Pak?",
            action_context,
        )

    if any(k in q for k in [
        "investigasi dan perbaiki", "diagnosa dan perbaiki", "selesaikan semua",
        "perbaiki semua masalah", "health check lengkap", "cek dan perbaiki",
        "langkah demi langkah", "step by step perbaikan", "multi step",
    ]):
        action_context.action_taken = "MULTI_STEP_TASK_PLAN"
        planner = getattr(self, "_task_planner", None)
        if planner:
            plan = planner.create_plan(query_text, target_dev or "")
            narration = planner.narrate_plan(plan)
            results = list(planner.run_plan_sync(plan))
            action_context.execution_status = "SUCCESS"
            return (narration + "\n\n" + "\n".join(results[-3:])), action_context
        action_context.execution_status = "SUCCESS"
        return "🔄 Multi-Step Task Planner siap. Sebutkan device target untuk mulai.", action_context

    if any(k in q for k in [
        "ganti shift", "pergantian shift", "briefing shift", "handoff",
        "kondisi saat ini lengkap", "serah terima", "laporan shift",
        "status untuk shift baru", "ringkasan untuk operator",
    ]):
        action_context.action_taken = "SHIFT_HANDOFF_BRIEFING"
        briefer = getattr(self, "_shift_briefer", None)
        if briefer:
            m = re.search(r"(?:ke|untuk|dari)\s+([A-Za-z]+)", query_text, re.IGNORECASE)
            briefing = briefer.generate_briefing(incoming_operator=m.group(1) if m else "", verbose=True)
            action_context.execution_status = "SUCCESS"
            return briefing, action_context
        action_context.execution_status = "SUCCESS"
        return "📋 Shift Handoff Briefer aktif, NOC Bridge belum terhubung.", action_context

    if any(k in q for k in [
        "analisa korelasi", "korelasi insiden", "cascade failure", "insiden berkaitan",
        "root cause cascade", "temukan root cause", "korelasikan insiden", "cari pola insiden",
    ]):
        action_context.action_taken = "EVENT_CORRELATION"
        correlator = getattr(self, "_event_correlator", None)
        r = self.noc_bridge._get("/api/incidents") if hasattr(self, "noc_bridge") and self.noc_bridge else None
        incidents = (r.data if isinstance(r.data, list) else r.data.get("incidents", [])) if r and r.success and r.data else []
        if correlator and incidents:
            action_context.execution_status = "SUCCESS"
            return correlator.get_correlation_summary_text(incidents), action_context
        action_context.execution_status = "SUCCESS"
        return f"📊 Terdapat {len(incidents)} insiden. Correlation engine siap.", action_context

    if any(k in q for k in ["status alert", "registry alert", "alert fatigue", "mood operator", "tingkat stress operator"]):
        action_context.action_taken = "ALERT_REGISTRY_STATUS"
        dedup = getattr(self, "_alert_dedup", None)
        if dedup:
            action_context.execution_status = "SUCCESS"
            return f"{dedup.get_active_alerts_summary()}\n\n💭 Mood: {dedup.mood_tracker.get_stress_level()}", action_context
        action_context.execution_status = "SUCCESS"
        return "🔔 Alert Dedup Engine aktif — cegah alert fatigue.", action_context

    if any(k in q for k in ["status memori", "memori jarvis", "jarvis ingat apa", "device bermasalah terbanyak"]):
        action_context.action_taken = "EPISODIC_MEMORY_STATUS"
        mem = getattr(self, "_episodic_memory", None)
        if mem:
            action_context.execution_status = "SUCCESS"
            return mem.get_summary(), action_context
        action_context.execution_status = "SUCCESS"
        return "🧠 Episodic Memory aktif — menyimpan history device lintas-session.", action_context

    if any(k in q for k in ["deep diagnostics", "diagnostik mendalam", "diagnosa mendalam", "diagnosa lengkap"]):
        answer = self.deep_diag_adapter.get_full_diagnostics(target_dev or "PC-STORE-01")
        action_context.action_taken = "GET_DEEP_DIAGNOSTICS"
        action_context.execution_status = "SUCCESS"
        return answer, action_context

    elif any(k in q for k in [
        "buka website", "buka site", "buka url", "buka youtube", "play musik",
        "play music", "putar musik", "play lagu", "putar lagu", "stop musik",
        "stop music", "matikan musik", "hentikan musik", "stop lagu", "matikan lagu",
        "hentikan lagu", "pause musik", "jeda musik", "jarvis stop", "stop player",
        "stop media", "matikan player", "jarvis diam", "berhenti", "chatgpt", "gpt.ai",
        "buka dashboard", "buka noc", "buka portal", "tampilan awal", "dashboard jarvis",
        "carikan musik", "carikan lagu", "memutar musik", "memutar lagu", "saya ingin memutar",
        "ingin memutar", "putar", "saya ingin musik", "saya ingin lagu", "mau musik", "mau lagu",
        "dengarkan musik", "dengarkan lagu", "setel musik", "setel lagu", "musik", "lagu", "music",
    ]) or q.strip() in ["stop", "jarvis stop"] or self.browser_control.is_waiting_for_song():
        res = self.browser_control.handle_browser_command(query_text)
        action_context.action_taken = res["action_taken"]
        action_context.execution_status = res["execution_status"]
        return res["answer_text"], action_context

    elif any(k in q for k in ["browser", "tab aktif", "non-produktif", "unproductive", "monitoring browser"]):
        if "laporan" in q or "ringkasan" in q or "analytics" in q:
            answer = self.browser_bridge.get_analytics_summary()
        elif "non-produktif" in q or "unproductive" in q:
            answer = self.browser_bridge.get_unproductive_report()
        else:
            r = self.noc_bridge._get("/api/browser_monitoring/live")
            if r.success and r.data:
                answer = f"🌐 BROWSER MONITORING LIVE:\n• Tab aktif terpantau: {r.data.get('count', 0)} sesi\n• Status: {r.data.get('status', 'ACTIVE')}"
            else:
                answer = self.browser_bridge.get_live_tabs(target_dev)
        action_context.action_taken = "GET_BROWSER_MONITOR"
        action_context.execution_status = "SUCCESS"
        return answer, action_context

    elif not any(w in q for w in ["analisa", "analisis", "rca", "akar masalah", "ground truth"]) and any(k in q for k in [
        "insiden", "incident", "ada insiden", "status insiden", "insiden aktif",
        "berapa insiden", "open insiden", "cek insiden", "insiden terbaru",
        "insiden hari ini", "ada masalah", "ada gangguan", "detail insiden",
    ]):
        r = self.noc_bridge._get("/api/incidents")
        action_context.action_taken = "GET_INCIDENTS_LIVE"
        if r.success and r.data is not None:
            incidents = r.data if isinstance(r.data, list) else r.data.get("incidents", [])
            target_inc_id = next((int(w.lstrip("#incINC-").strip()) for w in q.split() if w.lstrip("#incINC-").strip().isdigit() and len(w.lstrip("#incINC-").strip()) >= 4), None)
            if target_inc_id:
                matched = [i for i in incidents if str(i.get("incident_id")) == str(target_inc_id) or str(i.get("id")) == str(target_inc_id)]
                if matched:
                    inc = matched[0]
                    inc_id = inc.get("incident_id") or inc.get("id")
                    sev = inc.get("severity", "UNKNOWN")
                    rec_prompt = ""
                    if hasattr(self, "one_click_remediator") and self.one_click_remediator:
                        rec = self.one_click_remediator.get_recommendation(inc)
                        if rec:
                            self.one_click_remediator.set_pending_action(session_id, rec)
                            rec_prompt = rec["prompt_text"]
                    answer = (
                        f"🚨 DETAIL INSIDEN INC-{inc_id} (real-time):\n"
                        f"• Severity     : {sev} {'🔴' if sev in ['CRITICAL','HIGH'] else '⚠️'}\n"
                        f"• Status       : {inc.get('status', 'OPEN')}\n"
                        f"• Perangkat    : {inc.get('device_name') or inc.get('agent', 'Global')} ({inc.get('location', 'Head Office')})\n"
                        f"• Terdeteksi   : {inc.get('timestamp', 'Terbaru')}\n"
                        f"• Indikator    : {inc.get('evidence') or inc.get('flag') or inc.get('title', 'No evidence')}\n"
                        f"• Hasil Analisa: {inc.get('analysis') or 'Sistem sedang melakukan korelasi akar masalah.'}\n"
                        f"• Keyakinan AI : {int(float(inc.get('confidence', 0.9)) * 100)}%"
                        f"{rec_prompt}\n"
                    )
                    action_context.execution_status = "SUCCESS"
                    return answer, action_context

            open_inc = [i for i in incidents if str(i.get("status", "")).upper() in ["OPEN", "ACTIVE", "NEW", "PENDING"]]
            crit_inc = [i for i in open_inc if str(i.get("severity", "")).upper() in ["CRITICAL", "HIGH"]]
            answer = (
                f"🚨 UPDATE INSIDEN LIVE TERBARU (real-time):\n"
                f"• Total Insiden Terdaftar : {len(incidents)}\n"
                f"• Insiden Status OPEN     : {len(open_inc)} insiden {'⚠️' if open_inc else '✅'}\n"
                f"• Kritikal (CRITICAL/HIGH): {len(crit_inc)} insiden {'🔴' if crit_inc else '✅'}\n"
            )
            if open_inc:
                answer += "\n📍 Rincian Insiden Terbuka Terbaru:\n"
                for inc in open_inc[:3]:
                    inc_id = inc.get("incident_id") or inc.get("id", "?")
                    sev = inc.get("severity", "MEDIUM")
                    device = inc.get("device_name") or inc.get("agent", "Host")
                    evid = inc.get("evidence") or inc.get("flag") or inc.get("title", "")
                    ts = str(inc.get("timestamp", ""))[:19].replace("T", " ")
                    icon = "🔴" if sev in ["CRITICAL", "HIGH"] else "⚠️"
                    answer += f"  {icon} INC-{inc_id} [{sev}] | {device}\n     Indikator: {str(evid)[:70]}\n     Waktu: {ts}\n"
            else:
                answer += "\n✅ Semua sistem aman, tidak ada insiden aktif saat ini."
        else:
            answer = f"❌ Gagal mengambil data insiden live: {r.error or 'koneksi terputus'}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    return None
