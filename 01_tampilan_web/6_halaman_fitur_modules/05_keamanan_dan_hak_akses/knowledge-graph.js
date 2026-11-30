/* modules/5_security_governance/knowledge-graph.js — Atomic Design Modules Layer (5_security_governance / kgraph) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.kgraph = window.Panels.kgraph || {};
Object.assign(window.Panels.kgraph, {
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
});
window.Modules["5_security_governance"]["kgraph"] = window.Panels.kgraph;
