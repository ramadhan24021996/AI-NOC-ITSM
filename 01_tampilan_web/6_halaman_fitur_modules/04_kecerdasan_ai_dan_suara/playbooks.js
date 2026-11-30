/* modules/4_ai_lifecycle/playbooks.js — Atomic Design Modules Layer (4_ai_lifecycle / playbooks core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["4_ai_lifecycle"] = window.Modules["4_ai_lifecycle"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.playbooks = window.Panels.playbooks || {};
Object.assign(window.Panels.playbooks, {
  _data: [],

  _catalogData: [],

  _activeTab: 'exec',

  _catOffset: 0,

  _catTotal: 0,

  _filterTimer: null,

  _autoRefreshTimer: null,

  _wsInitialized: false,

  _delegationBound: false,

  _esc(val) {
          if (typeof window._esc === 'function') return window._esc(val);
          return String(val ?? '')
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
        },

  _getToken() {
          return sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || '';
        },

  async _authFetch(url, options = {}) {
          const token = this._getToken();
          const headers = Object.assign({}, options.headers || {});
          if (token) {
            if (!headers['Authorization']) headers['Authorization'] = `Bearer ${token}`;
            if (!headers['X-CSRF-Token']) headers['X-CSRF-Token'] = token;
          }
          if (options.body && !headers['Content-Type']) {
            headers['Content-Type'] = 'application/json';
          }
          return fetch(url, Object.assign({}, options, { headers }));
        },

  init() {
          this._bindDelegatedEvents();
          this._initWSListeners();
          this._syncWsBadge();
        },

  _bindDelegatedEvents() {
          if (this._delegationBound) return;
          const tbodyExec = document.getElementById('tbody-playbooks');
          const tbodyCat = document.getElementById('tbody-playbooks-catalog');

          if (tbodyExec) {
            tbodyExec.addEventListener('click', (e) => {
              const btn = e.target.closest('[data-pb-action]');
              if (!btn) return;
              const action = btn.getAttribute('data-pb-action');
              const id = parseInt(btn.getAttribute('data-pb-id') || '0', 10);
              if (!id) return;
              if (action === 'preview') this.previewScript(id, 'exec');
              else if (action === 'dryrun') this.execute(id, true);
              else if (action === 'run') this.openExecuteModal(id);
              else if (action === 'edit') this.openEditor(id);
              else if (action === 'delete') this.confirmDelete(id);
            });
          }

          if (tbodyCat) {
            tbodyCat.addEventListener('click', (e) => {
              const btn = e.target.closest('[data-cat-action]');
              if (!btn) return;
              const action = btn.getAttribute('data-cat-action');
              const id = parseInt(btn.getAttribute('data-cat-id') || '0', 10);
              if (!id) return;
              if (action === 'preview') this.previewScript(id, 'catalog');
              else if (action === 'promote') this.promoteCatalog(id);
            });
          }

          if (tbodyExec && tbodyCat) {
            this._delegationBound = true;
          }
        },

  _initWSListeners() {
          if (this._wsInitialized) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._wsInitialized = true;

          bus.on('ws:status', (s) => this._syncWsBadge(s));
          bus.on('ws:connected', () => this._syncWsBadge('online'));
          bus.on('ws:disconnected', () => this._syncWsBadge('offline'));
          bus.on('playbook:updated', () => {
            if (!document.getElementById('p-playbooks')?.classList.contains('active')) return;
            const modalOverlay = document.getElementById('modal-overlay');
            if (modalOverlay && !modalOverlay.classList.contains('hidden')) return;
            this.load(false);
          });
        },

  _syncWsBadge(explicitState) {
          const badge = document.getElementById('pb-ws-badge');
          if (!badge) return;
          let state = explicitState;
          if (!state) {
            const ws = (window.Services && window.Services.WS) || (typeof WSService !== 'undefined' ? WSService : null);
            const sock = ws && ws.socket;
            if (sock && sock.readyState === WebSocket.OPEN) state = 'online';
            else if (sock && sock.readyState === WebSocket.CONNECTING) state = 'connecting';
            else state = 'offline';
          }
          if (state === 'online') {
            badge.className = 'badge bd-gr';
            badge.innerHTML = '<i class="fa-solid fa-signal" style="margin-right:4px"></i>WS Live Active';
          } else if (state === 'connecting') {
            badge.className = 'badge bd-or';
            badge.innerHTML = '<i class="fa-solid fa-spinner fa-spin" style="margin-right:4px"></i>WS Connecting...';
          } else {
            badge.className = 'badge bd-rd';
            badge.innerHTML = '<i class="fa-solid fa-triangle-exclamation" style="margin-right:4px"></i>WS Offline';
          }
        },

  startAutoRefresh() {
          this.init();
          this.stopAutoRefresh();
          this._autoRefreshTimer = setInterval(() => {
            if (document.hidden) return;
            if (!document.getElementById('p-playbooks')?.classList.contains('active')) return;
            const modalOverlay = document.getElementById('modal-overlay');
            if (modalOverlay && !modalOverlay.classList.contains('hidden')) return;
            const activeEl = document.activeElement;
            if (activeEl && activeEl.id === 'pb-search-inp') return;
            this.load(false);
          }, 15000);
        },

  stopAutoRefresh() {
          if (this._autoRefreshTimer) {
            clearInterval(this._autoRefreshTimer);
            this._autoRefreshTimer = null;
          }
          if (this._filterTimer) {
            clearTimeout(this._filterTimer);
            this._filterTimer = null;
          }
        },

  switchTab(tab) {
          this._activeTab = tab === 'catalog' ? 'catalog' : 'exec';
          const execPane = document.getElementById('pb-pane-exec');
          const catPane = document.getElementById('pb-pane-catalog');
          const execBtn = document.getElementById('pb-tab-exec');
          const catBtn = document.getElementById('pb-tab-catalog');
          if (execPane) execPane.style.display = this._activeTab === 'exec' ? 'block' : 'none';
          if (catPane) catPane.style.display = this._activeTab === 'catalog' ? 'block' : 'none';
          if (execBtn) execBtn.className = `btn btn-sm ${this._activeTab === 'exec' ? 'btn-primary' : 'btn-ghost'}`;
          if (catBtn) catBtn.className = `btn btn-sm ${this._activeTab === 'catalog' ? 'btn-primary' : 'btn-ghost'}`;
          this.load(true);
        },

  onFilterChange() {
          this._catOffset = 0;
          if (this._filterTimer) clearTimeout(this._filterTimer);
          this._filterTimer = setTimeout(() => {
            this.load(true);
          }, 260);
        },

  prevCatalogPage() {
          if (this._catOffset <= 0) return;
          this._catOffset = Math.max(0, this._catOffset - 50);
          this.load(true);
        },

  nextCatalogPage() {
          if (this._catOffset + 50 >= this._catTotal) return;
          this._catOffset += 50;
          this.load(true);
        },

  _getFilterQueryString(includeCatalogPaging = false) {
          const search = (document.getElementById('pb-search-inp')?.value || '').trim();
          const layer = (document.getElementById('pb-layer-select')?.value || '').trim();
          const status = (document.getElementById('pb-status-select')?.value || '').trim();
          const params = new URLSearchParams();
          if (search) params.set('search', search);
          if (layer) params.set('layer', layer);
          if (status) params.set('status', status);
          if (includeCatalogPaging) {
            params.set('limit', '50');
            params.set('offset', String(this._catOffset));
          }
          return params.toString();
        },

  async load(showSpinner = true) {
          this.init();
          const qs = this._getFilterQueryString(false);
          const catQs = this._getFilterQueryString(true);

          const tbody = document.getElementById('tbody-playbooks');
          if (tbody && showSpinner && this._data.length === 0) {
            tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:20px;color:var(--txt3)"><div style="display:flex;align-items:center;justify-content:center;gap:8px"><div style="width:14px;height:14px;border:2px solid var(--blue);border-top-color:transparent;border-radius:50%;animation:spin .6s linear infinite"></div> Memuat Playbooks...</div></td></tr>';
          }

          try {
            const [execResp, catResp] = await Promise.all([
              this._authFetch(`/api/playbooks${qs ? '?' + qs : ''}`),
              this._authFetch(`/api/playbooks/catalog${catQs ? '?' + catQs : ''}`)
            ]);

            if (catResp.ok) {
              const catJson = await catResp.json();
              this._updateCatalogAndKPIs(catJson);
            }

            if (!execResp.ok) {
              throw new Error(`HTTP ${execResp.status}`);
            }
            const playbooks = await execResp.json();
            this._data = Array.isArray(playbooks) ? playbooks : [];
            this._renderExecTable(this._data);
          } catch (err) {
            if (tbody) {
              tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;padding:20px;color:var(--red)"><i class="fa-solid fa-circle-xmark" style="margin-right:6px"></i>Gagal memuat playbook: ${this._esc(err.message)}</td></tr>`;
            }
          }
        },

  _updateCatalogAndKPIs(catJson) {
          if (!catJson) return;
          const aiTotal = Number(catJson.ai_playbooks_total || 0);
          const aiActive = Number(catJson.ai_playbooks_active || 0);
          const okTotal = Number(catJson.rlof_success_total || 0);
          const failTotal = Number(catJson.rlof_fail_total || 0);
          const golden = Number(catJson.golden_count || 0);
          const draft = Number(catJson.draft_count || 0);
          const filteredCatalogTotal = Number(catJson.total || 0);

          setEl('pb-kpi-total', aiTotal);
          setEl('pb-kpi-active', aiActive);
          setEl('pb-kpi-rlof', `${okTotal} / ${failTotal}`);
          const totalRuns = okTotal + failTotal;
          const winRate = totalRuns > 0 ? ((okTotal / totalRuns) * 100).toFixed(1) + '%' : '0.0%';
          setEl('pb-kpi-rlof-sub', `Win Rate: ${winRate} (Closed-Loop Rule #6)`);
          setEl('pb-kpi-catalog', (golden + draft).toLocaleString('id-ID'));
          setEl('pb-kpi-catalog-sub', `${golden.toLocaleString('id-ID')} GOLDEN · ${draft} Draft`);
          setEl('pb-catalog-tab-count', filteredCatalogTotal.toLocaleString('id-ID'));

          this._catTotal = filteredCatalogTotal;
          const catalogRows = Array.isArray(catJson.data) ? catJson.data : [];
          if (catalogRows.length === 0 && this._catOffset > 0 && this._catTotal > 0) {
            this._catOffset = 0;
            this.load(false);
            return;
          }
          this._catalogData = catalogRows;
          this._renderCatalogTable(catalogRows);
        }
});
window.Modules["4_ai_lifecycle"]["playbooks"] = window.Panels.playbooks;
