/* o-remote-settings-devices.js — Organism: RemoteSettings fleet device registry CRUD. */
(function () {
  'use strict';
  if (window.RemoteSettings) {
    Object.assign(window.RemoteSettings, {
  async loadDevicesRegistry() {
    try {
      const resp = await fetch('/api/fleet/admin/devices', { headers: this._authHeaders() });
      const data = await resp.json();
      const devicesList = Array.isArray(data) ? data : (data && Array.isArray(data.devices) ? data.devices : []);
      const tbody = document.getElementById('rs-device-tbody');
      if (!tbody) return;

      if (devicesList.length === 0) {
        tbody.innerHTML = '<tr><td colspan="5" style="text-align:center;padding:12px;color:var(--txt3)">Belum ada device manual terdaftar.</td></tr>';
        return;
      }

      // Load sites list for lookup
      const sResp = await fetch('/api/fleet/admin/sites', { headers: this._authHeaders() });
      const sData = await sResp.json();
      const sitesMap = {};
      (sData.sites || []).forEach(s => { sitesMap[s.site_id] = s.site_name; });

      tbody.innerHTML = devicesList.map(d => {
        const hw = d.hardware_info || {};
        const pcName = d.pc_name || d.name || 'Unknown';
        const ip = d.ip || hw.ip || '—';

        let ids = [];
        if (d.rustdesk_id || hw.rustdesk_id) ids.push(`RustDesk: <b>${this._esc(d.rustdesk_id || hw.rustdesk_id)}</b>`);
        if (hw.anydesk_id) ids.push(`AnyDesk: <b>${this._esc(hw.anydesk_id)}</b>`);
        const vnc = hw.vnc_info || {};
        if (vnc.host || vnc.port) ids.push(`VNC: <b>${this._esc(vnc.host || ip)}:${this._esc(vnc.port || 5900)}</b>`);

        return `<tr style="font-size:10.5px">
      <td style="padding:6px 8px;border:1px solid var(--bd);font-weight:600;color:var(--txt)">${this._esc(pcName)}</td>
      <td style="padding:6px 8px;border:1px solid var(--bd)">${this._esc(sitesMap[d.site_id] || d.site || d.site_id || '—')}</td>
      <td style="padding:6px 8px;border:1px solid var(--bd);font-family:monospace">${this._esc(ip)}</td>
      <td style="padding:6px 8px;border:1px solid var(--bd);color:var(--txt2);line-height:1.4">${ids.join('<br>') || '—'}</td>
      <td style="padding:6px 8px;border:1px solid var(--bd)">
        <div style="display:flex;gap:4px">
          <button class="btn btn-ghost btn-xs" onclick="RemoteSettings.editDevice('${this._jsAttr(pcName)}')">✏ Edit</button>
          <button class="btn btn-danger btn-xs" onclick="RemoteSettings.deleteDevice('${this._jsAttr(pcName)}')">🗑 Hapus</button>
        </div>
      </td>
    </tr>`;
      }).join('');
    } catch (e) {
      console.error("Failed to load device registry:", e);
    }
  },

  async addDevice() {
    try {
      const resp = await fetch('/api/fleet/admin/sites', { headers: this._authHeaders() });
      const data = await resp.json();
      const sites = data.sites || [];

      const siteOptions = sites.map(s => `<option value="${this._esc(s.site_id)}" data-gw="${this._esc(s.router_ip || '')}">${this._esc(s.site_name)} (${this._esc(s.router_ip || '')})</option>`).join('');

      Modal.show('🖥️ Register Target Device', `
    <div>
      <label class="inp-label">Device PC Name (Hostname)</label>
      <input class="inp" id="rs-dev-name" placeholder="PC-001" style="margin-bottom:8px">
      
      <label class="inp-label">Target Site</label>
      <select class="inp" id="rs-dev-site" style="margin-bottom:8px" onchange="
        const opt = this.options[this.selectedIndex];
        const gw = opt.getAttribute('data-gw');
        const gwEl = document.getElementById('rs-dev-gw');
        if (gwEl && gw) gwEl.value = gw;
      ">
        <option value="">Pilih Site...</option>
        ${siteOptions}
      </select>
      
      <label class="inp-label">Gateway / Router IP</label>
      <input class="inp" id="rs-dev-gw" placeholder="10.20.0.1" style="margin-bottom:8px">
      
      <label class="inp-label">PC IP Address</label>
      <input class="inp" id="rs-dev-ip" placeholder="10.20.0.49" style="margin-bottom:8px">
      
      <div style="border-top:1px solid rgba(255,255,255,0.06);margin:10px 0;padding-top:10px;font-size:11px;font-weight:700;color:var(--blue2)">Remote Tools Config</div>
      
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">RustDesk ID</label>
          <input class="inp" id="rs-dev-rd-id" placeholder="ID (RustDesk)">
        </div>
        <div>
          <label class="inp-label">RustDesk Password</label>
          <input class="inp" id="rs-dev-rd-pass" type="password" placeholder="Password (RustDesk)" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
        </div>
      </div>
      
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">AnyDesk ID</label>
          <input class="inp" id="rs-dev-ad-id" placeholder="ID (AnyDesk)">
        </div>
        <div>
          <label class="inp-label">AnyDesk Password</label>
          <input class="inp" id="rs-dev-ad-pass" type="password" placeholder="Password (AnyDesk)" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
        </div>
      </div>
      
      <div style="display:grid;grid-template-columns:1.5fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">VNC Port / VNC Password</label>
          <div style="display:flex;gap:4px">
            <input class="inp" id="rs-dev-vnc-port" value="5900" style="width:70px">
            <input class="inp" id="rs-dev-vnc-pass" type="password" placeholder="Password (VNC)" style="flex:1" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
          </div>
        </div>
      </div>
    </div>
  `, [
        { label: 'Register', cls: 'btn-success', fn: 'RemoteSettings._saveDevice(false)' },
        { label: 'Batal', cls: 'btn-ghost', fn: 'Modal.close()' }
      ]);
    } catch (e) {
      Notify.toast('❌ Error', 'Gagal memuat daftar site', 'err');
    }
  },

  async editDevice(pcName) {
    try {
      const dResp = await fetch('/api/fleet/admin/devices', { headers: this._authHeaders() });
      const dData = await dResp.json();
      const devicesList = Array.isArray(dData) ? dData : (dData && Array.isArray(dData.devices) ? dData.devices : []);
      const d = devicesList.find(x => (x.pc_name || x.name) === pcName);
      if (!d) { Notify.toast('⚠️ Edit', 'Device tidak ditemukan', 'warn'); return; }

      const sResp = await fetch('/api/fleet/admin/sites', { headers: this._authHeaders() });
      const sData = await sResp.json();
      const sites = sData.sites || [];

      const siteOptions = sites.map(s => `<option value="${this._esc(s.site_id)}" data-gw="${this._esc(s.router_ip || '')}" ${d.site_id === s.site_id ? 'selected' : ''}>${this._esc(s.site_name)} (${this._esc(s.router_ip || '')})</option>`).join('');

      const hw = d.hardware_info || {};
      const vnc = hw.vnc_info || {};
      const passwords = hw.remote_passwords || {};

      const rdPassMasked = passwords.rustdesk ? "********" : "";
      const adPassMasked = passwords.anydesk ? "********" : "";
      const vncPassMasked = passwords.vnc ? "********" : "";
      const devName = d.pc_name || d.name || pcName;
      const devIP = d.ip || hw.ip || '';
      const devGW = d.gateway || hw.gateway || '';

      Modal.show('✏ Edit Target Device', `
    <div>
      <label class="inp-label">Device PC Name (ReadOnly)</label>
      <input class="inp" id="rs-dev-name" value="${this._esc(devName)}" readonly style="margin-bottom:8px;background:var(--bg3);opacity:0.7">
      
      <label class="inp-label">Target Site</label>
      <select class="inp" id="rs-dev-site" style="margin-bottom:8px" onchange="
        const opt = this.options[this.selectedIndex];
        const gw = opt.getAttribute('data-gw');
        const gwEl = document.getElementById('rs-dev-gw');
        if (gwEl && gw) gwEl.value = gw;
      ">
        <option value="">Pilih Site...</option>
        ${siteOptions}
      </select>
      
      <label class="inp-label">Gateway / Router IP</label>
      <input class="inp" id="rs-dev-gw" value="${this._esc(devGW)}" style="margin-bottom:8px">
      
      <label class="inp-label">PC IP Address</label>
      <input class="inp" id="rs-dev-ip" value="${this._esc(devIP)}" style="margin-bottom:8px">
      
      <div style="border-top:1px solid rgba(255,255,255,0.06);margin:10px 0;padding-top:10px;font-size:11px;font-weight:700;color:var(--blue2)">Remote Tools Config</div>
      
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">RustDesk ID</label>
          <input class="inp" id="rs-dev-rd-id" value="${this._esc(d.rustdesk_id || hw.rustdesk_id || '')}" placeholder="ID (RustDesk)">
        </div>
        <div>
          <label class="inp-label">RustDesk Password</label>
          <input class="inp" id="rs-dev-rd-pass" type="password" value="${rdPassMasked}" placeholder="${passwords.rustdesk ? '(Unchanged)' : 'Password (RustDesk)'}" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
        </div>
      </div>
      
      <div style="display:grid;grid-template-columns:1fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">AnyDesk ID</label>
          <input class="inp" id="rs-dev-ad-id" value="${this._esc(hw.anydesk_id || '')}" placeholder="ID (AnyDesk)">
        </div>
        <div>
          <label class="inp-label">AnyDesk Password</label>
          <input class="inp" id="rs-dev-ad-pass" type="password" value="${adPassMasked}" placeholder="${passwords.anydesk ? '(Unchanged)' : 'Password (AnyDesk)'}" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
        </div>
      </div>
      
      <div style="display:grid;grid-template-columns:1.5fr 1fr;gap:8px;margin-bottom:8px">
        <div>
          <label class="inp-label">VNC Port / VNC Password</label>
          <div style="display:flex;gap:4px">
            <input class="inp" id="rs-dev-vnc-port" value="${this._esc(vnc.port || 5900)}" style="width:70px">
            <input class="inp" id="rs-dev-vnc-pass" type="password" value="${vncPassMasked}" placeholder="${passwords.vnc ? '(Unchanged)' : 'Password (VNC)'}" style="flex:1" autocomplete="new-password" data-passbolt-ignore="true" data-1p-ignore="true" data-lpignore="true">
          </div>
        </div>
      </div>
    </div>
  `, [
        { label: 'Simpan', cls: 'btn-primary', fn: 'RemoteSettings._saveDevice(true)' },
        { label: 'Batal', cls: 'btn-ghost', fn: 'Modal.close()' }
      ]);
    } catch (e) {
      Notify.toast('❌ Error', 'Gagal memuat data device', 'err');
    }
  },

  async _saveDevice(isEdit) {
    const pcName = document.getElementById('rs-dev-name')?.value;
    const siteId = document.getElementById('rs-dev-site')?.value;
    const gw = document.getElementById('rs-dev-gw')?.value;
    const ip = document.getElementById('rs-dev-ip')?.value;
    const rustdeskId = document.getElementById('rs-dev-rd-id')?.value;
    const anydeskId = document.getElementById('rs-dev-ad-id')?.value;
    const vncPort = document.getElementById('rs-dev-vnc-port')?.value;

    const rdPass = document.getElementById('rs-dev-rd-pass')?.value;
    const adPass = document.getElementById('rs-dev-ad-pass')?.value;
    const vncPass = document.getElementById('rs-dev-vnc-pass')?.value;

    if (!pcName || !ip) { Notify.toast('⚠️ Input', 'PC Name dan IP Address harus diisi', 'warn'); return; }
    Modal.close();

    const passwords = {};
    if (rdPass && rdPass !== "********") passwords.rustdesk = rdPass;
    if (adPass && adPass !== "********") passwords.anydesk = adPass;
    if (vncPass && vncPass !== "********") passwords.vnc = vncPass;

    try {
      const resp = await fetch('/api/fleet/admin/devices/save', {
        method: 'POST',
        headers: this._authHeaders(),
        body: JSON.stringify({
          pc_name: pcName,
          site_id: siteId,
          gateway: gw,
          ip: ip,
          rustdesk_id: rustdeskId,
          anydesk_id: anydeskId,
          vnc_port: vncPort,
          passwords: passwords
        })
      });

      const data = await resp.json();
      if (data.status === 'success') {
        Notify.toast('✅ Saved', isEdit ? 'Device berhasil diupdate' : 'Device berhasil terdaftar', 'ok');
        this.loadDevicesRegistry();
        await DataService.loadDevices();
        if (window.Panels && Panels.fleet) Panels.fleet.load();
        if (window.GlobalTopology) GlobalTopology.load();
      } else {
        Notify.toast('⚠️ Gagal', data.message || 'Gagal menyimpan device', 'warn');
      }
    } catch (e) {
      Notify.toast('❌ Error', 'Gagal berkomunikasi dengan server', 'err');
    }
  },

  deleteDevice(pcName) {
    Modal.confirm('🗑 Hapus Device', `Hapus device target <b>${this._esc(pcName)}</b> dari database?`, async () => {
      Modal.close();
      try {
        const resp = await fetch('/api/fleet/admin/devices/delete/' + encodeURIComponent(pcName), {
          method: 'POST',
          headers: this._authHeaders()
        });
        const data = await resp.json();
        if (data.status === 'success') {
          Notify.toast('✅ Deleted', 'Device berhasil dihapus', 'ok');
          this.loadDevicesRegistry();
          await DataService.loadDevices();
          if (window.Panels && Panels.fleet) Panels.fleet.load();
          if (window.GlobalTopology) GlobalTopology.load();
        } else {
          Notify.toast('⚠️ Gagal', data.message || 'Gagal menghapus device', 'warn');
        }
      } catch (e) {
        Notify.toast('❌ Error', 'Gagal berkomunikasi dengan server', 'err');
      }
    });
  }
    });
  }
})();
