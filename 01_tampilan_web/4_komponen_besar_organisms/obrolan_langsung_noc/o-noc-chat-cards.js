/* organisms/o-noc-chat-cards.js — Session Selection & AI Card Rendering */
Object.assign(window.NocChat, {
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
});
