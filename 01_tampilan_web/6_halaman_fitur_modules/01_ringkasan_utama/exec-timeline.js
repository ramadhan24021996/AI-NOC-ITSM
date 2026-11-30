/* modules/1_overview/exec-timeline.js — Execution Timeline Data Stream & State */
    // 1. Execution Timeline (Tri-Stream Live Architecture + Governance Rule #6 Compliant)
    Panels.exec_timeline = {
      _timeout: null,
      _offset: 0,
      _limit: 20,
      _data: [],
      _autoRefreshInterval: null,
      _busBound: false,
      _expandedDetails: new Set(),
      _expandedStreams: new Set(),

      _esc(str) {
        if (typeof _esc === 'function') return _esc(str);
        return String(str == null ? '' : str)
          .replace(/&/g, '&amp;')
          .replace(/</g, '&lt;')
          .replace(/>/g, '&gt;')
          .replace(/"/g, '&quot;')
          .replace(/'/g, '&#39;');
      },

      _getToken() {
        return sessionStorage.getItem('noc_jwt_token') ||
               localStorage.getItem('noc_jwt_token') ||
               localStorage.getItem('token') || '';
      },

      _bindBusEvents() {
        if (this._busBound) return;
        const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
        if (!bus || typeof bus.on !== 'function') return;
        this._busBound = true;

        const onLiveUpdate = () => {
          const nav = (window.UI && window.UI.Templates && window.UI.Templates.AppShell) || (typeof Nav !== 'undefined' ? Nav : null);
          if (nav && nav.active === 'exec_timeline') {
            this.refreshLive();
          }
        };
        bus.on('timeline:updated', onLiveUpdate);
        bus.on('incident:status_changed', onLiveUpdate);
        bus.on('incident:verified', onLiveUpdate);
        bus.on('health:loaded', () => {
          const nav = (window.UI && window.UI.Templates && window.UI.Templates.AppShell) || (typeof Nav !== 'undefined' ? Nav : null);
          if (nav && nav.active === 'exec_timeline') {
            this.render();
          }
        });
      },

      handleRealtimeEvent(payload) {
        if (payload && payload.incident_id && Array.isArray(this._data)) {
          const targetId = Number(payload.incident_id);
          let mutated = false;
          this._data.forEach(item => {
            if (Number(item.incident_id) === targetId) {
              if (payload.status) item.status = payload.status;
              if (payload.approval_status) item.approval_status = payload.approval_status;
              mutated = true;
            }
          });
          if (mutated) this.render();
        }
        this.refreshLive();
      },

      debounceLoad() {
        clearTimeout(this._timeout);
        this._timeout = setTimeout(() => this.load(true), 300);
      },

      startAutoRefresh() {
        this._bindBusEvents();
        this.stopAutoRefresh();
        this._autoRefreshInterval = setInterval(() => {
          this.refreshLive();
        }, 10000);
      },

      stopAutoRefresh() {
        if (this._autoRefreshInterval) {
          clearInterval(this._autoRefreshInterval);
          this._autoRefreshInterval = null;
        }
      },

      toggleDetails(rowKey) {
        const key = String(rowKey);
        const el = document.getElementById('exec-raw-' + key);
        if (!el) return;
        if (el.style.display === 'none') {
          el.style.display = 'block';
          this._expandedDetails.add(key);
        } else {
          el.style.display = 'none';
          this._expandedDetails.delete(key);
        }
      },

      toggleStream(rowKey) {
        const key = String(rowKey);
        const el = document.getElementById('exec-events-' + key);
        if (!el) return;
        if (el.style.display === 'none') {
          el.style.display = 'block';
          this._expandedStreams.delete('closed:' + key);
        } else {
          el.style.display = 'none';
          this._expandedStreams.add('closed:' + key);
        }
      },

      async refreshLive() {
        const container = document.getElementById('exec-timeline-container');
        if (!container) return;
        try {
          const stageFilter = (document.getElementById('exec-stage-filter')?.value || '').trim();
          const searchVal = (document.getElementById('exec-search-inp')?.value || '').trim();
          const currentWindow = Math.max(this._limit, this._data.length || this._limit);
          const query = new URLSearchParams();
          if (stageFilter) query.set('stage', stageFilter);
          if (searchVal) query.set('search', searchVal);
          query.set('limit', currentWindow);
          query.set('offset', 0);

          const rows = await (window.Services.Data || DataService).fetch('/api/execution_timeline?' + query.toString()).catch(() => null);
          if (Array.isArray(rows)) {
            this._data = rows;
            this.render();
          }
        } catch (e) {
          console.warn("Exec timeline live refresh error:", e);
        }
      },

      async load(reset = true, silent = false) {
        this._bindBusEvents();
        if (reset) {
          this._offset = 0;
          if (!silent) this._data = [];
        }
        const container = document.getElementById('exec-timeline-container');
        if (!container) return;

        if (reset && !silent) {
          container.innerHTML = '<div class="empty-state"><div class="es-icon">⏳</div><div class="es-text">Loading execution timeline...</div></div>';
        }

        try {
          const stageFilter = (document.getElementById('exec-stage-filter')?.value || '').trim();
          const searchVal = (document.getElementById('exec-search-inp')?.value || '').trim();
          const query = new URLSearchParams();
          if (stageFilter) query.set('stage', stageFilter);
          if (searchVal) query.set('search', searchVal);
          query.set('limit', this._limit);
          query.set('offset', this._offset);

          const rows = await (window.Services.Data || DataService).fetch('/api/execution_timeline?' + query.toString()).catch(() => []);

          if (reset) {
            this._data = Array.isArray(rows) ? rows : [];
          } else if (Array.isArray(rows)) {
            const existingMap = new Map(this._data.map((d, i) => [d.audit_id, i]));
            rows.forEach(r => {
              if (existingMap.has(r.audit_id)) {
                this._data[existingMap.get(r.audit_id)] = r;
              } else {
                this._data.push(r);
              }
            });
          }

          const loadMoreBtn = document.getElementById('exec-load-more-btn');
          if (loadMoreBtn) {
            loadMoreBtn.style.display = (Array.isArray(rows) && rows.length >= this._limit) ? 'inline-flex' : 'none';
          }
        } catch (e) {
          console.error("Exec timeline load error:", e);
        } finally {
          this.render();
        }
      },

      loadMore() {
        this._offset += this._limit;
        this.load(false);
      },

      _isEngineOnline(stageId) {
        const ds = (window.Services && window.Services.Data) || (typeof DataService !== 'undefined' ? DataService : null);
        const comps = (ds && ds._health && ds._health.components) ? ds._health.components : null;
        if (!comps) return true;
        const isOk = (name) => {
          const c = comps[name];
          if (!c) return true;
          const st = String(c.status || c).toUpperCase();
          return st === 'OK' || st === 'ONLINE' || st === 'HEALTHY' || st === 'CONNECTED';
        };
        switch (stageId) {
          case 'normalizer':
          case 'correlate':
            return isOk('Ingestion') && isOk('PostgreSQL');
          case 'rag_retrieval':
            return isOk('RAG Engine');
          case 'llm_routing':
          case 'confidence_calibration':
          case 'self_reflection':
            return isOk('AI API');
          case 'policy_evaluation':
          case 'AI Supervisor':
            return isOk('Dashboard') && isOk('PostgreSQL');
          default:
            return true;
        }
      },
    };
