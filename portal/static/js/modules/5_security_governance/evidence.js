/* modules/5_security_governance/evidence.js
 * Atomic Design — 3. Modules Layer (5_security_governance / evidence)
 * Contract: Consumes window.UI.{Atoms,Molecules,Organisms} & window.Services.{Data,WS,ApiInterceptor,JarvisAutoMic,JarvisDuplex}
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
Object.assign(window.Panels, {

      evidence: {
        _network: null,
        _lastPayload: null,
        _lastDetail: null,
        _activeStatusFilter: 'ALL',
        _activeQueryFilter: '',
        _activeDetailIncidentId: null,
        _busBound: false,
        _STATUS_TAG: {
          'PASS': 'tag-green', 'CONFLICT': 'tag-red', 'STALE': 'tag-orange',
          'DUPLICATE': 'tag-gray', 'NEED MORE': 'tag-blue', 'REJECTED': 'tag-red'
        },
        _LEVEL_STYLE: {
          ok: { color: 'var(--green)', icon: 'fa-check-circle' },
          warning: { color: 'var(--orange)', icon: 'fa-triangle-exclamation' },
          critical: { color: 'var(--red)', icon: 'fa-ban' },
          none: { color: 'var(--txt2)', icon: 'fa-circle-question' }
        },
        _esc(v) {
          return String(v === undefined || v === null ? '' : v)
            .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
        },
        _num(v) {
          const n = Number(v);
          return Number.isFinite(n) ? n : 0;
        },
        _fmtDate(v) {
          if (!v) return '—';
          const d = new Date(v);
          if (Number.isNaN(d.getTime()) || d.getFullYear() < 1971) return '—';
          return d.toLocaleString('id-ID');
        },
        _data() {
          return window.Services.Data || (typeof DataService !== 'undefined' ? DataService : null);
        },
        _notify() {
          return (window.UI && window.UI.Molecules && window.UI.Molecules.Notify) ||
                 (window.UI && window.UI.Atoms && window.UI.Atoms.Notify) ||
                 (typeof Notify !== 'undefined' ? Notify : null);
        },
        async _request(url, opts) {
          const svc = this._data();
          if (!svc) {
            return { ok: false, status: 0, data: null, message: 'DataService tidak tersedia' };
          }
          if (typeof svc.fetchWithStatus === 'function') {
            return await svc.fetchWithStatus(url, opts);
          }
          const data = await svc.fetch(url, opts);
          return {
            ok: Boolean(data),
            status: data ? 200 : 500,
            data,
            message: data ? '' : 'Tidak ada respons dari server'
          };
        },
        _bindBus() {
          if (this._busBound) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._busBound = true;
          const onLiveEvidenceChange = (ev) => {
            const p = document.getElementById('p-evidence');
            if (!p || !p.classList.contains('active')) return;
            this.refresh(true);
            const detailCard = document.getElementById('card-evidence-detail');
            if (this._activeDetailIncidentId && detailCard && detailCard.style.display !== 'none') {
              if (!ev || !ev.incident_id || String(ev.incident_id) === String(this._activeDetailIncidentId)) {
                this.showDetail(this._activeDetailIncidentId);
              }
            }
          };
          bus.on('incident:status_changed', onLiveEvidenceChange);
          bus.on('incident:verified', onLiveEvidenceChange);
        },
        async load() {
          this._bindBus();
          const sel = document.getElementById('ev-filter-status');
          if (sel) sel.value = this._activeStatusFilter || 'ALL';
          const inp = document.getElementById('ev-filter-search');
          if (inp) inp.value = this._activeQueryFilter || '';
          window.ActiveIntervals = window.ActiveIntervals || {};
          if (!window.ActiveIntervals.evidence_live) {
            window.ActiveIntervals.evidence_live = setInterval(() => {
              const p = document.getElementById('p-evidence');
              if (document.hidden || !p || !p.classList.contains('active')) return;
              this.refresh(true);
            }, 15000);
          }
          return this.refresh(false);
        },
        closeDetail() {
          this._lastDetail = null;
          this._activeDetailIncidentId = null;
          const card = document.getElementById('card-evidence-detail');
          if (card) card.style.display = 'none';
        },
        inspectEvidence(incidentId) {
          return this.showDetail(incidentId);
        },
        async refresh(silent = false) {
          const tbody = document.getElementById('tbody-evidence-explorer');
          if (tbody && !silent && !this._lastPayload) {
            tbody.innerHTML = '<tr><td colspan="8" style="text-align:center;color:var(--txt2)"><i class="fa-solid fa-spinner fa-spin"></i> Memuat jejak bukti nyata...</td></tr>';
          }
          try {
            const resp = await this._request('/api/evidence_explorer');
            if (!resp.ok || !resp.data) {
              if (resp.status === 403) {
                const msg = (resp.data && (resp.data.message || resp.data.error)) || 'Role Anda tidak memiliki izin view_evidence untuk mengakses Evidence Explorer.';
                if (tbody) tbody.innerHTML = `<tr><td colspan="8" style="text-align:center;color:var(--orange)"><i class="fa-solid fa-lock" style="margin-right:6px"></i>Akses Ditolak (403): ${this._esc(msg)}</td></tr>`;
                this.renderReadiness({ status: 'ACCESS DENIED (RBAC)', level: 'warning', reason: msg });
                return;
              }
              if (resp.status === 401) {
                if (tbody) tbody.innerHTML = '<tr><td colspan="8" style="text-align:center;color:var(--orange)">Sesi autentikasi berakhir — silakan login kembali.</td></tr>';
                this.renderReadiness({ status: 'AUTHENTICATION REQUIRED', level: 'warning', reason: 'Sesi login tidak ditemukan atau telah kedaluwarsa.' });
                return;
              }
              throw new Error(resp.message || ('HTTP ' + resp.status));
            }
            const res = resp.data;
            const prevNodeCount = (this._lastPayload && this._lastPayload.graph && Array.isArray(this._lastPayload.graph.nodes)) ? this._lastPayload.graph.nodes.length : -1;
            const newNodeCount = (res.graph && Array.isArray(res.graph.nodes)) ? res.graph.nodes.length : 0;
            this._lastPayload = res;
            this.renderReadiness(res.readiness || {});
            this.renderStats(res.stats || {});
            this.renderCollectors(res.collectors || []);
            this.renderLogs(res.logs || []);
            if (!silent || !this._network || prevNodeCount !== newNodeCount) {
              this.drawGraph(res.graph);
            }
          } catch (e) {
            console.error('Failed to fetch evidence explorer data:', e);
            if (!this._lastPayload) {
              if (tbody) tbody.innerHTML = `<tr><td colspan="8" style="text-align:center;color:var(--red)">Gagal terhubung ke Evidence Engine: ${this._esc(e.message)}</td></tr>`;
              this.renderReadiness({ status: 'EVIDENCE ENGINE UNREACHABLE', level: 'critical', reason: 'Tidak dapat mengambil data /api/evidence_explorer: ' + (e.message || '') });
            }
          }
        },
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
      },

      /* ---- KNOWLEDGE GRAPH ---- */
      kgraph: {
        _network: null,
        _graphData: null,
        _STAGES: ['NEW', 'VALIDATING', 'GRAPH_BUILT', 'RANKING', 'RAG_RUNNING', 'LLM_RUNNING', 'EVIDENCE_CHECK', 'APPROVED', 'CLOSED'],
        _esc(v) {
          return String(v === undefined || v === null ? '' : v)
            .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
        },
        _data() {
          return window.Services.Data || (typeof DataService !== 'undefined' ? DataService : null);
        },
        _notify() {
          return (window.UI && window.UI.Molecules && window.UI.Molecules.Notify) ||
                 (window.UI && window.UI.Atoms && window.UI.Atoms.Notify) ||
                 (typeof Notify !== 'undefined' ? Notify : null);
        },
        async _request(url, opts) {
          const svc = this._data();
          if (!svc) {
            return { ok: false, status: 0, data: null, message: 'DataService tidak tersedia' };
          }
          if (typeof svc.fetchWithStatus === 'function') {
            return await svc.fetchWithStatus(url, opts);
          }
          const data = await svc.fetch(url, opts);
          return {
            ok: Boolean(data),
            status: data ? 200 : 500,
            data,
            message: data ? '' : 'Tidak ada respons dari server'
          };
        },
        renderStepper(activeStage) {
          const container = document.getElementById('kg-stepper-container');
          if (!container) return;
          const stageUp = String(activeStage || 'GRAPH_BUILT').toUpperCase();
          let activeIdx = this._STAGES.indexOf(stageUp);
          if (activeIdx < 0) activeIdx = 2;
          const isTerminal = stageUp === 'CLOSED';
          container.innerHTML = this._STAGES.map((st, idx) => {
            if (isTerminal || idx < activeIdx) {
              return `<span class="tag tag-green"><i class="fa-solid fa-circle-check"></i> ${this._esc(st)}</span>`;
            }
            if (idx === activeIdx) {
              return `<span class="tag tag-blue"><i class="fa-solid fa-circle-dot"></i> ${this._esc(st)}</span>`;
            }
            return `<span class="tag tag-gray">${this._esc(st)}</span>`;
          }).join(' ➔ ');
        },
        _renderErrorState(msg, isAuth) {
          const col = isAuth ? 'var(--orange)' : 'var(--red)';
          const icon = isAuth ? 'fa-lock' : 'fa-triangle-exclamation';
          const mapEl = document.getElementById('kgraph-network-map');
          if (mapEl) {
            mapEl.innerHTML = `<div style="display:flex;height:100%;align-items:center;justify-content:center;color:${col};font-weight:600;padding:16px;text-align:center;"><i class="fa-solid ${icon}" style="margin-right:8px"></i> ${this._esc(msg)}</div>`;
          }
          const tb = document.getElementById('kg-centrality-tbody');
          if (tb) {
            tb.innerHTML = `<tr><td colspan="5" style="text-align:center;color:${col};">${this._esc(msg)}</td></tr>`;
          }
          const rp = document.getElementById('kg-rca-path');
          if (rp) {
            rp.innerHTML = `<div style="color:${col}">${this._esc(msg)}</div>`;
          }
        },
        async load(silent = false) {
          try {
            const resp = await this._request('/api/knowledge_graph');
            if (!resp.ok || !resp.data) {
              if (resp.status === 403) {
                const msg = (resp.data && (resp.data.message || resp.data.error)) || 'Akses Ditolak (403): Role Anda tidak memiliki izin view_kgraph.';
                this._renderErrorState(msg, true);
                return;
              }
              if (resp.status === 401) {
                this._renderErrorState('Sesi autentikasi berakhir — silakan login kembali.', true);
                return;
              }
              throw new Error(resp.message || ('HTTP ' + resp.status));
            }
            const res = resp.data;
            const prevCount = (this._graphData && this._graphData.graph && Array.isArray(this._graphData.graph.nodes)) ? this._graphData.graph.nodes.length : -1;
            const newCount = (res.graph && Array.isArray(res.graph.nodes)) ? res.graph.nodes.length : 0;
            this._graphData = res;
            if (res.metrics) {
              setEl('kg-nodes', Number(res.metrics.nodes || 0).toLocaleString());
              setEl('kg-edges', Number(res.metrics.relationships || 0).toLocaleString());
              setEl('kg-criticality', Number(res.metrics.critical || 0).toLocaleString());
              setEl('kg-coverage', res.metrics.coverage || '—');
            }
            if (res.topology) {
              if (res.topology.version) setEl('kg-version-tag', res.topology.version);
              const streamEl = document.getElementById('kg-stream-status');
              if (streamEl) {
                const natsOk = res.topology.nats_connected !== false;
                streamEl.style.color = natsOk ? 'var(--green)' : 'var(--orange)';
                streamEl.textContent = natsOk
                  ? `NATS Active · Sync ${res.topology.last_sync || 'live'}`
                  : `PostgreSQL Direct · Sync ${res.topology.last_sync || 'live'}`;
              }
            }
            if (res.active_incident) {
              setEl('kg-active-incident-id', res.active_incident);
            }
            this.renderStepper(res.state_machine || 'GRAPH_BUILT');
            if (!silent || !this._network || prevCount !== newCount) {
              this.drawGraph(res);
            }
            this.renderRcaPath(res.rca_path || []);
            this.renderCentrality(res.centrality || []);
          } catch (e) {
            console.error('Failed to load Knowledge Graph:', e);
            if (!this._graphData) {
              this._renderErrorState('Gagal memuat Knowledge Graph: ' + (e.message || 'Unknown error'), false);
            }
          }
          window.ActiveIntervals = window.ActiveIntervals || {};
          if (!window.ActiveIntervals.kgraph_live) {
            window.ActiveIntervals.kgraph_live = setInterval(() => {
              const p = document.getElementById('p-kgraph');
              if (document.hidden || !p || !p.classList.contains('active')) return;
              this.load(true);
            }, 15000);
          }
        },
        drawGraph(res) {
          const container = document.getElementById('kgraph-network-map');
          if (!container) return;
          if (this._network) { this._network.destroy(); this._network = null; }

          const nodesData = (res && res.graph && Array.isArray(res.graph.nodes)) ? res.graph.nodes : [];
          const edgesData = (res && res.graph && Array.isArray(res.graph.edges)) ? res.graph.edges : [];

          if (nodesData.length === 0) {
            container.innerHTML = '<div style="display:flex;height:100%;align-items:center;justify-content:center;color:var(--txt2);font-weight:600;"><i class="fa-solid fa-circle-info" style="margin-right:8px"></i> Belum ada node Knowledge Graph</div>';
            return;
          }

          if (typeof vis === 'undefined') {
            container.innerHTML = '<div style="display:flex;height:100%;align-items:center;justify-content:center;color:var(--txt2);font-weight:600;"><i class="fa-solid fa-triangle-exclamation" style="margin-right:8px"></i> Library visualisasi (vis-network) tidak tersedia</div>';
            return;
          }
          container.innerHTML = '';

          const nodes = new vis.DataSet(nodesData.map(n => ({
            id: n.id,
            label: (n.label || n.id).replace(/\\n/g, '\n'),
            shape: n.shape || 'box',
            color: n.color || '#3b82f6',
            font: { color: '#ffffff' }
          })));

          const edges = new vis.DataSet(edgesData.map(e => ({
            from: e.from,
            to: e.to,
            arrows: 'to',
            label: (e.label || e.relationship || '').replace(/\\n/g, '\n'),
            font: { size: 10, align: 'middle', color: '#94a3b8' }
          })));

          const data = { nodes, edges };
          const options = {
            layout: { hierarchical: { direction: 'UD', sortMethod: 'directed', nodeSpacing: 150, levelSeparation: 100 } },
            physics: false,
            interaction: { zoomView: true, dragView: true }
          };

          this._network = new vis.Network(container, data, options);

          this._network.on("selectNode", (params) => {
            if (params.nodes.length > 0) {
              const nodeId = params.nodes[0];
              const node = nodes.get(nodeId);
              const impactPanel = document.getElementById('kg-impact-panel');
              if (impactPanel) impactPanel.style.display = 'block';
              setEl('kg-sel-node', node ? node.label.replace(/\n/g, ' ') : nodeId);

              // Semantic dependency evaluation:
              // - For DEPENDS_ON / STORED_ON / CONNECTED_TO: `from` depends on `to`.
              //   If `nodeId` fails, any node that depends on `nodeId` (`e.to === nodeId` for depends_on/stored_on/connected_to,
              //   or `e.from === nodeId` for hosts/routes_to/uplink/trunk) is in its Blast Radius.
              const impactedSet = new Set();
              const providerSet = new Set();
              edgesData.forEach(e => {
                const rel = String(e.relationship || '').toUpperCase();
                const isForwardFlow = /HOSTS|ROUTES_TO|UPLINK|TRUNK|ACCESSES/.test(rel);
                if (e.to === nodeId) {
                  if (isForwardFlow) {
                    providerSet.add(e.from);
                  } else {
                    impactedSet.add(e.from);
                  }
                } else if (e.from === nodeId) {
                  if (isForwardFlow) {
                    impactedSet.add(e.to);
                  } else {
                    providerSet.add(e.to);
                  }
                }
              });
              const impacted = Array.from(impactedSet);
              const providers = Array.from(providerSet);
              setEl('kg-blast-radius', impacted.length ? `${impacted.length} node terdampak (${impacted.join(', ')})` : '0 node terdampak langsung');
              setEl('kg-upstream', providers.length ? providers.join(', ') : 'Root / Provider Mandiri');
              setEl('kg-missing', (impacted.length === 0 && providers.length === 0) ? 'Node terisolasi — klik Sync Topology untuk memperbarui relasi.' : 'Topologi terhubung penuh.');
            }
          });
        },
        renderRcaPath(pathData) {
          const rcaPath = document.getElementById('kg-rca-path');
          if (!rcaPath) return;
          if (!Array.isArray(pathData) || pathData.length === 0) {
            rcaPath.innerHTML = '<div style="color:var(--txt2)">Belum ada jalur RCA aktif.</div>';
            return;
          }
          rcaPath.innerHTML = pathData.map(item => {
            const isCrit = item.status === 'CRITICAL';
            const isDeg = item.status === 'DEGRADED';
            const borderCol = isCrit ? 'var(--red)' : isDeg ? 'var(--orange)' : 'var(--blue)';
            const bgCol = isCrit ? 'background:rgba(239,68,68,0.12);' : isDeg ? 'background:rgba(245,158,11,0.10);' : '';
            const nodeText = this._esc(item.node || '—');
            const relText = this._esc(item.relationship || '');
            return `
              <div style="padding:4px 8px; border-left:3px solid ${borderCol}; ${bgCol}">
                ${isCrit ? `<b>${nodeText} (${relText})</b>` : `<span>${nodeText}</span>`}
              </div>
              ${relText && !isCrit ? `<div style="padding:0 0 0 10px; color:var(--txt2);"><i class="fa-solid fa-arrow-down"></i> <span style="font-size:0.75rem">${relText}</span></div>` : ''}
            `;
          }).join('');
        },
        renderCentrality(centralityData) {
          const tbody = document.getElementById('kg-centrality-tbody');
          if (!tbody) return;
          if (!Array.isArray(centralityData) || centralityData.length === 0) {
            tbody.innerHTML = '<tr><td colspan="5" style="text-align:center;color:var(--txt2);">Belum ada data centrality graph.</td></tr>';
            return;
          }
          tbody.innerHTML = centralityData.map(c => `
            <tr>
              <td><code>${this._esc(c.node_id)}</code></td>
              <td><span class="tag tag-blue">${this._esc(c.layer)}</span></td>
              <td>${Number(c.pagerank || 0).toFixed(3)}</td>
              <td>${Number(c.betweenness || 0).toFixed(3)}</td>
              <td><span style="color:var(--green)">${this._esc(c.confidence || '95.0%')}</span></td>
            </tr>
          `).join('');
        },
        async openRollbackModal() {
          const n = this._notify();
          try {
            if (n && n.toast) n.toast('🕒 Rollback Topology', 'Memulihkan snapshot versi stabil Knowledge Graph...', 'info', 2500);
            const resp = await this._request('/api/knowledge_graph/rollback', { method: 'POST', body: JSON.stringify({}) });
            const res = resp.data;
            if (!resp.ok || !res || res.status !== 'success') {
              throw new Error((res && (res.message || res.error)) || resp.message || 'Gagal melakukan rollback topologi');
            }
            if (n && n.toast) n.toast('✅ Rollback Berhasil', this._esc(res.message || 'Versi topologi berhasil dipulihkan.'), 'ok', 4000);
            await this.load();
          } catch (e) {
            console.error('Failed to rollback Knowledge Graph:', e);
            if (n && n.toast) n.toast('❌ Rollback Gagal', this._esc(e.message || 'Error'), 'crit', 4000);
          }
        },
        async triggerDiscovery() {
          const n = this._notify();
          try {
            if (n && n.toast) n.toast('📡 Discovery Triggered', 'Menjalankan sinkronisasi & discovery topologi live...', 'info', 2500);
            const resp = await this._request('/api/knowledge_graph/discovery', { method: 'POST', body: JSON.stringify({}) });
            const res = resp.data;
            if (!resp.ok || !res || res.status !== 'success') {
              throw new Error((res && (res.message || res.error)) || resp.message || 'Gagal menjalankan discovery topologi');
            }
            if (n && n.toast) n.toast('✅ Discovery Complete', this._esc(res.message), 'ok', 4000);
            await this.load();
          } catch (e) {
            console.error('Failed to trigger discovery:', e);
            if (n && n.toast) n.toast('❌ Discovery Gagal', this._esc(e.message || 'Error'), 'crit', 4000);
          }
        }
      },

      /* ---- SOP ---- */

});
window.Modules["5_security_governance"]["evidence"] = window.Panels;
