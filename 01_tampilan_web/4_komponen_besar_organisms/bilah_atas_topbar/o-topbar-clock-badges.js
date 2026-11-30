/* components/organisms/o-topbar-clock-badges.js — Global Search, Server Clock & Badges */
    /* ==================================================
       GLOBAL SEARCH
    ================================================== */
    const globalSearch = document.getElementById('global-search');
    if (globalSearch) {
      globalSearch.addEventListener('input', function () {
        const q = this.value.toLowerCase().trim();
        if (!q) {
          document.querySelectorAll('.nav-item').forEach(i => i.style.display = '');
          document.querySelectorAll('.sidebar-group').forEach(group => {
            group.style.display = '';
            const groupName = group.getAttribute('data-group');
            const state = localStorage.getItem(`sidebar_group_${groupName}`);
            if (state === 'open') {
              group.classList.add('open');
            } else {
              group.classList.remove('open');
            }
          });
          if (window.SidebarManager) window.SidebarManager.syncActiveMenu();
          return;
        }
        document.querySelectorAll('.sidebar-group').forEach(group => {
          let matchCount = 0;
          group.querySelectorAll('.nav-item').forEach(item => {
            const matches = item.textContent.toLowerCase().includes(q);
            item.style.display = matches ? 'flex' : 'none';
            if (matches) matchCount++;
          });
          if (matchCount > 0) {
            group.style.display = 'block';
            group.classList.add('open');
          } else {
            group.style.display = 'none';
          }
        });
      });
      globalSearch.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') {
          this.value = '';
          this.dispatchEvent(new Event('input'));
        }
      });
    }

    // Global keyboard shortcuts: Alt+S → Remote Settings | Alt+R → Refresh
    document.addEventListener('keydown', function (e) {
      if (e.altKey && e.key === 's') { e.preventDefault(); RemoteSettings.open(); }
      if (e.altKey && e.key === 'r') { e.preventDefault(); (window.Services.Data || DataService).refreshAll(); }
    });


    /* ==================================================
       SIDEBAR TOGGLE
    ================================================== */
    function toggleSidebar() {
      document.getElementById('sidebar').classList.toggle('collapsed');
    }

    /* ==================================================
       CLOCK
    ================================================== */
    let serverTimeOffset = 0;

    async function syncServerTime() {
      try {
        const res = await fetch('/api/server/time');
        if (res.ok) {
          const data = await res.json();
          serverTimeOffset = Date.now() - data.timestamp;
        }
      } catch (err) {
        console.warn("Failed to sync server time:", err);
      }
    }

    function updateClock() {
      const now = new Date(Date.now() - serverTimeOffset);
      setEl('clock-txt', now.toLocaleTimeString());
      document.title = 'NOC IT AI · ' + now.toLocaleTimeString();
    }

    setInterval(updateClock, 1000);
    updateClock();
    syncServerTime();
    setInterval(syncServerTime, 60000);

    /* ==================================================
       BUS LISTENERS
    ================================================== */
    Bus.on('incidents:loaded', incidents => {
      const active = (incidents || []).filter(i => {
        const st = String(i.status || '').toUpperCase();
        return st !== 'RESOLVED' && st !== 'CLOSED' && st !== 'SOLVED VERIFIED';
      });
      if (isPanelActive('overview')) Panels.overview._renderIncidents(active);
      if (isPanelActive('incident')) {
        Panels.incident._renderTable(incidents);
        setEl('tri-active', active.length);
        const devices = (window.Services.Data || DataService)._devices || [];
        setEl('tri-online', devices.filter(d => d.status === 'ONLINE').length);
        setEl('tri-offline', devices.filter(d => d.status !== 'ONLINE').length);
      }
      if (isPanelActive('event_correlation') && Panels.event_correlation && typeof Panels.event_correlation.load === 'function') {
        Panels.event_correlation.load();
      }
      if (isPanelActive('rca')) {
        const sel = document.getElementById('rca-select');
        const prevVal = sel ? sel.value : '';
        Panels.rca.load();
        if (sel && prevVal) sel.value = prevVal;
      }
      updateGlobalBadges();
      if (isPanelActive('approval_queue')) {
        Panels.approval_queue.load();
      }
      if (isPanelActive('pending_verification')) {
        Panels.pending_verification.load();
      }
      if (isPanelActive('rollback_history')) {
        Panels.rollback_history.load();
      }
      if (isPanelActive('unified_dag')) {
        const sel = document.getElementById('unified-dag-select');
        const prevVal = sel ? sel.value : '';
        Panels.unified_dag.load(prevVal);
      }
    });
    Bus.on('devices:loaded', devices => {
      Remote._fleetDevices = null; // Invalidate cached registry to force refresh
      Remote.populateSelect(devices); // Keep remote tools target dropdown in sync
      if (isPanelActive('pchealth')) Panels.pchealth._render(devices);
      if (isPanelActive('fleet')) Panels.fleet._render(devices);
      if (isPanelActive('rca')) {
        const targetSelect = document.getElementById('rca-target');
        const prevVal = targetSelect ? targetSelect.value : '';
        Panels.rca.load();
        if (targetSelect && prevVal) targetSelect.value = prevVal;
      }
    });
    Bus.on('sites:loaded', sites => {
      // Update Overview KPI sites subtext in real-time
      const kpiTotalS = document.getElementById('kpi-total-s');
      if (kpiTotalS) kpiTotalS.textContent = sites.length + ' sites';

      // Update triage site filter dynamically
      const triFilterSite = document.getElementById('tri-filter-site');
      if (triFilterSite) {
        const currentVal = triFilterSite.value;
        triFilterSite.innerHTML = '<option value="">Semua Site</option>' + sites.map(s => `<option value="${s}">${s}</option>`).join('');
        if (sites.includes(currentVal)) triFilterSite.value = currentVal;
      }

      // Refresh Fleet panel if active to show correct site cards
      if (isPanelActive('fleet')) Panels.fleet.load();
    });
    Bus.on('health:loaded', async health => {
      if (isPanelActive('server')) {
        try {
          const audits = await (window.Services.Data || DataService).loadAudits();
          (window.Services.Data || DataService)._audits = audits;
          Panels.server._renderHealth(health, audits);
          Panels.server._renderAuditHistory(audits);
        } catch (e) {
          Panels.server._renderHealth(health);
        }
      }
      if (isPanelActive('overview')) Panels.overview._renderPipeline(health);
    });
    Bus.on('log:entry', entry => {
      LogStreamer.add(entry.type || 'INFO', entry.src || 'SYS', entry.message || '');
      if (Nav.active === 'exec_timeline') Panels.exec_timeline.debounceLoad();
    });


    /* ==================================================
       AUTO REFRESH (30s) — Smart panel refresh
       Fleet & PCHealth panels have dedicated real-time pushes (WS + polling)
       so we skip them here to avoid redundant API calls.
    ================================================== */
    setInterval(async () => {
      await (window.Services.Data || DataService).loadIncidents();
      await (window.Services.Data || DataService).loadHealth();

      // Selalu load queue dan storage karena widgetnya bisa dipasang di Overview
      const [q, s] = await Promise.all([(window.Services.Data || DataService).loadQueues(), (window.Services.Data || DataService).loadStorageStats()]);

      // Update Widget di Overview
      if (q) {
        const totalPending = (q.metrics_queue_size || 0) + (q.logs_queue_size || 0) + (q.events_queue_size || 0);
        setEl('ov-queue-val', totalPending + ' pending');
        if (q.dlq_rate_5s > 0) htmlEl('ov-queue-sub', '<span style="color:var(--red2)">' + q.dlq_rate_5s + ' in DLQ</span>');
        else htmlEl('ov-queue-sub', 'Redis Streams OK');
      }
      if (s) {
        const fmtSize = (bytes) => {
          if (!bytes || bytes <= 0) return '0 B';
          const units = ['B', 'KB', 'MB', 'GB', 'TB'];
          let i = 0; let size = bytes;
          while (size >= 1024 && i < units.length - 1) { size /= 1024; i++; }
          return size.toFixed(1) + ' ' + units[i];
        };
        setEl('ov-redis-val', fmtSize(s.redis_memory));
        setEl('ov-redis-sub', 'Memory Used');
      } else {
        setEl('ov-redis-val', 'Error');
        setEl('ov-redis-sub', 'Gagal memuat');
      }

      if (isPanelActive('ai') && Panels.ai && typeof Panels.ai.load === 'function') {
        await Panels.ai.load();
      }
      // Auto refresh active panel — skip panels that have dedicated Tri-Stream / silent intervals
      // OR interactive form/config/canvas panels where blind reload would reset user input or camera zoom/pan.
      const activePanel = document.querySelector('.panel.active');
      if (activePanel) {
        const id = activePanel.id.replace('p-', '');
        const skipPanels = [
          // Tier 1: Dedicated Tri-Stream / Silent Live Interval panels
          'overview', 'fleet', 'pchealth', 'monitoring', 'activity', 'printer', 'storage',
          'runtime_monitor', 'nats_subjects', 'agent_health', 'smart_stream', 'logs', 'incident',
          'evidence', 'kgraph', 'exec_timeline', 'rollback_history', 'failed_actions', 'training',
          // Tier 2: Interactive Graph / Canvas / Voice / Chat panels
          'rca', 'unified_dag', 'ai_lifecycle_topology', 'jarvis_voice_overview', 'chat',
          // Tier 3: Form / Config / Studio panels (never overwrite user input while editing)
          'models', 'playbooks', 'fleet_config', 'rbac', 'security_policies',
          'learning_gate_policy', 'recovery_mode_config', 'knowledge_center'
        ];
        if (!skipPanels.includes(id) && Panels[id] && Panels[id].load) {
          try { await Panels[id].load(); } catch (e) { }
        }
      }
      // Refresh global metrics/badges
      if (typeof updateGlobalBadges === 'function') {
        updateGlobalBadges();
      }
      updateLastRefresh();
    }, 30000);

    /* ==================================================
       HITL DASHBOARD CONTROLLERS EXTENSION
    ================================================== */
    async function updateGlobalBadges() {
      try {
        const metrics = await (window.Services.Data || DataService).fetch('/api/governance_metrics');
        if (metrics) {
          setEl('bdg-approval', metrics.pending_approvals || 0);
          setEl('bdg-pend-verify', metrics.pending_verification || 0);
          setEl('bdg-dlq', metrics.dlq_count || 0);
          setEl('bdg-schema-fail', metrics.schema_validation_fails || 0);
        }
        const topStatus = await (window.Services.Data || DataService).fetch('/api/top_status');
        if (topStatus) {
          // Update topbar badges/statuses if they exist
          const natsEl = document.getElementById('nats-status-indicator');
          if (natsEl) {
            natsEl.className = 'status-tag ' + (topStatus.nats === 'ONLINE' ? 'st-ok' : 'st-err');
            natsEl.textContent = 'NATS: ' + topStatus.nats;
          }
        }
      } catch (e) {
        console.error('Error loading governance metrics:', e);
      }
    }

