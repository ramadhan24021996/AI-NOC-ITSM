/* modules/2_fleet_health/pc-health.js — Atomic Design Modules Layer (2_fleet_health / pc-health core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["2_fleet_health"] = window.Modules["2_fleet_health"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.pchealth = window.Panels.pchealth || {};
Object.assign(window.Panels.pchealth, {
  _allCards: [],

  async load() {
          const devices = await (window.Services.Data || DataService).loadDevices();
          this._render(devices);
          this._populateRemoteSelect(devices);
          // Populate site filter dropdown
          const siteSelect = document.getElementById('pc-filter-site');
          if (siteSelect) {
            const sites = [...new Set(devices.map(d => getSite(d.ip) || d.location || '').filter(Boolean))];
            const currentVal = siteSelect.value;
            siteSelect.innerHTML = '<option value="">Semua Site</option>' + sites.map(s => `<option value="${_esc(s)}">${_esc(s)}</option>`).join('');
            if (currentVal) siteSelect.value = currentVal;
          }
        },

  _updateKPIs(pcs) {
          const totalEl = document.getElementById('pc-kpi-total');
          const onEl = document.getElementById('pc-kpi-online');
          const offEl = document.getElementById('pc-kpi-offline');
          const avgEl = document.getElementById('pc-kpi-avg');
          if (!totalEl) return;
          const total = pcs.length;
          const onlinePcs = pcs.filter(d => d.status === 'ONLINE');
          const offlineCount = total - onlinePcs.length;
          let cpuSum = 0, ramSum = 0;
          onlinePcs.forEach(d => {
            const meta = d.metadata || {};
            const hw = (() => { try { return (typeof d.hardware_info === 'string') ? JSON.parse(d.hardware_info) : (d.hardware_info || {}); } catch (e) { return {}; } })();
            cpuSum += Math.round(d.cpu || hw.cpu_usage || hw.cpu_percent || meta.cpu || 0);
            ramSum += Math.round(d.ram || hw.ram_usage || hw.mem_percent || meta.ram || 0);
          });
          const avgCpu = onlinePcs.length ? Math.round(cpuSum / onlinePcs.length) : 0;
          const avgRam = onlinePcs.length ? Math.round(ramSum / onlinePcs.length) : 0;
          totalEl.textContent = total;
          if (onEl) onEl.textContent = onlinePcs.length;
          if (offEl) offEl.textContent = offlineCount;
          if (avgEl) avgEl.textContent = onlinePcs.length ? `${avgCpu}% / ${avgRam}%` : '—';
        },

  toggleSitePartition(partKey) {
          if (!this.collapsed) this.collapsed = {};
          this.collapsed[partKey] = !this.collapsed[partKey];
          const el = document.getElementById('pc-part-body-' + partKey);
          const icon = document.getElementById('pc-part-icon-' + partKey);
          if (el) {
            if (this.collapsed[partKey]) {
              el.style.display = 'none';
              if (icon) icon.className = 'fa-solid fa-chevron-right';
            } else {
              el.style.display = 'grid';
              if (icon) icon.className = 'fa-solid fa-chevron-down';
            }
          }
        },

  _render(devices) {
          const grid = document.getElementById('pc-grid');
          if (!grid) return;
          // Filter out printers to show only PCs
          const pcs = devices.filter(d => !(d.name || '').toLowerCase().includes('printer') && !(d.metadata && d.metadata.type === 'printer'));
          this._updateKPIs(pcs);
          const isOff = d => d.status !== 'ONLINE';

          if (pcs.length === 0) {
            grid.innerHTML = '<div style="grid-column:1/-1;text-align:center;padding:40px;color:var(--txt3)"><i class="fa-solid fa-desktop" style="font-size:32px;margin-bottom:10px;display:block;opacity:.3"></i><div>Tidak ada PC terdaftar.</div></div>';
            this._allCards = [];
            return;
          }

          // Group PCs by Site & Router Gateway IP
          const siteGroups = {};
          pcs.forEach(d => {
            const site = getSite(d.ip) || d.location || 'Kantor Pusat - NUC';
            const gw = (d.ip && d.ip.includes('.')) ? (d.ip.split('.').slice(0, 3).join('.') + '.1') : (d.gateway || '192.168.1.1');
            const groupKey = site + '___' + gw;
            if (!siteGroups[groupKey]) {
              siteGroups[groupKey] = {
                siteName: site,
                gatewayIP: gw,
                onlineCount: 0,
                offlineCount: 0,
                devices: []
              };
            }
            if (isOff(d)) {
              siteGroups[groupKey].offlineCount++;
            } else {
              siteGroups[groupKey].onlineCount++;
            }
            siteGroups[groupKey].devices.push(d);
          });

          let html = '';
          Object.values(siteGroups).forEach(group => {
            const total = group.devices.length;
            const safeKey = 'pc_part_' + (group.siteName + '_' + group.gatewayIP).replace(/[^a-zA-Z0-9_-]/g, '_');
            const isCollapsed = this.collapsed && this.collapsed[safeKey];
            const displayStyle = isCollapsed ? 'display:none' : 'display:grid';
            const iconClass = isCollapsed ? 'fa-solid fa-chevron-right' : 'fa-solid fa-chevron-down';
            const siteBadgeCls = group.offlineCount > 0 ? 'border: 1px solid rgba(239,68,68,.35)' : 'border: 1px solid rgba(16,185,129,.35)';
            const escSite = _esc(group.siteName);
            const escGw = _esc(group.gatewayIP);
            html += `
              <div class="site-block-section" data-site-group="${escSite}" style="grid-column:1/-1;margin-bottom:20px;background:rgba(15,23,42,.6);border-radius:12px;padding:16px;box-shadow:0 4px 20px rgba(0,0,0,.25);${siteBadgeCls}">
                <div class="site-block-header" onclick="Panels.pchealth.toggleSitePartition('${safeKey}')" style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:14px;padding-bottom:10px;border-bottom:1px solid rgba(255,255,255,.08);cursor:pointer;user-select:none;transition:background .2s" title="Klik untuk melipat / membuka partisi site ini">
                  <div style="display:flex;align-items:center;gap:10px">
                    <button type="button" onclick="event.stopPropagation(); Panels.pchealth.toggleSitePartition('${safeKey}')" style="background:rgba(255,255,255,.08);border:1px solid rgba(255,255,255,.15);color:var(--cyan);width:26px;height:26px;border-radius:6px;display:flex;align-items:center;justify-content:center;cursor:pointer" title="Toggle Partisi ${escSite}">
                      <i id="pc-part-icon-${safeKey}" class="${iconClass}" style="font-size:11px"></i>
                    </button>
                    <div style="width:34px;height:34px;border-radius:8px;background:rgba(59,130,246,.15);display:flex;align-items:center;justify-content:center;color:var(--blue);font-size:16px">
                      <i class="fa-solid fa-building-circle-check"></i>
                    </div>
                    <div>
                      <div style="font-size:13.5px;font-weight:700;color:var(--txt);letter-spacing:0.2px">🏢 ${escSite}</div>
                      <div style="font-size:11px;color:var(--txt3);display:flex;align-items:center;gap:6px">
                        <span style="background:rgba(6,182,212,.12);color:var(--cyan);padding:1px 6px;border-radius:4px;font-family:monospace;font-weight:600"><i class="fa-solid fa-network-wired" style="margin-right:4px"></i>GW: ${escGw}</span>
                        <span>· Subnet Connected</span>
                      </div>
                    </div>
                  </div>
                  <div style="display:flex;align-items:center;gap:8px">
                    <span style="font-size:11px;font-weight:600;background:rgba(16,185,129,.15);color:var(--green);padding:4px 10px;border-radius:6px;border:1px solid rgba(16,185,129,.25)"><i class="fa-solid fa-circle" style="font-size:7px;margin-right:5px"></i>${group.onlineCount} Online</span>
                    ${group.offlineCount > 0 ? `<span style="font-size:11px;font-weight:600;background:rgba(239,68,68,.15);color:var(--red2);padding:4px 10px;border-radius:6px;border:1px solid rgba(239,68,68,.25)"><i class="fa-solid fa-circle" style="font-size:7px;margin-right:5px"></i>${group.offlineCount} Offline</span>` : ''}
                    <span style="font-size:11px;color:var(--txt3);background:rgba(255,255,255,.05);padding:4px 8px;border-radius:6px">${total} PC</span>
                  </div>
                </div>
                <div id="pc-part-body-${safeKey}" class="site-device-subgrid" style="${displayStyle};grid-template-columns:repeat(auto-fill, minmax(260px, 1fr));gap:12px">
            `;

            group.devices.forEach(d => {
              const offline = isOff(d);
              const meta = d.metadata || {};
              const hw = (() => { try { return (typeof d.hardware_info === 'string') ? JSON.parse(d.hardware_info) : (d.hardware_info || {}); } catch (e) { return {}; } })();
              const site = group.siteName;
              const cpu = Math.round(d.cpu || (hw && (hw.cpu_usage || hw.cpu_percent)) || (meta && meta.cpu) || 0);
              const ram = Math.round(d.ram || (hw && (hw.ram_usage || hw.mem_percent)) || (meta && meta.ram) || 0);
              const safeName = (d.name || '').replace(/[^a-zA-Z0-9]/g, '-');
              const statusBadge = offline
                ? `<span class="dc-rt-status dc-rt-offline"><span class="dc-rt-pulse"></span>OFFLINE</span>`
                : `<span class="dc-rt-status dc-rt-online"><span class="dc-rt-pulse"></span>ONLINE</span>`;
              html += `<div class="device-card ${offline ? 'offline dc-offline' : 'dc-online'}" data-name="${_esc((d.name || '').toLowerCase())}" data-ip="${_esc((d.ip || '').toLowerCase())}" data-status="${_esc(d.status)}" data-site="${_esc(site)}" id="dc-card-${safeName}" onclick="Panels.pchealth.showDetail(${_jsAttr(d.name || '')})">
            <button class="dc-delete-btn" title="Hapus Device" onclick="event.stopPropagation(); Panels.pchealth.confirmDelete(${_jsAttr(d.name || '')})"><i class="fa-solid fa-xmark"></i></button>
            <div class="dc-name" style="padding-left:20px">${getDeviceIcon(d.layer)} <span class="dc-device-name-text" style="flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${_esc(d.name || '')}">${_esc(d.name || 'Unidentified')}</span> <span class="dc-rt-badge" id="rt-badge-${safeName}">${statusBadge}</span></div>
            <div class="dc-row"><span class="dc-lbl">IP</span><span class="dc-val" style="font-family:monospace;font-weight:600">${_esc(d.ip || '—')}</span></div>
            <div class="dc-row"><span class="dc-lbl">Gateway</span><span class="dc-val" style="font-family:monospace;color:var(--cyan)">${escGw}</span></div>
            <div class="dc-row"><span class="dc-lbl">Last Seen</span><span class="dc-val dc-last-seen" id="rt-lastseen-${safeName}" style="color:${offline ? 'var(--red2)' : 'var(--txt2)'}"> ${timeSince(d.last_seen)}</span></div>
            ${meta.hostname ? `<div class="dc-row"><span class="dc-lbl">Hostname</span><span class="dc-val">${_esc(meta.hostname)}</span></div>` : ''}
            ${!offline ? `<div style="margin-top:8px"><div class="pb-wrap"><div class="pb-label"><span>CPU</span><span id="rt-cpu-val-${safeName}">${cpu}%</span></div><div class="pb"><div id="rt-cpu-bar-${safeName}" class="pb-fill ${pbColor(cpu)}" style="width:${cpu}%;animation:none"></div></div></div><div class="pb-wrap"><div class="pb-label"><span>RAM</span><span id="rt-ram-val-${safeName}">${ram}%</span></div><div class="pb"><div id="rt-ram-bar-${safeName}" class="pb-fill ${pbColor(ram)}" style="width:${ram}%;animation:none"></div></div></div></div>` : '<div style="margin-top:8px"><div class="pb"><div class="pb-fill pb-red" style="width:100%;animation:none"></div></div><div style="font-size:10px;color:var(--red2);text-align:center;margin-top:4px">DEVICE OFFLINE</div></div>'}
            <div style="display:flex;gap:4px;margin-top:8px">
              <button class="btn btn-ghost btn-xs" style="flex:1;display:flex;align-items:center;justify-content:center;gap:4px" onclick="event.stopPropagation(); const sel=document.getElementById('remote-target-select'); if(sel){ sel.value=${_jsAttr(d.name)}; sel.dispatchEvent(new Event('change')); } Remote.launch('ping');"><i class="fa-solid fa-signal"></i> Ping</button>
              <button class="btn btn-primary btn-xs" style="flex:1" onclick="event.stopPropagation(); Remote.launchDefault(${_jsAttr(d.name || '')});"><i class="fa-solid fa-desktop" style="margin-right:4px"></i> Remote</button>
            </div>
          </div>`;
            });

            html += `</div></div>`;
          });

          grid.innerHTML = html;
          this._allCards = Array.from(grid.querySelectorAll('.device-card'));
          this.applyFilters();
          // Start real-time status polling if not already running
          this._startStatusPolling();
        },

  _startStatusPolling() {
          if (window.ActiveIntervals.pchealth_status) return; // already running
          window.ActiveIntervals.pchealth_status = setInterval(() => this._pollDeviceStatus(), 30000);
        },

  async _pollDeviceStatus() {
          // Only poll when PC Health panel is active
          const panel = document.getElementById('p-pchealth');
          if (!panel || !panel.classList.contains('active')) return;
          try {
            const devices = await (window.Services.Data || DataService).loadDevices();
            if (!devices || !devices.length) return;
            // Live-patch each card badge & metrics without re-rendering the whole grid
            const pcs = devices.filter(d => !(d.name || '').toLowerCase().includes('printer') && !(d.metadata && d.metadata.type === 'printer'));
            this._updateKPIs(pcs);
            pcs.forEach(d => {
              const safeName = (d.name || '').replace(/[^a-zA-Z0-9]/g, '-');
              const badge = document.getElementById('rt-badge-' + safeName);
              const card = document.getElementById('dc-card-' + safeName);
              const lastSeenEl = document.getElementById('rt-lastseen-' + safeName);
              if (!badge || !card) return;
              const isOnline = d.status === 'ONLINE';
              // Update badge
              badge.innerHTML = isOnline
                ? `<span class="dc-rt-status dc-rt-online"><span class="dc-rt-pulse"></span>ONLINE</span>`
                : `<span class="dc-rt-status dc-rt-offline"><span class="dc-rt-pulse"></span>OFFLINE</span>`;
              // Update card border class
              card.classList.toggle('dc-online', isOnline);
              card.classList.toggle('dc-offline', !isOnline);
              card.classList.toggle('offline', !isOnline);
              card.setAttribute('data-status', d.status);
              // Update last seen
              if (lastSeenEl) {
                lastSeenEl.textContent = ' ' + timeSince(d.last_seen);
                lastSeenEl.style.color = isOnline ? 'var(--txt2)' : 'var(--red2)';
              }
              // Update CPU/RAM bars
              if (isOnline) {
                const meta = d.metadata || {};
                const hw = (() => { try { return (typeof d.hardware_info === 'string') ? JSON.parse(d.hardware_info) : (d.hardware_info || {}); } catch (e) { return {}; } })();
                const cpu = Math.round(d.cpu || hw.cpu_usage || hw.cpu_percent || meta.cpu || 0);
                const ram = Math.round(d.ram || hw.ram_usage || hw.mem_percent || meta.ram || 0);
                const cpuValEl = document.getElementById('rt-cpu-val-' + safeName);
                const cpuBarEl = document.getElementById('rt-cpu-bar-' + safeName);
                const ramValEl = document.getElementById('rt-ram-val-' + safeName);
                const ramBarEl = document.getElementById('rt-ram-bar-' + safeName);
                if (cpuValEl) cpuValEl.textContent = cpu + '%';
                if (cpuBarEl) { cpuBarEl.style.width = Math.min(100, Math.max(0, cpu)) + '%'; cpuBarEl.className = 'pb-fill ' + pbColor(cpu); }
                if (ramValEl) ramValEl.textContent = ram + '%';
                if (ramBarEl) { ramBarEl.style.width = Math.min(100, Math.max(0, ram)) + '%'; ramBarEl.className = 'pb-fill ' + pbColor(ram); }
              }
            });
            // Re-apply search/filter without full re-render
            this.applyFilters();
          } catch (e) { console.warn('[PCHealth] Poll error:', e); }
        },

  async confirmDelete(name) {
          const escName = _esc(name);
          Modal.confirm(
            `⚠️ Hapus Device`,
            `<div style="text-align:center;padding:8px">
          <div style="font-size:28px;margin-bottom:10px">🗑️</div>
          <div style="font-size:13px;font-weight:600;color:var(--txt)">Hapus <span style="color:var(--red2)">${escName}</span>?</div>
          <div style="font-size:11px;color:var(--txt3);margin-top:6px">Device akan dihapus dari database fleet.<br>Data historis tetap tersimpan di telemetry_logs.</div>
        </div>`,
            async () => {
              Modal.close();
              const res = await (window.Services.Data || DataService).fetch('/api/fleet/admin/devices/delete/' + encodeURIComponent(name), { method: 'DELETE' });
              if (res && res.status === 'success') {
                Notify.toast('🗑️ Dihapus', `Device ${escName} berhasil dihapus.`, 'ok');
                // Remove card from DOM immediately
                const safeName = (name || '').replace(/[^a-zA-Z0-9]/g, '-');
                const card = document.getElementById('dc-card-' + safeName);
                if (card) { card.style.transition = 'opacity .3s,transform .3s'; card.style.opacity = '0'; card.style.transform = 'scale(.9)'; setTimeout(() => card.remove(), 320); }
                // Refresh device list
                await this.load();
              } else {
                const errMsg = (res && (res.message || res.error)) ? res.message || res.error : `Gagal menghapus device ${escName}.`;
                Notify.toast('❌ Gagal', errMsg, 'warn');
              }
            }
          );
        },

  closeDetail() {
          const card = document.getElementById('pc-detail-card');
          if (card) card.style.display = 'none';
          if (window._pcDetailTimer) {
            clearInterval(window._pcDetailTimer);
            window._pcDetailTimer = null;
          }
          window._activeDetailDevice = null;
        },

  refreshCurrentDetail() {
          if (window._activeDetailDevice) {
            this.showDetail(window._activeDetailDevice, false);
          }
        },

  applyFilters() {
          const q = (document.getElementById('pc-search').value || '').toLowerCase().trim();
          const st = document.getElementById('pc-filter-status').value;
          const si = document.getElementById('pc-filter-site').value;
          this._allCards.forEach(c => {
            const matchQuery = !q || (c.dataset.name || '').includes(q) || (c.dataset.ip || '').includes(q);
            const visible = matchQuery && (!st || c.dataset.status === st) && (!si || c.dataset.site === si);
            c.style.display = visible ? '' : 'none';
          });
          document.querySelectorAll('.site-block-section').forEach(sec => {
            const siteName = sec.getAttribute('data-site-group');
            if (si && siteName !== si) {
              sec.style.display = 'none';
              return;
            }
            const hasVisibleCard = sec.querySelector('.device-card:not([style*="display: none"])');
            sec.style.display = hasVisibleCard ? '' : 'none';
          });
        },

  _populateRemoteSelect(devices) {
          Remote.populateSelect(devices);
        },

  handleLiveTelemetry(ev) {
          if (!ev) return;
          const rawName = (ev.device || (ev.data && (ev.data.pc_name || ev.data.agent_id)) || '');
          const devName = rawName.toLowerCase();
          const activeDev = (window._activeDetailDevice || '').toLowerCase();

          // 1. If Deep Diagnostics detail modal is currently open for this device, refresh immediately in real time
          if (activeDev && devName && (devName === activeDev || activeDev.includes(devName) || devName.includes(activeDev))) {
            const card = document.getElementById('pc-detail-card');
            if (card && card.style.display !== 'none') {
              this.showDetail(window._activeDetailDevice, true);
            }
          }

          // 2. Hot-patch matching card in PC Health grid if data contains metrics
          if (ev.data && devName && this._allCards) {
            const card = this._allCards.find(c => (c.dataset.name || '').toLowerCase() === devName);
            if (card) {
              const safeName = rawName.replace(/[^a-zA-Z0-9]/g, '-');
              const cpuVal = ev.data.cpu_usage ?? ev.data.cpu ?? ev.data.cpu_percent;
              const ramVal = ev.data.ram_usage ?? ev.data.ram ?? ev.data.memory_percent ?? ev.data.mem_percent;
              if (cpuVal !== undefined) {
                const cpuPct = Math.min(100, Math.max(0, Math.round(cpuVal)));
                const cpuBar = document.getElementById('rt-cpu-bar-' + safeName);
                const cpuLbl = document.getElementById('rt-cpu-val-' + safeName);
                if (cpuBar) { cpuBar.style.width = cpuPct + '%'; cpuBar.className = 'pb-fill ' + pbColor(cpuPct); }
                if (cpuLbl) cpuLbl.textContent = cpuPct + '%';
              }
              if (ramVal !== undefined) {
                const ramPct = Math.min(100, Math.max(0, Math.round(ramVal)));
                const ramBar = document.getElementById('rt-ram-bar-' + safeName);
                const ramLbl = document.getElementById('rt-ram-val-' + safeName);
                if (ramBar) { ramBar.style.width = ramPct + '%'; ramBar.className = 'pb-fill ' + pbColor(ramPct); }
                if (ramLbl) ramLbl.textContent = ramPct + '%';
              }
            }
          }
        }
});
window.Modules["2_fleet_health"]["pc-health"] = window.Panels.pchealth;
