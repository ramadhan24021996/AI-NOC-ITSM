/* modules/6_telemetry_stream/smart-stream.js — Atomic Design Modules Layer (6_telemetry_stream / smart_stream) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["6_telemetry_stream"] = window.Modules["6_telemetry_stream"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.smart_stream = window.Panels.smart_stream || {};
Object.assign(window.Panels.smart_stream, {
  _data: [],

  _kpi: null,

  _busBound: false,

  _escHtml(v) {
          if (typeof _esc === 'function') return _esc(v);
          return String(v == null ? '' : v)
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
        },

  _bindBus() {
          if (this._busBound) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._busBound = true;
          const reloadIfActive = () => {
            const p = document.getElementById('p-smart_stream');
            if (p && p.classList.contains('active')) this.load(true);
          };
          bus.on('incidents:loaded', reloadIfActive);
          bus.on('incident:status_changed', reloadIfActive);
          bus.on('incident:verified', reloadIfActive);
        },

  async load(silent = false) {
          this._bindBus();
          const container = document.getElementById('ss-feed-container');
          if (!container) return;
          if (!silent && this._data.length === 0) {
            container.innerHTML = '<div style="text-align:center;padding:30px;color:var(--txt3);"><i class="fa-solid fa-spinner fa-spin" style="font-size:24px;margin-bottom:8px;color:var(--blue)"></i><div>Memuat Smart Incident Stream terstruktur bahasa manusia...</div></div>';
          }

          try {
            const svc = window.Services.Data || DataService;
            let resp = await svc.fetch('/api/incidents/smart_stream?limit=50');

            if (resp && Array.isArray(resp.items)) {
              this._kpi = resp.kpi || null;
              this._data = resp.items.map(item => ({
                id: item.id || ('INC-' + item.incident_id),
                incident_id: String(item.incident_id || ''),
                numeric_incident_id: Number(item.numeric_incident_id || item.incident_id || 0),
                pc_name: item.pc_name || 'PC-MKT-NUC',
                pc_online: Boolean(item.pc_online),
                flag: item.flag || 'TELEMETRY_EVENT',
                source: item.source || 'AI_INCIDENT_ENGINE',
                summary: item.summary || ('Anomali Telemetri pada ' + (item.pc_name || 'Perangkat')),
                root_cause: item.root_cause || 'Anomali sinyal telemetri terdeteksi oleh pipeline observabilitas.',
                recommended_action: item.recommended_action || 'SOP-NET-01: Verifikasi health-check agen & telemetri NATS',
                confidence: Number(item.confidence || 0).toFixed(1).replace(/\.0$/, ''),
                confidence_num: Number(item.confidence || 0),
                status: item.status || 'PLAYBOOK_RUNNING',
                severity: item.severity || 'MEDIUM',
                timestamp: item.timestamp || '—',
                telemetry: item.telemetry || {}
              }));
            } else {
              // Fallback if dedicated endpoint unavailable
              const [logs, fleetRaw] = await Promise.all([
                svc.loadAIDecisionLogs(50).catch(() => []),
                svc.fetch('/api/fleet/admin/devices').catch(() => [])
              ]);
              const fleet = Array.isArray(fleetRaw) ? fleetRaw : (Array.isArray(fleetRaw?.devices) ? fleetRaw.devices : []);
              const onlineMap = {};
              fleet.forEach(d => {
                const name = (d.pc_name || d.name || d.hostname || '').toLowerCase();
                if (name) onlineMap[name] = d.status === 'ONLINE' || d.online === true;
              });
              const seenInc = new Set();
              this._data = (Array.isArray(logs) ? logs : []).filter(l => {
                const key = String(l.incident_id || l.id || '');
                if (seenInc.has(key)) return false;
                seenInc.add(key);
                return true;
              }).map(l => {
                const pcName = l.host || l.device_name || l.node_id || 'PC-MKT-NUC';
                const pcKey = String(pcName).toLowerCase();
                const isOnline = onlineMap[pcKey] !== undefined ? onlineMap[pcKey] : true;
                const rawConf = parseFloat(l.confidence_score || 0);
                const confNum = rawConf * (rawConf <= 1 ? 100 : 1);
                return {
                  id: 'INC-' + (l.incident_id || l.id),
                  incident_id: String(l.incident_id || l.id || ''),
                  numeric_incident_id: Number(l.incident_id || l.id || 0),
                  pc_name: pcName,
                  pc_online: isOnline,
                  flag: l.incident_flag || 'TELEMETRY_EVENT',
                  source: 'AI_INCIDENT_ENGINE',
                  summary: l.first_hypothesis || ('Anomali Telemetri Terdeteksi pada ' + pcName),
                  root_cause: l.second_hypothesis || l.first_hypothesis || 'Anomali telemetri layanan terdeteksi oleh agen.',
                  recommended_action: (l.final_decision && !String(l.final_decision).startsWith('###')) ? l.final_decision : 'Evaluasi Playbook Remediasi',
                  confidence: Math.round(confNum),
                  confidence_num: confNum,
                  status: 'PLAYBOOK_RUNNING',
                  severity: confNum > 90 ? 'HIGH' : 'MEDIUM',
                  timestamp: l.timestamp ? new Date(l.timestamp).toLocaleString('id-ID') : '—',
                  telemetry: {
                    osi_layer_label: 'L7 Application',
                    rule6_gate: 'LOCKED: PENDING DUAL-EVIDENCE',
                    rule6_verified: false
                  }
                };
              });
              this._kpi = null;
            }

            if (this._data.length === 0) {
              this.updateKpis();
              container.innerHTML = '<div style="text-align:center;padding:30px;color:var(--txt3);"><i class="fa-solid fa-circle-check" style="font-size:24px;margin-bottom:8px;color:var(--green2)"></i><div>Tidak ada insiden terdeteksi. Sistem berjalan normal.</div></div>';
              return;
            }

            this.updateKpis();
            this.render();
          } catch (e) {
            console.error("Failed to load Smart Incident Stream:", e);
            if (container && this._data.length === 0) {
              container.innerHTML = '<div style="text-align:center;padding:20px;color:var(--red2)">Gagal terhubung ke AI Stream Engine: ' + this._escHtml(e.message) + '</div>';
            }
          }

          window.ActiveIntervals = window.ActiveIntervals || {};
          if (!window.ActiveIntervals.smart_stream) {
            window.ActiveIntervals.smart_stream = setInterval(() => {
              const panel = document.getElementById('p-smart_stream');
              if (document.hidden || !panel || !panel.classList.contains('active')) return;
              this.load(true);
            }, 10000);
          }
        }
});
window.Modules["6_telemetry_stream"]["smart_stream"] = window.Panels.smart_stream;
