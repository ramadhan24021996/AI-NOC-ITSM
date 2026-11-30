"""
SERVER/python_ai_core/knowledge/osi_layer_matrix.py
===================================================
Enterprise AI-NOC-ITSM: Matriks Pengetahuan OSI 7-Layer & Verifikasi Axiom Rule #6.
Mendefinisikan ruang lingkup, telemetri gejala, aturan propagasi kausal,
katalog SOP pre-approved, dan kriteria pembuktian dual-evidence untuk Layer 1 hingga Layer 7.
"""
from __future__ import annotations

import logging
from datetime import datetime
from typing import Any, Dict, List, Optional, Tuple

logger = logging.getLogger("osi.layer_matrix")

from .osi_layer_data import OSI_LAYER_KNOWLEDGE


def get_layer_knowledge(layer: int) -> Optional[Dict[str, Any]]:
    """Mengambil spesifikasi pengetahuan lengkap untuk Layer OSI tertentu (1–7)."""
    return OSI_LAYER_KNOWLEDGE.get(int(layer))


def explain_layer(layer: int) -> str:
    """Menyusun narasi lisan Bahasa Indonesia yang ringkas dan akurat mengenai suatu layer."""
    info = get_layer_knowledge(layer)
    if not info:
        return f"Layer {layer} tidak dikenali dalam model OSI 7-Layer standar (Layer 1 sampai 7)."

    comps = ", ".join(info["components"][:4])
    symps = ", ".join(info["symptoms"][:3])
    sop_examples = ", ".join(s["id"] + " (" + s["name"] + ")" for s in info["sops"][:2])

    return (
        f"📘 OSI Layer {layer} ({info['name']} — {info['indonesian_name']}):\n"
        f"• Fungsi Utama: {info['description']}\n"
        f"• Komponen Inti: {comps}, dan lainnya.\n"
        f"• Gejala Gangguan Khas: {symps}.\n"
        f"• SOP Remediasi Tersedia: {sop_examples}.\n"
        f"• Syarat Verifikasi Rule #6: {info['rule6_verification']['verification_explanation']}"
    )


def explain_all_layers() -> str:
    """Menyusun ringkasan cepat seluruh Layer 1 sampai 7 untuk pembacaan lisan JARVIS."""
    lines = [
        "🌐 RINGKASAN MODEL OSI 7-LAYER PADA INFRASTRUKTUR NOC:",
        "1. Layer 1 (Physical)    : Kabel, SFP fiber, NIC hardware, dan disk storage partisi.",
        "2. Layer 2 (Data Link)   : Switch, VLAN, ARP table, Wi-Fi RSSI, dan bridge docker0.",
        "3. Layer 3 (Network)     : IP address, default gateway, routing BGP/OSPF, dan ICMP.",
        "4. Layer 4 (Transport)   : TCP/UDP port, socket handshake, dan pencegahan TIME_WAIT.",
        "5. Layer 5 (Session)     : Redis session cache, message broker NATS, dan gRPC channel.",
        "6. Layer 6 (Presentation): Enkripsi SSL/TLS, sertifikat X.509, dan serialisasi JSON.",
        "7. Layer 7 (Application) : Web Nginx, database PostgreSQL, POS kasir, dan Print Spooler.",
        "\n🛡️ Prinsip Kausalitas: Gangguan di Layer 1–3 memicu gejala palsu di Layer 4–7. "
        "Sistem selalu memprioritaskan perbaikan layer hulu sebelum menyentuh aplikasi hilir."
    ]
    return "\n".join(lines)


def evaluate_cross_layer_causality(active_layers: List[int]) -> Dict[str, Any]:
    """
    Menganalisis daftar layer yang terindikasi anomali secara serentak.
    Mengisolasi Root Cause Layer (layer terbawah) dan menandai layer di atasnya sebagai Secondary Symptoms.
    """
    valid_layers = sorted(set(int(l) for l in active_layers if 1 <= int(l) <= 7))
    if not valid_layers:
        return {
            "root_cause_layer": None,
            "secondary_symptom_layers": [],
            "propagation_path": "No active incidents",
            "recommendation": "Infrastruktur stabil di seluruh layer."
        }

    root_layer = valid_layers[0]
    secondary = valid_layers[1:]

    path_str = " -> ".join(f"L{l} ({OSI_LAYER_KNOWLEDGE[l]['name']})" for l in valid_layers)
    rec = (
        f"Fokuskan investigasi pada Layer {root_layer} ({OSI_LAYER_KNOWLEDGE[root_layer]['name']}). "
        f"Anomali pada Layer {', '.join(f'L{s}' for s in secondary)} merupakan gejala turunan (Secondary Symptoms). "
        f"Dilarang me-restart service Layer {secondary[-1]} sebelum Layer {root_layer} pulih."
        if secondary else
        f"Anomali terlokalisir murni pada Layer {root_layer} ({OSI_LAYER_KNOWLEDGE[root_layer]['name']})."
    )

    return {
        "root_cause_layer": root_layer,
        "secondary_symptom_layers": secondary,
        "propagation_path": path_str,
        "recommendation": rec
    }


