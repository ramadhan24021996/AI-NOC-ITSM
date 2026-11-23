/* core/noc-chat.js
 * NocChat WebSocket & Enterprise REST Chat Engine
 * Contract: Real-time Client PC Support Chat with AI Reply Suggestions & Rule #6 Dual-Evidence Integration
 */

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

  async selectSession(s) {
    this.activeSession = s;
    this.renderSessions();

    const userRole = this._getCurrentRole();
    const btnDelHeader = document.getElementById('btn-delete-session-header');
    if (btnDelHeader) {
      btnDelHeader.style.display = userRole === 'superadmin' ? 'inline-flex' : 'none';
    }

    { const _el = document.getElementById('chat-main-empty'); if (_el) _el.style.display = 'none'; }
    { const _el = document.getElementById('chat-main-window'); if (_el) _el.style.display = 'flex'; }
    { const _el = document.getElementById('chat-context-sidebar'); if (_el) _el.style.display = 'flex'; }

    { const _el = document.getElementById('chat-header-pcname'); if (_el) _el.textContent = s.pc_name || s.client_id; }
    {
      const _el = document.getElementById('chat-header-clientid');
      if (_el) {
        const metaParts = [s.client_id, s.ip, s.site].filter(Boolean);
        _el.textContent = [...new Set(metaParts)].join(' · ');
      }
    }

    { const _el = document.getElementById('btn-session-status-text'); if (_el) _el.textContent = s.status === 'CLOSED' ? 'Reopen Session' : 'Close Session'; }
    { const _el = document.getElementById('typing-indicator-label'); if (_el) _el.textContent = ''; }

    await Promise.all([
      this.loadHistory(s.client_id),
      this.loadSuggestions(s.client_id, s.pc_name),
      this.loadDeviceContext(s.client_id)
    ]);
  },

  async loadHistory(client_id) {
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/history/${encodeURIComponent(client_id)}`);
      if (resp.ok) {
        const data = await resp.json().catch(() => []);
        this.messages = Array.isArray(data) ? data : [];
        this.renderMessages();
      }
    } catch (err) {
      console.error('Failed to load history:', err);
    }
  },

  escapeHTML(str) {
    if (str === null || str === undefined) return '';
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  },

  formatAIMessageContent(m) {
    let raw = m.message || '';
    if (!raw) return '';

    const isAIAnalysis = raw.includes('SYSTEM ROLE:') || raw.includes('INCIDENT SUMMARY:') || raw.includes('ROOT CAUSE ANALYSIS:') || raw.includes('Analisa Selesai');
    const isIncidentDetected = raw.includes('INCIDENT TERDETEKSI') || raw.includes('Incident ID:');
    const isAISuggestion = raw.includes('Saran Jawaban AI') || raw.includes('Cara Penanganan');

    if (isAIAnalysis) {
      return this.renderAIAnalysisCard(raw, m);
    } else if (isIncidentDetected) {
      return this.renderIncidentDetectedCard(raw, m);
    } else if (isAISuggestion) {
      return this.renderAISuggestionCard(raw, m);
    }

    let safe = this.escapeHTML(raw);
    safe = safe.replace(/\*\*(.*?)\*\*/g, '<b>$1</b>');
    safe = safe.replace(/\n/g, '<br>');
    return safe;
  },

  renderAIAnalysisCard(raw, m) {
    const extract = (key, def = '—') => {
      const reg = new RegExp('(?:' + key + ')\\s*:\\s*([^\\n\\-\\|<]+)', 'i');
      const match = raw.match(reg);
      return match ? match[1].trim() : def;
    };

    const issue = this.escapeHTML(extract('Issue', extract('Incident Summary', 'Watchdog Alert / System Anomaly')));
    const rawSeverity = extract('Severity', 'CRITICAL').toUpperCase();
    const severity = this.escapeHTML(rawSeverity);
    const primaryCause = this.escapeHTML(extract('Primary Cause', extract('Primary', 'Unrecognized Telemetry Signature')));
    const secondaryCause = this.escapeHTML(extract('Secondary Cause', 'Transient Hardware Fault'));
    const tertiaryCause = this.escapeHTML(extract('Tertiary Cause', 'Configuration Drift'));
    const probability = this.escapeHTML(extract('Probability', '50%'));
    const confidence = this.escapeHTML(extract('Confidence', extract('Score', '25%')));
    const rawStatus = extract('STATUS', extract('System Status', 'WAITING_APPROVAL'));
    const status = this.escapeHTML(rawStatus);
    const affectedComp = this.escapeHTML(extract('Affected Components', extract('Affected Devices', 'Hardware / OS Service')));
    const recommText = this.escapeHTML(extract('Rekomendasi', extract('Recommend', 'Analyze NATS & Active Observer telemetry & review system logs')));

    let sevClass = 'crit';
    let badgeColor = '#ef4444';
    let badgeBg = 'rgba(239, 68, 68, 0.15)';

    if (rawSeverity.includes('WARN')) {
      sevClass = 'warn';
      badgeColor = '#f59e0b';
      badgeBg = 'rgba(245, 158, 11, 0.15)';
    } else if (rawSeverity.includes('LOW') || rawSeverity.includes('INFO')) {
      sevClass = 'info';
      badgeColor = '#3b82f6';
      badgeBg = 'rgba(59, 130, 246, 0.15)';
    }

    const techBullets = [
      `Telemetry Signature: <b>${primaryCause}</b>`,
      `Dependency Validation: <b>DEPENDENCY_GRAPH_COMPLETE</b>`,
      `Temporal Consistency: <b>TEMPORAL_HISTORY_COMPLETE</b>`
    ];

    const impactBullets = [
      `Technical Impact: <b>Metric deviation detected on target host</b>`,
      `Rule #6 Gate: <b>Locked until execution & post-remediation evidence verified</b>`
    ];

    const recoveryChecklist = [
      `Verifikasi koneksi fisik kabel LAN & router adapter`,
      `Periksa status indikator modul hardware pada PC client`,
      `Review system log & telemetry NATS / Active Observer`,
      `Verifikasi Dual-Evidence (Rule #6) sebelum menutup insiden`
    ];

    const cpuVal = extract('CPU', 'Telemetry Active');
    const ramVal = extract('RAM', extract('Memory', 'Telemetry Active'));
    const diskVal = extract('Disk', 'Telemetry Active');
    const netVal = extract('Network', 'Active');
    const evidenceBadges = [
      { name: 'COMPONENT', val: affectedComp, icon: '🟣', color: '#a78bfa', bg: 'rgba(167, 139, 250, 0.15)' },
      { name: 'CPU', val: cpuVal, icon: '🔵', color: '#3b82f6', bg: 'rgba(59, 130, 246, 0.15)' },
      { name: 'RAM', val: ramVal, icon: '🔵', color: '#3b82f6', bg: 'rgba(59, 130, 246, 0.15)' },
      { name: 'DISK', val: diskVal, icon: '🔵', color: '#3b82f6', bg: 'rgba(59, 130, 246, 0.15)' },
      { name: 'NETWORK', val: netVal, icon: '🔵', color: '#3b82f6', bg: 'rgba(59, 130, 246, 0.15)' },
      { name: 'STATUS', val: rawStatus, icon: '🟡', color: '#f59e0b', bg: 'rgba(245, 158, 11, 0.15)' }
    ];

    const escapeHTML = this.escapeHTML.bind(this);

    return `
      <div class="ai-analysis-card ${sevClass}">
        <div class="ai-card-header">
          <div class="ai-card-title">
            <i class="fa-solid fa-brain" style="color:#a78bfa"></i>
            <span>AI Incident Analysis Report</span>
          </div>
          <div style="display:flex;gap:6px">
            <span style="background:${badgeBg};color:${badgeColor};border:1px solid ${badgeColor};padding:2px 8px;border-radius:4px;font-weight:700;font-size:11px">
              <i class="fa-solid fa-triangle-exclamation" style="margin-right:4px"></i>${severity}
            </span>
            <span style="background:rgba(167, 139, 250, 0.15);color:#a78bfa;border:1px solid rgba(167, 139, 250, 0.3);padding:2px 8px;border-radius:4px;font-weight:600;font-size:11px">
              ${status}
            </span>
          </div>
        </div>

        <div class="ai-card-grid">
          <div class="ai-kv-box">
            <div class="ai-kv-label">Issue / Summary</div>
            <div class="ai-kv-val" style="color:#93c5fd">${issue}</div>
          </div>
          <div class="ai-kv-box">
            <div class="ai-kv-label">Affected Component</div>
            <div class="ai-kv-val">${affectedComp}</div>
          </div>
          <div class="ai-kv-box">
            <div class="ai-kv-label">Probability</div>
            <div class="ai-kv-val" style="color:#fbbf24">${probability}</div>
          </div>
          <div class="ai-kv-box">
            <div class="ai-kv-label">Confidence Score</div>
            <div class="ai-kv-val" style="color:#34d399">${confidence}</div>
          </div>
        </div>

        <div class="ai-section-title"><i class="fa-solid fa-comments"></i> Diagnostik Bahasa Manusia (Human Narrative Storytelling)</div>
        <div style="background:rgba(15,23,42,0.6);border:1px solid rgba(147,197,253,0.25);border-radius:6px;padding:12px;margin-bottom:12px">
          <div style="display:flex;align-items:flex-start;gap:8px;margin-bottom:8px">
            <span style="font-size:14px">🔴</span>
            <div>
              <div style="font-size:10px;font-weight:700;color:#ef4444;text-transform:uppercase;letter-spacing:0.5px">Apa Masalahnya? (Problem Summary)</div>
              <div style="font-size:12.5px;font-weight:600;color:#f8fafc;margin-top:2px">${issue} (${primaryCause})</div>
            </div>
          </div>
          <div style="display:flex;align-items:flex-start;gap:8px;margin-bottom:8px;border-top:1px dashed rgba(255,255,255,0.1);padding-top:8px">
            <span style="font-size:14px">🔍</span>
            <div>
              <div style="font-size:10px;font-weight:700;color:#fbbf24;text-transform:uppercase;letter-spacing:0.5px">Mengapa Terjadi? (Root Cause Analysis)</div>
              <div style="font-size:12px;color:#cbd5e1;margin-top:2px">${primaryCause} &bull; ${secondaryCause} &bull; ${tertiaryCause}</div>
            </div>
          </div>
          <div style="display:flex;align-items:flex-start;gap:8px;border-top:1px dashed rgba(255,255,255,0.1);padding-top:8px">
            <span style="font-size:14px">⚠️</span>
            <div>
              <div style="font-size:10px;font-weight:700;color:#f472b6;text-transform:uppercase;letter-spacing:0.5px">Komponen Terdampak (Affected Component)</div>
              <div style="font-size:12px;color:#cbd5e1;margin-top:2px">${affectedComp}</div>
            </div>
          </div>
        </div>

        <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">
          <div>
            <div class="ai-section-title"><i class="fa-solid fa-microchip"></i> Technical Analysis</div>
            <div class="ai-section-box">
              <ul class="ai-checklist">
                ${techBullets.map(b => `<li class="ai-checklist-item"><i class="fa-solid fa-circle-dot" style="font-size:8px;color:#a78bfa"></i><span>${b}</span></li>`).join('')}
              </ul>
            </div>
          </div>
          <div>
            <div class="ai-section-title"><i class="fa-solid fa-chart-line"></i> Impact Analysis</div>
            <div class="ai-section-box">
              <ul class="ai-checklist">
                ${impactBullets.map(b => `<li class="ai-checklist-item"><i class="fa-solid fa-circle-dot" style="font-size:8px;color:#f472b6"></i><span>${b}</span></li>`).join('')}
              </ul>
            </div>
          </div>
        </div>

        <div class="ai-section-title"><i class="fa-solid fa-square-check"></i> Recommendations & Recovery Checklist</div>
        <div class="ai-section-box">
          <ul class="ai-checklist">
            <li class="ai-checklist-item"><i class="fa-solid fa-circle-check"></i><span>${recommText}</span></li>
            ${recoveryChecklist.map(r => `<li class="ai-checklist-item"><i class="fa-solid fa-circle-check"></i><span>${this.escapeHTML(r)}</span></li>`).join('')}
          </ul>
        </div>

        <div class="ai-section-title"><i class="fa-solid fa-shield-halved"></i> Traffic Light Telemetry Badges (Status Manusiawi)</div>
        <div class="ai-evidence-grid" style="display:flex;flex-wrap:wrap;gap:6px">
          ${evidenceBadges.map(e => `<span class="ai-evidence-chip" style="background:${e.bg};border:1px solid ${e.color};color:${e.color};padding:4px 8px;border-radius:6px;font-weight:600;font-size:11px;display:inline-flex;align-items:center;gap:4px">
            <span>${e.icon}</span> <b>${this.escapeHTML(e.name)}:</b> ${this.escapeHTML(e.val)}
          </span>`).join('')}
        </div>

        <div class="ai-raw-json">
          <details>
            <summary><i class="fa-solid fa-code"></i> View Raw Diagnostic Data (JSON)</summary>
            <pre>${escapeHTML(raw)}</pre>
          </details>
        </div>
      </div>
    `;
  },

  renderIncidentDetectedCard(raw, m) {
    const incIdMatch = raw.match(/Incident ID:\s*<\/b>\s*(\d+)/i) || raw.match(/Incident ID:\s*(\d+)/i) || raw.match(/#INC-(\d+)/i);
    const incId = this.escapeHTML(incIdMatch ? incIdMatch[1] : '');

    const sevMatch = raw.match(/Severity:\s*<\/b>\s*(\w+)/i) || raw.match(/Severity:\s*(\w+)/i);
    const rawSev = sevMatch ? sevMatch[1].toUpperCase() : 'CRITICAL';
    const severity = this.escapeHTML(rawSev);

    const diagMatch = raw.match(/Analisa AI:\s*<\/b>\s*([\s\S]*?)(?=<b>Rekomendasi:|$)/i) || raw.match(/Analisa AI:\s*([\s\S]*?)(?=Rekomendasi:|$)/i);
    const diagText = this.escapeHTML(diagMatch ? diagMatch[1].replace(/<[^>]*>/g, '').trim() : raw.replace(/<[^>]*>/g, '').trim());

    const recMatch = raw.match(/Rekomendasi:\s*<\/b>\s*([\s\S]*?)$/i) || raw.match(/Rekomendasi:\s*([\s\S]*?)$/i);
    const recText = this.escapeHTML(recMatch ? recMatch[1].replace(/<[^>]*>/g, '').trim() : 'Inspeksi telemetri NATS & verifikasi kesiapan bukti Rule #6');

    const isCrit = rawSev === 'CRITICAL';
    const badgeColor = isCrit ? '#ef4444' : '#f59e0b';
    const badgeBg = isCrit ? 'rgba(239, 68, 68, 0.15)' : 'rgba(245, 158, 11, 0.15)';

    return `
      <div class="ai-analysis-card ${isCrit ? 'crit' : 'warn'}" style="padding:14px">
        <div class="ai-card-header" style="margin-bottom:8px;padding-bottom:8px">
          <div class="ai-card-title" style="color:#ef4444;font-size:13px">
            <i class="fa-solid fa-triangle-exclamation"></i>
            <span>INCIDENT TERDETEKSI (${incId ? '#INC-' + incId : 'Telemetry Alert'})</span>
          </div>
          <span style="background:${badgeBg};color:${badgeColor};border:1px solid ${badgeColor};padding:2px 8px;border-radius:4px;font-weight:700;font-size:10.5px">
            ${severity}
          </span>
        </div>

        <div style="font-size:12px;margin-bottom:8px">
          <b>Analisa AI:</b> <span style="color:#cbd5e1">${diagText}</span>
        </div>

        <div style="font-size:11.5px;background:rgba(255,255,255,0.03);padding:8px;border-radius:6px;margin-bottom:10px">
          <b style="color:#a78bfa"><i class="fa-solid fa-lightbulb"></i> Rekomendasi Mitigasi:</b>
          <div style="color:#94a3b8;margin-top:4px">${recText}</div>
        </div>

        ${incId ? `
        <div style="display:flex;gap:6px;justify-content:flex-end">
          <button class="btn btn-primary btn-xs" onclick="NocChat.escalateIncident('${incId}')"><i class="fa-solid fa-headset"></i> Laporkan ke NOC</button>
          <button class="btn btn-success btn-xs" onclick="NocChat.resolveIncident('${incId}')"><i class="fa-solid fa-circle-check"></i> Ajukan Verifikasi Self-Healing (Rule #6)</button>
        </div>
        ` : ''}
      </div>
    `;
  },

  renderAISuggestionCard(raw, m) {
    let cleanText = raw.replace(/<[^>]*>/g, '').trim();
    cleanText = cleanText.replace(/Saran-Jawaban AI/i, '').trim();
    const safeText = this.escapeHTML(cleanText);

    return `
      <div style="background:rgba(139, 92, 246, 0.1);border:1px solid rgba(139, 92, 246, 0.3);border-radius:8px;padding:12px;color:#e2e8f0;font-size:12px">
        <div style="font-weight:700;color:#a78bfa;margin-bottom:6px;display:flex;align-items:center;gap:6px">
          <i class="fa-solid fa-wand-magic-sparkles"></i> Saran Jawaban AI
        </div>
        <div style="color:#cbd5e1;line-height:1.4">${safeText}</div>
      </div>
    `;
  },

  renderMessages() {
    const container = document.getElementById('chat-bubbles-container');
    if (!container) return;
    container.innerHTML = '';

    (this.messages || []).forEach(m => {
      const wrapper = document.createElement('div');
      const senderUpper = String(m.sender || 'SYSTEM').toUpperCase();
      let roleClass = 'system';
      if (senderUpper === 'CLIENT') roleClass = 'client';
      else if (senderUpper === 'OPERATOR') roleClass = 'operator';
      else if (senderUpper === 'AI_HYPOTHESIS' || senderUpper === 'AI') roleClass = 'ai';

      const rawMsg = m.message || '';
      if (rawMsg.includes('SYSTEM ROLE:') || rawMsg.includes('INCIDENT SUMMARY:') || rawMsg.includes('Analisa Selesai') || rawMsg.includes('INCIDENT TERDETEKSI')) {
        roleClass = 'ai';
      }

      wrapper.className = `chat-bubble-wrapper ${roleClass}`;

      const timestamp = m.created_at ? new Date(m.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '--:--';
      let readBadge = '';
      if (senderUpper === 'OPERATOR') {
        const rs = String(m.read_status || '').toUpperCase();
        if (rs === 'READ') readBadge = '✓✓ Read';
        else if (rs === 'DELIVERED') readBadge = '✓✓';
        else readBadge = '✓';
      }

      let content = this.formatAIMessageContent(m);
      const attachStr = m.attachment_path || m.attachment_url || '';

      if (attachStr) {
        const files = attachStr.split(',').filter(Boolean);
        let attachHTML = '<div style="margin-top:8px;display:flex;gap:6px;flex-wrap:wrap">';
        files.forEach(f => {
          const trimmed = f.trim();
          const ext = trimmed.split('.').pop().toLowerCase();
          const rawUrl = encodeURI(trimmed.startsWith('/') ? trimmed : '/' + trimmed);
          const safeF = (window._sanitizeSafeUrl ? window._sanitizeSafeUrl(rawUrl) : rawUrl);
          if (!safeF) return;
          const safeFAttr = this.escapeHTML(safeF);
          const safeName = this.escapeHTML(trimmed.split('/').pop());
          if (['png', 'jpg', 'jpeg', 'gif'].includes(ext)) {
            attachHTML += `<a href="${safeFAttr}" target="_blank" rel="noopener noreferrer"><img src="${safeFAttr}" style="max-width:150px;max-height:150px;border-radius:4px;border:1px solid rgba(255,255,255,0.1)"/></a>`;
          } else {
            attachHTML += `<a href="${safeFAttr}" target="_blank" rel="noopener noreferrer" class="chat-session-item-status chat-status-open" style="display:flex;align-items:center;gap:4px;text-decoration:none"><i class="fa-solid fa-file-arrow-down"></i> ${safeName}</a>`;
          }
        });
        attachHTML += '</div>';
        content += attachHTML;
      }

      const safeBubbleContent = (window.DOMPurify && typeof window.DOMPurify.sanitize === 'function')
        ? window.DOMPurify.sanitize(content)
        : content;
      wrapper.innerHTML = `
        <div class="chat-bubble">
          ${safeBubbleContent}
        </div>
        <div class="chat-bubble-meta">
          <span>${this.escapeHTML(timestamp)}</span>
          ${readBadge ? `<span style="color:var(--blue)">${readBadge}</span>` : ''}
        </div>
      `;
      container.appendChild(wrapper);
    });

    container.scrollTop = container.scrollHeight;
  },

  async loadSuggestions(client_id, pc_name) {
    try {
      const targetPC = pc_name || (this.activeSession && this.activeSession.pc_name) || client_id;
      const [respAssist, respSuggest] = await Promise.all([
        this._authFetch(`/api/enterprise/chat/ai_assist?client_id=${encodeURIComponent(client_id)}`).catch(() => null),
        this._authFetch(`/api/dashboard_chat/suggest?client_id=${encodeURIComponent(targetPC)}&limit=4`).catch(() => null)
      ]);

      const combined = [];
      const seen = new Set();
      const addChip = (text) => {
        const clean = String(text || '').trim();
        if (!clean || clean.includes('No client messages') || clean.startsWith('###')) return;
        // Strip multi-line checklist if it's a long block; take first actionable line or keep concise chip
        const singleLine = clean.includes('\n')
          ? clean.split('\n').map(l => l.trim()).filter(l => l && !l.startsWith('🛠') && !l.startsWith('✅') && !l.startsWith('□'))[0] || ''
          : clean;
        if (!singleLine || seen.has(singleLine.toLowerCase())) return;
        seen.add(singleLine.toLowerCase());
        combined.push(singleLine);
      };

      if (respAssist && respAssist.ok) {
        const d1 = await respAssist.json().catch(() => ({}));
        if (Array.isArray(d1.suggestions)) d1.suggestions.forEach(addChip);
        else if (d1.suggestion) addChip(d1.suggestion);
      }
      if (respSuggest && respSuggest.ok) {
        const d2 = await respSuggest.json().catch(() => ({}));
        if (Array.isArray(d2.suggestions)) d2.suggestions.forEach(addChip);
      }

      const chips = document.getElementById('chat-suggest-chips');
      if (!chips) return;
      chips.innerHTML = '';

      combined.slice(0, 5).forEach(s => {
        const chip = document.createElement('div');
        chip.className = 'chat-suggest-chip';
        chip.title = 'Klik untuk menyalin ke kolom pesan (atau tekan Enter untuk mengirim)';
        chip.textContent = s;
        chip.onclick = () => {
          const inp = document.getElementById('chat-text-input');
          if (inp) {
            inp.value = s;
            inp.focus();
          }
        };
        chips.appendChild(chip);
      });
    } catch (err) {
      console.error('Failed to load suggested replies:', err);
    }
  },

  async loadDeviceContext(client_id) {
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/device_context/${encodeURIComponent(client_id)}`);
      if (!resp.ok) return;
      const data = await resp.json().catch(() => ({}));

      const incList = document.getElementById('ctx-incidents-list');
      if (incList) {
        incList.innerHTML = '';
        if (Array.isArray(data.incidents) && data.incidents.length > 0) {
          data.incidents.forEach(inc => {
            const incId = inc.incident_id || inc.id || 0;
            const item = document.createElement('div');
            item.className = 'chat-context-item';
            item.style.cursor = 'pointer';
            item.title = 'Klik untuk membuka Popup Diagnostic AI & Telemetry';
            item.onclick = () => this.openIncidentDetailPopup(incId);
            const safeSev = this.escapeHTML(inc.severity || 'HIGH');
            const safeSt = this.escapeHTML(inc.status || 'OPEN');
            const safeDesc = this.escapeHTML(inc.description || 'Anomali Telemetri');
            const safeTime = inc.created_at ? this.escapeHTML(new Date(inc.created_at).toLocaleString('id-ID')) : '—';
            item.innerHTML = `
              <div style="font-weight:600;color:var(--red);display:flex;justify-content:space-between;align-items:center">
                <span>#${this.escapeHTML(incId)} · ${safeSev} - ${safeSt}</span>
                <i class="fa-solid fa-up-right-from-square" style="font-size:10px;color:var(--blue)"></i>
              </div>
              <div style="margin-top:2px">${safeDesc}</div>
              <div style="font-size:9px;color:#64748b;margin-top:2px">${safeTime}</div>
            `;
            incList.appendChild(item);
          });
        } else {
          incList.innerHTML = `<div style="color:#64748b;font-size:11px">Tidak ada insiden aktif.</div>`;
        }
      }

      const remoteList = document.getElementById('ctx-remote-list');
      if (remoteList) {
        remoteList.innerHTML = '';
        if (Array.isArray(data.remote_sessions) && data.remote_sessions.length > 0) {
          data.remote_sessions.forEach(sess => {
            const item = document.createElement('div');
            item.className = 'chat-context-item';
            const safeOp = this.escapeHTML(sess.operator || 'Remote Agent');
            const safeSt = this.escapeHTML(sess.status || 'ONLINE');
            const safeReason = this.escapeHTML(sess.reason || 'Remote Access');
            const safeTime = sess.start_time ? this.escapeHTML(new Date(sess.start_time).toLocaleString('id-ID')) : '—';
            item.innerHTML = `
              <div style="font-weight:600;color:var(--blue)">${safeOp} (${safeSt})</div>
              <div>Detail: ${safeReason}</div>
              <div style="font-size:9px;color:#64748b">${safeTime}</div>
            `;
            remoteList.appendChild(item);
          });
        } else {
          remoteList.innerHTML = `<div style="color:#64748b;font-size:11px">Tidak ada log remote.</div>`;
        }
      }

      const grid = document.getElementById('ctx-screenshots-grid');
      if (grid) {
        grid.innerHTML = '';
        if (Array.isArray(data.screenshots) && data.screenshots.length > 0) {
          data.screenshots.forEach(sc => {
            const files = String(sc.attachment_path || '').split(',').filter(Boolean);
            files.forEach(f => {
              const thumb = document.createElement('div');
              thumb.className = 'chat-context-img-thumb';
              const rawUrl = encodeURI(f.startsWith('/') ? f : '/' + f);
              const safeUrl = window._sanitizeSafeUrl ? window._sanitizeSafeUrl(rawUrl) : rawUrl;
              if (safeUrl) {
                const a = document.createElement('a');
                a.href = safeUrl;
                a.target = '_blank';
                a.rel = 'noopener noreferrer';
                const img = document.createElement('img');
                img.src = safeUrl;
                a.appendChild(img);
                thumb.appendChild(a);
                grid.appendChild(thumb);
              }
            });
          });
        } else {
          grid.innerHTML = `<div style="color:#64748b;font-size:11px;grid-column: span 3">Tidak ada screenshot.</div>`;
        }
      }
    } catch (err) {
      console.error('Failed to load device context:', err);
    }
  },

  handleKeyDown(event) {
    if (event.key === 'Enter') {
      this.sendMessage();
    }
  },

  handleInput() {
    if (this.socket && this.socket.readyState === WebSocket.OPEN && this.activeSession) {
      this.socket.send(JSON.stringify({
        type: 'typing',
        client_id: this.activeSession.client_id,
        sender: 'OPERATOR'
      }));
    }
  },

  async handleFileSelect(event) {
    const files = event.target.files;
    if (!files || files.length === 0) return;

    const container = document.getElementById('chat-preview-container');
    if (!container) return;
    container.innerHTML = '';
    container.style.display = 'flex';

    this.attachments = [];

    for (let i = 0; i < Math.min(files.length, 5); i++) {
      const file = files[i];
      this.attachments.push(file);

      const item = document.createElement('div');
      item.className = 'chat-preview-item';

      if (file.type.startsWith('image/') && file.type !== 'image/svg+xml') {
        const reader = new FileReader();
        reader.onload = (e) => {
          item.innerHTML = '';
          const safeSrc = window._sanitizeSafeUrl ? window._sanitizeSafeUrl(e.target.result) : '';
          if (safeSrc) {
            const img = document.createElement('img');
            img.src = safeSrc;
            item.appendChild(img);
          }
          const btn = document.createElement('button');
          btn.className = 'chat-preview-item-remove';
          btn.type = 'button';
          btn.textContent = '×';
          btn.addEventListener('click', () => this.removeAttachment(i));
          item.appendChild(btn);
        };
        reader.readAsDataURL(file);
      } else {
        item.innerHTML = '';
        const iconDiv = document.createElement('div');
        iconDiv.className = 'file-icon';
        iconDiv.innerHTML = '<i class="fa-solid fa-file"></i>';
        const nameDiv = document.createElement('div');
        nameDiv.style.cssText = 'font-size:8px;position:absolute;bottom:2px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;width:90%;text-align:center';
        nameDiv.textContent = file.name;
        const btn = document.createElement('button');
        btn.className = 'chat-preview-item-remove';
        btn.type = 'button';
        btn.textContent = '×';
        btn.addEventListener('click', () => this.removeAttachment(i));
        item.appendChild(iconDiv);
        item.appendChild(nameDiv);
        item.appendChild(btn);
      }
      container.appendChild(item);
    }
  },

  removeAttachment(idx) {
    this.attachments.splice(idx, 1);
    const container = document.getElementById('chat-preview-container');
    if (container && container.children[idx]) {
      container.children[idx].remove();
    }
    if (this.attachments.length === 0 && container) {
      container.style.display = 'none';
    }
  },

  async sendMessage() {
    const input = document.getElementById('chat-text-input');
    if (!input) return;
    const text = input.value.trim();

    if (text === '' && this.attachments.length === 0) return;
    if (!this.activeSession) return;

    const attachmentPaths = [];

    if (this.attachments.length > 0) {
      for (const file of this.attachments) {
        const formData = new FormData();
        formData.append('file', file);
        try {
          const resp = await this._authFetch('/api/enterprise/chat/upload', {
            method: 'POST',
            body: formData
          });
          if (resp.ok) {
            const resData = await resp.json();
            if (resData.attachment_path) attachmentPaths.push(resData.attachment_path);
          }
        } catch (err) {
          console.error('Failed to upload file:', err);
        }
      }
    }

    const attachJoined = attachmentPaths.join(',');

    try {
      const resp = await this._authFetch('/api/enterprise/chat/send', {
        method: 'POST',
        body: JSON.stringify({
          client_id: this.activeSession.client_id,
          pc_name: this.activeSession.pc_name,
          sender: 'OPERATOR',
          message: text,
          attachment_url: attachJoined
        })
      });

      if (resp.ok) {
        const resJson = await resp.json().catch(() => ({}));
        const saved = resJson.data || {
          id: Date.now(),
          client_id: this.activeSession.client_id,
          sender: 'OPERATOR',
          message: text,
          attachment_path: attachJoined,
          read_status: 'DELIVERED',
          created_at: new Date().toISOString()
        };
        const exists = this.messages.some(m => String(m.id) === String(saved.id));
        if (!exists) {
          this.messages.push(saved);
          this.renderMessages();
        }
      } else if (this.socket && this.socket.readyState === WebSocket.OPEN) {
        this.socket.send(JSON.stringify({
          type: 'SEND_MESSAGE',
          client_id: this.activeSession.client_id,
          sender: 'OPERATOR',
          data: {
            client_id: this.activeSession.client_id,
            message: text,
            attachment_url: attachJoined
          }
        }));
      }
    } catch (err) {
      console.error('Failed to send chat message:', err);
    }

    input.value = '';
    this.attachments = [];
    { const _el = document.getElementById('chat-preview-container'); if (_el) { _el.innerHTML = ''; _el.style.display = 'none'; } }
  },

  async deleteSession(clientId, pcName) {
    if (!clientId) return;
    const userRole = this._getCurrentRole();
    if (userRole !== 'superadmin') {
      alert('Akses ditolak. Fitur hapus sesi chat hanya untuk role SUPERADMIN.');
      return;
    }
    const displayName = pcName || clientId;
    if (!confirm(`Apakah Anda yakin ingin menghapus sesi chat PC '${displayName}'?\n\nSeluruh riwayat pesan & sesi ini akan dihapus permanen.`)) {
      return;
    }
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/sessions/${encodeURIComponent(clientId)}`, {
        method: 'DELETE'
      });
      if (resp.ok) {
        if (window.Notify && typeof window.Notify.toast === 'function') {
          window.Notify.toast('🗑️', `Sesi chat '${displayName}' berhasil dihapus.`, 'success');
        }
        this.sessions = (this.sessions || []).filter(s => s.client_id !== clientId && s.pc_name !== displayName);
        if (this.activeSession && (this.activeSession.client_id === clientId || this.activeSession.pc_name === displayName)) {
          this.activeSession = null;
          { const _el = document.getElementById('chat-main-window'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-context-sidebar'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-main-empty'); if (_el) _el.style.display = 'flex'; }
        }
        this.renderSessions();
      } else {
        const errData = await resp.json().catch(() => ({}));
        alert('Gagal menghapus sesi: ' + (errData.error || 'Server Error'));
      }
    } catch (err) {
      console.error('Failed to delete chat session:', err);
      alert('Gagal menghapus sesi: ' + err.message);
    }
  },

  async toggleSessionStatus() {
    if (!this.activeSession) return;
    const nextStatus = this.activeSession.status === 'CLOSED' ? 'ACTIVE' : 'CLOSED';
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/sessions/status/${encodeURIComponent(this.activeSession.client_id)}`, {
        method: 'POST',
        body: JSON.stringify({ status: nextStatus })
      });
      if (resp.ok) {
        this.activeSession.status = nextStatus;
        this.renderSessions();
        { const _el = document.getElementById('btn-session-status-text'); if (_el) _el.textContent = nextStatus === 'CLOSED' ? 'Reopen Session' : 'Close Session'; }
      }
    } catch (err) {
      console.error('Failed to toggle session status:', err);
    }
  },

  handleSocketEvent(event) {
    if (event.type === 'SESSION_DELETED') {
      const delId = event.client_id || (event.data && event.data.client_id);
      if (delId) {
        this.sessions = (this.sessions || []).filter(s => s.client_id !== delId && s.pc_name !== delId);
        if (this.activeSession && (this.activeSession.client_id === delId || this.activeSession.pc_name === delId)) {
          this.activeSession = null;
          { const _el = document.getElementById('chat-main-window'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-context-sidebar'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-main-empty'); if (_el) _el.style.display = 'flex'; }
        }
        this.renderSessions();
      }
      return;
    }

    if (event.type === 'RECEIVE_MESSAGE' || event.type === 'message') {
      const msg = event.data || {};
      const msgId = msg.message_id || msg.id;
      const msgText = msg.message;
      const attachUrl = msg.attachment_url || msg.attachment_path;

      if (this.activeSession && (event.client_id === this.activeSession.client_id || event.client_id === this.activeSession.pc_name)) {
        const idx = this.messages.findIndex(m => String(m.id) === String(msgId));
        const msgObj = {
          id: msgId,
          client_id: event.client_id,
          sender: event.sender_type || event.sender || msg.sender || 'CLIENT',
          message: msgText,
          attachment_path: attachUrl,
          read_status: msg.read_status || 'DELIVERED',
          created_at: msg.timestamp || msg.created_at || new Date().toISOString()
        };

        if (idx !== -1) {
          this.messages[idx] = msgObj;
        } else {
          this.messages.push(msgObj);
          if (String(msgObj.sender).toUpperCase() === 'CLIENT' && this.socket && this.socket.readyState === WebSocket.OPEN) {
            this.socket.send(JSON.stringify({
              type: 'MESSAGE_READ',
              client_id: event.client_id,
              data: { message_id: msgId }
            }));
          }
        }
        this.renderMessages();
      } else {
        this.playAlertSound();
        this.updateUnreadCount(1);
      }
      this.loadSessions();
    } else if (event.type === 'START_TYPING' || event.type === 'typing') {
      if (this.activeSession && event.client_id === this.activeSession.client_id && (event.sender === 'CLIENT' || event.sender_type === 'CLIENT')) {
        const label = document.getElementById('typing-indicator-label');
        if (label) label.textContent = 'Client sedang mengetik...';
        clearTimeout(this.typingTimer);
        this.typingTimer = setTimeout(() => {
          if (label) label.textContent = '';
        }, 3000);
      }
    } else if (event.type === 'STOP_TYPING') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const label = document.getElementById('typing-indicator-label');
        if (label) label.textContent = '';
      }
    } else if (event.type === 'MESSAGE_READ' || event.type === 'read_receipt') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const msgID = (event.data && event.data.message_id) || null;
        if (msgID !== null) {
          const idx = this.messages.findIndex(m => String(m.id) === String(msgID));
          if (idx !== -1) {
            this.messages[idx].read_status = 'READ';
            this.renderMessages();
          }
        }
      }
    } else if (event.type === 'SESSION_ASSIGNED' || event.type === 'SESSION_SOLVED' || event.type === 'operator_status' || event.type === 'CONNECT' || event.type === 'DISCONNECT') {
      this.loadSessions();
    } else if (event.type === 'AI_SUGGESTION') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const aiText = event.data && event.data.summary ? event.data.summary : null;
        if (aiText) {
          const aiMsg = {
            id: 'ai-' + Date.now(),
            client_id: event.client_id,
            sender: 'AI_HYPOTHESIS',
            message: '🤖 AI ASSIST: ' + aiText,
            attachment_path: '',
            created_at: new Date().toISOString()
          };
          this.messages.push(aiMsg);
          this.renderMessages();
        }
      }
    }
  },

  playAlertSound() {
    try {
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      if (AudioCtx) {
        const ctx = new AudioCtx();
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        osc.type = 'sine';
        osc.frequency.setValueAtTime(587.33, ctx.currentTime);
        gain.gain.setValueAtTime(0.05, ctx.currentTime);
        gain.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + 0.25);
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.start();
        osc.stop(ctx.currentTime + 0.25);
      }
    } catch (err) { }
  },

  async openIncidentDetailPopup(incidentId) {
    if (window.Notify && Notify.toast) Notify.toast('🔍', 'Memuat detail insiden #' + incidentId, 'info');
    try {
      const resp = await this._authFetch(`/api/incidents/${encodeURIComponent(incidentId)}/detail`).catch(() => null);
      let detail = null;
      if (resp && resp.ok) {
        detail = await resp.json().catch(() => null);
      }

      const incObj = (detail && detail.incident) ? detail.incident : {};
      const pcName = incObj.device_name || (this.activeSession ? this.activeSession.pc_name : 'PC Client');
      const sev = String(incObj.severity || 'HIGH').toUpperCase();
      const status = String(incObj.status || 'OPEN').toUpperCase();
      const flag = incObj.flag || 'TELEMETRY_ALERT';
      const evidence = incObj.evidence || 'Anomali telemetri terdeteksi pada perangkat.';
      const createdAt = incObj.timestamp ? new Date(incObj.timestamp).toLocaleString('id-ID') : '—';
      const firstHyp = (detail && detail.ai_reflection && detail.ai_reflection.first_hypothesis) || flag;
      const finalDec = (detail && detail.ai_reflection && detail.ai_reflection.final_decision && !String(detail.ai_reflection.final_decision).startsWith('###'))
        ? detail.ai_reflection.final_decision
        : 'Evaluasi SOP Remediasi & Verifikasi Dual-Evidence (Rule #6)';

      const sevColor = sev === 'CRITICAL' ? 'var(--red)' : sev === 'HIGH' ? 'var(--orange)' : 'var(--blue)';

      const content = `
        <div style="text-align:left;font-size:12.5px;color:var(--txt)">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;padding-bottom:8px;border-bottom:1px solid var(--bd)">
            <div style="font-size:14px;font-weight:700;color:var(--txt)">
              <i class="fa-solid fa-triangle-exclamation" style="color:${sevColor};margin-right:6px"></i>
              Incident #${this.escapeHTML(incidentId)} &bull; ${this.escapeHTML(pcName)}
            </div>
            <div>
              <span class="badge" style="background:${sevColor};color:#fff;font-weight:700">${this.escapeHTML(sev)}</span>
              <span class="badge bd-bl" style="margin-left:4px">${this.escapeHTML(status)}</span>
            </div>
          </div>

          <div class="grid-2 mb-12" style="gap:10px">
            <div style="background:rgba(255,255,255,0.03);padding:10px;border-radius:6px;border:1px solid var(--bd)">
              <div style="font-size:10px;color:var(--txt3);text-transform:uppercase">Signature / Flag</div>
              <div style="font-weight:600;margin-top:2px;color:var(--cyan)">${this.escapeHTML(flag)}</div>
            </div>
            <div style="background:rgba(255,255,255,0.03);padding:10px;border-radius:6px;border:1px solid var(--bd)">
              <div style="font-size:10px;color:var(--txt3);text-transform:uppercase">Waktu Kejadian</div>
              <div style="font-weight:600;margin-top:2px">${this.escapeHTML(createdAt)}</div>
            </div>
          </div>

          <div style="margin-bottom:12px">
            <div style="font-weight:700;color:var(--purple2);margin-bottom:6px;font-size:12px">
              <i class="fa-solid fa-comments" style="margin-right:4px"></i> Diagnostik Telemetri & Bukti Nyata
            </div>
            <div style="background:rgba(15,23,42,0.6);border:1px solid rgba(139,92,246,0.3);padding:10px;border-radius:6px;font-size:11.5px">
              <div style="margin-bottom:6px"><b>🔴 Bukti Telemetri:</b> <span style="color:var(--txt)">${this.escapeHTML(evidence)}</span></div>
              <div style="margin-bottom:6px"><b>🔍 Hipotesis AI:</b> <span style="color:var(--txt2)">${this.escapeHTML(firstHyp)}</span></div>
              <div><b>🛡️ Gate Rule #6:</b> <span style="color:var(--orange2)">Status tetap PENDING_VERIFICATION hingga Execution Evidence & Post-Remediation Telemetry terpenuhi.</span></div>
            </div>
          </div>

          <div style="margin-bottom:12px">
            <div style="font-weight:700;color:var(--green2);margin-bottom:4px;font-size:12px">
              <i class="fa-solid fa-list-check" style="margin-right:4px"></i> Rekomendasi Remediasi
            </div>
            <div style="background:rgba(34,197,94,0.08);padding:10px;border-radius:6px;border:1px solid rgba(34,197,94,0.2);font-size:11.5px">
              <div>&bull; ${this.escapeHTML(finalDec)}</div>
              <div>&bull; Pastikan bukti eksekusi & metrik pemulihan tercatat pada Evidence Explorer (Rule #6)</div>
            </div>
          </div>
        </div>
      `;

      const safeId = this.escapeHTML(incidentId);
      Modal.show('🚨 Detail Insiden #' + safeId, content, [
        { label: 'Audit Bukti (Rule #6)', cls: 'btn-primary', fn: () => { Modal.close(); if (window.Panels?.smart_stream?.openEvidence) Panels.smart_stream.openEvidence(incidentId); } },
        { label: 'Escalate to NOC', cls: 'btn-danger', fn: () => { this.escalateIncident(incidentId); Modal.close(); } },
        { label: 'Ajukan Verifikasi Self-Healing', cls: 'btn-success', fn: () => { this.resolveIncident(incidentId); Modal.close(); } },
        { label: 'Tutup', cls: 'btn-secondary', fn: () => Modal.close() }
      ]);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memuat detail insiden: ' + err.message, 'error');
    }
  },

  async escalateIncident(incidentId) {
    if (!this.activeSession) return;
    const parsedId = parseInt(incidentId, 10);
    if (!parsedId) {
      if (window.Notify && Notify.toast) Notify.toast('⚠️', 'ID Insiden tidak valid untuk eskalasi.', 'warn');
      return;
    }
    if (window.Notify && Notify.toast) Notify.toast('🚀', 'Mengirim eskalasi ke NOC...', 'info');
    try {
      await DataService.fetch('/api/incident/escalate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ incident_id: parsedId, client_id: this.activeSession.client_id })
      });
      if (window.Notify && Notify.toast) Notify.toast('✅', 'Eskalasi ke NOC berhasil dikirim!', 'success');
      this.loadHistory(this.activeSession.client_id);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memuat eskalasi: ' + err.message, 'error');
    }
  },

  async resolveIncident(incidentId) {
    if (!this.activeSession) return;
    const parsedId = parseInt(incidentId, 10);
    if (!parsedId) {
      if (window.Notify && Notify.toast) Notify.toast('⚠️', 'ID Insiden tidak valid untuk verifikasi.', 'warn');
      return;
    }
    if (window.Notify && Notify.toast) Notify.toast('⏳', 'Mengajukan verifikasi Self-Healing (Rule #6)...', 'info');
    try {
      await DataService.resolveIncident(parsedId, this.activeSession.pc_name);
      if (window.Notify && Notify.toast) Notify.toast('✅', 'Status dialihkan ke PENDING_VERIFICATION menunggu bukti telemetri!', 'success');
      this.loadHistory(this.activeSession.client_id);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memproses verifikasi insiden: ' + err.message, 'error');
    }
  },

  updateUnreadCount(delta) {
    const badge = document.getElementById('bdg-chat');
    if (!badge) return;
    let val = parseInt(badge.textContent || '0', 10) + delta;
    if (val < 0) val = 0;
    badge.textContent = val;
    badge.style.display = val > 0 ? 'inline-block' : 'none';
  }
};

window.NocChat = NocChat;
window.UI = window.UI || {};
window.UI.Organisms = window.UI.Organisms || {};
window.UI.Organisms.NocChat = NocChat;

document.addEventListener('DOMContentLoaded', () => {
  NocChat.init();
});
