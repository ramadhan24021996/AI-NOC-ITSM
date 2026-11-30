/* modules/4_ai_lifecycle/ai-decision-logs.js — Atomic Design Modules Layer (4_ai_lifecycle / audit core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["4_ai_lifecycle"] = window.Modules["4_ai_lifecycle"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.ai_decision_logs = window.Panels.ai_decision_logs || {};
Object.assign(window.Panels.ai_decision_logs, {
  _cachedLogs: [],

  _totalCount: 0,

  _offset: 0,

  _filterTimer: null,

  _autoRefreshTimer: null,

  _wsReloadTimer: null,

  _wsInitialized: false,

  _delegationBound: false,

  _activeDetailPayload: null,

  _escKeyHandler: null,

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
          return fetch(url, Object.assign({}, options, { headers }));
        },

  _normConf(val) {
          const num = Number(val);
          if (!Number.isFinite(num) || num <= 0) return 0;
          return Math.round(num <= 1 ? num * 100 : num);
        },

  _stripMarkdown(txt) {
          return String(txt || '')
            .replace(/^#{1,6}\s*/gm, '')
            .replace(/\*\*([^*]+)\*\*/g, '$1')
            .replace(/\*([^*]+)\*/g, '$1')
            .replace(/`([^`]+)`/g, '$1')
            .replace(/\s+/g, ' ')
            .trim();
        },

  _formatMarkdownSafe(txt) {
          const escaped = this._esc(txt);
          return escaped
            .replace(/^###\s+(.+)$/gm, '<div style="font-size:13px;font-weight:700;color:#c084fc;margin:6px 0 3px">$1</div>')
            .replace(/^##\s+(.+)$/gm, '<div style="font-size:14px;font-weight:700;color:#38bdf8;margin:8px 0 4px">$1</div>')
            .replace(/^#\s+(.+)$/gm, '<div style="font-size:15px;font-weight:800;color:#f8fafc;margin:8px 0 4px">$1</div>')
            .replace(/\*\*([^*\n]+)\*\*/g, '<b>$1</b>')
            .replace(/`([^`\n]+)`/g, '<code style="background:rgba(15,23,42,.8);padding:1px 5px;border-radius:4px;color:#38bdf8">$1</code>')
            .replace(/^---\s*$/gm, '<hr style="border:none;border-top:1px solid rgba(255,255,255,.1);margin:8px 0">')
            .replace(/\n/g, '<br>');
        },

  _formatHumanReadableSafe(txt) {
          if (!txt) return '<span style="color:var(--txt3);font-style:italic">Belum ada data analisis tersimpan.</span>';
          const str = String(txt).trim();

          const staticMap = {
            'UNKNOWN_OFFLINE': 'Perangkat / Sistem Tidak Merespons (Offline / Terputus dari Jaringan)',
            'OFFLINE': 'Perangkat / Sistem Tidak Merespons (Offline / Terputus dari Jaringan)',
            'PRINTER_STALLED': 'Antrean Cetak Macet / Layanan Printer Mengalami Stall (PRINTER_STALLED)',
            'PRINTER_SPOOLER_STUCK': 'Layanan Cetak (Print Spooler) Terhenti / Dokumen Cetak Macet',
            'PRINT_SPOOLER_OFFLINE': 'Layanan Cetak (Print Spooler) Offline / Tidak Berjalan',
            'HIGH_CPU': 'Penggunaan Processor (CPU) Sangat Tinggi (>95% Terus-Menerus)',
            'CPU_CRITICAL': 'Penggunaan Processor (CPU) Sangat Tinggi (>95% Terus-Menerus)',
            'RAM_LEAK': 'Alokasi Memori (RAM) Penuh / Indikasi Memory Leak',
            'MEMORY_FULL': 'Alokasi Memori (RAM) Penuh / Indikasi Memory Leak',
            'NETWORK_DISRUPTION': 'Disrupsi Jalur Jaringan / Packet Loss Tinggi',
            'PING_RTO': 'Koneksi Jaringan Timeout (Ping RTO)',
          };
          if (staticMap[str]) {
            return this._esc(staticMap[str]);
          }

          if (str.includes('OFFLINE RULE ENGINE FALLBACK') || str.includes('Model Reasoning')) {
            const intentMatch = str.match(/Diagnosed Intent:\s*([^\(\n]+)/i);
            const confMatch = str.match(/Confidence:\s*([\d\.]+%?)/i);
            const reasonMatch = str.match(/Model Reasoning\s*:\s*([^–\n]+)/i);
            const recMatch = str.match(/Recommendation\s*:\s*([^–\n]+)/i);

            let intentText = intentMatch ? intentMatch[1].trim() : 'FALLBACK_RULE_ENGINE';
            if (staticMap[intentText]) intentText = staticMap[intentText];

            const confText = confMatch ? confMatch[1].trim() : 'Rule Engine Confidence';
            const reasonText = reasonMatch ? reasonMatch[1].trim() : 'Menggunakan aturan lokal Decision Tree saat LLM cloud tidak aktif/terbatas.';
            const recText = recMatch
              ? recMatch[1].trim().replace(/Execute standard SOP for/g, 'Jalankan SOP Standar untuk')
              : 'Jalankan SOP Pemulihan Standar dengan verifikasi Rule #6.';

            return `
              <div style="display:flex;flex-direction:column;gap:5px">
                <div><b>📌 Diagnosa Rule Engine:</b> ${this._esc(intentText)}</div>
                <div><b>🎯 Skor Lokal:</b> ${this._esc(confText)}</div>
                <div><b>💡 Penalaran Model:</b> ${this._esc(reasonText)}</div>
                <div><b>🛠️ Rekomendasi Tindakan:</b> ${this._esc(recText)}</div>
                ${!reasonMatch ? `<details style="margin-top:4px;font-size:11px;color:var(--txt2)"><summary style="cursor:pointer">Teks Lengkap Upstream</summary><div style="margin-top:4px">${this._formatMarkdownSafe(str)}</div></details>` : ''}
              </div>
            `;
          }

          return this._formatMarkdownSafe(str);
        },

  _shortLabel(txt, fallback) {
          const str = String(txt || '').trim();
          if (!str) return fallback || '—';
          if (str === 'UNKNOWN_OFFLINE' || str === 'OFFLINE') return 'Perangkat / Klien Offline';
          if (str === 'PRINTER_STALLED') return 'Printer Stalled (Antrean Macet)';
          if (str.includes('OFFLINE RULE ENGINE FALLBACK') || str.includes('Random Forest Model')) {
            const intentMatch = str.match(/Diagnosed Intent:\s*([^\(\n]+)/i);
            const intent = intentMatch ? intentMatch[1].trim() : '';
            return intent ? `Rule Engine Fallback (${intent})` : 'Local Decision Tree (Fallback)';
          }
          return this._stripMarkdown(str);
        },

  init() {
          this._bindDelegatedEvents();
          this._initWSListeners();
          this._syncWsBadge();
        },

  _bindDelegatedEvents() {
          if (this._delegationBound) return;
          const tbody = document.getElementById('ai-decision-logs-tbody');
          if (tbody) {
            tbody.addEventListener('click', (e) => {
              const btn = e.target.closest('[data-log-detail]');
              const row = e.target.closest('tr[data-log-id]');
              const target = btn || row;
              if (!target) return;
              const logId = parseInt(target.getAttribute('data-log-detail') || target.getAttribute('data-log-id') || '0', 10);
              if (logId > 0) this.showDetail(logId);
            });
            this._delegationBound = true;
          }
        },

  _initWSListeners() {
          if (this._wsInitialized) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._wsInitialized = true;

          bus.on('ws:status', (status) => this._syncWsBadge(status));
          bus.on('ws:connected', () => this._syncWsBadge('online'));
          bus.on('ws:disconnected', () => this._syncWsBadge('offline'));

          const onRealtimeEvent = () => {
            if (!document.getElementById('p-ai_decision_logs')?.classList.contains('active')) return;
            if (document.getElementById('ai-log-modal-overlay')) return;
            if (this._wsReloadTimer) clearTimeout(this._wsReloadTimer);
            this._wsReloadTimer = setTimeout(() => this.load(false), 600);
          };
          bus.on('incident:verified', onRealtimeEvent);
          bus.on('incident:status_changed', onRealtimeEvent);
          bus.on('incidents:loaded', onRealtimeEvent);
        },

  _syncWsBadge(explicitState) {
          const badge = document.getElementById('dl-ws-badge');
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
            if (!document.getElementById('p-ai_decision_logs')?.classList.contains('active')) return;
            const activeEl = document.activeElement;
            if (activeEl && activeEl.id === 'dl-search-inp') return;
            if (document.getElementById('ai-log-modal-overlay')) return;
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
          if (this._wsReloadTimer) {
            clearTimeout(this._wsReloadTimer);
            this._wsReloadTimer = null;
          }
        },

  onFilterChange() {
          this._offset = 0;
          if (this._filterTimer) clearTimeout(this._filterTimer);
          this._filterTimer = setTimeout(() => {
            this.load(true);
          }, 280);
        },

  prevPage() {
          const limit = parseInt(document.getElementById('dl-limit-select')?.value || '50', 10) || 50;
          if (this._offset <= 0) return;
          this._offset = Math.max(0, this._offset - limit);
          this.load(true);
        },

  nextPage() {
          const limit = parseInt(document.getElementById('dl-limit-select')?.value || '50', 10) || 50;
          if (this._offset + limit >= this._totalCount) return;
          this._offset += limit;
          this.load(true);
        },

  _getFilterQueryString(includePaging = true) {
          const search = (document.getElementById('dl-search-inp')?.value || '').trim();
          const source = (document.getElementById('dl-source-select')?.value || 'incident').trim();
          const conf = (document.getElementById('dl-conf-select')?.value || '').trim();
          const limit = parseInt(document.getElementById('dl-limit-select')?.value || '50', 10) || 50;

          const params = new URLSearchParams();
          if (source) params.set('source', source);
          if (search) params.set('search', search);
          if (conf) params.set('conf', conf);
          if (includePaging) {
            params.set('limit', String(limit));
            params.set('offset', String(this._offset));
          }
          return params.toString();
        },

  async loadStats(qs) {
          try {
            const resp = await this._authFetch(`/api/ai_decision_logs/stats?${qs}`);
            if (!resp.ok) return;
            const s = await resp.json();
            if (!s) return;

            const totalInc = Number(s.total_incident_logs || 0);
            const totalChat = Number(s.total_chat_logs || 0);
            const totalFiltered = Number(s.total_filtered || 0);
            setEl('dl-kpi-total', totalFiltered.toLocaleString('id-ID'));
            setEl('dl-kpi-chat-note', `${totalInc.toLocaleString('id-ID')} insiden · ${totalChat} chat terfilter`);
            setEl('dl-kpi-conf', Number(s.avg_confidence || 0).toFixed(1) + '%');
            setEl('dl-kpi-latency', Math.round(Number(s.avg_decision_ms || 0)) + ' ms');
            setEl('dl-kpi-consensus', `${s.consensus_count || 0} / ${s.fallback_count || 0}`);
            setEl('dl-kpi-fallback-sub', `${s.consensus_count || 0} LLM/Engine · ${s.fallback_count || 0} Rule Fallback`);
            setEl('dl-kpi-audit', Number(s.immutable_audit_count || 0).toLocaleString('id-ID'));
            setEl('dl-kpi-audit-sub', `${s.ai_audit_trail_count || 0} pipeline · ${s.immutable_audit_count || 0} immutable`);
          } catch (e) {
            console.warn('Failed to load AI decision log stats:', e);
          }
        }
});
window.Modules["4_ai_lifecycle"]["ai_decision_logs"] = window.Panels.ai_decision_logs;
