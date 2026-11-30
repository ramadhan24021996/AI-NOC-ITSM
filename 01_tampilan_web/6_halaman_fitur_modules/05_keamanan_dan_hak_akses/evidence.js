/* modules/5_security_governance/evidence.js — Atomic Design Modules Layer (5_security_governance / evidence core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.evidence = window.Panels.evidence || {};
Object.assign(window.Panels.evidence, {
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
        }
});
window.Modules["5_security_governance"]["evidence"] = window.Panels.evidence;
