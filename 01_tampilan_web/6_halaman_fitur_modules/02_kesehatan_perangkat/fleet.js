/* modules/2_fleet_health/fleet.js — Atomic Design Modules Layer (2_fleet_health / fleet core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["2_fleet_health"] = window.Modules["2_fleet_health"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.fleet = window.Panels.fleet || {};
Object.assign(window.Panels.fleet, {
  viewMode: 'tree',

  setViewMode(mode) {
          this.viewMode = mode;
          const bTree = document.getElementById('fl-btn-tree');
          const bTbl = document.getElementById('fl-btn-table');
          const cTree = document.getElementById('fleet-tree-container');
          const cTbl = document.getElementById('tbl-fleet-wrap');
          if (bTree && bTbl && cTree && cTbl) {
            if (mode === 'tree') {
              bTree.className = 'btn btn-primary btn-sm';
              bTbl.className = 'btn btn-ghost btn-sm';
              cTree.style.display = 'block';
              cTbl.style.display = 'none';
            } else {
              bTbl.className = 'btn btn-primary btn-sm';
              bTree.className = 'btn btn-ghost btn-sm';
              cTree.style.display = 'none';
              cTbl.style.display = 'block';
            }
          }
        },

  toggleSiteTree(siteId) {
          if (!this.collapsed) this.collapsed = {};
          const safeKey = String(siteId).startsWith('site_') ? siteId : 'site_' + String(siteId).replace(/[^a-zA-Z0-9_-]/g, '_');
          this.collapsed[safeKey] = !this.collapsed[safeKey];
          this.collapsed[siteId] = this.collapsed[safeKey];

          const el = document.getElementById('site-tree-body-' + safeKey) || document.getElementById('site-tree-body-' + siteId);
          const icon = document.getElementById('site-tree-icon-' + safeKey) || document.getElementById('site-tree-icon-' + siteId);
          if (el) {
            if (this.collapsed[safeKey]) {
              el.style.display = 'none';
              if (icon) icon.className = 'fa-solid fa-chevron-right';
            } else {
              el.style.display = 'block';
              if (icon) icon.className = 'fa-solid fa-chevron-down';
            }
          }
        },

  toggleGwTree(gwKey) {
          if (!this.collapsedGw) this.collapsedGw = {};
          this.collapsedGw[gwKey] = !this.collapsedGw[gwKey];
          const el = document.getElementById('gw-tree-body-' + gwKey);
          const icon = document.getElementById('gw-tree-icon-' + gwKey);
          if (el) {
            if (this.collapsedGw[gwKey]) {
              el.style.display = 'none';
              if (icon) icon.className = 'fa-solid fa-chevron-right';
            } else {
              el.style.display = 'block';
              if (icon) icon.className = 'fa-solid fa-chevron-down';
            }
          }
        },

  focusSite(safeSiteKey) {
          if (this.viewMode !== 'tree') {
            this.setViewMode('tree');
          }
          if (this.collapsed && this.collapsed[safeSiteKey]) {
            this.toggleSiteTree(safeSiteKey);
          }
          const el = document.getElementById('site-tree-body-' + safeSiteKey);
          if (el) {
            el.scrollIntoView({ behavior: 'smooth', block: 'center' });
            if (el.parentElement) {
              el.parentElement.style.boxShadow = '0 0 15px rgba(6,182,212,0.5)';
              setTimeout(() => {
                if (el.parentElement) el.parentElement.style.boxShadow = '';
              }, 1500);
            }
          }
        },

  _searchQ: '',

  filter(val) {
          this._searchQ = String(val || '').toLowerCase().trim();
          if (this._devices) {
            this._render(this._devices);
          }
          if (typeof Tables !== 'undefined' && typeof Tables.filter === 'function') {
            Tables.filter('tbl-fleet', val);
          }
        },

  async load() {
          const [devices] = await Promise.all([
            (window.Services.Data || DataService).loadDevices(),
            (window.Services.Data || DataService).loadSites()
          ]);
          const searchInp = document.getElementById('fl-search');
          if (searchInp) {
            this._searchQ = String(searchInp.value || '').toLowerCase().trim();
          }
          this._render(devices);
        },

  async openBatchOTAModal() {
          const devices = await (window.Services.Data || DataService).loadDevices().catch(() => []);
          const optionsHtml = devices.map(d => `<option value="${_esc(d.name)}">${_esc(d.name)} (${_esc(d.ip || 'Offline')}) — ${_esc(d.status)}</option>`).join('');
          Modal.show(
            `🚀 Fleet Push OTA Update Center`,
            `<div style="padding:12px">
              <div style="font-size:12.5px;color:var(--txt2);margin-bottom:12px;line-height:1.5">
                Kirim pembaruan binary agen (v1.1.0) secara langsung via TCP Socket Port 10000 dengan verifikasi checksum SHA-256 otomatis.
              </div>
              <div style="margin-bottom:14px">
                <label style="font-size:11px;font-weight:700;color:var(--txt3);display:block;margin-bottom:6px">Pilih Perangkat Target:</label>
                <select id="ota-target-select" style="width:100%;padding:8px;background:#1e1e1e;color:#fff;border:1px solid var(--border);border-radius:6px;font-size:12px">
                  <option value="__ALL__">🌐 SEMUA PERANGKAT FLEET (Batch Push Update)</option>
                  ${optionsHtml}
                </select>
              </div>
              <div style="background:rgba(34,211,238,.08);border:1px solid rgba(34,211,238,.2);padding:10px;border-radius:6px;font-size:11px;color:var(--cyan)">
                <i class="fa-solid fa-circle-info" style="margin-right:6px"></i>Biner target: <b>linux_agent</b> &amp; <b>windows_agent.exe</b> (SHA-256 Verifikasi Terintegrasi).
              </div>
            </div>`,
            [
              {
                label: '🚀 Jalankan Push OTA',
                cls: 'btn-primary',
                fn: async () => {
                  const sel = document.getElementById('ota-target-select');
                  const val = sel ? sel.value : '__ALL__';
                  Modal.close();
                  if (val === '__ALL__') {
                    Notify.toast('🚀 Batch OTA Initiated', 'Mengirim sinyal Push OTA ke seluruh armada perangkat...', 'info', 3000);
                    for (const d of devices) {
                      await this.pushOTA(d.name);
                    }
                  } else {
                    await this.pushOTA(val);
                  }
                }
              },
              { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() }
            ],
            '🚀'
          );
        },

  async pushOTA(name) {
          const safeName = _esc(name);
          Modal.show(
            `🚀 Memproses Push OTA Update — ${safeName}`,
            `<div style="text-align:center;padding:24px">
              <div style="font-size:42px;margin-bottom:14px;animation:pulse 1s infinite">📡</div>
              <div style="font-size:15px;font-weight:700;color:var(--txt);margin-bottom:6px">Menghubungkan ke ${safeName}...</div>
              <div style="font-size:12px;color:var(--txt3);line-height:1.5">Menghitung SHA-256 binary & mengirimkan payload OTA via TCP Socket Port 10000...</div>
            </div>`,
            [],
            '🚀'
          );
          Notify.toast('🚀 OTA Initiated', `Mempersiapkan pembaruan OTA untuk ${name}...`, 'info', 2000);
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/fleet/ota/trigger', {
              method: 'POST',
              body: JSON.stringify({ device_name: name })
            });
            if (res && (res.status === 'success' || res.ota_status === 'SUCCESS')) {
              const isOk = res.ota_status === 'SUCCESS';
              Modal.show(
                isOk ? `✅ OTA Update Berhasil Terkirim` : `⚠️ OTA Payload Queued`,
                `<div style="text-align:center;padding:18px">
                  <div style="font-size:44px;margin-bottom:12px">${isOk ? '🚀' : '⏳'}</div>
                  <div style="font-size:16px;font-weight:700;color:${isOk ? 'var(--green2)' : 'var(--orange)'};margin-bottom:10px">${isOk ? 'BERHASIL DIKIRIM (ONLINE)' : 'TERJADWAL / QUEUED'}</div>
                  <div style="font-size:12.5px;color:var(--txt);line-height:1.6;background:var(--glass);padding:12px;border-radius:8px;border:1px solid var(--border);margin-bottom:12px">${_esc(res.message)}</div>
                  <div style="font-size:11.5px;color:var(--txt3);background:rgba(0,0,0,.2);padding:8px;border-radius:6px">Platform: <b style="color:var(--cyan)">${_esc((res.platform || 'WINDOWS').toUpperCase())}</b> | Versi: <b style="color:var(--purple2)">${_esc(res.version || 'v1.1.0')}</b><br>SHA256: <span style="font-family:monospace;color:var(--cyan)">${_esc((res.sha256 || '').substring(0, 20))}...</span></div>
                </div>`,
                [{ label: 'Tutup & Selesai', cls: 'btn-primary', fn: () => Modal.close() }],
                isOk ? '✅' : '⚠️'
              );
              Notify.toast(isOk ? '🚀 OTA Success' : '⏳ OTA Queued', res.message, isOk ? 'ok' : 'warn', 5000);
              if (window.LogStreamer) LogStreamer.add(isOk ? 'OK' : 'WARN', 'OTA', res.message);
            } else {
              const errMsg = res ? res.message : `Gagal mengirim sinyal OTA ke ${name}. Server tidak merespons.`;
              Modal.show(
                `❌ OTA Update Gagal`,
                `<div style="text-align:center;padding:18px">
                  <div style="font-size:44px;margin-bottom:12px">❌</div>
                  <div style="font-size:16px;font-weight:700;color:var(--red2);margin-bottom:10px">GAGAL MENGIRIM OTA UPDATE</div>
                  <div style="font-size:12.5px;color:var(--txt);background:rgba(239,68,68,.12);padding:12px;border-radius:8px;border:1px solid rgba(239,68,68,.3);margin-bottom:10px">${_esc(errMsg)}</div>
                  <div style="font-size:11px;color:var(--txt3)">Pastikan service agen pada PC klien (${safeName}) sudah berjalan di port 10000.</div>
                </div>`,
                [{ label: 'Tutup', cls: 'btn-ghost', fn: () => Modal.close() }],
                '❌'
              );
              Notify.toast('❌ OTA Failed', errMsg, 'crit', 5000);
            }
          } catch (e) {
            Modal.show(
              `❌ OTA Error Exception`,
              `<div style="text-align:center;padding:18px">
                <div style="font-size:44px;margin-bottom:12px">💥</div>
                <div style="font-size:16px;font-weight:700;color:var(--red2);margin-bottom:10px">SYSTEM EXCEPTION ERROR</div>
                <div style="font-size:12.5px;color:var(--txt);background:rgba(239,68,68,.12);padding:12px;border-radius:8px;border:1px solid rgba(239,68,68,.3)">${_esc(e.message)}</div>
              </div>`,
              [{ label: 'Tutup', cls: 'btn-ghost', fn: () => Modal.close() }],
              '💥'
            );
            Notify.toast('❌ OTA Error', e.message, 'crit', 5000);
          }
        },

  async deleteDevice(name) {
          const safeName = _esc(name);
          Modal.confirm(
            `⚠️ Hapus Device`,
            `<div style="text-align:center;padding:8px">
          <div style="font-size:28px;margin-bottom:10px">🗑️</div>
          <div style="font-size:13px;font-weight:600;color:var(--txt)">Hapus <span style="color:var(--red2)">${safeName}</span>?</div>
          <div style="font-size:11px;color:var(--txt3);margin-top:6px">Device akan dihapus dari database fleet.<br>Data historis tetap tersimpan di telemetry_logs.</div>
        </div>`,
            async () => {
              Modal.close();
              const res = await (window.Services.Data || DataService).fetch('/api/fleet/admin/devices/delete/' + encodeURIComponent(name), { method: 'DELETE' });
              if (res && (res.status === 'success' || res.ok)) {
                Modal.show(
                  `✅ Device Berhasil Dihapus`,
                  `<div style="text-align:center;padding:16px">
                    <div style="font-size:40px;margin-bottom:12px">🗑️</div>
                    <div style="font-size:15px;font-weight:700;color:var(--green2);margin-bottom:8px">PENGHAPUSAN BERHASIL (SUCCESS)</div>
                    <div style="font-size:12px;color:var(--txt);line-height:1.5;background:var(--glass);padding:12px;border-radius:6px;border:1px solid var(--border)">Perangkat <b style="color:var(--cyan)">${safeName}</b> telah berhasil dihapus dari database Fleet Management.</div>
                  </div>`,
                  [{ label: 'Selesai', cls: 'btn-primary', fn: () => Modal.close() }],
                  '✅'
                );
                Notify.toast('🗑️ Dihapus', `Device ${name} berhasil dihapus.`, 'ok');
                await (window.Services.Data || DataService).loadDevices();
                Panels.fleet.load();
              } else {
                const errMsg = res ? (res.message || res.error) : `Gagal menghapus device ${name}. Server tidak merespons.`;
                Modal.show(
                  `❌ Penghapusan Gagal`,
                  `<div style="text-align:center;padding:16px">
                    <div style="font-size:40px;margin-bottom:12px">❌</div>
                    <div style="font-size:15px;font-weight:700;color:var(--red2);margin-bottom:8px">GAGAL MENGHAPUS DEVICE</div>
                    <div style="font-size:12px;color:var(--txt);background:rgba(239,68,68,.12);padding:12px;border-radius:6px;border:1px solid rgba(239,68,68,.3)">${_esc(errMsg)}</div>
                  </div>`,
                  [{ label: 'Tutup', cls: 'btn-ghost', fn: () => Modal.close() }],
                  '❌'
                );
                Notify.toast('❌ Gagal', errMsg, 'warn');
              }
            }
          );
        },

  _matchesSearch(d, siteName = '', gwIP = '') {
          const q = this._searchQ;
          if (!q) return true;
          const haystack = [
            d.name, d.pc_name, d.ip, d.status, d.site, d.site_id, d.location,
            d.gateway, d.version, d.agent_version, d.os_version, siteName, gwIP
          ].map(x => String(x || '').toLowerCase()).join(' ');
          return haystack.includes(q);
        }
});
window.Modules["2_fleet_health"]["fleet"] = window.Panels.fleet;
