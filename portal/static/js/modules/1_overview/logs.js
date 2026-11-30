/* modules/1_overview/logs.js
 * Atomic Design — 3. Modules Layer (1_overview / logs & smart_stream)
 * Contract: Consumes window.UI.{Atoms,Molecules,Organisms} & window.Services.{Data,WS,ApiInterceptor,JarvisAutoMic,JarvisDuplex}
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["1_overview"] = window.Modules["1_overview"] || {};

if (!window.Panels) window.Panels = {};
Object.assign(window.Panels, {

      logs: {
        _busBound: false,
        _bindBus() {
          if (this._busBound) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._busBound = true;
          bus.on('incident:status_changed', (data) => {
            if (!data || !window.LogStreamer) return;
            const st = String(data.status || 'IN_PROGRESS').toUpperCase();
            const lv = st === 'RESOLVED' ? 'OK' : (st === 'REJECTED' || st === 'CRITICAL') ? 'ERR' : 'INFO';
            window.LogStreamer.add(lv, 'ORCH', `[Incident #${data.incident_id || '?'}] Status transitioned to ${st}${data.approval_status ? ' (HITL: ' + data.approval_status + ')' : ''}`);
          });
          bus.on('incident:verified', (data) => {
            if (!data || !window.LogStreamer) return;
            window.LogStreamer.add('OK', 'AUDIT', `[Rule #6 Dual-Evidence Verified] Incident #${data.incident_id || '?'} verified & closed`);
          });
        },
        async load(silent = false) {
          this._bindBus();
          try {
            const limitEl = document.getElementById('log-limit-select');
            const limit = parseInt(limitEl?.value, 10) || (window.LogStreamer && window.LogStreamer._maxLogs) || 500;
            const logs = await (window.Services.Data || DataService).loadServerLogs(limit);
            if (logs && Array.isArray(logs) && window.LogStreamer) {
              window.LogStreamer.loadBulk(logs, false);
            }
          } catch (err) {
            console.error("Failed to load server logs:", err);
          }
          window.ActiveIntervals = window.ActiveIntervals || {};
          if (!window.ActiveIntervals.live_logs) {
            window.ActiveIntervals.live_logs = setInterval(() => {
              const panel = document.getElementById('p-logs');
              if (document.hidden || !panel || !panel.classList.contains('active')) return;
              if (window.LogStreamer && window.LogStreamer._paused) return;
              this.load(true);
            }, 15000);
          }
        }
      },

      smart_stream: {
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
        },

        updateKpis() {
          const total = this._data.length;
          const resolved = this._data.filter(d => d.status === 'AUTO_RESOLVED').length;
          const hitl = this._data.filter(d => d.status === 'WAITING_APPROVAL').length;
          const avgConf = total > 0
            ? (this._data.reduce((a, b) => a + Number(b.confidence_num || b.confidence || 0), 0) / total).toFixed(1) + '%'
            : '0.0%';

          const uniqueDevices = new Set(this._data.map(d => d.pc_name)).size;
          const onlineCount = this._data.filter(d => d.pc_online).length;
          const offlineCount = total - onlineCount;

          setEl('ss-kpi-total', total);
          setEl('ss-kpi-total-sub', `${uniqueDevices} perangkat (${onlineCount} Online · ${offlineCount} Offline)`);
          setEl('ss-kpi-resolved', resolved);
          setEl('ss-kpi-hitl', hitl);
          setEl('ss-kpi-confidence', avgConf);
        },

        openRCA(incidentId, pcName) {
          if (typeof Nav !== 'undefined' && Nav.go) Nav.go('rca');
          setTimeout(async () => {
            if (window.Panels?.rca?.load) {
              await window.Panels.rca.load();
            }
            const sel = document.getElementById('rca-select');
            if (sel && incidentId) {
              const idStr = String(incidentId);
              if (!Array.from(sel.options).some(o => String(o.value) === idStr)) {
                const opt = document.createElement('option');
                opt.value = idStr;
                opt.textContent = `${idStr} · ${pcName || 'Device'} · STREAM`;
                sel.appendChild(opt);
              }
              sel.value = idStr;
            }
            const target = document.getElementById('rca-target');
            if (target && pcName) {
              if (!Array.from(target.options).some(o => String(o.value) === String(pcName))) {
                const opt = document.createElement('option');
                opt.value = String(pcName);
                opt.textContent = String(pcName);
                target.appendChild(opt);
              }
              target.value = String(pcName);
            }
            if (window.Panels?.rca?.analyze) {
              window.Panels.rca.analyze();
            }
          }, 150);
        },

        openKGraph(incidentId, pcName) {
          if (typeof Nav !== 'undefined' && Nav.go) Nav.go('kgraph');
          setTimeout(() => {
            if (window.Panels?.kgraph?.load) {
              window.Panels.kgraph.load();
            }
          }, 120);
        },

        openEvidence(incidentId) {
          if (typeof Nav !== 'undefined' && Nav.go) Nav.go('evidence');
          setTimeout(() => {
            if (window.Panels?.evidence?.inspectEvidence) {
              window.Panels.evidence.inspectEvidence(String(incidentId));
            }
          }, 180);
        },

        openApproval(incidentId) {
          if (typeof Nav !== 'undefined' && Nav.go) Nav.go('approval_queue');
          setTimeout(() => {
            if (window.Panels?.approval_queue?.load) {
              window.Panels.approval_queue.load();
            }
          }, 120);
        },

        render() {
          const container = document.getElementById('ss-feed-container');
          if (!container) return;

          const searchQ = (document.getElementById('ss-search-inp')?.value || '').toLowerCase().trim();
          const statusF = document.getElementById('ss-filter-status')?.value || '';
          const deviceF = document.getElementById('ss-filter-device')?.value || '';

          const filtered = this._data.filter(item => {
            if (statusF && item.status !== statusF) return false;
            if (deviceF === 'ONLINE' && !item.pc_online) return false;
            if (deviceF === 'OFFLINE' && item.pc_online) return false;
            if (searchQ) {
              const tel = item.telemetry || {};
              const haystack = [
                item.pc_name,
                item.id,
                item.incident_id,
                item.flag,
                item.summary,
                item.root_cause,
                item.recommended_action,
                item.status,
                item.severity,
                item.pc_online ? 'online' : 'offline',
                tel.ip || '',
                tel.location || '',
                tel.osi_layer_label || '',
                tel.rule6_gate || '',
                tel.anomaly_metric || ''
              ].join(' ').toLowerCase();
              if (!haystack.includes(searchQ)) return false;
            }
            return true;
          });

          if (filtered.length === 0) {
            container.innerHTML = '<div style="text-align:center;padding:25px;color:var(--txt3);font-family:monospace;"><i class="fa-solid fa-filter" style="margin-right:6px"></i> Tidak ada insiden yang cocok dengan filter pencarian.</div>';
            return;
          }

          container.innerHTML = filtered.map(item => {
            const esc = (v) => this._escHtml(v);
            const isOnline = item.pc_online;
            const deviceBadge = isOnline
              ? '<span class="tag tag-green" style="font-size:9.5px;">● ONLINE</span>'
              : '<span class="tag tag-gray" style="font-size:9.5px;">○ OFFLINE</span>';

            let statusBadge = '<span class="tag tag-blue">▶ PLAYBOOK RUNNING</span>';
            if (item.status === 'AUTO_RESOLVED') statusBadge = '<span class="tag tag-green">✔ AUTO-RESOLVED (RULE #6)</span>';
            else if (item.status === 'WAITING_APPROVAL') statusBadge = '<span class="tag tag-orange">⚡ WAITING HITL APPROVAL</span>';
            else if (item.status === 'FAILED') statusBadge = '<span class="tag tag-red">❌ CRITICAL / FAILED</span>';

            const sevBorder = item.severity === 'CRITICAL' ? 'var(--red)' : item.severity === 'HIGH' ? 'var(--orange)' : 'var(--blue)';
            const tel = item.telemetry || {};
            const layerBadge = tel.osi_layer_label ? `<span class="badge bd-bl" style="font-size:9.5px;">${esc(tel.osi_layer_label)}</span>` : '';
            const ipLocText = [tel.ip, tel.location].filter(Boolean).join(' · ');
            const ipLocBadge = ipLocText ? `<span style="font-size:10px;color:var(--txt3);font-family:monospace;"><i class="fa-solid fa-network-wired" style="margin-right:3px;color:var(--cyan)"></i>${esc(ipLocText)}</span>` : '';

            const telPills = [];
            if (tel.anomaly_metric && tel.z_score) {
              telPills.push(`<span class="tag tag-orange" style="font-size:9.5px;"><i class="fa-solid fa-wave-square" style="margin-right:3px"></i>Metric: ${esc(tel.anomaly_metric)} · Z-Score: ${esc(Number(tel.z_score).toFixed(2))}σ</span>`);
            }
            if (tel.cpu_percent > 0) {
              telPills.push(`<span class="tag tag-red" style="font-size:9.5px;"><i class="fa-solid fa-microchip" style="margin-right:3px"></i>CPU: ${esc(Number(tel.cpu_percent).toFixed(1))}%</span>`);
            }
            if (tel.disk_percent > 0) {
              telPills.push(`<span class="tag tag-blue" style="font-size:9.5px;"><i class="fa-solid fa-hard-drive" style="margin-right:3px"></i>Disk: ${esc(Number(tel.disk_percent).toFixed(0))}%</span>`);
            }
            if (tel.reflection_count > 1) {
              telPills.push(`<span class="tag tag-gray" style="font-size:9.5px;" title="Jumlah iterasi refleksi AI yang telah dideduplikasi untuk insiden ini"><i class="fa-solid fa-layer-group" style="margin-right:3px"></i>${esc(tel.reflection_count.toLocaleString())}x Refleksi AI Dideduplikasi</span>`);
            }
            const rule6Color = tel.rule6_verified ? 'tag-green' : (item.status === 'WAITING_APPROVAL' ? 'tag-orange' : 'tag-gray');
            const rule6Icon = tel.rule6_verified ? 'fa-shield-check' : 'fa-lock';
            if (tel.rule6_gate) {
              telPills.push(`<span class="tag ${rule6Color}" style="font-size:9.5px;"><i class="fa-solid ${rule6Icon}" style="margin-right:3px"></i>${esc(tel.rule6_gate)}</span>`);
            }

            const incIdSafe = esc(item.incident_id);
            const pcNameSafe = esc(item.pc_name);

            return `
              <div style="background:rgba(15,23,42,0.65); border:1px solid var(--bd2); border-left:4px solid ${sevBorder}; border-radius:8px; padding:14px; box-shadow:0 4px 12px rgba(0,0,0,0.25);">
                <div style="display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:8px; margin-bottom:8px;">
                  <div style="display:flex; align-items:center; flex-wrap:wrap; gap:8px;">
                    <b style="font-size:13px; color:var(--txt1);"><i class="fa-solid fa-desktop" style="color:var(--blue);margin-right:4px"></i> ${pcNameSafe}</b>
                    ${deviceBadge}
                    <span class="badge bd-bl" style="font-size:10px;">${esc(item.id)}</span>
                    ${layerBadge}
                    ${ipLocBadge}
                  </div>
                  <div style="display:flex; align-items:center; flex-wrap:wrap; gap:8px;">
                    ${statusBadge}
                    <span style="font-size:11px; color:var(--purple2); font-weight:600;"><i class="fa-solid fa-brain" style="margin-right:3px"></i> Conf: ${esc(item.confidence)}%</span>
                    <span style="font-size:10.5px; color:var(--txt3);">${esc(item.timestamp)}</span>
                  </div>
                </div>

                <div style="font-weight:600; font-size:12.5px; color:var(--txt1); margin-bottom:6px;">
                  🚨 ${esc(item.summary)}
                </div>

                ${telPills.length > 0 ? `<div style="display:flex; flex-wrap:wrap; gap:6px; margin-bottom:8px;">${telPills.join('')}</div>` : ''}

                <div style="background:rgba(0,0,0,0.3); border-radius:6px; padding:8px 12px; margin-bottom:10px; font-size:11.5px; color:var(--txt2); border:1px solid rgba(255,255,255,0.05);">
                  <div style="margin-bottom:4px;"><b>Sebab Masalah:</b> <span style="color:var(--txt1);">${esc(item.root_cause)}</span></div>
                  <div><b>Rekomendasi AI:</b> <code style="color:var(--cyan2);">${esc(item.recommended_action)}</code></div>
                </div>

                <div style="display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:8px;">
                  <div style="display:flex; flex-wrap:wrap; gap:6px;">
                    <button class="btn btn-ghost btn-xs" onclick="Panels.smart_stream.openRCA('${incIdSafe}','${pcNameSafe}');"><i class="fa-solid fa-magnifying-glass" style="margin-right:4px"></i>RCA 5-Why</button>
                    <button class="btn btn-ghost btn-xs" onclick="Panels.smart_stream.openKGraph('${incIdSafe}','${pcNameSafe}');"><i class="fa-solid fa-diagram-project" style="margin-right:4px"></i>Knowledge Graph</button>
                    <button class="btn btn-ghost btn-xs" onclick="Panels.smart_stream.openEvidence('${incIdSafe}');"><i class="fa-solid fa-shield-halved" style="margin-right:4px"></i>Audit Bukti (Rule #6)</button>
                  </div>
                  ${item.status === 'WAITING_APPROVAL' ? `<button class="btn btn-success btn-xs" onclick="Panels.smart_stream.openApproval('${incIdSafe}');"><i class="fa-solid fa-check" style="margin-right:4px"></i>Approve Remediasi (HITL)</button>` : ''}
                </div>
              </div>
            `;
          }).join('');
        }
      },

});

window.Modules["1_overview"]["logs"] = window.Panels;
