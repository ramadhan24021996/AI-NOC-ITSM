/* modules/5_security_governance/evidence-render.js — Evidence readiness, collectors & forensic modal */
(function () {
  'use strict';
  if (window.Panels && window.Panels.evidence) {
    Object.assign(window.Panels.evidence, {
  renderReadiness(r) {
          const lvl = this._LEVEL_STYLE[r.level] || this._LEVEL_STYLE.none;
          const statusEl = document.getElementById('ev-readiness-status');
          if (statusEl) {
            statusEl.style.color = lvl.color;
            statusEl.innerHTML = `<i class="fa-solid ${lvl.icon}" style="margin-right:8px;"></i>${this._esc(r.status || 'NO EVIDENCE DATA')}`;
          }
          const card = document.getElementById('ev-readiness-card');
          if (card) card.style.borderLeftColor = lvl.color;
          setEl('ev-readiness-reason', r.reason || '—');
          setEl('ev-ready-quality', r.quality || '—');
          setEl('ev-ready-conf', r.confidence || '—');
          setEl('ev-ready-conflicts', r.conflicts !== undefined ? r.conflicts : '—');
          setEl('ev-ready-missing', r.missing !== undefined ? r.missing : '—');
        },

  renderStats(st) {
          setEl('gt-val-pct', st.validated_pct || '—');
          setEl('gt-conf-pct', st.conflict_pct || '—');
          setEl('gt-need-pct', st.need_more_pct || '—');
          setEl('gt-rej-pct', st.rejected_pct || '—');
          setEl('gt-stats-scope', st.scope_label || st.window || '24 Jam');
          const dist = Array.isArray(st.osi_distribution) ? st.osi_distribution : [];
          htmlEl('gt-osi-dist', dist.length
            ? dist.map(d => `<span class="tag tag-blue" style="font-size:11px;">${this._esc(d)}</span>`).join('')
            : '<span class="tag" style="border:1px solid var(--bd2); background:transparent;">Belum ada distribusi OSI insiden</span>');
          const p = st.pipeline || {};
          const map = {
            'ev-pipe-raw': p.raw, 'ev-pipe-normalized': p.normalized, 'ev-pipe-validated': p.validated,
            'ev-pipe-pass': p.pass, 'ev-pipe-conflict': p.conflict, 'ev-pipe-stale': p.stale,
            'ev-pipe-duplicate': p.duplicate, 'ev-pipe-needmore': p.need_more, 'ev-pipe-rejected': p.rejected
          };
          Object.keys(map).forEach(id => setEl(id, map[id] !== undefined ? map[id] : '—'));
        },

  renderCollectors(collectors) {
          if (!collectors.length) {
            htmlEl('tbody-collector-perf', '<tr><td colspan="4" style="text-align:center;color:var(--txt2)">Belum ada data collector</td></tr>');
            return;
          }
          htmlEl('tbody-collector-perf', collectors.map(c => {
            const tag = c.status === 'Healthy' ? 'tag-green' : c.status === 'Warning' ? 'tag-orange' : c.status === 'No Data' ? 'tag-gray' : 'tag-red';
            const rate = c.status === 'No Data' ? '—' : `${this._num(c.success_rate).toFixed(1)}%`;
            return `
              <tr title="${this._esc(c.detail)}">
                <td><b>${this._esc(c.name)}</b></td>
                <td><span class="tag ${tag}">${this._esc(c.status)}</span></td>
                <td><b style="color:var(--green2)">${rate}</b></td>
                <td><small style="color:var(--txt3)">${this._esc(c.last_seen)}</small></td>
              </tr>`;
          }).join(''));
        },

  filterByStatus(status) {
          this._activeStatusFilter = status || 'ALL';
          const sel = document.getElementById('ev-filter-status');
          if (sel && sel.value !== this._activeStatusFilter) sel.value = this._activeStatusFilter;
          this.renderLogs((this._lastPayload && this._lastPayload.logs) || []);
        },

  filterByQuery(query) {
          this._activeQueryFilter = String(query || '').trim().toLowerCase();
          this.renderLogs((this._lastPayload && this._lastPayload.logs) || []);
        },

  exportBundle() {
          const detailCard = document.getElementById('card-evidence-detail');
          const detailVisible = detailCard && detailCard.style.display !== 'none';
          const bundle = (detailVisible && this._lastDetail) ? this._lastDetail : this._lastPayload;
          const n = this._notify();
          if (!bundle) {
            if (n && n.toast) n.toast('⚠️ Export Evidence', 'Belum ada data bukti untuk diekspor.', 'warn', 3000);
            return;
          }
          const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: 'application/json' });
          const url = URL.createObjectURL(blob);
          const a = document.createElement('a');
          const incTag = (detailVisible && this._lastDetail && this._lastDetail.incident && this._lastDetail.incident.incident_id)
            ? `inc_${String(this._lastDetail.incident.incident_id).replace(/[^A-Za-z0-9_-]/g, '_')}` : 'all';
          a.href = url;
          a.download = `evidence_audit_bundle_${incTag}_${Date.now()}.json`;
          document.body.appendChild(a);
          a.click();
          document.body.removeChild(a);
          URL.revokeObjectURL(url);
          if (n && n.toast) n.toast('✅ Evidence Bundle Exported', `Paket bukti forensik (${this._esc(incTag)}) berhasil diunduh.`, 'ok', 3500);
        },

  renderLogs(logs) {
          const filtered = (logs || []).filter(l => {
            if (this._activeStatusFilter && this._activeStatusFilter !== 'ALL' && l.status !== this._activeStatusFilter) {
              return false;
            }
            if (this._activeQueryFilter) {
              const hay = `${l.trace_id || ''} ${l.incident_id || ''} ${l.source || ''} ${l.host || ''} ${l.status || ''} ${l.decision_reason || ''}`.toLowerCase();
              if (!hay.includes(this._activeQueryFilter)) return false;
            }
            return true;
          });
          if (!filtered.length) {
            htmlEl('tbody-evidence-explorer', '<tr><td colspan="8" style="text-align:center;color:var(--txt2)">Belum ada jejak bukti yang cocok dengan filter</td></tr>');
            return;
          }
          htmlEl('tbody-evidence-explorer', filtered.map(l => {
            const safeInc = this._esc(String(l.incident_id || '').replace(/\\/g, '\\\\').replace(/'/g, "\\'"));
            const clickable = l.incident_id ? `style="cursor:pointer" onclick="Panels.evidence.showDetail('${safeInc}')"` : '';
            const qVal = Math.min(100, Math.max(0, this._num(l.quality)));
            const cVal = Math.min(100, Math.max(0, this._num(l.confidence)));
            return `
              <tr ${clickable}>
                <td><code style="font-size:11px;color:var(--purple2)">${this._esc(l.trace_id)}</code></td>
                <td><span class="tag tag-blue">${this._esc(l.source)}</span></td>
                <td><b>${this._esc(l.host)}</b></td>
                <td><span class="tag ${this._STATUS_TAG[l.status] || 'tag-gray'}">${this._esc(l.status)}</span></td>
                <td style="max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${this._esc(l.decision_reason)}">${this._esc(l.decision_reason)}</td>
                <td><b style="color:var(--green2)">${qVal.toFixed(0)}%</b></td>
                <td><b style="color:var(--blue2)">${cVal.toFixed(0)}%</b></td>
                <td><small style="color:var(--txt3)">${this._esc(l.age)}</small></td>
              </tr>`;
          }).join(''));
        },

  async showDetail(incidentId) {
          this._activeDetailIncidentId = incidentId;
          const card = document.getElementById('card-evidence-detail');
          const tl = document.getElementById('evidence-timeline-container');
          const tb = document.getElementById('evidence-audit-detail-tbody');
          if (!card || !tl || !tb) return;
          card.style.display = 'block';
          tl.innerHTML = '<div style="color:var(--txt2)"><i class="fa-solid fa-spinner fa-spin"></i> Memuat timeline...</div>';
          tb.innerHTML = '';
          try {
            const resp = await this._request('/api/evidence_explorer/' + encodeURIComponent(incidentId));
            const res = resp.data;
            if (!resp.ok || !res || res.status !== 'success') {
              throw new Error((res && (res.message || res.error)) || resp.message || 'Detail tidak tersedia');
            }
            this._lastDetail = res;
            const timeline = Array.isArray(res.timeline) ? res.timeline : [];
            tl.innerHTML = timeline.length ? timeline.map(t => {
              const isExec = /EXECUTION_EVIDENCE|AUTO_MITIGATE|ACTION_EXECUTED/.test(t.type || '');
              const isPost = /POST_REMEDIATION_EVIDENCE|VERIFICATION_SUCCESS|VERIFICATION_PASSED/.test(t.type || '');
              const color = isPost ? 'var(--green)' : isExec ? 'var(--blue)' : 'var(--purple)';
              return `
                <div style="position:relative;">
                  <span style="position:absolute;left:-27px;top:3px;width:12px;height:12px;border-radius:50%;background:${color};"></span>
                  <div style="font-size:11px;color:var(--txt3)">${this._esc(this._fmtDate(t.at))} · ${this._esc(t.source)}</div>
                  <div style="font-weight:600;color:${color}">${this._esc(t.type)}</div>
                  <div style="font-size:12px;color:var(--txt2);word-break:break-word">${this._esc(t.summary)}</div>
                </div>`;
            }).join('') : '<div style="color:var(--txt2)">Belum ada event pada timeline insiden ini.</div>';

            const inc = res.incident || {};
            const state = res.state || {};
            const r6 = res.rule6 || {};
            const r6ok = Boolean(r6.bound && !r6.asset_mismatch);
            const rawConf = inc.confidence !== undefined && inc.confidence !== null ? this._num(inc.confidence) : null;
            const confStr = rawConf !== null ? `${Math.min(100, Math.max(0, rawConf <= 1 && rawConf > 0 ? rawConf * 100 : rawConf)).toFixed(0)}%` : '—';
            const rows = [
              ['Incident', `#${inc.incident_id || incidentId} · ${inc.device_name || r6.target_asset || '—'}`],
              ['Flag / Layer', `${inc.flag || '—'} · L${inc.layer || '?'}`],
              ['Confidence', confStr],
              ['State (incident_states)', state.status || inc.raw_status || '—'],
              ['Verification Time', this._fmtDate(inc.verification_time)],
              ['T_exec (execution_evidence)', this._fmtDate(r6.exec_at)],
              ['T_post (post_remediation_evidence)', this._fmtDate(r6.post_at)],
              ['HITL Approvals', res.approvals !== undefined ? res.approvals : 0],
              ['Audit Hash (SHA-256)', res.audit_hash ? `${res.audit_hash.slice(0, 24)}…` : '—'],
              ['Evidence', inc.evidence || '—']
            ];
            tb.innerHTML = rows.map(([k, v]) => `<tr><td style="color:var(--txt3);padding:4px 8px;white-space:nowrap">${this._esc(k)}</td><td style="padding:4px 8px;word-break:break-word">${this._esc(v)}</td></tr>`).join('') +
              `<tr><td style="color:var(--txt3);padding:4px 8px">Governance Rule #6</td><td style="padding:4px 8px"><span class="tag ${r6ok ? 'tag-green' : 'tag-red'}">${r6ok ? 'SATISFIED' : 'NOT SATISFIED'}</span> <small>${this._esc(r6.verdict || '')}</small></td></tr>`;
            card.scrollIntoView({ behavior: 'smooth', block: 'start' });
          } catch (e) {
            tl.innerHTML = `<div style="color:var(--red)">Gagal memuat detail: ${this._esc(e.message)}</div>`;
            const n = this._notify();
            if (n && n.toast) n.toast('❌ Evidence Detail', this._esc(e.message), 'crit', 4000);
          }
        },

  drawGraph(graphData) {
          const container = document.getElementById('evidence-network-map');
          if (!container) return;
          if (this._network) { this._network.destroy(); this._network = null; }

          const rawNodes = (graphData && Array.isArray(graphData.nodes)) ? graphData.nodes : [];
          const rawEdges = (graphData && Array.isArray(graphData.edges)) ? graphData.edges : [];

          if (rawNodes.length === 0) {
            container.innerHTML = '<div style="display:flex;height:100%;align-items:center;justify-content:center;color:var(--txt2);font-weight:600;"><i class="fa-solid fa-circle-info" style="margin-right:8px"></i> Belum ada relasi bukti</div>';
            return;
          }

          if (typeof vis === 'undefined') {
            container.innerHTML = '<div style="display:flex;height:100%;align-items:center;justify-content:center;color:var(--txt2);font-weight:600;"><i class="fa-solid fa-triangle-exclamation" style="margin-right:8px"></i> Library visualisasi (vis-network) tidak tersedia</div>';
            return;
          }
          container.innerHTML = '';

          const nodes = new vis.DataSet(rawNodes);
          const edges = new vis.DataSet(rawEdges.map(e => ({ ...e, font: { size: 10, align: 'middle', color: '#94a3b8' } })));
          const options = {
            layout: { hierarchical: { direction: 'UD', sortMethod: 'directed', nodeSpacing: 150, levelSeparation: 100 } },
            physics: false,
            interaction: { zoomView: true, dragView: true }
          };
          this._network = new vis.Network(container, { nodes, edges }, options);
          this._network.on('selectNode', (params) => {
            const node = params.nodes.length ? nodes.get(params.nodes[0]) : null;
            if (node && node.incident_id) this.showDetail(node.incident_id);
          });
        }
    });
  }
})();
