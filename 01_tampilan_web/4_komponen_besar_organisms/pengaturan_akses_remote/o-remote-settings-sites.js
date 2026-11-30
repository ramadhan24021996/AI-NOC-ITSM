/* o-remote-settings-sites.js — Organism: RemoteSettings site & router CRUD. */
(function () {
  'use strict';
  if (window.RemoteSettings) {
    Object.assign(window.RemoteSettings, {
  async loadSites() {
    await DataService.loadSites();
    const sites = DataService._sites || [];
    const tbody = document.getElementById('rs-site-tbody');
    if (!tbody) return;

    tbody.innerHTML = '';
    const toolColors = { rustdesk: 'tag-blue', anydesk: 'tag-purple', vnc: 'tag-orange', rdp: 'tag-cyan' };

    sites.forEach(site => {
      const tr = document.createElement('tr');
      tr.style.fontSize = '10.5px';

      const name = site.site_name || '—';
      const gw = site.router_ip || '—';
      const subnet = site.dns_primary || '—';
      const tool = site.default_remote_tool || 'rustdesk';

      tr.innerHTML = `
    <td style="padding:6px 8px;border:1px solid var(--bd)">${this._esc(name)}</td>
    <td style="padding:6px 8px;border:1px solid var(--bd)">${this._esc(gw)}</td>
    <td style="padding:6px 8px;border:1px solid var(--bd)">${this._esc(subnet)}</td>
    <td style="padding:6px 8px;border:1px solid var(--bd)"><span class="tag ${toolColors[tool] || 'tag-gray'}">${this._esc(tool)}</span></td>
    <td style="padding:6px 8px;border:1px solid var(--bd)">
      <div style="display:flex;gap:4px">
        <button class="btn btn-ghost btn-xs" onclick="RemoteSettings.editSite('${this._jsAttr(site.site_id)}')">✏ Edit</button>
        <button class="btn btn-ghost btn-xs" style="color:var(--red2)" onclick="RemoteSettings.deleteSite('${this._jsAttr(site.site_id)}', '${this._jsAttr(name)}')">🗑️ Hapus</button>
      </div>
    </td>
  `;
      tbody.appendChild(tr);
    });
  },

  deleteSite(siteId, name) {
    Modal.confirm(
      `🗑️ Hapus Site`,
      `<div style="text-align:center;padding:8px">
    <div style="font-size:28px;margin-bottom:10px">🏢</div>
    <div style="font-size:13px;font-weight:600;color:var(--txt)">Hapus site <span style="color:var(--red2)">${this._esc(name)}</span>?</div>
    <div style="font-size:11px;color:var(--txt3);margin-top:6px">Site akan dihapus dari database fleet.<br>Perangkat yang terhubung dengan site ini akan kehilangan pemetaan nama site.</div>
  </div>`,
      async () => {
        Modal.close();
        try {
          const resp = await fetch('/api/fleet/admin/sites/delete/' + encodeURIComponent(siteId), {
            method: 'DELETE',
            headers: this._authHeaders()
          });
          const data = await resp.json();
          if (data.status !== 'success') {
            Notify.toast('⚠️ Gagal', data.message || 'Gagal menghapus site', 'warn');
            return;
          }

          Notify.toast('🗑️ Deleted', 'Site berhasil dihapus', 'ok');
          LogStreamer.add('OK', 'CONFIG', 'Site deleted: ' + name);

          // Reload sites map & table
          await this.loadSites();

          // Reload Fleet panel
          if (window.Panels && Panels.fleet) {
            Panels.fleet.load();
          }
          if (window.GlobalTopology) {
            GlobalTopology.load();
          }
        } catch (e) {
          Notify.toast('❌ Error', 'Gagal berkomunikasi dengan server', 'err');
        }
      }
    );
  },

  addSite() {
    Modal.show('🌐 Add Site', `
  <div>
    <label class="inp-label">Site Name</label>
    <input class="inp" id="rs-new-site-name" placeholder="Contoh: Kantor Pusat" style="margin-bottom:8px">
    <label class="inp-label">Gateway IP</label>
    <input class="inp" id="rs-new-site-gw" placeholder="10.20.0.1" style="margin-bottom:8px">
    <label class="inp-label">Subnet (CIDR)</label>
    <input class="inp" id="rs-new-site-subnet" placeholder="10.20.0.0/24" style="margin-bottom:8px">
    <label class="inp-label">Default Tool</label>
    <select class="inp" id="rs-new-site-tool">
      <option value="rustdesk">RustDesk</option>
      <option value="anydesk">AnyDesk</option>
      <option value="vnc">VNC</option>
      <option value="rdp">RDP</option>
    </select>
  </div>
`, [{ label: 'Create', cls: 'btn-success', fn: 'RemoteSettings._createSite()' }, { label: 'Batal', cls: 'btn-ghost', fn: 'Modal.close()' }]);
  },

  async _createSite() {
    const name = document.getElementById('rs-new-site-name')?.value;
    const gw = document.getElementById('rs-new-site-gw')?.value;
    const subnet = document.getElementById('rs-new-site-subnet')?.value;
    const tool = document.getElementById('rs-new-site-tool')?.value;
    if (!name || !gw) { Notify.toast('⚠️ Input', 'Site Name dan Gateway harus diisi', 'warn'); return; }
    Modal.close();

    const siteId = name.replace(/\s+/g, '-').toLowerCase() + '-' + Math.floor(Math.random() * 1000);

    try {
      const resp = await fetch('/api/fleet/admin/sites', {
        method: 'POST',
        headers: this._authHeaders(),
        body: JSON.stringify({
          site_id: siteId,
          site_name: name,
          router_ip: gw,
          dns_primary: subnet,
          default_remote_tool: tool
        })
      });
      const data = await resp.json();
      if (data.status === 'success') {
        Notify.toast('✅ Site Added', 'Site ' + name + ' berhasil ditambahkan', 'ok');
        LogStreamer.add('OK', 'CONFIG', 'New site added: ' + name + ' (' + gw + ')');
        await this.loadSites();
        await DataService.loadSites();
        if (window.Panels && Panels.fleet) Panels.fleet.load();
        if (window.GlobalTopology) GlobalTopology.load();
      } else {
        Notify.toast('⚠️ Site Added', data.message || 'Gagal menambahkan site', 'warn');
      }
    } catch (e) {
      Notify.toast('❌ Error', 'Connection failed', 'err');
    }
  },

  async editSite(siteId) {
    try {
      const resp = await fetch('/api/fleet/admin/sites', { headers: this._authHeaders() });
      const data = await resp.json();
      const siteList = data.sites || [];
      const site = siteList.find(s => s.site_id === siteId);
      if (!site) { Notify.toast('⚠️ Edit', 'Site tidak ditemukan', 'warn'); return; }

      Modal.show('✏ Edit Site', `
    <div>
      <label class="inp-label">Site Name</label>
      <input class="inp" id="rs-edit-site-name" value="${this._esc(site.site_name)}" style="margin-bottom:8px">
      <label class="inp-label">Gateway IP</label>
      <input class="inp" id="rs-edit-site-gw" value="${this._esc(site.router_ip || '')}" style="margin-bottom:8px">
      <label class="inp-label">Subnet (CIDR)</label>
      <input class="inp" id="rs-edit-site-subnet" value="${this._esc(site.dns_primary || '')}" style="margin-bottom:8px">
      <label class="inp-label">Default Tool</label>
      <select class="inp" id="rs-edit-site-tool">
        <option value="rustdesk" ${site.default_remote_tool === 'rustdesk' ? 'selected' : ''}>RustDesk</option>
        <option value="anydesk" ${site.default_remote_tool === 'anydesk' ? 'selected' : ''}>AnyDesk</option>
        <option value="vnc" ${site.default_remote_tool === 'vnc' ? 'selected' : ''}>VNC</option>
        <option value="rdp" ${site.default_remote_tool === 'rdp' ? 'selected' : ''}>RDP</option>
      </select>
    </div>
  `, [
        { label: 'Simpan', cls: 'btn-primary', fn: `RemoteSettings._updateSite('${this._jsAttr(siteId)}')` },
        { label: 'Batal', cls: 'btn-ghost', fn: 'Modal.close()' }
      ]);
    } catch (e) {
      Notify.toast('❌ Error', 'Gagal memuat data site', 'err');
    }
  },

  async _updateSite(siteId) {
    const name = document.getElementById('rs-edit-site-name')?.value;
    const gw = document.getElementById('rs-edit-site-gw')?.value;
    const subnet = document.getElementById('rs-edit-site-subnet')?.value;
    const tool = document.getElementById('rs-edit-site-tool')?.value;
    if (!name || !gw) { Notify.toast('⚠️ Input', 'Site Name dan Gateway harus diisi', 'warn'); return; }
    Modal.close();

    try {
      const resp = await fetch('/api/fleet/admin/sites', {
        method: 'POST',
        headers: this._authHeaders(),
        body: JSON.stringify({
          site_id: siteId,
          site_name: name,
          router_ip: gw,
          dns_primary: subnet,
          default_remote_tool: tool
        })
      });
      const data = await resp.json();
      if (data.status === 'success') {
        Notify.toast('✅ Site Updated', 'Site ' + name + ' berhasil diubah', 'ok');
        LogStreamer.add('OK', 'CONFIG', 'Site updated: ' + name);
        await this.loadSites();
        await DataService.loadSites();
        if (window.Panels && Panels.fleet) Panels.fleet.load();
        if (window.GlobalTopology) GlobalTopology.load();
      } else {
        Notify.toast('⚠️ Site Edit', data.message || 'Gagal mengubah site', 'warn');
      }
    } catch (e) {
      Notify.toast('❌ Error', 'Connection failed', 'err');
    }
  },

  syncAllRoutes() {
    Modal.confirm('🔄 Sync Routes', 'Sync routes untuk semua sites yang terkonfigurasi?', async () => {
      Modal.close();
      Notify.toast('🔄 Sync', 'Syncing routes untuk semua sites...', 'info');
      try {
        const r = await DataService.sendCommand('SYNC_ALL_SITE_ROUTES', 'ALL', {});
        Notify.toast('🌐 Sync Complete', r.message || 'All routes synchronized', 'ok');
        LogStreamer.add('OK', 'REMOTE', 'SYNC_ALL_SITE_ROUTES completed');
      } catch (e) {
        Notify.toast('❌ Sync Failed', 'Gagal sync routes: ' + e.message, 'err');
      }
    });
  }
    });
  }
})();
