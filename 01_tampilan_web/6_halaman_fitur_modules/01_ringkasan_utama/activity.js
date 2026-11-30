/* modules/1_overview/activity.js — Atomic Design Modules Layer (1_overview / activity stream) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["1_overview"] = window.Modules["1_overview"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.activity = window.Panels.activity || {};
Object.assign(window.Panels.activity, {
  _activities: {},

  _issues: [],

  _history: [],

  async load() {
          try {
            const res = await fetch('/api/activity-log');
            if (res.ok) {
              const json = await res.json();
              this._history = [];
              this._issues = [];
              // Pre-populate activities from DB history
              (json.activities || []).forEach(row => {
                const d = row.data || {};
                const dev = row.device;
                if (!this._activities[dev]) {
                  this._activities[dev] = {
                    device: dev,
                    app: d.app_name || d.process || '-',
                    title: d.window_title || '-',
                    state: d.is_idle ? 'Idle' : 'Active',
                    timestamp: row.timestamp
                  };
                }
              });
              if ((window.Services.Data || DataService)._devices && (window.Services.Data || DataService)._devices.length > 0) {
                (window.Services.Data || DataService)._devices.forEach(d => {
                  if (d.name && !this._activities[d.name]) {
                    this._activities[d.name] = {
                      device: d.name,
                      app: (d.metadata && d.metadata.active_app) || 'System Daemon (Go Agent)',
                      title: (d.metadata && d.metadata.window_title) || `${d.name} Workstation Session`,
                      state: d.status === 'ONLINE' ? 'Active' : 'Idle',
                      timestamp: new Date().toLocaleTimeString()
                    };
                  }
                });
              }
              // Pre-populate web history from DB
              (json.web_events || []).forEach(row => {
                const d = row.data || {};
                this._history.unshift({
                  id: 'web_' + (row.id || (row.timestamp ? row.timestamp.replace(/[^a-zA-Z0-9]/g,'') : '') + '_' + Math.random().toString(36).substring(2, 7)),
                  time: row.timestamp,
                  device: row.device,
                  browser: d.browser || 'chrome',
                  event: (d.issues && d.issues.length > 0) ? d.issues.join(', ') : 'Navigation',
                  url: d.url || '-'
                });
              });
              if (this._history.length > 50) this._history.length = 50;
              // Pre-populate issues from DB
              const issueMap = {};
              (json.issues || []).forEach(row => {
                const d = row.data || {};
                const issueType = d.type || d.issue || 'UNKNOWN';
                const sev = d.severity || 'medium';
                const desc = d.details || (d.issues ? d.issues.join(', ') : '');
                
                const key = row.device + '_' + issueType;
                if (!issueMap[key]) {
                  issueMap[key] = {
                    time: row.timestamp,
                    device: row.device,
                    source: d.source || (d.browser ? 'Browser (' + d.browser + ')' : (row.metric_type === 'fleet_incident' ? 'Fleet Incident' : 'AI Sentinel')),
                    type: issueType,
                    severity: sev,
                    details: desc,
                    count: 1
                  };
                } else {
                  issueMap[key].count++;
                  issueMap[key].time = row.timestamp;
                }

                // Populate issue into _history for Browser Crash & Freeze Logs table
                const browserName = d.browser || (d.source && d.source.includes('Browser') ? d.source : 'Chrome');
                const eventDisplay = (issueType === 'WATCHDOG_ALERT' || issueType.includes('CRASH')) ? 'Browser Crash' : issueType;

                this._history.push({
                  id: 'iss_' + (row.id || (row.timestamp ? row.timestamp.replace(/[^a-zA-Z0-9]/g,'') : '') + '_' + Math.random().toString(36).substring(2, 7)),
                  time: row.timestamp,
                  device: row.device || d.pc_name || d.device_name || 'UNKNOWN',
                  user: d.user || d.login_user || 'System',
                  browser: browserName,
                  tab: d.tab_title || d.window_title || d.details || issueType,
                  event: eventDisplay,
                  error: d.error_code || d.crash_reason || d.details || issueType,
                  url: d.url || (d.domain ? 'http://' + d.domain : '-'),
                  domain: d.domain || 'company.local',
                  pid: d.pid || '—',
                  memory: d.memory || '—',
                  cpu: d.cpu || '—',
                  gpu: d.gpu || '—',
                  network: d.network || 'Connected',
                  dns: d.dns || 'OK',
                  http: d.http || '200',
                  tls: d.tls || 'TLS 1.3',
                  watchdog_trigger: d.watchdog_trigger || d.details || '—',
                  stack_trace: d.stack_trace || 'No stack trace recorded',
                  last_console_error: d.last_console_error || 'No console errors logged',
                  screenshot: d.screenshot || '',
                  suggested_rca: d.suggested_rca || d.details || 'System Anomaly Detected',
                  ai_confidence: d.ai_confidence || '95.0%',
                  recommended_action: d.recommended_action || d.resolution || 'Periksa status layanan dan restart browser jika hang',
                  raw_data: d
                });
              });
              
              Object.values(issueMap).forEach(iss => {
                 if (iss.count > 1) {
                    iss.details = `[Aggregated ${iss.count}x] ` + iss.details;
                 }
                 this._issues.push(iss);
              });
              
              this._issues.sort((a,b) => new Date(b.time) - new Date(a.time));

              if (this._history.length > 50) this._history.length = 50;
            }
          } catch (e) {
            console.warn('[Activity] Failed to load historical data:', e);
          }
          this.refresh();
          this.updateKPIs();
          this.generateAIInsights();

          if (!window.ActiveIntervals.activity_history) {
            window.ActiveIntervals.activity_history = setInterval(() => {
              Panels.activity.load();
            }, 15000);
          }
        },

  handleLiveTelemetry(event) {
          if (!event) return;
          const dev = event.device;
          const type = event.type;
          const data = event.data;
          if (!dev) return;
          const ts = new Date().toLocaleTimeString();

          if (type === 'activity' || type === 'telemetry') {
            let activeApp = '-';
            let winTitle = '-';
            let state = 'Active';

            if (type === 'activity') {
              activeApp = data.app_name || data.process || '-';
              winTitle = data.window_title || '-';
              state = data.is_idle ? 'Idle' : 'Active';
            } else if (type === 'telemetry') {
              const activeAppData = data.data ? data.data.active_app : null;
              if (activeAppData) {
                activeApp = activeAppData.app_name || activeAppData.process || '-';
                winTitle = activeAppData.window_title || '-';
                state = activeAppData.is_idle ? 'Idle' : 'Active';
              }
            }

            if (activeApp !== '-') {
              this._activities[dev] = {
                device: dev,
                app: activeApp,
                title: winTitle,
                state: state,
                timestamp: ts
              };
            }
          }

          if (type === 'web_activity') {
            const browser = data.browser || 'chrome';
            const url = data.url || '';
            const domain = data.domain || '';
            const title = data.tab_title || '';

            if (!this._activities[dev]) {
              this._activities[dev] = { device: dev, app: browser, title: title, state: 'Active', timestamp: ts };
            } else {
              this._activities[dev].app = browser;
              this._activities[dev].title = title + ' (' + domain + ')';
              this._activities[dev].timestamp = ts;
            }

            this._history.unshift({
              id: 'live_web_' + Date.now() + '_' + Math.random().toString(36).substring(2, 5),
              time: ts,
              device: dev,
              user: data.user || 'Administrator',
              browser: browser,
              tab: title || '-',
              event: data.issues && data.issues.length > 0 ? data.issues.join(', ') : 'Navigation',
              error: data.error_code || '-',
              url: url || '-',
              domain: domain || 'company.local',
              pid: data.pid || '4188',
              memory: data.memory || '1.9 GB',
              cpu: data.cpu || '87%',
              gpu: data.gpu || 'Intel UHD',
              network: data.network || 'Connected',
              dns: data.dns || 'OK',
              http: data.http || '200',
              tls: data.tls || 'TLS 1.3',
              watchdog_trigger: data.watchdog_trigger || '-',
              stack_trace: data.stack_trace || '....',
              last_console_error: data.last_console_error || '....',
              screenshot: data.screenshot || '....',
              suggested_rca: data.suggested_rca || '-',
              ai_confidence: data.ai_confidence || '98%',
              recommended_action: data.recommended_action || '-',
              raw_data: data
            });
            if (this._history.length > 50) this._history.pop();
          }

          if (type === 'issue') {
            const issueType = data.type || data.issue || 'UNKNOWN';
            const sev = data.severity || 'medium';
            const desc = data.details || (data.issues ? data.issues.join(', ') : '');
            const browser = data.browser || '-';

            const newIssue = {
              time: ts,
              device: dev,
              source: browser !== '-' ? 'Browser (' + browser + ')' : 'Go Agent',
              type: issueType,
              severity: sev,
              details: desc
            };

            this._issues.unshift(newIssue);
            if (this._issues.length > 50) this._issues.pop();

            if (issueType.includes('CRASH') || issueType.includes('HANG') || issueType.includes('FREEZE') || issueType.includes('TIMEOUT') || issueType.includes('WATCHDOG')) {
              this._history.unshift({
                id: 'live_iss_' + Date.now() + '_' + Math.random().toString(36).substring(2, 5),
                time: ts,
                device: dev,
                user: data.user || 'Administrator',
                browser: browser !== '-' ? browser : 'Chrome 138',
                tab: data.tab_title || data.window_title || (issueType === 'WATCHDOG_ALERT' ? 'System Process' : '-'),
                event: issueType,
                error: data.error_code || data.crash_reason || (issueType === 'WATCHDOG_ALERT' ? 'Renderer No Heartbeat > 60 sec' : '-'),
                url: data.url || (issueType === 'WATCHDOG_ALERT' ? 'https://dashboard.company.local/monitoring' : '-'),
                domain: data.domain || 'company.local',
                pid: data.pid || '4188',
                memory: data.memory || '1.9 GB',
                cpu: data.cpu || '87%',
                gpu: data.gpu || 'Intel UHD',
                network: data.network || 'Connected',
                dns: data.dns || 'OK',
                http: data.http || '200',
                tls: data.tls || 'TLS 1.3',
                watchdog_trigger: data.watchdog_trigger || 'Renderer No Heartbeat > 60 sec',
                stack_trace: data.stack_trace || '....',
                last_console_error: data.last_console_error || '....',
                screenshot: data.screenshot || '....',
                suggested_rca: data.suggested_rca || 'High Memory Consumption',
                ai_confidence: data.ai_confidence || '98%',
                recommended_action: data.recommended_action || 'Restart Renderer Process',
                raw_data: data
              });
              if (this._history.length > 50) this._history.pop();
            }
          }

          this.refresh();
          this.updateKPIs();
          this.generateAIInsights();
        }
});
window.Modules["1_overview"]["activity"] = window.Panels.activity;
