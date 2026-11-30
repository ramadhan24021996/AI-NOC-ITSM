/* modules/2_fleet_health/fleet-tree.js — Fleet site panel & hierarchical gateway tree */
(function () {
  'use strict';
  if (!window.Panels || !window.Panels.fleet) return;
  Object.assign(window.Panels.fleet, {
    _renderSitesPanel(sites) {
          // Sites list panel
          htmlEl('fl-sites-list', sites.map((s, idx) => {
            const safeSiteKey = 'site_' + String(s.site_id || s.site_name || idx).replace(/[^a-zA-Z0-9_-]/g, '_');
            const siteDevs = this._devices.filter(d => (d.site_id === s.site_id) || (d.site === s.site_name) || (d.location === s.site_name) || (getSite(d.ip) === s.site_name));
            const ok = siteDevs.filter(d => d.status === 'ONLINE').length;
            const editBtn = `<button class="btn btn-ghost btn-xs" style="padding:2px 6px;border-radius:4px;cursor:pointer" onclick="event.stopPropagation(); RemoteSettings.open(); RemoteSettings.switchTab('siterouter'); RemoteSettings.editSite('${_jsAttr(s.site_id)}')" title="Edit Site"><i class="fa-solid fa-pen" style="font-size:9px"></i></button>`;
            const deleteBtn = `<button class="btn btn-xs" style="background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.4);color:var(--red2);padding:2px 6px;border-radius:4px;cursor:pointer" onclick="event.stopPropagation(); RemoteSettings.deleteSite('${_jsAttr(s.site_id)}', '${_jsAttr(s.site_name)}')" title="Hapus Site"><i class="fa-solid fa-trash-can" style="font-size:9px"></i> Hapus</button>`;
            const gwText = s.router_ip ? `<span style="font-size:10px;font-family:monospace;color:var(--cyan)">GW: ${_esc(s.router_ip)}:${_esc(s.router_port || 80)}</span>` : '<span style="font-size:10px;color:var(--txt3)">No Gateway</span>';
            return `<div class="li-row" style="padding:10px 12px;cursor:pointer;transition:background .2s" onclick="Panels.fleet.focusSite('${_jsAttr(safeSiteKey)}')" title="Klik untuk melipat / melihat perangkat di site ini">
          <div>
            <div style="font-weight:600;color:var(--txt);font-size:12px">🏢 ${_esc(s.site_name)} <span style="font-size:10px;color:var(--txt3)">(${_esc(s.site_id)})</span></div>
            <div style="margin-top:2px">${gwText}</div>
          </div>
          <div style="display:flex;align-items:center;gap:6px">
            <span class="tag ${ok < siteDevs.length && siteDevs.length > 0 ? 'tag-orange' : (siteDevs.length > 0 ? 'tag-green' : 'tag-gray')}">${siteDevs.length ? ok + '/' + siteDevs.length + ' OK' : 'No Devices'}</span>
            ${editBtn}
            ${deleteBtn}
          </div>
        </div>`;
          }).join(''));
    },

    _renderGwPartition(safeSiteKey, gwInfo) {
                  const isGwCollapsed = !this._searchQ && this.collapsedGw && this.collapsedGw[gwInfo.gwKey];
                  const gwDisplayStyle = isGwCollapsed ? 'display:none' : 'display:block';
                  const gwIconClass = isGwCollapsed ? 'fa-solid fa-chevron-right' : 'fa-solid fa-chevron-down';
                  const firstDevAttr = _jsAttr(gwInfo.devices[0]?.name || '');

                  return `
                  <div style="background:rgba(15,23,42,0.45);border:1px solid rgba(6,182,212,0.18);border-radius:6px;margin-bottom:10px;overflow:hidden">
                    <div onclick="Panels.fleet.toggleGwTree('${_jsAttr(gwInfo.gwKey)}')" style="display:flex;justify-content:space-between;align-items:center;padding:8px 12px;background:rgba(6,182,212,0.06);cursor:pointer;user-select:none;border-bottom:1px solid rgba(6,182,212,0.15);transition:background .2s" onmouseover="this.style.background='rgba(6,182,212,0.12)'" onmouseout="this.style.background='rgba(6,182,212,0.06)'" title="Klik untuk melipat / membuka partisi gateway ini">
                      <div style="display:flex;align-items:center;gap:8px">
                        <button type="button" onclick="event.stopPropagation(); Panels.fleet.toggleGwTree('${_jsAttr(gwInfo.gwKey)}')" style="background:rgba(6,182,212,0.15);border:1px solid rgba(6,182,212,0.3);color:var(--cyan);width:22px;height:22px;border-radius:4px;display:flex;align-items:center;justify-content:center;cursor:pointer" title="Toggle Gateway ${_esc(gwInfo.gwIP)}">
                          <i id="gw-tree-icon-${_esc(gwInfo.gwKey)}" class="${gwIconClass}" style="font-size:10px"></i>
                        </button>
                        <span style="font-size:12px;font-weight:700;color:var(--txt)"><i class="fa-solid fa-network-wired" style="color:var(--cyan);margin-right:6px"></i>Partisi Gateway: <span style="font-family:monospace;color:var(--cyan)">${_esc(gwInfo.gwIP)}</span></span>
                        <span style="font-size:10.5px;font-family:monospace;color:var(--purple2);background:rgba(168,85,247,0.1);padding:1px 6px;border-radius:4px">Subnet: ${_esc(gwInfo.subnet)}</span>
                      </div>
                      <div style="display:flex;align-items:center;gap:8px">
                        <span class="tag ${gwInfo.onlineCount === gwInfo.devices.length ? 'tag-green' : 'tag-orange'}" style="font-size:9.5px">● ${gwInfo.onlineCount}/${gwInfo.devices.length} Online</span>
                        <button class="btn btn-ghost btn-xs" style="padding:2px 8px;font-size:9.5px" onclick="event.stopPropagation(); const sel=document.getElementById('remote-target-select'); if(sel){ sel.value='${firstDevAttr}'; sel.dispatchEvent(new Event('change')); } Remote.launch('ping');" title="Ping Gateway ${_esc(gwInfo.gwIP)}"><i class="fa-solid fa-signal" style="margin-right:3px"></i>Ping GW</button>
                      </div>
                    </div>
                    <div id="gw-tree-body-${_esc(gwInfo.gwKey)}" style="padding:8px 10px;${gwDisplayStyle}">
                      <table class="table-compact" style="width:100%;font-size:11px">
                        <thead>
                          <tr style="color:var(--txt3);border-bottom:1px solid rgba(255,255,255,.05);text-align:left">
                            <th style="padding:5px 6px">Device / Hostname</th>
                            <th style="padding:5px 6px">IP Address</th>
                            <th style="padding:5px 6px">Layer</th>
                            <th style="padding:5px 6px">Version</th>
                            <th style="padding:5px 6px">Status</th>
                            <th style="padding:5px 6px">Telemetry (CPU / RAM / Disk)</th>
                            <th style="padding:5px 6px">Last Seen</th>
                            <th style="padding:5px 6px;text-align:right">Action</th>
                          </tr>
                        </thead>
                        <tbody>
                          ${gwInfo.devices.map(d => {
                            const cpu = Math.round(d.cpu || 0);
                            const ram = Math.round(d.ram || 0);
                            const disk = Math.round(d.disk || 0);
                            const devAttr = _jsAttr(d.name);
                            return `<tr style="border-bottom:1px solid rgba(255,255,255,.03);cursor:pointer;transition:background .15s" onmouseover="this.style.background='rgba(255,255,255,.04)'" onmouseout="this.style.background='transparent'" onclick="event.stopPropagation(); Nav.go('pchealth'); setTimeout(() => { if (window.Panels && window.Panels.pchealth) Panels.pchealth.showDetail('${devAttr}'); }, 150);" title="Klik untuk membuka detail &amp; diagnostik ${_esc(d.name)}">
                              <td style="padding:6px;font-weight:600;color:var(--txt)">
                                <i class="fa-solid ${d.os_type === 'linux' ? 'fa-linux' : 'fa-desktop'}" style="margin-right:6px;color:var(--blue)"></i><span style="color:var(--cyan);text-decoration:underline;text-underline-offset:3px">${_esc(d.name)}</span>
                              </td>
                              <td style="padding:6px;font-family:monospace;color:var(--cyan);font-size:10.5px">${_esc(d.ip || '—')}</td>
                              <td style="padding:6px"><span class="tag tag-blue" style="font-size:9px">L${_esc(d.layer || 1)}</span></td>
                              <td style="padding:6px;font-size:10px;color:var(--purple2)">${_esc(d.version || d.agent_version || d.os_version || 'v2.0.0-Go')}</td>
                              <td style="padding:6px">${statusTag(d.status)}</td>
                              <td style="padding:6px">
                                <div style="display:flex;align-items:center;gap:6px;font-size:9.5px">
                                  <span style="min-width:40px">C: ${cpu}%</span>
                                  <span style="min-width:40px">R: ${ram}%</span>
                                  <span style="min-width:40px">D: ${disk}%</span>
                                </div>
                              </td>
                              <td style="padding:6px;font-size:10px;color:var(--txt2)">${timeSince(d.last_seen)}</td>
                              <td style="padding:6px;text-align:right" onclick="event.stopPropagation()">
                                <div style="display:flex;gap:4px;justify-content:flex-end">
                                  <button class="btn btn-ghost btn-xs" style="padding:2px 6px;font-size:9.5px" onclick="event.stopPropagation(); RemoteSettings.open(); RemoteSettings.switchTab('devicelist'); RemoteSettings.editDevice('${devAttr}');" title="Edit Device &amp; Remote ID"><i class="fa-solid fa-pen"></i></button>
                                  <button class="btn btn-warning btn-xs" style="padding:2px 6px;font-size:9.5px" onclick="event.stopPropagation(); Panels.fleet.pushOTA('${devAttr}')" title="Push OTA Update"><i class="fa-solid fa-cloud-arrow-up"></i> OTA</button>
                                  <button class="btn btn-xs" style="background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.4);color:var(--red2);padding:2px 6px;border-radius:4px;cursor:pointer;font-size:9.5px" onclick="event.stopPropagation(); Panels.fleet.deleteDevice('${devAttr}')"><i class="fa-solid fa-trash-can" style="font-size:9px"></i> Hapus</button>
                                </div>
                              </td>
                            </tr>`;
                          }).join('')}
                        </tbody>
                      </table>
                    </div>
                  </div>
                  `;
    },

    _renderUnassignedDevices(sites) {
      let treeHtml = '';
            // Devices with unassigned site
            const allUnassignedDevs = this._devices.filter(d => !sites.some(s => s.site_id === d.site_id || s.site_name === d.site || s.site_name === d.location || s.site_name === getSite(d.ip)));
            const unassignedDevs = this._searchQ
              ? allUnassignedDevs.filter(d => this._matchesSearch(d, 'Unassigned', ''))
              : allUnassignedDevs;
            if (unassignedDevs.length > 0) {
              const safeUnassignedKey = 'site_unassigned';
              const isCollapsed = !this._searchQ && (this.collapsed[safeUnassignedKey] || this.collapsed['unassigned'] || false);
              const displayStyle = isCollapsed ? 'display:none' : 'display:block';
              const iconClass = isCollapsed ? 'fa-solid fa-chevron-right' : 'fa-solid fa-chevron-down';

              treeHtml += `
            <div style="background:var(--card-bg);border:1px dashed var(--border);border-radius:8px;margin-bottom:12px;overflow:hidden">
              <div onclick="Panels.fleet.toggleSiteTree('${safeUnassignedKey}')" style="display:flex;justify-content:space-between;align-items:center;padding:12px 16px;background:rgba(255,255,255,.01);cursor:pointer;user-select:none;border-bottom:1px solid var(--border);transition:background .2s" onmouseover="this.style.background='rgba(255,255,255,.05)'" onmouseout="this.style.background='rgba(255,255,255,.01)'" title="Klik untuk melipat / membuka perangkat tanpa site">
                <div style="display:flex;align-items:center;gap:10px">
                  <button type="button" onclick="event.stopPropagation(); Panels.fleet.toggleSiteTree('${safeUnassignedKey}')" style="background:rgba(255,255,255,.08);border:1px solid rgba(255,255,255,.15);color:var(--cyan);width:26px;height:26px;border-radius:6px;display:flex;align-items:center;justify-content:center;cursor:pointer">
                    <i id="site-tree-icon-${safeUnassignedKey}" class="${iconClass}" style="font-size:11px"></i>
                  </button>
                  <span style="font-size:14px;font-weight:700;color:var(--txt2)">🌐 Unassigned Devices</span>
                </div>
                <span style="font-size:11px;color:var(--txt3)"><i class="fa-solid fa-desktop" style="margin-right:4px"></i>${unassignedDevs.length} Perangkat</span>
              </div>
              <div id="site-tree-body-${safeUnassignedKey}" style="padding:10px 14px;${displayStyle}">
                <table class="table-compact" style="width:100%;font-size:11.5px">
                  <thead>
                    <tr style="color:var(--txt3);border-bottom:1px solid rgba(255,255,255,.05);text-align:left">
                      <th style="padding:6px 8px">Device</th>
                      <th style="padding:6px 8px">IP</th>
                      <th style="padding:6px 8px">Version</th>
                      <th style="padding:6px 8px">Status</th>
                      <th style="padding:6px 8px">Last Seen</th>
                      <th style="padding:6px 8px;text-align:right">Action</th>
                    </tr>
                  </thead>
                  <tbody>
                    ${unassignedDevs.map(d => {
                      const devAttr = _jsAttr(d.name);
                      return `<tr style="border-bottom:1px solid rgba(255,255,255,.03);cursor:pointer" onclick="event.stopPropagation(); Nav.go('pchealth'); setTimeout(() => { if (window.Panels && window.Panels.pchealth) Panels.pchealth.showDetail('${devAttr}'); }, 150);" title="Klik untuk membuka detail ${_esc(d.name)}">
                      <td style="padding:8px;font-weight:600;color:var(--txt)"><span style="color:var(--cyan);text-decoration:underline;text-underline-offset:3px">${_esc(d.name)}</span></td>
                      <td style="padding:8px;font-family:monospace;color:var(--cyan);font-size:11px">${_esc(d.ip || '—')}</td>
                      <td style="padding:8px;font-size:10.5px;color:var(--purple2)">${_esc(d.version || d.agent_version || d.os_version || 'v2.0.0-Go')}</td>
                      <td style="padding:8px">${statusTag(d.status)}</td>
                      <td style="padding:8px;font-size:10.5px;color:var(--txt2)">${timeSince(d.last_seen)}</td>
                      <td style="padding:8px;text-align:right" onclick="event.stopPropagation()">
                        <div style="display:flex;gap:6px;justify-content:flex-end">
                          <button class="btn btn-ghost btn-xs" onclick="event.stopPropagation(); RemoteSettings.open(); RemoteSettings.switchTab('devicelist'); RemoteSettings.editDevice('${devAttr}');" title="Edit Device &amp; Assign Site"><i class="fa-solid fa-pen"></i></button>
                          <button class="btn btn-warning btn-xs" onclick="event.stopPropagation(); Panels.fleet.pushOTA('${devAttr}')" title="Push OTA Update"><i class="fa-solid fa-cloud-arrow-up"></i> OTA</button>
                          <button class="btn btn-xs" style="background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.4);color:var(--red2);padding:2px 6px;border-radius:4px;cursor:pointer" onclick="event.stopPropagation(); Panels.fleet.deleteDevice('${devAttr}')" title="Hapus Device"><i class="fa-solid fa-trash-can" style="font-size:9px"></i> Hapus</button>
                        </div>
                      </td>
                    </tr>`;}).join('')}
                  </tbody>
                </table>
              </div>
            </div>
          `;
            }
      return treeHtml;
    },

    _renderSiteTree(sites) {
      const treeContainer = document.getElementById('fleet-tree-container');
      if (!treeContainer) return;
      if (!this.collapsed) this.collapsed = {};
      if (!this.collapsedGw) this.collapsedGw = {};
      let treeHtml = '';
            sites.forEach((s, idx) => {
              const safeSiteKey = 'site_' + String(s.site_id || s.site_name || idx).replace(/[^a-zA-Z0-9_-]/g, '_');
              const allSiteDevs = this._devices.filter(d => (d.site_id === s.site_id) || (d.site === s.site_name) || (d.location === s.site_name) || (getSite(d.ip) === s.site_name));
              const siteDevs = this._searchQ
                ? allSiteDevs.filter(d => this._matchesSearch(d, s.site_name, s.router_ip))
                : allSiteDevs;

              if (this._searchQ && siteDevs.length === 0 && !String(s.site_name + ' ' + s.site_id + ' ' + s.router_ip).toLowerCase().includes(this._searchQ)) {
                return;
              }

              const okDevs = siteDevs.filter(d => d.status === 'ONLINE').length;
              const statusBadge = siteDevs.length > 0
                ? (okDevs === siteDevs.length ? `<span class="tag tag-green">● ${okDevs}/${siteDevs.length} Online</span>` : `<span class="tag tag-orange">⚠️ ${okDevs}/${siteDevs.length} Online</span>`)
                : `<span class="tag tag-gray">No Devices</span>`;

              const isCollapsed = !this._searchQ && (this.collapsed[safeSiteKey] || this.collapsed[s.site_id] || false);
              const displayStyle = isCollapsed ? 'display:none' : 'display:block';
              const iconClass = isCollapsed ? 'fa-solid fa-chevron-right' : 'fa-solid fa-chevron-down';

              // Sub-group devices by Gateway Partition
              const gwGroups = {};
              siteDevs.forEach(d => {
                const gwIP = (d.gateway || (d.ip && d.ip.includes('.') ? (d.ip.split('.').slice(0, 3).join('.') + '.1') : '') || s.router_ip || '10.20.0.1');
                const subnet = gwIP.includes('.') ? (gwIP.split('.').slice(0, 3).join('.') + '.0/24') : '10.20.0.0/24';
                const gwKey = `${safeSiteKey}_gw_${gwIP.replace(/[^a-zA-Z0-9_-]/g, '_')}`;

                if (!gwGroups[gwKey]) {
                  gwGroups[gwKey] = {
                    gwKey: gwKey,
                    gwIP: gwIP,
                    subnet: subnet,
                    devices: [],
                    onlineCount: 0,
                    offlineCount: 0
                  };
                }
                if (d.status === 'ONLINE') gwGroups[gwKey].onlineCount++;
                else gwGroups[gwKey].offlineCount++;
                gwGroups[gwKey].devices.push(d);
              });

              const gwKeys = Object.keys(gwGroups);
              const gwPartitionsCount = gwKeys.length;

              let gwPartitionsHtml = '';
              if (siteDevs.length === 0) {
                gwPartitionsHtml = '<div style="font-size:11px;color:var(--txt3);padding:12px 0;text-align:center">Belum ada perangkat terdaftar di site ini.</div>';
              } else {
                gwPartitionsHtml = gwKeys.map(gk => this._renderGwPartition(safeSiteKey, gwGroups[gk])).join('');
              }
              treeHtml += `
            <div style="background:var(--card-bg);border:1px solid var(--border);border-radius:8px;margin-bottom:12px;overflow:hidden">
              <div onclick="Panels.fleet.toggleSiteTree('${_jsAttr(safeSiteKey)}')" style="display:flex;justify-content:space-between;align-items:center;padding:12px 16px;background:rgba(255,255,255,.03);cursor:pointer;user-select:none;border-bottom:1px solid var(--border);transition:background .2s" onmouseover="this.style.background='rgba(255,255,255,.07)'" onmouseout="this.style.background='rgba(255,255,255,.03)'" title="Klik untuk melipat / membuka site ini">
                <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
                  <button type="button" onclick="event.stopPropagation(); Panels.fleet.toggleSiteTree('${_jsAttr(safeSiteKey)}')" style="background:rgba(255,255,255,.08);border:1px solid rgba(255,255,255,.15);color:var(--cyan);width:26px;height:26px;border-radius:6px;display:flex;align-items:center;justify-content:center;cursor:pointer" title="Toggle ${_esc(s.site_name)}">
                    <i id="site-tree-icon-${_esc(safeSiteKey)}" class="${iconClass}" style="font-size:11px"></i>
                  </button>
                  <span style="font-size:14px;font-weight:700;color:var(--txt)">🏢 ${_esc(s.site_name)}</span>
                  <span style="font-size:11px;font-family:monospace;color:var(--cyan);background:rgba(34,211,238,.1);padding:2px 8px;border-radius:4px"><i class="fa-solid fa-network-wired" style="margin-right:4px"></i>GW Utama: ${_esc(s.router_ip || '10.20.0.1')}</span>
                  <span style="font-size:10.5px;color:var(--purple2);background:rgba(168,85,247,.1);padding:2px 6px;border-radius:4px">${gwPartitionsCount} Partisi Gateway</span>
                  <span style="font-size:10px;color:var(--txt3);background:var(--glass);padding:2px 6px;border-radius:4px">Prioritas: ${_esc(s.criticality || 'HIGH')}</span>
                </div>
                <div style="display:flex;align-items:center;gap:12px">
                  ${statusBadge}
                  <span style="font-size:11px;color:var(--txt3)"><i class="fa-solid fa-desktop" style="margin-right:4px"></i>${siteDevs.length} Perangkat</span>
                </div>
              </div>
              <div id="site-tree-body-${_esc(safeSiteKey)}" style="padding:10px 14px;${displayStyle}">
                ${gwPartitionsHtml}
              </div>
            </div>
              `;
            });
      treeHtml += this._renderUnassignedDevices(sites);
      if (!treeHtml) {
        treeHtml = `<div style="padding:24px;text-align:center;color:var(--txt3);font-size:12px"><i class="fa-solid fa-filter" style="margin-right:6px"></i> Tidak ada perangkat atau site yang cocok dengan pencarian "<b>${_esc(this._searchQ)}</b>".</div>`;
      }
      treeContainer.innerHTML = treeHtml;
    }
  });
})();
