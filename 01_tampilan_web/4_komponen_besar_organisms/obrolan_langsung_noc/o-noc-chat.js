/* organisms/o-noc-chat.js — Core WS & Session State */
var NocChat = {
  socket: null,
  _reconnectTimer: null,
  sessions: [],
  activeSession: null,
  messages: [],
  selectedTab: 'ALL',
  searchQuery: '',
  attachments: [],
  typingTimer: null,

  _getToken() {
    return sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || '';
  },

  _getCurrentRole() {
    return String(
      window.currentUserRole ||
      sessionStorage.getItem('noc_user_role') ||
      localStorage.getItem('noc_user_role') ||
      sessionStorage.getItem('role') ||
      ''
    ).toLowerCase().trim();
  },

  _authHeaders(isMultipart = false) {
    const headers = { 'Accept': 'application/json' };
    if (!isMultipart) {
      headers['Content-Type'] = 'application/json';
    }
    const token = this._getToken();
    if (token) {
      headers['Authorization'] = 'Bearer ' + token;
      headers['X-CSRF-Token'] = token;
    }
    return headers;
  },

  async _authFetch(url, opts = {}) {
    const isMultipart = opts.body instanceof FormData;
    const headers = { ...this._authHeaders(isMultipart), ...(opts.headers || {}) };
    return fetch(url, { ...opts, headers });
  },

  init() {
    this.connectWS();
    this.loadSessions();
  },

  connectWS() {
    if (this.socket && (this.socket.readyState === WebSocket.OPEN || this.socket.readyState === WebSocket.CONNECTING)) {
      return;
    }
    if (this._reconnectTimer) {
      clearTimeout(this._reconnectTimer);
      this._reconnectTimer = null;
    }

    const wsToken = this._getToken();
    if (!wsToken) {
      // Wait for JWT auth bootstrap before opening WebSocket
      this._reconnectTimer = setTimeout(() => this.connectWS(), 2000);
      return;
    }

    try {
      const protocol = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
      const wsUrl = protocol + window.location.host + '/ws/operator_chat?operator_id=NOC_OPERATOR';
      this.socket = new WebSocket(wsUrl, ['bearer', wsToken]);

      this.socket.onopen = () => {
        console.debug(' [CHAT] Connected to Enterprise Chat WebSocket (/ws/operator_chat)');
      };

      this.socket.onmessage = (event) => {
        try {
          const ev = JSON.parse(event.data);
          this.handleSocketEvent(ev);
        } catch (e) {
          console.warn(' [CHAT] Invalid WS payload:', e);
        }
      };

      this.socket.onclose = () => {
        this.socket = null;
        if (this._reconnectTimer) clearTimeout(this._reconnectTimer);
        this._reconnectTimer = setTimeout(() => this.connectWS(), 5000);
      };
    } catch (e) {
      console.warn(' [CHAT] WebSocket init error:', e);
    }
  },

  async loadSessions() {
    try {
      const [respChat, respFleet] = await Promise.all([
        this._authFetch('/api/enterprise/chat/sessions').catch(() => null),
        this._authFetch('/api/fleet/admin/devices').catch(() => null)
      ]);

      let chatSessions = [];
      if (respChat && respChat.ok) {
        const parsed = await respChat.json().catch(() => []);
        if (Array.isArray(parsed)) chatSessions = parsed;
      }

      let registeredFleet = [];
      if (respFleet && respFleet.ok) {
        const rawFleet = await respFleet.json().catch(() => []);
        registeredFleet = Array.isArray(rawFleet)
          ? rawFleet
          : (Array.isArray(rawFleet?.devices) ? rawFleet.devices : []);
      }

      const sessionMap = new Map();
      chatSessions.forEach(s => {
        const pcName = (s.pc_name === 'MKT-NUC' ? 'PC-MKT-NUC' : (s.pc_name || s.client_id || '')).trim();
        const key = pcName.toLowerCase();
        if (!key) return;
        s.pc_name = pcName;
        sessionMap.set(key, s);
      });

      registeredFleet.forEach(dev => {
        const devName = (dev.pc_name || dev.name || dev.hostname || '').trim();
        const pcKey = devName.toLowerCase();
        if (!pcKey) return;
        const isOnline = dev.status === 'ONLINE' || dev.online === true;
        if (!sessionMap.has(pcKey)) {
          sessionMap.set(pcKey, {
            id: 'fleet-' + (dev.id || devName),
            client_id: devName,
            pc_name: devName,
            status: isOnline ? 'ACTIVE' : 'CLOSED',
            client_online: isOnline,
            ip: dev.ip || '',
            site: dev.site || dev.location || 'HQ',
            updated_at: dev.last_seen || new Date().toISOString()
          });
        } else {
          const existing = sessionMap.get(pcKey);
          if (existing.client_online === undefined) existing.client_online = isOnline;
          existing.ip = existing.ip || dev.ip || '';
          existing.site = existing.site || dev.site || dev.location || '';
        }
      });

      this.sessions = Array.from(sessionMap.values());
      this.renderSessions();

      // Auto-select first session when panel #p-chat is active and no session is selected yet
      const chatPanel = document.getElementById('p-chat');
      if (!this.activeSession && this.sessions.length > 0 && chatPanel && chatPanel.classList.contains('active')) {
        this.selectSession(this.sessions[0]);
      }
    } catch (err) {
      console.error('Failed to load chat sessions & registered fleet:', err);
    }
  },

  setTab(tab, el) {
    this.selectedTab = tab;
    document.querySelectorAll('.chat-sidebar-tab').forEach(btn => btn.classList.remove('active'));
    if (el) el.classList.add('active');
    this.renderSessions();
  },

  searchSessions(q) {
    this.searchQuery = String(q || '').toLowerCase().trim();
    this.renderSessions();
  },

  renderSessions() {
    const container = document.getElementById('chat-sessions-list');
    if (!container) return;
    container.innerHTML = '';

    const filtered = (this.sessions || []).filter(s => {
      const st = String(s.status || '').toUpperCase();
      if (this.selectedTab !== 'ALL') {
        if (this.selectedTab === 'ACTIVE' && st !== 'ACTIVE' && st !== 'OPEN' && st !== 'ONLINE' && !s.client_online) return false;
        if (this.selectedTab === 'WAITING_OPERATOR' && st !== 'WAITING_OPERATOR') return false;
        if (this.selectedTab === 'CLOSED' && st !== 'CLOSED' && st !== 'OFFLINE') return false;
      }
      if (this.searchQuery) {
        const q = this.searchQuery;
        const nameMatch = (s.pc_name || '').toLowerCase().includes(q);
        const clientMatch = (s.client_id || '').toLowerCase().includes(q);
        const ipMatch = (s.ip || '').toLowerCase().includes(q);
        const siteMatch = (s.site || '').toLowerCase().includes(q);
        const statusStr = s.client_online || st === 'ONLINE' ? 'online' : 'offline';
        const statusMatch = statusStr.includes(q) || st.toLowerCase().includes(q);
        if (!nameMatch && !clientMatch && !ipMatch && !siteMatch && !statusMatch) {
          return false;
        }
      }
      return true;
    });

    if (filtered.length === 0) {
      container.innerHTML = `<div style="padding:16px;text-align:center;color:#64748b;font-size:12px">Tidak ada PC / sesi chat yang cocok.</div>`;
      return;
    }

    const isSuperadmin = this._getCurrentRole() === 'superadmin';

    filtered.forEach((s, idx) => {
      const activeClass = this.activeSession && (this.activeSession.client_id === s.client_id || this.activeSession.pc_name === s.pc_name) ? 'active' : '';
      const item = document.createElement('div');
      item.className = `chat-session-item ${activeClass}`;
      item.onclick = () => this.selectSession(s);

      const st = String(s.status || '').toUpperCase();
      let statusText = st || (s.client_online ? 'Online' : 'Offline');
      let statusClass = 'chat-status-open';
      if (st === 'WAITING_OPERATOR') {
        statusText = 'Menunggu';
        statusClass = 'chat-status-waiting';
      } else if (st === 'ACTIVE' || st === 'OPEN' || st === 'ONLINE' || s.client_online) {
        statusText = s.client_online ? 'Aktif · Online' : 'Aktif';
        statusClass = 'chat-status-active';
      } else if (st === 'CLOSED' || st === 'OFFLINE' || !s.client_online) {
        statusText = st === 'CLOSED' ? 'Selesai' : 'Offline';
        statusClass = 'chat-status-closed';
      }

      const dateStr = s.updated_at ? new Date(s.updated_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '--:--';
      const subMeta = [s.ip, s.site].filter(Boolean).join(' · ') || ((s.client_id || '').length > 16 ? s.client_id.substring(0, 14) + '...' : (s.client_id || '-'));

      const safePC = this.escapeHTML(s.pc_name || 'CLIENT-PC');
      const safeClient = this.escapeHTML(s.client_id || '');
      const safeSub = this.escapeHTML(subMeta);
      const safeStatus = this.escapeHTML(statusText);
      const safeDate = this.escapeHTML(dateStr);

      let deleteBtnHtml = '';
      if (isSuperadmin) {
        deleteBtnHtml = `<button class="btn btn-ghost btn-xs btn-del-session" data-session-idx="${idx}" style="color:#ef4444;padding:2px 6px;margin-left:4px;cursor:pointer" title="Hapus Sesi PC (Superadmin Only)"><i class="fa-solid fa-trash"></i></button>`;
      }

      item.innerHTML = `
        <div class="chat-session-item-header">
          <span class="chat-session-item-title">${safePC} ${deleteBtnHtml}</span>
          <span class="chat-session-item-status ${statusClass}">${safeStatus}</span>
        </div>
        <div style="display:flex;justify-content:space-between;font-size:11px;color:#94a3b8">
          <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:170px" title="${safeClient}">${safeSub}</span>
          <span>${safeDate}</span>
        </div>
      `;

      const delBtn = item.querySelector('.btn-del-session');
      if (delBtn) {
        delBtn.addEventListener('click', (ev) => {
          ev.stopPropagation();
          this.deleteSession(s.client_id, s.pc_name || s.client_id);
        });
      }

      container.appendChild(item);
    });
  },
};
window.NocChat = NocChat;
window.UI = window.UI || {};
window.UI.Organisms = window.UI.Organisms || {};
window.UI.Organisms.NocChat = NocChat;
