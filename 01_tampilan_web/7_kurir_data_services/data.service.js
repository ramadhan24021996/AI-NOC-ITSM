/* data.service.js — Services Layer: Core REST/Auth fetch & fleet/incident loaders. */
var DataService = {
  _devices: [],

  _incidents: [],

  _health: null,

  _sites: [],

  _refreshingToken: false,

  _refreshQueue: [],

  async _refreshToken() {
        // Auto-login to superadmin removed to preserve current user identity and RBAC role.
        return null;
      },

  async fetch(endpoint, opts = {}, _isRetry = false) {
        try {
          const mergedHeaders = { 'Accept': 'application/json', 'Content-Type': 'application/json', ...(opts.headers || {}) };
          const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token');
          if (token) {
            mergedHeaders['Authorization'] = 'Bearer ' + token;
            mergedHeaders['X-CSRF-Token'] = token;
          }

          const finalOpts = { ...opts };
          delete finalOpts.headers;

          const resp = await fetch(CFG.API + endpoint, {
            headers: mergedHeaders,
            signal: AbortSignal.timeout(15000), ...finalOpts
          });

          // Return null gracefully on 401 without forcing auto-login or destroying active user session
          if (resp.status === 401) {
            return null;
          }

          if (!resp.ok) throw new Error('HTTP ' + resp.status);
          return await resp.json();
        } catch (e) {
          console.warn(`[API Info] ${endpoint}:`, e.message);
          return null;
        }
      },

  async fetchWithStatus(endpoint, opts = {}) {
        try {
          const mergedHeaders = { 'Accept': 'application/json', 'Content-Type': 'application/json', ...(opts.headers || {}) };
          const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token');
          if (token) {
            mergedHeaders['Authorization'] = 'Bearer ' + token;
            mergedHeaders['X-CSRF-Token'] = token;
          }
          const finalOpts = { ...opts };
          delete finalOpts.headers;
          const resp = await fetch(CFG.API + endpoint, {
            headers: mergedHeaders,
            signal: AbortSignal.timeout(15000),
            ...finalOpts
          });
          let parsed = null;
          try {
            parsed = await resp.json();
          } catch (_) {
            parsed = null;
          }
          const msg = (parsed && (parsed.message || parsed.error)) || ('HTTP ' + resp.status);
          return { ok: resp.ok, status: resp.status, data: parsed, message: msg };
        } catch (e) {
          return { ok: false, status: 0, data: null, message: e.message || 'Network error' };
        }
      },

  async loadSites() {
        try {
          const data = await this.fetch('/api/fleet/admin/sites');
          CFG.GATEWAY_TO_SITE = {};
          CFG.SITES = [];

          if (data && data.status === 'success' && data.sites) {
            this._sites = data.sites;
            data.sites.forEach(s => {
              if (s.router_ip && s.site_name) {
                CFG.GATEWAY_TO_SITE[s.router_ip] = s.site_name;
                if (!CFG.SITES.includes(s.site_name)) {
                  CFG.SITES.push(s.site_name);
                }
              }
            });
          }
          Bus.emit('sites:loaded', CFG.SITES);
          return data;
        } catch (e) {
          console.error(e);
          return { status: 'error', sites: [] };
        }
      },

  async loadDevices() {
        let raw = await this.fetch('/api/fleet/admin/devices');
        let data = raw;

        // 1. Unwrap {devices: [...]} if backend returns it
        if (raw && raw.devices && Array.isArray(raw.devices)) {
          data = raw.devices;
        }

        // 2. Handle legacy dictionary format fallback
        if (data && !Array.isArray(data) && typeof data === 'object') {
          data = Object.keys(data).map(name => {
            const item = data[name];
            return {
              name: name,
              ip: item.data?.ip || '',
              location: item.data?.location || '',
              status: item.data?.status || 'OFFLINE',
              layer: item.data?.layer !== undefined ? item.data.layer : 1,
              cpu: item.data?.cpu !== undefined ? item.data.cpu : 0,
              ram: item.data?.ram !== undefined ? item.data.ram : 0,
              network: item.data?.network !== undefined ? item.data.network : 0,
              last_seen: item.timestamp || new Date().toISOString()
            };
          });
        } else if (!data || !Array.isArray(data)) {
          data = [];
        }

        // 3. Map FleetDevice fields (pc_name, hardware_info) to the standard schema
        data = data.map(d => {
          let hw = {};
          try {
            if (typeof d.hardware_info === 'string') {
              hw = JSON.parse(d.hardware_info);
            } else if (d.hardware_info) {
              hw = d.hardware_info;
            }
          } catch (e) { }

          return {
            ...d,
            name: d.name || d.pc_name || 'Unknown',
            ip: d.ip || hw.ip || '',
            location: d.location || d.site_id || 'Unknown',
            status: d.status || 'OFFLINE',
            layer: d.layer || hw.layer || 1,
            last_seen: d.last_seen || new Date().toISOString()
          };
        });

        this._devices = data;
        Bus.emit('devices:loaded', data);
        this._updateDeviceBadges(data);
        return data;
      },

  async loadIncidents() {
        let data = await this.fetch('/api/incidents');
        if (!data || !Array.isArray(data)) data = [];
        this._incidents = data;
        window.GlobalState.incidents = data; // Reactive update
        Bus.emit('incidents:loaded', data);
        return data;
      },

  async resolveIncident(incidentId, deviceName) {
        return this.fetch('/api/incident/resolve', {
          method: 'POST',
          body: JSON.stringify({ incident_id: Number(incidentId), device_name: deviceName })
        });
      },

  async sandboxVerifyIncident(incidentId, deviceName, description = '', actionCode = '') {
        return this.fetch('/api/incident/sandbox_verify', {
          method: 'POST',
          body: JSON.stringify({
            incident_id: incidentId,
            device_name: deviceName,
            description: description,
            action_code: actionCode
          })
        });
      },

  async remediateIncident(incidentId, deviceName, description = '', actionCode = '') {
        return this.fetch('/api/incident/remediate', {
          method: 'POST',
          body: JSON.stringify({
            incident_id: incidentId,
            device_name: deviceName,
            description: description,
            action_code: actionCode
          })
        });
      },

  async escalateIncident(incidentId, deviceName) {
        return this.fetch('/api/incident/escalate', {
          method: 'POST',
          body: JSON.stringify({ incident_id: Number(incidentId), device_name: deviceName })
        });
      },

  async loadHealth() {
        let data = await this.fetch('/api/system/health');
        if (!data) data = { health_score: 0, status: 'WARNING (OFFLINE)', auditor_version: 'v3.0', timestamp: new Date().toISOString(), components: {} };
        this._health = data;
        Bus.emit('health:loaded', data);
        return data;
      },

  async loadQueues() {
        let data = await this.fetch('/api/system/queues');
        if (!data) data = { metrics_queue_size: 0, logs_queue_size: 0, events_queue_size: 0, load_shedding_level: 0, processed_throughput_5s: 0, avg_processing_latency_ms: 0, error_rate_5s: 0, dlq_rate_5s: 0 };
        this._queues = data;
        Bus.emit('queues:loaded', data);
        return data;
      },

  async loadStorageStats() {
        let data = await this.fetch('/api/storage/stats');
        if (!data) data = { db_size: 0, redis_memory: 0, rag_vectors_size: 0, redis_dump_size: 0 };
        this._storage = data;
        Bus.emit('storage:loaded', data);
        return data;
      },

  async loadPrinters() {
        let res = await this.fetch('/api/fleet/admin/printers');
        if (Array.isArray(res)) return res;
        if (res && res.status === 'success' && Array.isArray(res.printers)) {
          return res.printers;
        }
        return [];
      },

  async loadAgentHealth() {
        let resp = await this.fetch('/api/system/agent_health');
        return resp || [];
      }
};
window.DataService = DataService;
window.Services = window.Services || {};
window.Services.Data = DataService;
