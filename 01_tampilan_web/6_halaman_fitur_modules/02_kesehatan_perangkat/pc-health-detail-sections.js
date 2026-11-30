/* modules/2_fleet_health/pc-health-detail-sections.js — PC Deep Diagnostics HTML section builders */
(function () {
  'use strict';
  if (!window.Panels || !window.Panels.pchealth) return;
  Object.assign(window.Panels.pchealth, {
    _renderDetailHardwareBase(d, diag, resp, meta) {
      let itemsHtml = '';
            const net = diag.network_advanced || {};
            const dataSource = diag.data_source || 'unknown';
            const dataSourceBadge = dataSource === 'live_agent'
              ? '<span class="tag tag-green" style="margin-left:8px">🟢 Live Agent</span>'
              : '<span class="tag tag-orange" style="margin-left:8px">🗄️ DB Snapshot</span>';

            // ─── Rebuild base metrics from agent data ────────────────────────────
            const cpuV = diag.cpu_usage || meta.cpu || 0;
            const ramV = diag.ram_usage || meta.ram || 0;
            const diskV = diag.disk_usage || meta.disk || 0;
            const agentBuild = diag.agent_build || meta.agent_build || '—';
            const agentVersion = diag.agent_version || meta.agent_version || '—';
            const bitlocker = diag.bitlocker || meta.bitlocker || '—';
            const firewallStatus = (diag.firewall !== undefined ? diag.firewall : meta.firewall);
            const cpuColor = cpuV > 85 ? 'var(--red2)' : cpuV > 60 ? 'var(--orange2)' : 'var(--green2)';
            const ramColor = ramV > 90 ? 'var(--red2)' : ramV > 70 ? 'var(--orange2)' : 'var(--txt)';
            const diskColor = diskV > 90 ? 'var(--red2)' : diskV > 75 ? 'var(--orange2)' : 'var(--txt)';

            const baseMetricsArr = [
              { k: 'CPU Usage', v: `${cpuV}%`, color: cpuColor },
              { k: 'RAM Usage', v: `${ramV}%`, color: ramColor },
              { k: 'Disk Usage', v: `${diskV}%`, color: diskColor },
              { k: 'Agent Build', v: agentBuild, color: 'var(--blue)' },
              { k: 'Agent Version', v: agentVersion, color: 'var(--txt)' },
              { k: 'OS Version', v: diag.os_version || meta.os_version || 'Windows', color: 'var(--txt)' },
              { k: 'Bitlocker', v: bitlocker, color: bitlocker === 'Protected' ? 'var(--green2)' : 'var(--orange2)' },
              { k: 'Firewall', v: firewallStatus ? '🛡️ Enabled' : '⚠️ Disabled', color: firewallStatus ? 'var(--green2)' : 'var(--red2)' },
              { k: 'IP Address', v: resp.ip || d.ip || '—', color: 'var(--txt)' },
            ];
            const updatedTimeStr = diag.updated_at || new Date().toLocaleTimeString();
            itemsHtml = `<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:10px">
          <span style="font-size:11px;color:var(--txt3)">Sumber data: ${dataSourceBadge}</span>
          <span style="font-size:10px;color:var(--txt3)">Terakhir diperbarui: <strong>${updatedTimeStr}</strong> · Auto-refresh 8s</span>
        </div>
        <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(170px,1fr));gap:8px;margin-bottom:15px">`
              + baseMetricsArr.map(i => `<div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase;letter-spacing:.5px">${_esc(i.k)}</div><div style="font-size:13px;font-weight:600;color:${i.color || 'var(--txt)'};margin-top:3px">${_esc(String(i.v ?? '—'))}</div></div>`).join('')
              + '</div>';
            // 1. Build Network Monitoring section
            let netHtml = `
          <div class="card-sec" style="margin-top:15px">
            <h4 style="margin-bottom:8px;color:var(--blue);font-size:12px;font-weight:700"><i class="fa-solid fa-network-wired" style="margin-right:6px"></i>Network Monitoring</h4>
            <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(200px,1fr));gap:8px">
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">Client IP Address</div><div style="font-size:12px;font-weight:600;color:var(--cyan);margin-top:2px">${_esc(diag.ip || net.ip || '—')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">Gateway IP</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">${_esc(net.gateway || '—')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">DNS Server</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">${_esc(net.dns || '—')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">DHCP</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">${_esc(net.dhcp || '—')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">MAC Address</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">${_esc(net.mac || '—')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">VPN Status</div><div style="font-size:12px;font-weight:600;color:${net.vpn_status === 'Connected' ? 'var(--green2)' : 'var(--txt)'};margin-top:2px">${_esc(net.vpn_status || 'Disconnected')}</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px">
                <div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">WiFi</div>
                <div style="font-size:11px;font-weight:600;color:${net.wifi_ssid ? 'var(--green2)' : 'var(--txt3)'};margin-top:2px">
                  ${net.wifi_ssid ? '📶 ' + _esc(net.wifi_ssid) : '📵 Disconnected'}
                </div>
                ${net.wifi_signal && net.wifi_ssid ? `<div style="font-size:10px;color:var(--txt3)">${_esc(net.wifi_signal)}</div>` : ''}
                ${net.wifi_bssid ? `<div style="font-size:9px;color:var(--txt3)">${_esc(net.wifi_bssid)} ${net.wifi_channel ? '· Ch.' + _esc(net.wifi_channel) : ''}</div>` : ''}
              </div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">Bandwidth Rate</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">⬇️ ${typeof net.bandwidth_download_kbps === 'number' ? net.bandwidth_download_kbps.toFixed(0) : _esc(net.bandwidth_download_kbps || 0)} KB/s · ⬆️ ${typeof net.bandwidth_upload_kbps === 'number' ? net.bandwidth_upload_kbps.toFixed(0) : _esc(net.bandwidth_upload_kbps || 0)} KB/s</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">Packet Loss & Jitter</div><div style="font-size:12px;font-weight:600;color:${(net.packet_loss_pct > 0) ? 'var(--red2)' : 'var(--txt)'};margin-top:2px">${_esc(net.packet_loss_pct || 0)}% Loss · ${_esc(net.jitter_ms || 0)} ms Jitter</div></div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">Ping Latency</div><div style="font-size:12px;font-weight:600;color:var(--txt);margin-top:2px">${_esc(net.ping_latency_ms || 0)} ms</div></div>
            </div>
          </div>
        `;
      return itemsHtml + netHtml;
    },

    _renderDetailWorkspace(diag, name, d) {
            // 2. Build Enterprise Web App Usage & Multi-Browser Tab Monitoring
            let websHtml = window.BrowserMonitoring ? window.BrowserMonitoring.renderSection(diag, name || (d && d.name) || '') : '';
            if (!websHtml) {
              const curUrl = diag.current_url || (diag.browser && diag.browser.current_url) || '';
              websHtml = `
                <div class="card-sec" style="margin-top:15px">
                  <h4 style="margin-bottom:8px;color:var(--cyan);font-size:12px;font-weight:700"><i class="fa-solid fa-earth-americas" style="margin-right:6px"></i>Web App Usage &amp; URL Monitoring</h4>
                  <div style="background:rgba(0,0,0,.15);border:1px solid rgba(255,255,255,.05);border-radius:6px;padding:10px;font-size:11px;color:var(--txt3)">
                    ${curUrl ? `<div>URL Aktif: <code style="color:var(--cyan)">${_esc(curUrl)}</code></div>` : 'Tidak ada aktivitas tab browser yang dilaporkan agent.'}
                  </div>
                </div>
              `;
            }

            // 3. Build Active Apps & Window Titles
            let appsHtml = '';
            if (diag.apps && diag.apps.length > 0) {
              appsHtml = `
            <div class="card-sec" style="margin-top:15px">
              <h4 style="margin-bottom:8px;color:var(--purple);font-size:12px;font-weight:700"><i class="fa-solid fa-cubes" style="margin-right:6px"></i>Aplikasi & Window Aktif</h4>
              <table class="tbl" style="width:100%;font-size:11px">
                <thead>
                  <tr>
                    <th style="text-align:left;width:120px">Nama Proses</th>
                    <th style="text-align:left">Window Title</th>
                    <th style="text-align:left;width:60px">PID</th>
                  </tr>
                </thead>
                <tbody>
                  ${diag.apps.slice(0, 10).map(app => `
                    <tr>
                      <td style="font-weight:600;color:var(--txt)">${_esc(app.Name || app.ProcessName || 'Unknown')}</td>
                      <td style="color:var(--txt2);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:250px">${_esc(app.MainWindowTitle || '—')}</td>
                      <td>${_esc(app.Id || app.PID || '—')}</td>
                    </tr>
                  `).join('')}
                </tbody>
              </table>
              ${diag.apps.length > 10 ? `<div style="font-size:9px;color:var(--txt3);margin-top:4px;text-align:right">+ ${diag.apps.length - 10} aplikasi lainnya</div>` : ''}
            </div>
          `;
            }
            // 4. Build Printers Status
            let printHtml = '';
            if (diag.printers && diag.printers.installed_list && diag.printers.installed_list.length > 0) {
              printHtml = `
            <div class="card-sec" style="margin-top:15px">
              <h4 style="margin-bottom:8px;color:var(--orange);font-size:12px;font-weight:700"><i class="fa-solid fa-print" style="margin-right:6px"></i>Printer status & drivers</h4>
              <table class="tbl" style="width:100%;font-size:11px">
                <thead>
                  <tr>
                    <th style="text-align:left">Nama Printer</th>
                    <th style="text-align:left">Port</th>
                    <th style="text-align:left">Status</th>
                  </tr>
                </thead>
                <tbody>
                  ${diag.printers.installed_list.map(p => `
                    <tr>
                      <td style="font-weight:600;color:var(--txt)">${_esc(p.name)}</td>
                      <td>${_esc(p.port || '—')}</td>
                      <td><span class="tag ${p.status === 'ONLINE' ? 'tag-green' : 'tag-orange'}">${_esc(p.status)}</span></td>
                    </tr>
                  `).join('')}
                </tbody>
              </table>
            </div>
          `;
            }

            // 4b. Build USB Devices Section
            let usbHtml = '';
            const usbList = diag.usb_devices || [];
            if (usbList.length > 0) {
              const usbTypeIcon = (t, d) => {
                const tl = ((t || '') + ' ' + (d || '')).toLowerCase();
                if (tl.includes('scanner') || tl.includes('barcode') || tl.includes('reader') || tl.includes('symbol') || tl.includes('honeywell') || tl.includes('datalogic') || tl.includes('zebra') || tl.includes('sunmi') || tl.includes('code') || tl.includes('posbarcodescanner') || tl.includes('wia')) return '📷';
                if (tl.includes('printer')) return '🖨️';
                if (tl.includes('hub')) return '🔌';
                if (tl.includes('storage') || tl.includes('diskdrive')) return '💾';
                if (tl.includes('camera') || tl.includes('webcam') || tl.includes('image')) return '📷';
                if (tl.includes('keyboard')) return '⌨️';
                if (tl.includes('mouse') || tl.includes('input') || tl.includes('hidclass')) return '🖱️';
                if (tl.includes('bluetooth')) return '📡';
                if (tl.includes('audio') || tl.includes('headset') || tl.includes('audioendpoint')) return '🔊';
                if (tl.includes('biometric') || tl.includes('fingerprint')) return '🔐';
                return '🔌';
              };
              usbHtml = `
              <div class="card-sec" style="margin-top:15px">
                <h4 style="margin-bottom:8px;color:var(--cyan);font-size:12px;font-weight:700"><i class="fa-solid fa-plug" style="margin-right:6px"></i>USB Devices (${usbList.length} terdeteksi)</h4>
                <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:6px">
                  ${usbList.filter(u => {
                    const desc = (u.description || u.FriendlyName || '').toLowerCase();
                    return desc && !desc.includes('root hub') && desc.trim() !== '';
                  }).map(u => {
                    const desc = _esc(u.description || u.FriendlyName || 'Unknown Device');
                    const type = _esc(u.type || u.Class || 'USB Device');
                    const status = u.status || 'Connected';
                    const vendorId = u.vendor_id || '';
                    const isOk = status === 'Connected' || status === 'OK';
                    const statusColor = isOk ? 'var(--green)' : status === 'Error' ? 'var(--red2)' : 'var(--orange)';
                    return `<div style="background:var(--glass);border-radius:6px;padding:8px 10px;display:flex;align-items:flex-start;gap:8px">
                      <span style="font-size:18px;flex-shrink:0;margin-top:1px">${usbTypeIcon(type, desc)}</span>
                      <div style="min-width:0">
                        <div style="font-size:11px;font-weight:600;color:var(--txt);white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="${desc}">${desc}</div>
                        <div style="font-size:9px;color:var(--txt3);margin-top:1px">${type}</div>
                        ${vendorId ? `<div style="font-size:8.5px;color:var(--txt3);font-family:monospace">${_esc(vendorId.split('\\')[0] || vendorId)}</div>` : ''}
                        <span style="background:${statusColor}20;color:${statusColor};border:1px solid ${statusColor}40;border-radius:3px;padding:1px 5px;font-size:8.5px;font-weight:600;margin-top:3px;display:inline-block">${_esc(status)}</span>
                      </div>
                    </div>`;
                  }).join('')}
                </div>
              </div>
              `;
            }
      return websHtml + appsHtml + printHtml + usbHtml;
    },

    _renderDetailServicesAndLogs(diag, name) {
            // 5. Build Critical Services & Stopped Services
            let servicesHtml = '';
            if (diag.service_status && Object.keys(diag.service_status).length > 0) {
              const svcs = Object.entries(diag.service_status);
              const stoppedSvc = diag.stopped_critical || [];
              const osStr = ((diag.os_version || diag.os || '') + '').toLowerCase();
              const isLinuxSvc = osStr.includes('linux') || (name || '').toLowerCase().includes('linux');
              const svcTitle = isLinuxSvc ? 'Linux Systemd Services (Critical)' : 'Windows Services (Critical)';
              servicesHtml = `
            <div class="card-sec" style="margin-top:15px">
              <h4 style="margin-bottom:8px;color:var(--red);font-size:12px;font-weight:700"><i class="fa-solid fa-sliders" style="margin-right:6px"></i>${svcTitle}</h4>
              <div style="font-size:11px;margin-bottom:6px">
                Critical stopped: ${stoppedSvc.length > 0 ? stoppedSvc.map(s => `<span class="tag tag-orange" style="margin-right:4px">${_esc(s)}</span>`).join('') : '<span class="tag tag-green">None (All running)</span>'}
              </div>
              <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(190px,1fr));gap:6px;max-height:140px;overflow-y:auto;padding-right:4px;border:1px solid rgba(255,255,255,.05);border-radius:4px;padding:6px;background:rgba(0,0,0,.1)">
                ${svcs.map(([sname, sstatus]) => `
                  <div style="display:flex;justify-content:space-between;align-items:center;font-size:10px;background:rgba(255,255,255,.03);padding:4px 8px;border-radius:4px">
                    <span style="color:var(--txt2);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;max-width:115px" title="${_esc(sname)}">${_esc(sname)}</span>
                    <span style="padding:1px 6px;border-radius:3px;font-weight:700;font-size:9px;background:${sstatus === 'Running' ? 'rgba(52,211,153,.15)' : 'rgba(239,68,68,.15)'};color:${sstatus === 'Running' ? 'var(--green2)' : 'var(--red2)'};border:1px solid ${sstatus === 'Running' ? 'rgba(52,211,153,.3)' : 'rgba(239,68,68,.3)'}">${_esc(sstatus)}</span>
                  </div>
                `).join('')}
              </div>
            </div>
          `;
            }

            // ─── 6. Remote Access (Anydesk / Rustdesk) ────────────────────────
            const rd = diag.rustdesk || {};
            const ad = diag.anydesk || {};
            const remoteHtml = `
          <div class="card-sec" style="margin-top:15px">
            <h4 style="margin-bottom:8px;color:var(--green);font-size:12px;font-weight:700"><i class="fa-solid fa-display" style="margin-right:6px"></i>Remote Access (Agent)</h4>
            <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px">
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px">
                <div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">RustDesk</div>
                <div style="font-size:12px;font-weight:600;margin-top:4px;color:var(--txt);display:flex;align-items:center;justify-content:space-between">
                  <span>ID: <code style="color:var(--cyan);font-weight:700">${rd.id && rd.id !== '---' ? _esc(rd.id) : '—'}</code></span>
                  <span class="tag ${rd.running ? 'tag-green' : 'tag-orange'}">${rd.running ? '🟢 Running' : '⚪ Stopped'}</span>
                </div>
              </div>
              <div style="background:var(--glass);border-radius:6px;padding:8px 10px">
                <div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase">AnyDesk</div>
                <div style="font-size:12px;font-weight:600;margin-top:4px;color:var(--txt);display:flex;align-items:center;justify-content:space-between">
                  <span>ID: <code style="color:var(--cyan);font-weight:700">${ad.id && ad.id !== '---' ? _esc(ad.id) : '—'}</code></span>
                  <span class="tag ${ad.running ? 'tag-green' : 'tag-orange'}">${ad.running ? '🟢 Running' : '⚪ Stopped'}</span>
                </div>
              </div>
            </div>
          </div>
        `;

            // ─── 7. Recent Activity from telemetry_logs ───────────────────────
            let recentActivityHtml = '';
            const recentAct = diag.recent_activity || [];
            if (recentAct.length > 0) {
              recentActivityHtml = `
            <div class="card-sec" style="margin-top:15px">
              <h4 style="margin-bottom:8px;color:var(--blue);font-size:12px;font-weight:700"><i class="fa-solid fa-user-check" style="margin-right:6px"></i>Recent User Activity (Agent 05)</h4>
              <table class="tbl" style="width:100%;font-size:11px">
                <thead><tr><th>Waktu</th><th>App Aktif</th><th>Window Title</th><th>Status</th></tr></thead>
                <tbody>
                  ${recentAct.map(a => `<tr>
                    <td style="font-size:10px;color:var(--txt3)">${_esc(a.timestamp || '—')}</td>
                    <td><span class="tag tag-blue">${_esc(a.app_name || '—')}</span></td>
                    <td style="max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${_esc(a.window_title || '—')}</td>
                    <td><span class="tag ${a.is_idle ? 'tag-orange' : 'tag-green'}">${a.is_idle ? 'Idle' : 'Active'}</span></td>
                  </tr>`).join('')}
                </tbody>
              </table>
            </div>
          `;
            }

            // ─── 8. Recent Issues from telemetry_logs ─────────────────────────
            let recentIssuesHtml = '';
            const recentIss = diag.recent_issues || [];
            if (recentIss.length > 0) {
              recentIssuesHtml = `
            <div class="card-sec" style="margin-top:15px">
              <h4 style="margin-bottom:8px;color:var(--red);font-size:12px;font-weight:700"><i class="fa-solid fa-triangle-exclamation" style="margin-right:6px"></i>Detected Issues (Dari Telemetry Agent)</h4>
              <table class="tbl" style="width:100%;font-size:11px">
                <thead><tr><th>Waktu</th><th>Tipe</th><th>Severity</th><th>Browser</th><th>Detail</th></tr></thead>
                <tbody>
                  ${recentIss.map(iss => {
                const sevC = iss.severity === 'high' || iss.severity === 'critical' ? 'tag-red' : 'tag-orange'; return `<tr>
                    <td style="font-size:10px;color:var(--txt3)">${_esc(iss.timestamp || '—')}</td>
                    <td><code style="color:var(--orange2)">${_esc(iss.type || '—')}</code></td>
                    <td><span class="tag ${sevC}">${_esc((iss.severity || '').toUpperCase())}</span></td>
                    <td>${_esc(iss.browser || '—')}</td>
                    <td style="max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${_esc(iss.details || '')}"> ${_esc(iss.details || '—')}</td>
                  </tr>`;
              }).join('')}
                </tbody>
              </table>
            </div>
          `;
            }
      return servicesHtml + remoteHtml + recentActivityHtml + recentIssuesHtml;
    }
  });
})();
