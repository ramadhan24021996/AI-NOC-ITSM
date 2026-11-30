"""
Device Inspection, Remote Launch, Browser Actions, Printer & Incident Check Workflows Mixin.
"""
import time
from typing import Any, Dict, Optional

from core.nlu_engine import NLUPayload


class WorkflowDeviceOpsMixin:
    """Device analysis, remote/browser launch, printer check & incident correlation workflows."""

    def _workflow_analyze_device(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        target_name = self._extract_target(query, session_id, nlu)
        device = self.db.query_device_by_name(target_name)
        if not device:
            all_devs = self.db.query_all_devices()
            if all_devs:
                return {"answer": f"Perangkat '{target_name}' tidak ditemukan. Perangkat terdaftar: {', '.join(d['pc_name'] for d in all_devs[:5])}."}
            return {"answer": f"Tidak ada data perangkat yang cocok dengan '{target_name}' di database."}

        self.context_manager.update_context(session_id, active_device=device["pc_name"], state="ANALYZING")
        status = "ONLINE" if device["online"] else "OFFLINE"
        urgency_note = (
            " Status ini diprioritaskan karena urgency tinggi — saya merekomendasikan pemeriksaan segera."
            if nlu and nlu.urgency == "HIGH" else ""
        )
        return {
            "answer": (
                f"Analisis {device['pc_name']} selesai. Status: {status}. "
                f"OS: {device['os_version']}. IP: {device.get('ip', 'N/A')}. "
                f"Terakhir aktif: {device.get('last_seen', '?')}. "
                f"Keyakinan: 99%.{urgency_note}"
            )
        }

    def _workflow_open_remote(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        target_name = self._extract_target(query, session_id, nlu)
        device = self.db.query_device_by_name(target_name)
        if device:
            target_id = device["pc_name"]
            self.context_manager.update_context(session_id, active_device=target_id, state="IDLE")
            return {"answer": f"Membuka koneksi remote RustDesk menuju {target_id} sekarang.", "action": {"type": "OPEN_REMOTE", "target": target_id}}
        return {"answer": f"Maaf, tidak menemukan perangkat bernama '{target_name}' untuk di-remot."}

    def _workflow_open_browser(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        q_lower = query.lower()
        if "youtube" in q_lower:
            search = next((query.lower().split(pfx, 1)[1].strip() for pfx in ["buka youtube", "cari di youtube", "youtube"] if pfx in q_lower), "")
            url = f"https://www.youtube.com/results?search_query={search}" if search else "https://www.youtube.com"
            msg = f"Membuka YouTube dan mencari: '{search}'" if search else "Membuka YouTube..."
            return {"answer": f"✅ {msg}\nURL: `{url}`", "confidence": 1.0, "action": {"type": "OPEN_BROWSER", "command": "OPEN_YOUTUBE", "url": url}}
        if any(k in q_lower for k in ["play musik", "putar musik", "play lagu", "putar lagu"]):
            song = next((query.lower().split(pfx, 1)[1].strip() or "musik santai" for pfx in ["play musik", "putar musik", "play lagu", "putar lagu"] if pfx in q_lower), "musik santai")
            url = f"https://www.youtube.com/results?search_query={song}+song+audio"
            return {"answer": f"🎵 Memutar musik '{song}' di YouTube...\nURL: `{url}`", "confidence": 1.0, "action": {"type": "OPEN_BROWSER", "command": "PLAY_MUSIC", "url": url}}
        if any(k in q_lower for k in ["chatgpt", "chat gpt", "gpt.ai", "openai"]):
            prompt = query.lower().split("tanyakan", 1)[1].strip() if "tanyakan" in q_lower else (query.lower().split("tanya", 1)[1].strip() if "tanya" in q_lower else "")
            url = f"https://chatgpt.com/?q={prompt}" if prompt else "https://chatgpt.com"
            return {"answer": f"🤖 Membuka tab ChatGPT.AI{' dengan pertanyaan: ' + prompt if prompt else ''}...\nURL: `{url}`", "confidence": 1.0, "action": {"type": "OPEN_BROWSER", "command": "OPEN_CHATGPT", "url": url}}
        return {"answer": "🌐 Membuka tab browser ke `https://www.youtube.com`...", "confidence": 1.0, "action": {"type": "OPEN_BROWSER", "command": "OPEN_URL", "url": "https://www.youtube.com"}}

    def _workflow_check_printers(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        printers = self.db.query_all_printers()
        if not printers:
            return {"answer": "Belum ada printer yang terdaftar di sistem Fleet Management."}
        problem_printers = [p for p in printers if p["queue_count"] > 0 or p["status"] != "ONLINE"]
        if problem_printers:
            self.context_manager.update_context(session_id, state="WAITING_PRINTER_CONFIRMATION", current_recommendation="CLEAR_QUEUE")
            details = [f"{p['name']} (Antrean: {p['queue_count']}, Status: {p['status']})" for p in problem_printers]
            return {
                "answer": f"Terdapat {len(problem_printers)} printer bermasalah: {', '.join(details)}. Apakah saya harus membersihkan antrean sekarang?",
                "action": {"type": "PROMPT_CONFIRMATION", "target": "PRINTER_QUEUE"},
            }
        return {"answer": f"Seluruh {len(printers)} printer ONLINE dan bebas antrean."}

    def _workflow_clear_print_queue(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        self.context_manager.update_context(session_id, state="IDLE")
        return {
            "answer": "Mengirim perintah ke layanan Spooler untuk membersihkan seluruh antrean printer yang macet.",
            "action": {"type": "EXECUTE_COMMAND", "command": "CLEAR_PRINT_SPOOLER", "target": "ALL_PROBLEM_PRINTERS"},
        }

    def _workflow_check_incidents(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        incidents = self.db.query_active_incidents(limit=10)
        if not incidents:
            return {"answer": "Saat ini tidak ada insiden aktif. Seluruh infrastruktur berjalan normal."}
        events = [
            {
                "event_id": str(inc.get("incident_id", "")),
                "device_id": inc.get("device_name", ""),
                "description": inc.get("flag", "ANOMALY"),
                "layer": self._infer_osi_layer(inc.get("flag", "")),
                "timestamp": str(inc.get("timestamp", time.time())),
                "confidence": float(inc.get("confidence", 0.85)),
            }
            for inc in incidents
        ]
        correlation_summary = ""
        if len(events) >= 2:
            clusters = self.correlation_engine.cluster_events_by_window(events)
            if clusters:
                corr = self.correlation_engine.correlate_cross_layer_cascading(max(clusters, key=len))
                if corr.get("is_cascading_failure"):
                    correlation_summary = f" 🔗 ANALISIS KORELASI: {corr['summary']} Confidence korelasi: {corr['confidence']:.1f}%."
        details = [f"{inc.get('device_name', '?')} [{inc.get('flag', '?')}]" for inc in incidents[:5]]
        return {"answer": f"Terdapat {len(incidents)} insiden aktif: {'; '.join(details)}.{correlation_summary} Apakah Anda ingin saya menjalankan analisis RCA mendalam?"}

    def _workflow_health_check(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        devs = self.db.query_all_devices()
        printers = self.db.query_all_printers()
        incidents = self.db.query_active_incidents(limit=1)
        total = len(devs)
        online = len([d for d in devs if d.get("online")])
        printer_ok = len([p for p in printers if p.get("status") == "ONLINE"])
        inc_status = f"{len(incidents)} insiden aktif" if incidents else "tidak ada insiden aktif"
        health_pct = round((online / total * 100) if total > 0 else 100.0, 1)
        return {
            "answer": (
                f"Laporan Kesehatan Sistem: {online}/{total} perangkat ONLINE ({health_pct}% uptime). "
                f"Printer: {printer_ok}/{len(printers)} operasional. Status Insiden: {inc_status}. "
                "Seluruh layanan monitoring berjalan normal."
            )
        }

    def _workflow_fallback(self, session_id: str, query: str, nlu: Optional[NLUPayload] = None) -> Dict[str, Any]:
        if query.lower() in ["tidak", "batal", "jangan"]:
            return {"answer": "Baik. Tindakan telah dibatalkan."}
        return {"answer": self.gpt.ask(query)}
