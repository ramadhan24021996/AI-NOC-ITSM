"""
Phase 2 GraphRAG, Blast Radius, Evidence Readiness (Rule #6), NATS Stream & Postmortem Draft Tools Mixin.
"""
from __future__ import annotations

import logging
import urllib.parse
from typing import Any, List

logger = logging.getLogger("jarvis.agentic.dispatcher")


class AgenticPhase2ToolsMixin:
    """GraphRAG & AIOps Governance tool executors for AgenticDispatcher."""

    @staticmethod
    def _clean_incident_id(raw_id: Any) -> str:
        s = str(raw_id or "").strip()
        if s.upper().startswith("INC-"):
            s = s[4:]
        return s.lstrip("#").strip()

    def _tool_graph_rag_diagnose(self, args, query, ctx, rt, action_context):
        action_context.action_taken = "GRAPH_RAG_DIAGNOSE"
        q = str(args.get("query") or query or "").strip()
        target = str(args.get("target_asset") or ctx.get("last_device") or "").strip()
        try:
            from jarvis.knowledge.graph_rag_engine import GraphRAGEngine
            result = GraphRAGEngine(noc_bridge=rt.noc_bridge).diagnose(query=q, target_asset=target)
            action_context.execution_status = "SUCCESS" if (result.graph_available or result.rag_available) else "PARTIAL"
            return result.format_summary(max_docs=3), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] graph_rag_diagnose error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menjalankan analisis GraphRAG: {e}", action_context

    def _tool_simulate_blast_radius(self, args, ctx, rt, action_context):
        action_context.action_taken = "SIMULATE_BLAST_RADIUS"
        target = str(args.get("target_asset") or ctx.get("last_device") or "").strip()
        proposed_action = str(args.get("proposed_action") or "").strip()
        inc_id = self._clean_incident_id(args.get("incident_id") or ctx.get("last_incident") or "")

        lines: List[str] = []
        try:
            from jarvis.knowledge.graph_rag_engine import GraphRAGEngine
            topo = GraphRAGEngine(noc_bridge=rt.noc_bridge).fetch_topology_impact(target_asset=target, query=proposed_action)
            act_note = f" untuk aksi {proposed_action}" if proposed_action else ""
            lines.append(f"Simulasi Blast Radius pada {target or 'sistem'}{act_note}:")

            if topo.graph_available and topo.matched_nodes:
                down, up = topo.downstream_blast_radius, topo.upstream_dependencies
                risk = "TINGGI" if len(down) >= 4 else ("SEDANG" if len(down) >= 1 else "RENDAH")
                lines.append(f"Tingkat Risiko Dampak: {risk} ({len(down)} aset downstream terdampak, {len(up)} provider upstream).")
                if down:
                    lines.append(f"Aset terdampak langsung (2-hop): {', '.join(down[:6])}.")
                if up:
                    lines.append(f"Dependensi upstream: {', '.join(up[:4])}.")
            elif topo.graph_available:
                lines.append(
                    f"Aset '{target}' belum memiliki edge dependensi eksplisit di Knowledge Graph "
                    f"({topo.total_graph_nodes} node total); risiko propagasi lokal."
                )
            else:
                lines.append("Knowledge Graph sedang tidak dapat diakses untuk kalkulasi blast radius.")

            if inc_id:
                cf_resp = rt.noc_bridge._get(f"/api/incidents/{urllib.parse.quote(inc_id)}/counterfactual")
                if cf_resp and getattr(cf_resp, "success", False) and isinstance(cf_resp.data, dict):
                    cf = cf_resp.data
                    matrix = cf.get("matrix")
                    if isinstance(matrix, list) and matrix:
                        ranked = sorted([m for m in matrix if isinstance(m, dict)], key=lambda m: float(m.get("score") or 0), reverse=True)
                        if ranked:
                            best = ranked[0]
                            hitl_txt = "Wajib HITL Approval" if cf.get("force_hitl") else "Dapat Auto-Execute"
                            lines.append(
                                f"Simulasi Counterfactual Insiden #{inc_id}: opsi terbaik {best.get('action')} "
                                f"(recovery {best.get('recovery_score')}%, blast_radius {best.get('blast_radius')}, "
                                f"rollback_risk {best.get('rollback_risk')}, {hitl_txt})."
                            )
                    else:
                        summary = cf.get("summary") or cf.get("recommendation") or cf.get("projected_outcome") or ""
                        if summary:
                            lines.append(f"Simulasi Counterfactual Insiden #{inc_id}: {str(summary)[:220]}.")

            lines.append("Pengingat Rule #6: eksekusi remediasi tetap memerlukan bukti eksekusi dan telemetri verifikasi pasca-tindakan.")
            action_context.execution_status = "SUCCESS"
            return "\n".join(lines), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] simulate_blast_radius error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menjalankan simulasi blast radius: {e}", action_context

    def _tool_inspect_evidence_readiness(self, args, ctx, rt, action_context):
        action_context.action_taken = "INSPECT_EVIDENCE_READINESS"
        inc_id = self._clean_incident_id(args.get("incident_id") or "")
        try:
            path = f"/api/evidence_explorer/{urllib.parse.quote(inc_id)}" if inc_id else "/api/evidence_explorer"
            resp = rt.noc_bridge._get(path)
            if not (resp and getattr(resp, "success", False) and isinstance(resp.data, dict)):
                action_context.execution_status = "PARTIAL"
                return (
                    f"Data Evidence Explorer untuk {'insiden #' + inc_id if inc_id else 'sistem'} "
                    f"tidak ditemukan atau belum tersedia."
                ), action_context

            d = resp.data
            if inc_id:
                inc = d.get("incident") or {}
                ev_list = d.get("evidences") or d.get("timeline") or []
                rule6 = d.get("rule6") if isinstance(d.get("rule6"), dict) else None
                gates = d.get("verification_gates") or d.get("gates") or {}
                st = inc.get("raw_status") or inc.get("status") or d.get("status") or "UNKNOWN"
                dev = inc.get("device_name") or inc.get("pc_name") or "UNKNOWN"
                if rule6 is not None:
                    has_exec, has_post = bool(rule6.get("exec_at")), bool(rule6.get("post_at"))
                    rule6_ok = bool(rule6.get("bound")) and not bool(rule6.get("asset_mismatch"))
                else:
                    has_exec = bool(gates.get("execution_evidence")) if isinstance(gates, dict) else False
                    has_post = bool(gates.get("post_remediation_evidence")) if isinstance(gates, dict) else False
                    rule6_ok = has_exec and has_post
                action_context.execution_status = "SUCCESS"
                return (
                    f"Evidence Explorer Insiden #{inc_id} ({dev}): status tiket {st}, tercatat {len(ev_list)} jejak bukti. "
                    f"Kepatuhan Rule #6 Dual-Evidence: execution_evidence={'ADA' if has_exec else 'BELUM ADA'}, "
                    f"post_remediation_evidence={'ADA' if has_post else 'BELUM ADA'} "
                    f"({'SIAP RESOLVED' if rule6_ok else 'TERKUNCI PENDING_VERIFICATION hingga kedua bukti terpenuhi'})."
                ), action_context

            rdy, stats = d.get("readiness") or {}, d.get("stats") or {}
            action_context.execution_status = "SUCCESS"
            return (
                f"Status Evidence Explorer Global: AI Readiness {rdy.get('status', 'UNKNOWN')} ({rdy.get('reason', '—')}). "
                f"Bukti tervalidasi {stats.get('validated_pct', '—')}, konflik bukti: {rdy.get('conflicts', 0)}, bukti kurang: {rdy.get('missing', 0)}."
            ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] inspect_evidence_readiness error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal memeriksa Evidence Explorer: {e}", action_context

    def _tool_query_nats_stream_health(self, args, rt, action_context):
        action_context.action_taken = "QUERY_NATS_STREAM_HEALTH"
        filt = str(args.get("filter_subject") or "").strip().lower()
        try:
            resp = rt.noc_bridge._get("/api/nats_subjects")
            if not (resp and getattr(resp, "success", False) and isinstance(resp.data, dict)):
                action_context.execution_status = "PARTIAL"
                return "Data telemetri NATS Subjects sedang tidak tersedia.", action_context
            d = resp.data
            streams, subjects = d.get("streams") or [], d.get("subjects") or []
            if filt:
                subjects = [s for s in subjects if filt in str(s.get("subject", "")).lower() or filt in str(s.get("stream", "")).lower()]
            total_msgs = sum(int(s.get("messages") or s.get("msg_count") or 0) for s in subjects if isinstance(s, dict))
            top_subjs = [str(s.get("subject", "")) for s in subjects[:4] if isinstance(s, dict) and s.get("subject")]
            rtt = d.get("rtt_ms")
            rtt_txt = f"{rtt} ms" if rtt is not None else "—"
            filt_txt = f" (filter '{filt}')" if filt else ""
            action_context.execution_status = "SUCCESS"
            return (
                f"Status NATS JetStream Broker: {d.get('nats_status', 'UNKNOWN')} (RTT {rtt_txt}). "
                f"Tersedia {len(streams)} JetStream stream dan {len(subjects)} subject aktif{filt_txt} "
                f"dengan total {total_msgs:,} pesan. Subject utama: {', '.join(top_subjs) if top_subjs else 'tidak ada yang cocok'}."
            ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] query_nats_stream_health error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal memeriksa kesehatan NATS JetStream: {e}", action_context

    def _tool_generate_postmortem_draft(self, args, ctx, rt, action_context):
        action_context.action_taken = "GENERATE_POSTMORTEM_DRAFT"
        inc_id = self._clean_incident_id(args.get("incident_id") or ctx.get("last_incident") or "")
        if not inc_id:
            action_context.execution_status = "PARTIAL"
            return "Sebutkan ID insiden yang ingin dibuatkan draf Post-Mortem, misalnya insiden 12.", action_context
        try:
            pm_resp = rt.noc_bridge._get(f"/api/incidents/{urllib.parse.quote(inc_id)}/post_mortem")
            ev_resp = rt.noc_bridge._get(f"/api/evidence_explorer/{urllib.parse.quote(inc_id)}")
            pm = pm_resp.data if (pm_resp and getattr(pm_resp, "success", False) and isinstance(pm_resp.data, dict)) else {}
            ev = ev_resp.data if (ev_resp and getattr(ev_resp, "success", False) and isinstance(ev_resp.data, dict)) else {}
            if not pm and not ev:
                action_context.execution_status = "PARTIAL"
                return f"Data insiden #{inc_id} tidak ditemukan untuk pembuatan draf Post-Mortem.", action_context

            inc = ev.get("incident") or pm.get("incident") or {}
            rule6 = ev.get("rule6") if isinstance(ev.get("rule6"), dict) else None
            device = inc.get("device_name") or inc.get("pc_name") or pm.get("device_name") or "UNKNOWN"
            status = inc.get("raw_status") or inc.get("status") or pm.get("status") or "OPEN"
            root_cause = pm.get("root_cause") or pm.get("analysis") or inc.get("analysis") or inc.get("evidence") or "Belum ada analisis RCA final"
            actions = pm.get("remediation_steps") or pm.get("actions_taken") or pm.get("steps") or []
            if not actions and isinstance(pm.get("markdown_report"), str):
                for line in pm["markdown_report"].splitlines():
                    if "Action Executed:" in line:
                        actions = [line.split("Action Executed:", 1)[1].replace("**", "").strip()]
                        break
            actions_txt = "; ".join(str(a) for a in actions[:3]) if isinstance(actions, list) and actions else str(actions or "Belum tercatat")
            is_verified_closed = (
                str(status).upper() in ("RESOLVED", "CLOSED") and bool(rule6.get("bound")) and not bool(rule6.get("asset_mismatch"))
                if rule6 is not None else str(status).upper() in ("RESOLVED", "CLOSED")
            )
            verif_note = (
                "Status terverifikasi RESOLVED/CLOSED dengan dual-evidence sah (layak dipromosikan ke RAG Knowledge Base)."
                if is_verified_closed
                else "PERINGATAN Rule #6: Insiden belum berstatus RESOLVED dengan dual-evidence lengkap, sehingga draf ini masih berstatus DRAFT dan belum boleh diklaim selesai."
            )
            action_context.execution_status = "SUCCESS"
            return (
                f"Draf Post-Mortem Insiden #{inc_id} ({device} | Status: {status}):\n"
                f"1. Akar Masalah (RCA): {str(root_cause)[:240]}\n"
                f"2. Langkah Remediasi: {actions_txt[:220]}\n"
                f"3. Status Verifikasi: {verif_note}"
            ), action_context
        except Exception as e:
            logger.warning("[AgenticDispatcher] generate_postmortem_draft error: %s", e)
            action_context.execution_status = "FAILED"
            return f"Gagal menyusun draf Post-Mortem insiden #{inc_id}: {e}", action_context
