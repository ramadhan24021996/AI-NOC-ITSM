"""Five-stage Chain-of-Thought cognitive reasoning layers mixin."""

from __future__ import annotations

import logging
import re
import time
from datetime import datetime
from typing import Any, Dict, List, Optional

from .cot_models import (
    _CLOSER_OK,
    _CLOSER_RECOMMEND,
    _OPENER_CRITICAL,
    _OPENER_OK,
    _OPENER_UNKNOWN,
    _OPENER_WARNING,
    AnalysisLayer,
    ChainOfThoughtResult,
    HypothesisLayer,
    ObservationLayer,
    ValidateLayer,
    _confidence_phrase,
    _pick,
)

logger = logging.getLogger("jarvis.cognition.chain_of_thought")


class CoTLayersMixin:
    """Implements Observe, Analyze, Hypothesize, Validate, and Compose pipeline stages."""

    def _get_live_incidents(self) -> List[Dict]:
        """Fetch incident data dengan caching 30 detik."""
        now = time.time()
        if self._noc and (now - self._cache_age > self._cache_ttl):
            try:
                r = self._noc._get("/api/incidents")
                if r and r.success and r.data:
                    data = r.data
                    if isinstance(data, list):
                        self._incident_cache = data
                    elif isinstance(data, dict):
                        self._incident_cache = data.get("incidents", [])
                    self._cache_age = now
            except Exception as e:
                logger.debug("[CoT] Incident fetch error: %s", e)
        return self._incident_cache

    # ─── PHASE 1: OBSERVE ─────────────────────────────────────────────────────

    def _observe(self, query: str, live_data: Dict[str, Any]) -> ObservationLayer:
        """Kumpulkan dan kategorikan semua data yang relevan."""
        t0 = time.time()
        obs = ObservationLayer(raw_query=query, real_data=live_data)

        # Tambahkan data incident live jika relevan
        incident_keywords = ["printer", "insiden", "incident", "spooler", "dns", "jaringan",
                              "network", "offline", "error", "gagal", "masalah", "crash",
                              "cpu", "ram", "disk", "latency"]
        if any(kw in query.lower() for kw in incident_keywords):
            incidents = self._get_live_incidents()
            if incidents:
                obs.real_data["live_incidents"] = incidents[:10]
                obs.data_sources.append("live_incident_feed")

        if live_data:
            obs.data_sources.extend(live_data.get("_sources", []))

        obs.data_freshness_ms = int((time.time() - t0) * 1000)
        return obs

    # ─── PHASE 2: ANALYZE ─────────────────────────────────────────────────────

    def _analyze(self, obs: ObservationLayer) -> AnalysisLayer:
        """Temukan pola, anomali, dan insight dari data observasi."""
        a = AnalysisLayer()
        incidents = obs.real_data.get("live_incidents", [])
        q = obs.raw_query.lower()

        if not incidents and not obs.real_data:
            a.severity = "UNKNOWN"
            a.key_findings.append("Data terbatas — analisis berdasarkan pengetahuan tersimpan")
            return a

        # Analisis insiden
        if incidents:
            open_inc = [i for i in incidents if str(i.get("status","")).upper() in ["OPEN","ACTIVE","NEW","PENDING"]]
            crit_inc = [i for i in open_inc if str(i.get("severity","")).upper() in ["CRITICAL","HIGH"]]

            a.key_findings.append(f"{len(open_inc)} insiden aktif dari {len(incidents)} total")

            if crit_inc:
                a.severity = "CRITICAL" if any(str(i.get("severity","")).upper() == "CRITICAL" for i in crit_inc) else "HIGH"
                a.anomalies.append(f"{len(crit_inc)} insiden CRITICAL/HIGH membutuhkan perhatian segera")
                for inc in crit_inc[:2]:
                    dev = inc.get("device_name") or inc.get("agent", "?")
                    evid = str(inc.get("evidence","") or inc.get("flag","") or "")[:60]
                    a.key_findings.append(f"  → {dev}: {evid}")
            elif open_inc:
                a.severity = "MEDIUM"
            else:
                a.severity = "LOW"
                a.key_findings.append("Tidak ada insiden aktif — sistem berjalan normal")

            # Pattern detection: insiden berulang pada device yang sama
            device_counts: Dict[str, int] = {}
            for inc in incidents:
                dev = str(inc.get("device_name") or inc.get("agent", ""))
                if dev:
                    device_counts[dev] = device_counts.get(dev, 0) + 1
            repeat_offenders = [(dev, cnt) for dev, cnt in device_counts.items() if cnt >= 3]
            if repeat_offenders:
                for dev, cnt in repeat_offenders[:2]:
                    a.patterns.append(f"Device {dev} tercatat {cnt}x insiden — indikasi masalah sistemik")

        # Analisis metrics jika ada
        metrics = obs.real_data.get("metrics", {})
        if metrics:
            cpu = float(metrics.get("cpu_pct", 0))
            ram = float(metrics.get("ram_pct", 0))
            if cpu > 85:
                a.anomalies.append(f"CPU tinggi: {cpu:.1f}%")
                a.severity = "HIGH" if a.severity not in ["CRITICAL"] else a.severity
            if ram > 90:
                a.anomalies.append(f"RAM kritis: {ram:.1f}%")

        # Analisis konteks telemetri & memori episodik dari runtime (Pilar 3)
        target_dev = str(obs.real_data.get("target_device") or "").strip()
        dev_risk = str(obs.real_data.get("device_risk_history") or "LOW").upper()
        exec_status = str(obs.real_data.get("execution_status") or "").upper()
        if target_dev and dev_risk in ("HIGH", "MEDIUM"):
            a.patterns.append(f"Device {target_dev} memiliki histori risiko {dev_risk} di Episodic Memory")
            if dev_risk == "HIGH" and a.severity in ("LOW", "UNKNOWN"):
                a.severity = "MEDIUM"
        if exec_status == "PENDING_VERIFICATION":
            a.key_findings.append(
                "Status insiden terkunci di PENDING_VERIFICATION sesuai Governance Rule #6 "
                "(menunggu Dual-Evidence: execution_evidence + post_remediation_evidence)"
            )
            if a.severity == "UNKNOWN":
                a.severity = "MEDIUM"
        elif obs.real_data.get("action_taken") and a.severity == "UNKNOWN":
            a.severity = "LOW"
            a.key_findings.append(f"Aksi telemetri {obs.real_data.get('action_taken')} dieksekusi ({exec_status or 'SUCCESS'})")

        return a

    # ─── PHASE 3: HYPOTHESIZE ─────────────────────────────────────────────────

    def _hypothesize(self, obs: ObservationLayer, analysis: AnalysisLayer) -> HypothesisLayer:
        """Formulasikan hipotesis berdasarkan observasi dan analisis."""
        h = HypothesisLayer()
        q = obs.raw_query.lower()

        # Pola keyword → hipotesis umum
        if "spooler" in q or "printer" in q:
            h.primary_hypothesis = "Print spooler crash akibat corrupted job atau driver incompatible"
            h.alternative_hypothesis = "Network share printer tidak dapat dijangkau (timeout)"
            h.confidence = 0.82
            h.supporting_evidence.append("Pola insiden spooler umumnya driver atau corrupted queue")
            if analysis.patterns:
                h.confidence = min(0.95, h.confidence + 0.08)
                h.supporting_evidence.extend(analysis.patterns)

        elif "dns" in q or "jaringan" in q or "network" in q:
            h.primary_hypothesis = "DNS cache stale atau routing mismatch akibat perubahan IP"
            h.alternative_hypothesis = "Firewall rule blocking port DNS (53/UDP)"
            h.confidence = 0.75
            h.supporting_evidence.append("DNS flush biasanya efektif untuk resolusi cepat")

        elif "cpu" in q or "ram" in q:
            h.primary_hypothesis = "Resource leak atau proses zombie yang mengonsumsi resource berlebihan"
            h.alternative_hypothesis = "Beban kerja puncak yang tidak proporsional dengan kapasitas"
            h.confidence = 0.70

        elif analysis.severity == "UNKNOWN":
            h.primary_hypothesis = "Tidak cukup data untuk formulasikan hipotesis yang kuat"
            h.knowledge_gaps.append(f"Tidak ada data spesifik untuk query: '{obs.raw_query}'")
            h.confidence = 0.35

        else:
            h.primary_hypothesis = "Kondisi normal atau gangguan ringan yang tidak kritis"
            h.confidence = 0.65

        # Tambah knowledge gaps jika data terbatas
        if not obs.data_sources:
            h.knowledge_gaps.append("Data real-time tidak tersedia — gunakan pengetahuan tersimpan")

        return h

    # ─── PHASE 4: VALIDATE ────────────────────────────────────────────────────

    def _validate(
        self,
        analysis: AnalysisLayer,
        hypothesis: HypothesisLayer,
        obs: Optional[ObservationLayer] = None,
    ) -> ValidateLayer:
        """Validasi konsistensi hipotesis dengan data dan Governance Rule #6."""
        v = ValidateLayer()

        if hypothesis.confidence >= 0.80 and hypothesis.supporting_evidence:
            v.is_validated = True
            v.validation_notes = "Hipotesis konsisten dengan data observasi"
        elif hypothesis.confidence >= 0.55:
            v.is_validated = True
            v.validation_notes = "Hipotesis plausible tapi butuh verifikasi tambahan"
            if hypothesis.knowledge_gaps:
                v.validation_notes += f" — Gap: {hypothesis.knowledge_gaps[0]}"
        else:
            v.is_validated = False
            v.validation_notes = "Data tidak cukup — diperlukan investigasi manual"
            v.requires_human = True

        # Governance Rule #6 (Dual-Evidence Binding Requirement) validation
        real_data = obs.real_data if obs else {}
        exec_status = str(real_data.get("execution_status") or "").upper()
        if exec_status in ("PENDING_VERIFICATION", "AWAITING_APPROVAL"):
            v.requires_human = True
            v.validation_notes += (
                " | Rule #6 Gate: Belum dinyatakan RESOLVED sampai execution_evidence "
                "dan post_remediation_evidence (T_post >= T_exec) terverifikasi."
            )

        # Rekomendasikan aksi berdasarkan severity
        severity_actions = {
            "CRITICAL": "Eskalasi segera ke L2/L3 dan aktifkan incident response protocol",
            "HIGH":     "Eksekusi SOP terkait dan monitor resolusi dalam 15 menit",
            "MEDIUM":   "Jadwalkan investigasi dalam 1 jam dan pantau perkembangan",
            "LOW":      "Catat dan monitor, tidak perlu tindakan segera",
            "UNKNOWN":  "Kumpulkan data lebih banyak sebelum mengambil tindakan",
        }
        v.recommended_action = severity_actions.get(analysis.severity, "Monitor situasi")

        return v

    # ─── PHASE 5: COMPOSE RESPONSE ────────────────────────────────────────────

    def _compose_response(
        self,
        base_response: str,
        obs: ObservationLayer,
        analysis: AnalysisLayer,
        hypo: HypothesisLayer,
        validate: ValidateLayer,
        show_reasoning: bool = False,
    ) -> str:
        """
        Compose respons final yang:
        1. Berdasarkan data real (bukan template statis)
        2. Tidak monoton (variasi frasa dari pool acak)
        3. Menyertakan confidence jika relevan
        4. Memberikan rekomendasi konkret
        """
        # Pilih opener berdasarkan severity
        if analysis.severity in ["CRITICAL", "HIGH"]:
            opener = _pick(_OPENER_CRITICAL if analysis.severity == "CRITICAL" else _OPENER_WARNING)
        elif analysis.severity == "UNKNOWN" and hypo.knowledge_gaps:
            opener = _pick(_OPENER_UNKNOWN)
        else:
            opener = _pick(_OPENER_OK)

        parts = []

        # Sentinel emojis that indicate a real handler already provided a structured answer.
        # Expanding this list prevents CoT from prefixing real responses with openers.
        _HANDLER_EMOJIS = (
            "✅", "🔴", "⚠️", "🚨", "📊", "📋", "🌐", "⚡", "💾",
            "🖨️", "🔔", "🤖", "🛡️", "🧪", "📡", "🔧", "🚀", "⚙️",
            "🔑", "🗂️", "💡", "🧠", "🔍", "📈", "📉", "🔗", "🌡️",
        )
        # Only prepend opener when:
        # - base_response doesn't already start with a handler emoji, AND
        # - It's not an UNKNOWN severity with a substantial existing answer
        #   (UNKNOWN means CoT found no data, but handler may have already answered)
        _response_has_real_content = len(base_response) >= 80
        _starts_with_handler_emoji = base_response and any(base_response.startswith(e) for e in _HANDLER_EMOJIS)
        _should_prepend_opener = (
            base_response and
            not _starts_with_handler_emoji and
            not (analysis.severity == "UNKNOWN" and _response_has_real_content)
        )
        if _should_prepend_opener:
            parts.append(opener + "\n")

        # Base response (dari handler yang sudah ada)
        parts.append(base_response)

        # Tambah chain-of-thought insights jika ada anomali atau pola
        cot_insights = []

        if analysis.anomalies and show_reasoning:
            cot_insights.append(f"\n📊 Analisis AI:\n" + "\n".join(f"  • {a}" for a in analysis.anomalies[:2]))

        if analysis.patterns:
            cot_insights.append(f"\n🔍 Pola Terdeteksi:\n" + "\n".join(f"  • {p}" for p in analysis.patterns[:2]))

        if hypo.knowledge_gaps and analysis.severity == "UNKNOWN" and not _response_has_real_content:
            cot_insights.append(f"\n❓ Data Tidak Tersedia:\n" + "\n".join(f"  • {g}" for g in hypo.knowledge_gaps[:2]))
            cot_insights.append(f"\nMau saya coba cara lain untuk mendapatkan informasi ini?")

        if cot_insights:
            parts.extend(cot_insights)

        # Confidence statement (hanya jika tidak terlalu obvious)
        if 0.40 <= hypo.confidence <= 0.80 and analysis.severity not in ["UNKNOWN"]:
            conf_stmt = _confidence_phrase(hypo.confidence)
            parts.append(f"\n\n💭 {conf_stmt}")

        # Recommended action (hanya jika ada sesuatu yang perlu dilakukan)
        if validate.recommended_action and analysis.severity in ["HIGH", "CRITICAL", "MEDIUM"]:
            closer_template = _pick(_CLOSER_RECOMMEND)
            parts.append(closer_template.format(validate.recommended_action))

        # Closer (random, kadang kosong untuk variasi)
        closer = _pick(_CLOSER_OK)
        if closer:
            parts.append(f"\n{closer}")

        return "".join(parts)