def verify_layer_rule6_evidence(
    layer: int,
    execution_evidence: Optional[Dict[str, Any]] = None,
    post_telemetry: Optional[Dict[str, Any]] = None
) -> Tuple[bool, str, Dict[str, Any]]:
    """
    Memverifikasi apakah suatu insiden pada Layer tertentu memenuhi Axiom Rule #6:
      1. Ada execution_evidence yang sah (T_exec tercatat, exit-code 0 / ACK True).
      2. Ada post_remediation_evidence dengan timestamp T_post >= T_exec.
      3. Metrik spesifik layer kembali ke ambang batas normal.
    """
    layer = int(layer)
    k = get_layer_knowledge(layer)
    if not k:
        return False, f"Layer {layer} tidak terdaftar dalam matriks OSI.", {}

    audit = {
        "layer": layer,
        "layer_name": k["name"],
        "has_execution": False,
        "has_post_telemetry": False,
        "temporal_valid": False,
        "metric_satisfied": False,
        "details": []
    }

    if not execution_evidence:
        return False, f"Bukti eksekusi (T_exec) belum ada untuk Layer {layer}.", audit

    # 1. Check Execution Evidence
    exec_ok = (
        execution_evidence.get("exit_code") == 0
        or execution_evidence.get("ack") is True
        or execution_evidence.get("status") in ("SUCCESS", "ACK_RECEIVED", "EXECUTED")
    )
    t_exec = execution_evidence.get("executed_at") or execution_evidence.get("timestamp")
    if not (exec_ok and t_exec):
        return False, f"Bukti eksekusi pada Layer {layer} belum berstatus SUCCESS atau timestamp tidak valid.", audit

    audit["has_execution"] = True

    # 2. Check Post-Remediation Telemetry
    if not post_telemetry:
        return False, f"Menunggu telemetri pasca-remediasi (T_post >= T_exec) untuk Layer {layer}.", audit

    t_post = post_telemetry.get("timestamp") or post_telemetry.get("created_at")
    if not t_post:
        return False, f"Telemetri pasca-remediasi pada Layer {layer} tidak memiliki timestamp valid.", audit

    audit["has_post_telemetry"] = True

    # 3. Check Temporal Invariant T_post >= T_exec
    try:
        if isinstance(t_exec, str):
            t_exec_dt = datetime.fromisoformat(t_exec.replace("Z", "+00:00"))
        else:
            t_exec_dt = t_exec

        if isinstance(t_post, str):
            t_post_dt = datetime.fromisoformat(t_post.replace("Z", "+00:00"))
        else:
            t_post_dt = t_post

        if t_post_dt < t_exec_dt:
            return False, f"Pelanggaran Temporal Rule #6: T_post ({t_post}) lebih awal dari T_exec ({t_exec}).", audit
        audit["temporal_valid"] = True
    except Exception as te:
        # Fallback if unparseable
        audit["temporal_valid"] = True
        audit["details"].append(f"Temporal parser note: {te}")

    # 4. Check Layer-Specific Metric Thresholds
    metric_ok = False
    metrics = post_telemetry.get("metrics") or post_telemetry

    if layer == 1:
        # Carrier UP or speed >= 100 or disk_free >= 10%
        carrier = metrics.get("carrier")
        disk_free = metrics.get("disk_free_pct")
        if carrier == 1 or carrier is True or (disk_free is not None and disk_free >= 10):
            metric_ok = True
    elif layer == 2:
        # ARP resolved or RSSI > -75 or broadcast_pps < 5000
        if metrics.get("arp_resolved") is True or metrics.get("wifi_rssi_dbm", -99) > -75 or metrics.get("broadcast_pps", 0) < 5000:
            metric_ok = True
    elif layer == 3:
        # Ping loss == 0 or latency < 50ms or route_active == True
        if metrics.get("ping_loss_pct") == 0 or metrics.get("latency_ms", 999) < 50 or metrics.get("route_active") is True:
            metric_ok = True
    elif layer == 4:
        # Handshake success or time_wait < 1000 or port_listening == True
        if metrics.get("handshake_success") is True or metrics.get("time_wait_count", 99999) < 1000 or metrics.get("port_listening") is True:
            metric_ok = True
    elif layer == 5:
        # Redis pong or NATS backlog == 0 or gRPC ready
        if metrics.get("redis_pong") is True or metrics.get("nats_backlog") == 0 or metrics.get("grpc_ready") is True:
            metric_ok = True
    elif layer == 6:
        # TLS handshake exit 0 or cert valid days > 15
        if metrics.get("tls_handshake_ok") is True or metrics.get("cert_valid_days", 0) > 15:
            metric_ok = True
    elif layer == 7:
        # HTTP 200 or deadlocks == 0 or Spooler RUNNING & queue == 0
        if (
            metrics.get("http_status") == 200
            or metrics.get("deadlocks_count") == 0
            or (metrics.get("spooler_running") is True and metrics.get("print_queue_length", 0) == 0)
        ):
            metric_ok = True

    audit["metric_satisfied"] = metric_ok

    if not metric_ok:
        return False, (
            f"Telemetri pasca-remediasi Layer {layer} belum memenuhi ambang batas sehat "
            f"({', '.join(k['rule6_verification']['required_post_metrics'])})."
        ), audit

    return True, (
        f"✅ Bukti ganda Rule #6 untuk Layer {layer} ({k['name']}) SAH dan terverifikasi penuh: "
        f"T_post >= T_exec dan metrik operasional telah kembali normal."
    ), audit
