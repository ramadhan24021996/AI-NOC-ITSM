"""
Live Infrastructure Telemetry Query Handlers:
System Health, Host Metrics, SLA Live, Storage, Printer, Network Ping, n8n, SOP, Queues, Audits, Top Resolutions & Runtime.
"""
import datetime
import logging
import re

logger = logging.getLogger("JARVIS.intent_query_handler")


def handle_live_infra_telemetry(self, q: str, action_context):
    if any(k in q for k in [
        "system health", "health system", "status sistem", "kesehatan sistem",
        "cek sistem", "kondisi sistem", "auditor", "audit sistem", "health check",
    ]):
        r = self.noc_bridge._get("/api/system/health")
        action_context.action_taken = "GET_SYSTEM_HEALTH"
        if r.success and r.data:
            components = r.data.get("components", {})
            confidence = float(r.data.get("confidence", 0) or 0)
            if confidence > 1:
                confidence = confidence / 100.0
            comp_ok = sum(1 for v in components.values() if isinstance(v, dict) and v.get("status") in ["UP", "OK", "healthy"])
            answer = (
                f"🏥 SYSTEM HEALTH (real-time):\n"
                f"• Komponen Aktif : {comp_ok}/{len(components)} UP ✅\n"
                f"• Confidence AI  : {confidence:.0%}\n"
                f"• Check Duration : {r.data.get('duration_ms', 0)}ms\n"
            )
            for name, val in list(components.items())[:4]:
                st = val.get("status", "?") if isinstance(val, dict) else str(val)
                answer += f"  {'✅' if st in ['UP', 'OK', 'healthy'] else '❌'} {name}: {st}\n"
        else:
            answer = f"❌ Gagal ambil system health: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in [
        "cpu", "ram", "memori", "memory", "disk usage", "berapa cpu",
        "penggunaan cpu", "penggunaan ram", "host metrics", "server metrics",
        "resource server", "performa server", "load server", "metrik",
    ]):
        r = self.noc_bridge.get_host_metrics()
        action_context.action_taken = "GET_HOST_METRICS_LIVE"
        if r.success and isinstance(r.data, dict):
            cpu = float(r.data.get("cpu_pct", 0))
            ram = float(r.data.get("ram_pct", 0))
            disk = float(r.data.get("disk_pct", 0))
            updated = r.data.get("last_update", datetime.datetime.now().strftime("%Y-%m-%dT%H:%M:%SZ"))
            cpu_icon = "🔴" if cpu > 85 else ("🟡" if cpu > 70 else "🟢")
            ram_icon = "🔴" if ram > 90 else ("🟡" if ram > 75 else "🟢")
            disk_icon = "🔴" if disk > 90 else ("🟡" if disk > 80 else "🟢")
            answer = (
                f"⚡ HOST METRICS LIVE (real-time):\n"
                f"  {cpu_icon} CPU Usage    : {cpu:.1f}%\n"
                f"  {ram_icon} RAM Usage    : {ram:.1f}%\n"
                f"  {disk_icon} Disk Usage   : {disk:.1f}%\n"
                f"  🕐 Last Update : {updated}\n"
            )
            if cpu > 85:
                answer += "⚠️ CPU tinggi! Perlu investigasi proses yang berjalan."
            elif ram > 90:
                answer += "⚠️ RAM kritis! Perlu cek memory leak atau tambah resource."
            else:
                answer += "✅ Seluruh resource host server terpantau stabil."
        else:
            answer = "❌ Gagal ambil host metrics."
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in [
        "sla", "service level", "compliance", "sla compliance", "sla hari ini",
        "berapa sla", "target sla", "sla site", "sla lokasi",
    ]):
        r = self.noc_bridge._get("/api/governance/sla_compliance")
        action_context.action_taken = "GET_SLA_COMPLIANCE_LIVE"
        if r.success and r.data:
            data = r.data
            if isinstance(data, dict):
                answer = "📈 SLA COMPLIANCE LIVE (per site):\n"
                overall_sum = 0.0
                count = 0
                for site, val in data.items():
                    pct = val.get("compliance_pct") or val.get("sla_pct") or val.get("value", 0) if isinstance(val, dict) else val
                    icon = "✅" if float(pct) >= 99 else ("🟡" if float(pct) >= 95 else "🔴")
                    answer += f"  {icon} {site:<15}: {pct}%\n"
                    overall_sum += float(pct)
                    count += 1
                if count:
                    answer += f"\n  📊 Rata-rata SLA: {overall_sum / count:.1f}%"
            else:
                answer = f"📈 SLA Compliance: {data}"
        else:
            answer = f"❌ Gagal ambil data SLA: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in [
        "storage", "disk", "database size", "ukuran db", "db size", "penyimpanan",
        "kapasitas", "storage stats", "berapa storage", "pgvector", "redis memory", "rag vector",
    ]):
        r = self.noc_bridge._get("/api/storage/stats")
        action_context.action_taken = "GET_STORAGE_STATS_LIVE"
        if r.success and r.data:
            answer = (
                f"💾 STORAGE STATS (real-time):\n"
                f"  🗄️  DB Size        : {r.data.get('db_size', '?')}\n"
                f"  🤖  AI Files       : {r.data.get('ai_files', '?')}\n"
                f"  📁  Host Disk      : {r.data.get('host_disk', '?')}\n"
                f"  🔢  RAG Vectors    : {r.data.get('rag_vectors_size', '?')}\n"
            )
        else:
            answer = f"❌ Gagal ambil storage stats: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif not any(w in q for w in ["analisa", "analisis", "rca", "akar masalah", "ground truth"]) and any(k in q for k in [
        "printer", "print", "spooler", "cetak", "struk", "print queue", "antrian cetak",
        "antrean printer", "printer offline", "printer kasir", "kertas printer", "paper jam", "status printer", "berapa printer",
    ]):
        action_context.action_taken = "GET_PRINTERS_DETAILED_STATUS"
        try:
            answer = self.noc_bridge.get_printers_detailed_status()
        except Exception:
            r = self.noc_bridge._get("/api/fleet/printer")
            answer = f"🖨️ PRINTER STATUS LIVE:\n{r.data}" if r.success and r.data else f"❌ Gagal mengambil status printer: {r.error or 'Koneksi terputus'}"
        action_context.execution_status = "SUCCESS"
        return answer, action_context

    elif bool(re.search(r"\bping\b", q)) or any(k in q for k in [
        "network status", "status jaringan", "konektivitas", "cek jaringan",
        "site online", "ping site", "latensi jaringan", "internet up", "jaringan putus", "network down",
    ]):
        r = self.noc_bridge._get("/api/ping_sites")
        action_context.action_taken = "GET_NETWORK_PING_LIVE"
        if r.success and r.data is not None:
            sites = r.data if isinstance(r.data, list) else [r.data]
            answer = f"🌐 NETWORK STATUS LIVE ({len(sites)} site dipantau):\n"
            for s in sites[:6]:
                if isinstance(s, dict):
                    name = s.get("site") or s.get("name", "?")
                    latency = s.get("latency_ms") or s.get("rtt", "?")
                    status = s.get("status", "?")
                    icon = "✅" if str(status).upper() in ["UP", "ONLINE", "OK"] else "❌"
                    answer += f"  {icon} {name:<20}: {latency}ms — {status}\n"
        else:
            answer = f"❌ Gagal ambil network status: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["n8n", "workflow", "automation", "automate", "automasi", "status n8n", "n8n jalan", "workflow aktif", "status otomasi"]):
        r = self.noc_bridge._get("/api/n8n/health")
        action_context.action_taken = "GET_N8N_STATUS_LIVE"
        if r.success and r.data:
            status = r.data.get("status", "?")
            icon = "✅" if str(status).upper() in ["OK", "UP", "RUNNING", "HEALTHY", "ONLINE"] else "🔴"
            answer = f"⚙️  N8N WORKFLOW ENGINE (real-time):\n  {icon} Status  : {status}\n  🔧 Engine  : {r.data.get('engine', '?')}\n"
            if r.data.get("error"):
                answer += f"  ❌ Error   : {r.data['error']}\n"
        else:
            answer = f"❌ Gagal ambil status N8N: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["sop", "prosedur", "standar operasi", "daftar sop", "sop aktif", "sop tersedia", "berapa sop", "review sop", "sop pending", "draft sop"]):
        r = self.noc_bridge._get("/api/governance/sops")
        action_context.action_taken = "GET_SOP_LIST_LIVE"
        if r.success and r.data:
            answer = (
                f"📋 SOP GOVERNANCE (real-time):\n"
                f"  ✅ SOP Aktif         : {r.data.get('active', 0)}\n"
                f"  📝 Draft             : {r.data.get('drafts', 0)}\n"
                f"  ⏳ Pending Review    : {r.data.get('pending_review', 0)}\n"
                f"  ✔️  Success Rate      : {r.data.get('success', 0)}\n"
            )
        else:
            answer = f"❌ Gagal ambil daftar SOP: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["queue", "antrian", "event queue", "dlq", "dead letter", "system queue", "antrian sistem", "backlog", "event backlog", "latency processing", "error rate"]):
        r = self.noc_bridge._get("/api/system/queues")
        action_context.action_taken = "GET_SYSTEM_QUEUES_LIVE"
        if r.success and r.data:
            q_size = r.data.get("events_queue_size", 0)
            err_rate = r.data.get("error_rate_5s", 0)
            q_icon = "✅" if q_size < 100 else ("🟡" if q_size < 500 else "🔴")
            e_icon = "✅" if float(err_rate) < 1 else "🔴"
            answer = (
                f"📬 SYSTEM QUEUES (real-time):\n"
                f"  {q_icon} Event Queue Size     : {q_size} events\n"
                f"  {e_icon} Error Rate (5s)      : {err_rate}%\n"
                f"  📊 DLQ Rate (5s)       : {r.data.get('dlq_rate_5s', 0)}%\n"
                f"  ⏱️  Avg Processing Lat  : {r.data.get('avg_processing_latency_ms', 0)}ms\n"
            )
            if float(err_rate) > 5:
                answer += "⚠️ Error rate tinggi! Periksa consumer dan producer."
        else:
            answer = f"❌ Gagal ambil queue status: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["audit", "log audit", "activity", "aktivitas", "siapa yang login", "history", "riwayat", "log aktivitas", "audit trail", "system audits"]):
        r = self.noc_bridge._get("/api/system/audits")
        action_context.action_taken = "GET_AUDIT_LOG_LIVE"
        if r.success and r.data is not None:
            logs = r.data if isinstance(r.data, list) else []
            answer = f"📋 AUDIT LOG TERBARU ({len(logs)} entri):\n"
            for entry in logs[:5]:
                if isinstance(entry, dict):
                    ts = entry.get("timestamp") or entry.get("created_at", "?")
                    user = entry.get("user") or entry.get("username", "system")
                    act = entry.get("action") or entry.get("event", "?")
                    answer += f"  🕐 {str(ts)[:16]} | 👤 {user} | {str(act)[:40]}\n"
        else:
            answer = f"❌ Gagal ambil audit log: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["resolusi", "top resolusi", "remediation terbaik", "aksi terbaik", "paling sering diperbaiki", "common fix", "resolution pattern"]):
        r = self.noc_bridge._get("/api/governance/top_resolutions")
        action_context.action_taken = "GET_TOP_RESOLUTIONS_LIVE"
        if r.success and r.data is not None:
            resolutions = r.data if isinstance(r.data, list) else []
            answer = "🏆 TOP RESOLUTIONS (dari knowledge base):\n"
            for i, res in enumerate(resolutions[:5], 1):
                if isinstance(res, dict):
                    answer += f"  {i}. {str(res.get('resolution') or res.get('action', '?'))[:50]} — {res.get('count') or res.get('frequency', '?')}x\n"
        else:
            answer = f"❌ Gagal ambil top resolutions: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    elif any(k in q for k in ["runtime", "agent runtime", "runtime monitor", "status agent", "agent aktif", "berapa agent", "agent online", "agent status"]):
        r = self.noc_bridge._get("/api/system/runtime_monitor")
        action_context.action_taken = "GET_RUNTIME_MONITOR_LIVE"
        if r.success and r.data is not None:
            agents = r.data if isinstance(r.data, list) else []
            online = sum(1 for a in agents if isinstance(a, dict) and str(a.get("status", "")).upper() in ["UP", "ONLINE", "ACTIVE"])
            answer = (
                f"🤖 RUNTIME MONITOR (real-time):\n"
                f"  • Total Agent Terdaftar : {len(agents)}\n"
                f"  • Agent Online          : {online} ✅\n"
                f"  • Agent Offline         : {len(agents) - online} {'❌' if len(agents) - online > 0 else '✅'}\n"
            )
            for agent in agents[:4]:
                if isinstance(agent, dict):
                    st = agent.get("status", "?")
                    icon = "✅" if str(st).upper() in ["UP", "ONLINE", "ACTIVE"] else "❌"
                    answer += f"  {icon} {str(agent.get('name') or agent.get('host', '?')):<20}: {st} | RTT: {agent.get('rtt_ms') or agent.get('latency', '?')}ms\n"
        else:
            answer = f"❌ Gagal ambil runtime monitor: {r.error}"
        action_context.execution_status = "SUCCESS" if r.success else "FAILED"
        return answer, action_context

    return None
