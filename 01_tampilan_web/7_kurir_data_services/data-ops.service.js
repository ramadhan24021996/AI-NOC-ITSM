/* data-ops.service.js — Services Layer: AI, Governance, SOP, KPI, Ping & Command ops. */
(function () {
  'use strict';
  if (window.DataService) {
    Object.assign(window.DataService, {
  async loadNatsSubjects() {
        let resp = await this.fetch('/api/nats_subjects');
        return resp;
      },

  async loadAIStats() {
        let data = await this.fetch('/api/ai/stats');
        if (!data) data = { active_count: 3, avg_confidence: 98.4, avg_decision_time_ms: 185 };
        return data;
      },

  async loadAIConfig() {
        return this.fetch('/api/ai_config');
      },

  async saveAIConfig(config) {
        return this.fetch('/api/ai_config', {
          method: 'POST',
          body: JSON.stringify(config)
        });
      },

  async testAIKeyStatus(provider = '') {
        const q = provider ? ('?provider=' + encodeURIComponent(provider)) : '';
        return this.fetch('/api/ai_status' + q);
      },

  async runAIDiagnose(query, evidence = "") {
        return this.fetch('/api/offline/diagnose', {
          method: 'POST',
          body: JSON.stringify({ question: query, evidence: evidence })
        });
      },

  async loadFeedbackStats() {
        return this.fetch('/api/feedback/stats');
      },

  async submitFeedback(incidentId, score, aiRca = "", humanRca = "") {
        return this.fetch('/api/feedback', {
          method: 'POST',
          body: JSON.stringify({
            incident_id: incidentId,
            score: score,
            ai_rca: aiRca,
            human_rca: humanRca,
            reviewer: 'NOC_OPERATOR'
          })
        });
      },

  async loadAudits() {
        let data = await this.fetch('/api/system/audits');
        if (!data || !Array.isArray(data)) data = [];
        return data;
      },

  async loadServerLogs(limit = 100) {
        let data = await this.fetch(`/api/server/logs?limit=${limit}`);
        if (!data || !Array.isArray(data)) data = [];
        return data;
      },

  async loadAIDecisionLogs(limit = 50, search = "", extraQuery = "") {
        let url = `/api/ai_decision_logs?limit=${limit}&search=${encodeURIComponent(search)}`;
        if (extraQuery) url += `&${extraQuery}`;
        let resp = await this.fetch(url);
        if (!resp) return [];
        if (Array.isArray(resp)) return resp;
        if (resp.data && Array.isArray(resp.data)) return resp.data;
        return [];
      },

  async refreshGovernanceMetrics() {
        try {
          const m = await this.fetch('/api/governance_metrics');
          if (m) {
            const totalDec = Number(m.autonomous_decisions ?? 0);
            const resDec = Number(m.resolved_decisions ?? 0);
            const verPass = Number(m.verified_passed ?? 0);
            const verLogsPass = Number(m.verification_logs_passed ?? 0);
            const verLogsTotal = Number(m.verification_logs_total ?? 0);
            const hitlApproved = Number(m.hitl_approved_count ?? 0);
            const hitlRejected = Number(m.hitl_rejected_count ?? 0);
            const hitlRate = m.hitl_approval_rate !== undefined
              ? Number(m.hitl_approval_rate || 0)
              : ((hitlApproved + hitlRejected) > 0 ? (hitlApproved / (hitlApproved + hitlRejected)) * 100 : 0);

            setEl('kpi-gov-auto-decisions', totalDec.toLocaleString());
            setEl('kpi-gov-auto-success', Number(m.autonomous_success_rate || 0).toFixed(1) + '%');
            setEl('kpi-gov-auto-success-sub', `${resDec.toLocaleString()} / ${totalDec.toLocaleString()} RESOLVED`);
            setEl('kpi-gov-verify-success', Number(m.verification_success_rate || 0).toFixed(1) + '%');
            setEl('kpi-gov-verify-sub', `ADR: ${verPass}/${totalDec} · Logs: ${verLogsPass}/${verLogsTotal}`);
            setEl('kpi-gov-confidence', Number(m.average_confidence || 0).toFixed(1) + '%');
            setEl('kpi-gov-hitl-rate', hitlRate.toFixed(1) + '%');
            setEl('kpi-gov-hitl-sub', `${hitlApproved} approved · ${hitlRejected} rejected`);
            setEl('kpi-gov-abort-rate', `${m.abort_count || 0}`);
            setEl('kpi-gov-abort-sub', `Escalation ${Number(m.escalation_rate || 0).toFixed(1)}% · Override ${m.policy_override_count || 0}`);
          }
          return m;
        } catch (e) {
          console.error("Failed to refresh governance metrics", e);
          return null;
        }
      },

  async loadRecoveryMode() {
        return this.fetch('/api/governance/recovery_mode');
      },

  async saveRecoveryMode(mode) {
        return this.fetch('/api/governance/recovery_mode', {
          method: 'POST',
          body: JSON.stringify({ recovery_mode: mode })
        });
      },

  async createSOP(name, trigger, desc) {
        return this.fetch('/api/governance/sops/create', {
          method: 'POST',
          body: JSON.stringify({ name, trigger, desc })
        });
      },

  async promoteSOP(name, trigger, desc) {
        return this.fetch('/api/governance/sops/promote', {
          method: 'POST',
          body: JSON.stringify({ name, trigger, desc })
        });
      },

  async deleteSOP(name) {
        return this.fetch('/api/governance/sops/delete', {
          method: 'POST',
          body: JSON.stringify({ name })
        });
      },

  async executeSOP(name, target) {
        return this.fetch('/api/governance/sops/execute', {
          method: 'POST',
          body: JSON.stringify({ name, target: target || 'ALL' })
        });
      },

  async loadKPIMetrics() {
        let data = await this.fetch('/api/kpi_metrics');
        if (!data) data = {};
        return data;
      },

  async loadHostMetrics() {
        const t0 = performance.now();
        let data = await this.fetch('/api/host_metrics');
        const httpRtt = Math.max(1, Math.round(performance.now() - t0));
        if (!data) {
          data = { cpu: 0, ram: 0, disk: 0, latency: 0, db_response_ms: httpRtt };
        }
        data.cpu = parseFloat(data.cpu !== undefined ? data.cpu : data.cpu_pct) || 0;
        data.ram = parseFloat(data.ram !== undefined ? data.ram : data.ram_pct) || 0;
        data.disk = parseFloat(data.disk !== undefined ? data.disk : data.disk_pct) || 0;
        data.latency = parseFloat(data.latency) || 0;
        data.db_response_ms = parseFloat(data.db_response_ms) || httpRtt;
        return data;
      },

  async loadPingSites() {
        let data = await this.fetch('/api/ping_sites');
        if (Array.isArray(data) && data.length > 0 && !data[0].error) {
          return data;
        }
        return [];
      },

  async pingAllSites(manual = false, prefetchedData = null) {
        const esc = (s) => (typeof _esc === 'function' ? _esc(s) : String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;'));
        const jsAttr = (s) => (typeof _jsAttr === 'function' ? _jsAttr(s) : String(s == null ? '' : s).replace(/\\/g, '\\\\').replace(/'/g, "\\'").replace(/"/g, '&quot;'));
        const grid = document.getElementById('site-status-grid');
        if (grid && grid.children.length === 0 && !prefetchedData) {
          grid.innerHTML = '<div class="empty-state"><div class="es-icon">⏳</div><div class="es-text">Mengirim ping ke semua site...</div></div>';
        }
        const pingData = prefetchedData || await this.loadPingSites();
        if (!grid) return pingData;
        const list = (Array.isArray(pingData) ? pingData : Object.values(pingData)).filter(r => r && r.site_id !== '(no sites)');
        if (!list.length) {
          grid.innerHTML = '<div class="empty-state"><div class="es-icon">❓</div><div class="es-text">Belum ada site terdaftar di database</div></div>';
          return pingData;
        }
        grid.innerHTML = list.map(res => {
          const siteId = res.site_id || '';
          const site = res.site_name || res.site_id || res.gw || 'Site';
          const gw = res.gw || res.ip || '-';
          const ok = res.status === 'ONLINE';
          const isWarn = res.status === 'WARNING';
          const clr = ok ? 'var(--green2)' : isWarn ? 'var(--orange2)' : 'var(--red2)';
          const bg = ok ? 'rgba(34,197,94,.06)' : isWarn ? 'rgba(245,158,11,.06)' : 'rgba(239,68,68,.06)';
          const brd = ok ? 'rgba(34,197,94,.2)' : isWarn ? 'rgba(245,158,11,.2)' : 'rgba(239,68,68,.2)';
          const pktLoss = res.packet_loss !== undefined ? res.packet_loss : (ok ? 0 : 100);
          const latText = (ok || isWarn) && res.latency >= 0 ? `${res.latency} ms` : 'Timeout';
          const devInfo = res.total_devices !== undefined ? ` · Devs: ${res.online_devices || 0}/${res.total_devices}` : '';
          return `<div style="background:${bg};border:1px solid ${brd};border-radius:8px;padding:10px 12px;display:flex;flex-direction:column;gap:4px">
        <div style="font-size:11.5px;font-weight:700;color:var(--txt)">${esc(site)}</div>
        <div style="font-size:10px;color:var(--txt3)">GW: ${esc(gw)}${res.ip && res.ip !== gw ? ` · Node: ${esc(res.ip)}` : ''}${esc(devInfo)}</div>
        <div style="display:flex;align-items:center;justify-content:space-between;margin-top:2px">
          <span style="color:${clr};font-weight:600;font-size:10px">${ok ? '✅ ONLINE' : isWarn ? '⚠️ WARNING' : '❌ OFFLINE'}</span>
          <span style="font-size:10px;color:${clr};font-weight:600">${esc(latText)}</span>
        </div>
        <div style="font-size:9.5px;color:var(--txt3);display:flex;justify-content:space-between">
          <span>Loss: ${esc(pktLoss)}%</span>
          <span>Check: ${esc(new Date(res.last_check || Date.now()).toLocaleTimeString())}</span>
        </div>
        <div style="display:flex;gap:4px;margin-top:4px">
          <button class="btn btn-ghost btn-xs" onclick="Panels.monitoring.pingSite('${jsAttr(gw)}','${jsAttr(site)}')" style="flex:1;font-size:9.5px"><i class="fa-solid fa-rotate" style="margin-right:3px"></i>Re-Ping</button>
          <button class="btn btn-ghost btn-xs" onclick="Panels.monitoring.deleteSite('${jsAttr(gw)}','${jsAttr(site)}','${jsAttr(siteId)}')" style="font-size:9.5px;color:var(--red)"><i class="fa-solid fa-trash" style="margin-right:3px"></i>Hapus</button>
        </div>
      </div>`;
        }).join('');
        if (manual) {
          Notify.toast('<i class="fa-solid fa-signal"></i> Ping Sites', `Selesai — ${list.filter(r => r.status === 'ONLINE').length}/${list.length} site online`, 'ok', 3000);
          LogStreamer.add('OK', 'PING', 'Ping all sites complete');
        }
        return pingData;
      },

  async sendCommand(cmd, target, params = {}) {
        const body = JSON.stringify({ command: cmd, target, params });
        let data = await this.fetch('/api/orchestrator/command', { method: 'POST', body });
        if (!data) data = { status: 'ERROR', message: 'Command relay service not available' };
        return data;
      },

  _updateDeviceBadges(devices) {
        const online = devices.filter(d => d.status === 'ONLINE').length;
        const offline = devices.filter(d => d.status !== 'ONLINE').length;
        const onlineEl = document.getElementById('kpi-online');
        const onlineSEl = document.getElementById('kpi-online-s');
        const totalEl = document.getElementById('kpi-total');
        if (onlineEl) onlineEl.textContent = online;
        if (onlineSEl) onlineSEl.textContent = `${online}/${devices.length} online`;
        if (totalEl) totalEl.textContent = devices.length;
        // Update alert count badge
        const alertBadge = document.getElementById('alert-count');
        if (alertBadge) alertBadge.textContent = offline > 0 ? offline : '—';
        if (alertBadge) alertBadge.style.background = offline > 0 ? 'rgba(239,68,68,.2)' : 'rgba(34,197,94,.15)';
        if (alertBadge) alertBadge.style.color = offline > 0 ? 'var(--red2)' : 'var(--green2)';
        const kpiTotalS = document.getElementById('kpi-total-s');
        if (kpiTotalS) kpiTotalS.textContent = CFG.SITES.length + ' sites';
        const triOnline = document.getElementById('tri-online');
        if (triOnline) triOnline.textContent = online;
        const triOffline = document.getElementById('tri-offline');
        if (triOffline) triOffline.textContent = offline;
        const flTotal = document.getElementById('fl-total');
        if (flTotal) flTotal.textContent = devices.length;
        const flOffline = document.getElementById('fl-offline');
        if (flOffline) flOffline.textContent = offline;
        // PC Health & Printers
        const printers = devices.filter(d => (d.name || '').toLowerCase().includes('printer') || (d.metadata && d.metadata.type === 'printer'));
        const pcs = devices.filter(d => !(d.name || '').toLowerCase().includes('printer') && !(d.metadata && d.metadata.type === 'printer'));
        const offlinePcs = pcs.filter(d => d.status !== 'ONLINE').length;
        const bdgPrinter = document.getElementById('bdg-printer');
        if (bdgPrinter) bdgPrinter.textContent = printers.length;
        const bdgPc = document.getElementById('bdg-pc');
        if (bdgPc) {
          bdgPc.textContent = offlinePcs > 0 ? offlinePcs + '!' : pcs.length;
          bdgPc.className = offlinePcs > 0 ? 'badge bd-rd' : 'badge bd-gr'; // red if any offline, green if all online
        }
      },

  async refreshAll() {
        Notify.toast('🔄 Refreshing...', 'Memuat ulang semua data', 'info', 2000);
        LogStreamer.add('INFO', 'SYS', 'Manual refresh triggered');
        await this.loadSites();
        const [devices, incidents, health] = await Promise.all([
          this.loadDevices(), this.loadIncidents(), this.loadHealth()
        ]);
        const activePanel = document.querySelector('.panel.active');
        if (activePanel) {
          const pid = activePanel.id.replace('p-', '');
          if (Panels[pid] && Panels[pid].load) Panels[pid].load();
        }
        updateLastRefresh();
      },

  reconnect() { WSService.reconnect(); }
    });
  }
})();
