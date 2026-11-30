/* organisms/o-ai-live-flow-status.js — Live Telemetry Status Polling & Alert Badges */
Object.assign(window.AiLiveFlow, {
  _liveStatusInterval: null,
  _liveStatusPrev: {},           // previous status per node-id
  _liveAlertCount: 0,            // badge counter (ERRORS + WARNINGS)
  _liveStatusMap: {},            // nodeId → {status, latency, last_ok}

  // Map: serviceId / component key returned by backend → canvas node IDs it covers
  _serviceToNodes: {
    // Container / Runtime Engine names (from /api/system/runtime_monitor & Docker)
    'osi-python-ai-core':    ['L4_PAI','L4_Router','L4_RAG','L4_DAG','L4_DBNEngine','L4_GOV','L4_MemoryGraph','L4_Backpressure','L4_Observer'],
    'osi-ai-daemons':        ['L4_ObsidianSyncDaemon','L4_Chaos','L4_ObsidianVault','L4_PostMortemExporter'],
    'osi-ai-consensus':      ['L4_Consensus','L4_MultiAgentOrch'],
    'osi-ai-critic':         ['L4_Critic','L4_CriticAuditor'],
    'osi-ai-policy':         ['L4_GOV','L4_PDP_Governance','L4_SafetyLayer'],
    'osi-ai-rag':            ['L4_RAG','L4_KnowledgeAutoBuilder','L4_ArchiveFTS'],
    'osi-jarvis-voice-server':['L4_JarvisVoice'],
    'osi-ingestion-server':  ['L3_Ingestion','L2_REST','L2_WS'],
    'osi-scheduler-service': ['L3_Scheduler'],
    'osi-secure-relay':      ['L3_Relay'],
    'osi-dashboard-server':  ['L1_UI','L1_Dash','L1_HITL','L1_Telem','L3_GoCore'],
    'osi-nginx':             ['L2_Nginx'],
    'osi-postgres':          ['L5_SQL_Inc','L5_SQL_RAG','L5_SQL_Cog','L5_SQL_SO'],
    'osi-nats':              ['L5_NATS'],
    'nats-node1':            ['L5_NATS'],
    'nats-node2':            ['L5_NATS'],
    'osi-redis':             ['L5_Redis','L4_DistributedLock'],
    'osi-telegram-bot':      ['L0_Telegram','L9_NocRelay'],
    'osi-portainer':         ['L6_Docker'],
    'osi-pgadmin':           ['L6_CasaOS'],
    'osi-zookeeper':         ['L8_Kafka'],
    'osi-kafka':             ['L8_Kafka'],
    'osi-kafka-ui':          ['L8_Kafka'],
    'netdata':               ['L6_Netdata'],
    'netdata_master':        ['L6_Netdata'],
    'n8n':                   ['L6_N8N','L6_N8N_v4_1','L6_N8N_v4_2'],
    'n8n_workflow_engine':   ['L6_N8N','L6_N8N_v4_1','L6_N8N_v4_2'],
    'ai-supervisor':         ['L4_PAI','L4_ClosedLoop'],
    'intent-router':         ['L4_Router','L4_IntentClassifier'],
    'ai-planner':            ['L4_Planner'],
    'ai-verifier':           ['L4_Verifier','L4_GroundingVerifier'],
    'ai-executor':           ['L4_Executor','L4_RollbackManager'],
    'ai-reflector':          ['L4_Reflector','L4_FeedbackCollector'],
    // /api/system/health -> components keys
    'PostgreSQL':            ['L5_SQL_Inc','L5_SQL_RAG','L5_SQL_Cog','L5_SQL_SO'],
    'Redis':                 ['L5_Redis','L4_DistributedLock'],
    'NATS':                  ['L5_NATS'],
    'Dashboard':             ['L1_UI','L1_Dash','L1_HITL','L1_Telem','L3_GoCore','L2_REST','L2_WS','L2_Nginx'],
    'Ingestion':             ['L3_Ingestion'],
    'RAG Engine':            ['L4_RAG','L4_KnowledgeAutoBuilder','L4_ArchiveFTS'],
    'AI API':                ['L4_Router','L4_ModelRegistry'],
  },

  startLiveStatus() {
    if (this._liveStatusInterval) return; // Already running
    this._injectStatusIndicatorStyles();
    this._injectStatusBanner();
    this._pollLiveStatus();
    this._liveStatusInterval = setInterval(() => {
      if (!this._isPanelActive()) return;
      this._pollLiveStatus();
    }, 15000);
    console.debug('[AiLiveFlow] Live Status Polling started (15s interval)');
  },

  stopLiveStatus() {
    if (this._liveStatusInterval) {
      clearInterval(this._liveStatusInterval);
      this._liveStatusInterval = null;
    }
  },

  async _pollLiveStatus() {
    try {
      const headers = this._authHeaders();
      const [sysResp, rtResp] = await Promise.all([
        fetch('/api/system/health', { headers, signal: AbortSignal.timeout(8000) }).catch(() => null),
        fetch('/api/system/runtime_monitor', { headers, signal: AbortSignal.timeout(8000) }).catch(() => null)
      ]);

      let processed = false;
      if (sysResp && sysResp.ok) {
        const sysData = await sysResp.json();
        this._processHealthData(sysData);
        processed = true;
      }
      if (rtResp && rtResp.ok) {
        const rtData = await rtResp.json();
        if (rtData) {
          this._processHealthData(rtData);
          processed = true;
        }
      }
      if (!processed) {
        this._applyStatusFromPing();
      }
    } catch (e) {
      this._applyStatusFromPing();
    }
  },

  _processHealthData(data) {
    // Accept /api/system/runtime_monitor ({engines: [...]}) or /api/system/health ({components: {...}}) or {services/containers}
    const services = data.engines || data.components || data.services || data.containers || data;
    const newAlerts = [];

    if (Array.isArray(services)) {
      services.forEach(svc => {
        const status = String(svc.status || svc.state || 'unknown').toLowerCase();
        const svcId = svc.engine || svc.name || svc.id || svc.service_id;
        const lat = parseFloat(String(svc.latency || svc.latency_ms || '').replace(/[^0-9.]/g, '')) || null;
        if (svcId) this._applyServiceStatus(svcId, status, lat, newAlerts);
      });
    } else if (services && typeof services === 'object') {
      Object.entries(services).forEach(([svcId, info]) => {
        if (!info || typeof info !== 'object') return;
        const status = String(info.status || info.state || (info.healthy ? 'running' : 'error')).toLowerCase();
        const latency = info.latency_ms || info.response_time_ms || (parseFloat(String(info.detail || '').replace(/[^0-9.]/g, '')) || null);
        this._applyServiceStatus(svcId, status, latency, newAlerts);
      });
    }

    this._fireAlertNotifications(newAlerts);
    this._updateStatusBanner();
  },

  _applyServiceStatus(svcId, status, latencyMs, newAlerts) {
    const nodeIds = this._serviceToNodes[svcId] || [];
    const isError = ['error','crashed','down','stopped','exited','unhealthy','timeout','oom','unavailable','disconnected'].some(s => status.includes(s));
    const isWarn  = ['degraded','slow','warning','restart','restarting','starting','no_heartbeat'].some(s => status.includes(s));
    const isOk    = !isError && !isWarn;

    const visualStatus = isError ? 'ERROR' : (isWarn ? 'WARNING' : 'OK');

    nodeIds.forEach(nodeId => {
      const prev = this._liveStatusMap[nodeId] || {};
      this._liveStatusMap[nodeId] = { status: visualStatus, latency: latencyMs, svcId };

      // Detect status transitions → only notify on NEW problems
      if (!prev.status || prev.status === 'OK') {
        if (isError) newAlerts.push({ nodeId, svcId, level: 'ERROR', status });
        else if (isWarn) newAlerts.push({ nodeId, svcId, level: 'WARNING', status });
      }

      this._applyNodeVisualStatus(nodeId, visualStatus, latencyMs);
    });
  },

  _applyNodeVisualStatus(nodeId, status, latencyMs) {
    const g = document.getElementById('gtn-' + nodeId);
    if (!g) return;

    // Remove old status classes
    g.classList.remove('node-status-ok','node-status-warn','node-status-error');

    const rect = g.querySelector('rect');
    const statusDot = g.querySelector('.node-status-dot');

    if (status === 'ERROR') {
      g.classList.add('node-status-error');
      if (rect) rect.style.stroke = '#ef4444';
      g.style.filter = 'drop-shadow(0 0 8px rgba(239,68,68,0.7))';
      if (statusDot) { statusDot.style.background = '#ef4444'; statusDot.setAttribute('data-status','⚠ DOWN'); }
    } else if (status === 'WARNING') {
      g.classList.add('node-status-warn');
      if (rect) rect.style.stroke = '#f59e0b';
      g.style.filter = 'drop-shadow(0 0 6px rgba(245,158,11,0.6))';
      if (statusDot) { statusDot.style.background = '#f59e0b'; statusDot.setAttribute('data-status','⚡ WARN'); }
    } else {
      g.classList.add('node-status-ok');
      if (rect) rect.style.stroke = '';
      g.style.filter = '';
      const lat = latencyMs ? latencyMs + 'ms' : 'OK';
      if (statusDot) { statusDot.style.background = '#22c55e'; statusDot.setAttribute('data-status','✅ ' + lat); }
    }
  },

  _applyStatusFromPing() {
    // Fallback: ping known endpoints to determine basic health
    const checks = [
      { url: '/api/health', nodeIds: ['L3_GoCore','L1_UI','L2_REST'] },
      { url: '/api/fleet/admin/sites', nodeIds: ['L3_GoCore'] },
    ];
    checks.forEach(({ url, nodeIds }) => {
      fetch(url, { signal: AbortSignal.timeout(3000) })
        .then(r => {
          const ok = r.ok;
          nodeIds.forEach(id => {
            this._applyNodeVisualStatus(id, ok ? 'OK' : 'ERROR', null);
          });
        })
        .catch(() => {
          nodeIds.forEach(id => this._applyNodeVisualStatus(id, 'ERROR', null));
        });
    });
  },

  _fireAlertNotifications(alerts) {
    if (!alerts || alerts.length === 0) return;

    alerts.forEach(alert => {
      if (alert.level === 'ERROR') {
        // Visual crash pulse animation on node only (no toast/sound/badge)
        const g = document.getElementById('gtn-' + alert.nodeId);
        if (g) {
          g.style.animation = 'node-crash-pulse 0.5s ease-in-out 4';
        }
      }
    });
  },

  _injectStatusBanner() {
    // Live status banner di bawah canvas HUD
    let banner = document.getElementById('ai-flow-status-banner');
    if (banner) return;
    banner = document.createElement('div');
    banner.id = 'ai-flow-status-banner';
    banner.style.cssText = `
      position:absolute; bottom:52px; right:16px; z-index:10;
      background:rgba(15,23,42,0.92); padding:6px 14px;
      border:1px solid rgba(34,197,94,0.4); border-radius:6px;
      font-family:'JetBrains Mono',monospace; font-size:11px;
      color:#94a3b8; backdrop-filter:blur(8px);
      display:flex; align-items:center; gap:8px;
    `;
    banner.innerHTML = `
      <span id="ai-flow-live-dot" style="width:8px;height:8px;border-radius:50%;background:#22c55e;animation:pulse 1.5s infinite;display:inline-block"></span>
      <span id="ai-flow-live-label">LIVE · Polling status...</span>
      <span id="ai-flow-live-errors" style="color:#ef4444;font-weight:700;display:none"></span>
      <span id="ai-flow-live-warns" style="color:#f59e0b;font-weight:700;display:none"></span>
    `;
    const wrap = document.getElementById('ai-flow-wrap');
    if (wrap) wrap.style.position = 'relative', wrap.appendChild(banner);
  },

  _updateStatusBanner() {
    const errors = Object.values(this._liveStatusMap).filter(s => s.status === 'ERROR').length;
    const warns  = Object.values(this._liveStatusMap).filter(s => s.status === 'WARNING').length;
    const total  = Object.keys(this._liveStatusMap).length;
    const ok     = total - errors - warns;
    const now    = new Date().toLocaleTimeString('id-ID');

    const dot   = document.getElementById('ai-flow-live-dot');
    const label = document.getElementById('ai-flow-live-label');
    const errEl = document.getElementById('ai-flow-live-errors');
    const wrnEl = document.getElementById('ai-flow-live-warns');

    if (errors > 0 && dot) dot.style.background = '#ef4444';
    else if (warns > 0 && dot) dot.style.background = '#f59e0b';
    else if (dot) dot.style.background = '#22c55e';

    if (label) label.textContent = `LIVE · ${ok}✅ ${warns > 0 ? warns+'⚠️ ' : ''}${errors > 0 ? errors+'❌' : ''} · ${now}`;

    if (errEl) { errEl.style.display = errors > 0 ? '' : 'none'; errEl.textContent = errors > 0 ? `${errors} DOWN` : ''; }
    if (wrnEl) { wrnEl.style.display = warns  > 0 ? '' : 'none'; wrnEl.textContent = warns  > 0 ? `${warns} WARN`  : ''; }
  },

  _injectStatusIndicatorStyles() {
    if (document.getElementById('ai-flow-live-styles')) return;
    const style = document.createElement('style');
    style.id = 'ai-flow-live-styles';
    style.textContent = `
      @keyframes node-crash-pulse {
        0%, 100% { filter: drop-shadow(0 0 4px #ef4444); }
        50%       { filter: drop-shadow(0 0 20px #ef4444) drop-shadow(0 0 40px #ef4444); }
      }
      .node-status-error { animation: node-crash-pulse 0.8s ease-in-out infinite !important; }
      .node-status-warn  { filter: drop-shadow(0 0 6px rgba(245,158,11,0.7)) !important; }
      .node-status-ok    { transition: filter 0.5s ease; }

      .node-status-dot {
        position: absolute; bottom: -4px; right: -4px;
        width: 9px; height: 9px; border-radius: 50%;
        background: #22c55e; border: 1.5px solid #0f172a;
        cursor: help;
      }
      .node-status-dot::after {
        content: attr(data-status);
        display: none; position: absolute; bottom: 14px; right: 0;
        background: rgba(15,23,42,0.95); color: #e2e8f0;
        font-size: 10px; padding: 3px 7px; border-radius: 4px;
        white-space: nowrap; border: 1px solid rgba(255,255,255,0.15);
        font-family: 'JetBrains Mono', monospace;
        pointer-events: none; z-index: 99;
      }
      .node-status-dot:hover::after { display: block; }
    `;
    document.head.appendChild(style);
  },

  getNodeLiveStatus(nodeId) {
    return this._liveStatusMap[nodeId] || { status: 'UNKNOWN' };
  },

  clearAllAlerts() {
    this._liveAlertCount = 0;
    // Reset any crashed nodes back to normal
    Object.keys(this._liveStatusMap).forEach(id => {
      if (this._liveStatusMap[id].status === 'ERROR') {
        this._applyNodeVisualStatus(id, 'OK', null);
      }
    });
  },
});
