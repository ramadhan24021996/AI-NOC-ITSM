/* modules/4_ai_lifecycle/training.js — Atomic Design Modules Layer (4_ai_lifecycle / training core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["4_ai_lifecycle"] = window.Modules["4_ai_lifecycle"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.training = window.Panels.training || {};
Object.assign(window.Panels.training, {
  _autoRefreshTimer: null,

  _filterTimer: null,

  _wsReloadTimer: null,

  _wsInitialized: false,

  _delegationBound: false,

  _lastStats: null,

  _queueMap: {},

  _skippedIds: new Set(),

  _lastChartSig: '',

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

  _getOperatorName() {
          return window.currentUserName || sessionStorage.getItem('noc_username') || window.currentUserRole || 'NOC_OPERATOR';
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
          const list = document.getElementById('tr-feedback-list');
          if (list) {
            list.addEventListener('click', (e) => {
              const btn = e.target.closest('[data-fb-action]');
              if (!btn) return;
              const action = btn.getAttribute('data-fb-action');
              const incId = parseInt(btn.getAttribute('data-incident-id') || '0', 10);
              if (!incId) return;
              const inc = this._queueMap[String(incId)] || {};
              const flag = inc.flag || '';
              if (action === 'approve') this.approveFeedback(incId);
              else if (action === 'reject') this.openSupervisorRejectModal(incId, flag);
              else if (action === 'correct') this.markFeedback(incId, 'correct', flag);
              else if (action === 'incorrect') this.markFeedback(incId, 'incorrect', flag);
              else if (action === 'skip') this.markFeedback(incId, 'skip', flag);
            });
          }

          const term = document.getElementById('tr-live-log-terminal');
          if (term) {
            term.addEventListener('click', (e) => {
              const btn = e.target.closest('[data-teach-prompt]');
              if (!btn) return;
              const promptText = btn.getAttribute('data-teach-prompt') || '';
              this.teachAIInteractive(promptText);
            });
          }
          if (list && term) {
            this._delegationBound = true;
          }
        },

  _initWSListeners() {
          if (this._wsInitialized) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._wsInitialized = true;

          bus.on('ws:status', (status) => {
            this._syncWsBadge(status);
          });
          bus.on('ws:connected', () => {
            this._syncWsBadge('online');
            this._appendTerminal('OK', 'WS-LIVE', 'WebSocket /ws/logs connected. Live AI Training & Continuous Learning stream active.');
          });
          bus.on('ws:disconnected', () => {
            this._syncWsBadge('offline');
            this._appendTerminal('WARN', 'WS-LIVE', 'WebSocket stream terputus. Mencoba reconnect otomatis...');
          });
          bus.on('feedback:updated', (data) => {
            const payload = data || {};
            if (payload.event === 'knowledge_taught') {
              this._appendTerminal('OK', 'RAG-TEACHER', `Knowledge Item ${payload.item_id || ''} (${payload.category || 'KB'}) oleh ${payload.actor || 'Teacher'}: "${payload.problem || ''}"`);
            } else {
              this._appendTerminal('INFO', 'RLOF-WS', `Feedback Incident #${payload.incident_id || '?'} -> ${payload.status || 'UPDATED'} (Reviewer: ${payload.reviewer || '-'})`);
            }
            this._scheduleLiveReload();
          });
          bus.on('incident:verified', (data) => {
            const payload = data || {};
            this._appendTerminal('OK', 'RULE6-WS', `Dual-Evidence Verified Incident #${payload.incident_id || payload.id || '?'}: ${payload.status || payload.message || 'VERIFIED'}`);
            this._scheduleLiveReload();
          });
          bus.on('incident:status_changed', (data) => {
            const payload = data || {};
            this._appendTerminal('INFO', 'INCIDENT-WS', `Incident #${payload.incident_id || payload.id || '?'} status -> ${payload.status || 'UPDATED'}`);
            this._scheduleLiveReload();
          });
          bus.on('log:entry', (entry) => {
            if (!entry || !entry.message) return;
            const src = String(entry.src || '').toUpperCase();
            if (/RLOF|RAG|TRAIN|HITL|FEEDBACK|TEACH|AI|JARVIS/.test(src)) {
              this._appendTerminal(entry.type || 'INFO', src, entry.message);
            }
          });
        },

  _syncWsBadge(explicitState) {
          const badge = document.getElementById('tr-ws-badge');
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
            badge.className = 'badge bd-gn';
            badge.innerHTML = '<i class="fa-solid fa-signal" style="margin-right:4px"></i>WS Live Active';
          } else if (state === 'connecting') {
            badge.className = 'badge bd-or';
            badge.innerHTML = '<i class="fa-solid fa-spinner fa-spin" style="margin-right:4px"></i>WS Reconnecting...';
          } else {
            badge.className = 'badge bd-rd';
            badge.innerHTML = '<i class="fa-solid fa-triangle-exclamation" style="margin-right:4px"></i>WS Offline';
          }
        },

  _appendTerminal(level, source, text, isSafeHtml = false) {
          const term = document.getElementById('tr-live-log-terminal');
          if (!term) return;
          const ts = new Date().toLocaleTimeString();
          const lvl = String(level || 'INFO').toUpperCase();
          const colorMap = {
            OK: '#34d399',
            WARN: '#fbbf24',
            ERR: '#ef4444',
            ERROR: '#ef4444',
            INFO: '#60a5fa',
            DEBUG: '#a78bfa'
          };
          const color = colorMap[lvl] || '#a7f3d0';
          const row = document.createElement('div');
          row.style.color = color;
          row.style.marginTop = '4px';
          const bodyHtml = isSafeHtml ? text : this._esc(text);
          row.innerHTML = `[${this._esc(ts)}] [${this._esc(source)}] ${bodyHtml}`;
          term.appendChild(row);
          while (term.children.length > 100) {
            term.removeChild(term.firstElementChild);
          }
          term.scrollTop = term.scrollHeight;
        },

  _scheduleLiveReload() {
          if (!document.getElementById('p-training')?.classList.contains('active')) return;
          if (this._wsReloadTimer) clearTimeout(this._wsReloadTimer);
          this._wsReloadTimer = setTimeout(() => {
            this.load();
          }, 400);
        },

  _isUserInteracting() {
          const activeEl = document.activeElement;
          if (activeEl && (activeEl.id === 'tr-search-inp' || activeEl.id === 'tr-teacher-input')) {
            return true;
          }
          const rejModal = document.getElementById('modal-feedback-rejection');
          if (rejModal && rejModal.style.display === 'flex') return true;
          const appModal = document.getElementById('modal-overlay');
          if (appModal && !appModal.classList.contains('hidden')) return true;
          return false;
        },

  startAutoRefresh() {
          this.init();
          this.stopAutoRefresh();
          this._autoRefreshTimer = setInterval(() => {
            if (document.hidden) return;
            if (!document.getElementById('p-training')?.classList.contains('active')) return;
            if (this._isUserInteracting()) return;
            this.load();
          }, 5000);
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
          if (this._wsReloadTimer) {
            clearTimeout(this._wsReloadTimer);
            this._wsReloadTimer = null;
          }
        },

  onFilterChange() {
          if (this._lastStats) {
            this.renderQueue(this._lastStats);
          }
          if (this._filterTimer) clearTimeout(this._filterTimer);
          this._filterTimer = setTimeout(() => {
            this.load();
          }, 300);
        },

  resetSkipped() {
          this._skippedIds.clear();
          this._updateSkipButton();
          if (this._lastStats) {
            this.renderQueue(this._lastStats);
          } else {
            this.load();
          }
        },

  _updateSkipButton() {
          const btn = document.getElementById('tr-reset-skip-btn');
          if (!btn) return;
          const count = this._skippedIds.size;
          btn.style.display = count > 0 ? 'inline-flex' : 'none';
          btn.innerHTML = `<i class="fa-solid fa-eye"></i> Skip (${count})`;
        }
});
window.Modules["4_ai_lifecycle"]["training"] = window.Panels.training;
