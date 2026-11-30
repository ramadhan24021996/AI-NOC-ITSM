/* o-remote-settings.js — Organism: RemoteSettings modal, config & connection tests. */
(function () {
  'use strict';

var RemoteSettings = {
  _activeTab: 'general',

  _tabs: ['general', 'anydesk', 'rustdesk', 'vnc', 'siterouter', 'devicelist', 'security', 'testconn'],

  _esc(s) {
    if (typeof _esc === 'function') return _esc(s);
    return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  },

  _jsAttr(s) {
    if (typeof _jsAttr === 'function') return _jsAttr(s);
    return String(s == null ? '' : s).replace(/\\/g, '\\\\').replace(/'/g, "\\'").replace(/"/g, '&quot;');
  },

  _authHeaders(extra = {}) {
    const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || '';
    const h = { 'Accept': 'application/json', 'Content-Type': 'application/json', ...extra };
    if (token) {
      h['Authorization'] = 'Bearer ' + token;
      h['X-CSRF-Token'] = token;
    }
    return h;
  },

  open() {
    const m = document.getElementById('modal-remote-settings');
    if (m) { m.style.display = 'block'; document.body.style.overflow = 'hidden'; }
    this.switchTab('general');
    this._checkLauncherStatus();
    this.load();
    this.loadSites();
    this.loadDevicesRegistry();
  },

  close() {
    const m = document.getElementById('modal-remote-settings');
    if (m) { m.style.display = 'none'; document.body.style.overflow = ''; }
  },

  switchTab(tab) {
    this._activeTab = tab;
    this._tabs.forEach(t => {
      const pane = document.getElementById('rs-pane-' + t);
      const btn = document.getElementById('rs-tab-' + t);
      if (pane) pane.style.display = t === tab ? '' : 'none';
      if (btn) {
        btn.style.borderBottom = t === tab ? '2px solid var(--blue2)' : '2px solid transparent';
        btn.style.color = t === tab ? 'var(--txt)' : 'var(--txt2)';
        btn.style.fontWeight = t === tab ? '600' : '400';
      }
    });
  },

  load() {
    fetch('/api/remote/settings', { headers: this._authHeaders() })
      .then(r => r.json())
      .then(data => {
        if (data && data.general) {
          const gen = data.general;
          const dt = document.getElementById('rs-dt-' + gen.defaultTool);
          if (dt) dt.checked = true;
          setChk('rs-auto-launch', gen.autoLaunch);
          setChk('rs-auto-connect', gen.autoConnect);
          setChk('rs-remember-device', gen.rememberDevice);
          setVal('rs-timeout', gen.timeout);
          setVal('rs-retry', gen.retry);

          const ad = data.anydesk;
          if (ad) {
            setVal('rs-anydesk-path', ad.path);
            setChk('rs-ad-fullscreen', ad.fullscreen);
            setChk('rs-ad-unattended', ad.unattended);
          }

          const rd = data.rustdesk;
          if (rd) {
            setVal('rs-rustdesk-path', rd.path);
            setVal('rs-rd-relay', rd.relay);
            setVal('rs-rd-api', rd.api);
          }

          const vnc = data.vnc;
          if (vnc) {
            setVal('rs-vnc-viewer', vnc.viewer);
            setVal('rs-vnc-path', vnc.path);
            setVal('rs-vnc-port', vnc.port);
          }

          if (data.passwords) {
            if (data.passwords.anydesk) setVal('rs-anydesk-pass', data.passwords.anydesk);
            if (data.passwords.vnc) setVal('rs-vnc-pass', data.passwords.vnc);
            if (data.passwords.rustdesk_key) setVal('rs-rd-key', data.passwords.rustdesk_key);
          }
        }
      })
      .catch(err => {
        console.error("Failed to load settings:", err);
        Notify.toast('⚠️ Settings', 'Gagal memuat remote settings dari server', 'warn');
      });

    function setVal(id, val) { const el = document.getElementById(id); if (el && val !== undefined) el.value = val; }
    function setChk(id, val) { const el = document.getElementById(id); if (el && val !== undefined) el.checked = !!val; }
  },

  save() {
    const settings = {
      general: {
        defaultTool: document.querySelector('[name=rs-default-tool]:checked')?.value || 'rustdesk',
        autoLaunch: document.getElementById('rs-auto-launch')?.checked,
        autoConnect: document.getElementById('rs-auto-connect')?.checked,
        rememberDevice: document.getElementById('rs-remember-device')?.checked,
        timeout: document.getElementById('rs-timeout')?.value || 30,
        retry: document.getElementById('rs-retry')?.value || 3
      },
      anydesk: {
        path: document.getElementById('rs-anydesk-path')?.value,
        fullscreen: document.getElementById('rs-ad-fullscreen')?.checked,
        unattended: document.getElementById('rs-ad-unattended')?.checked
      },
      rustdesk: {
        path: document.getElementById('rs-rustdesk-path')?.value,
        relay: document.getElementById('rs-rd-relay')?.value,
        api: document.getElementById('rs-rd-api')?.value
      },
      vnc: {
        viewer: document.getElementById('rs-vnc-viewer')?.value,
        path: document.getElementById('rs-vnc-path')?.value,
        port: document.getElementById('rs-vnc-port')?.value || 5900
      }
    };
    const adPass = document.getElementById('rs-anydesk-pass')?.value;
    const vncPass = document.getElementById('rs-vnc-pass')?.value;
    const rdKey = document.getElementById('rs-rd-key')?.value;

    fetch('/api/remote/settings/save', {
      method: 'POST',
      headers: this._authHeaders(),
      body: JSON.stringify({ ...settings, passwords: { anydesk: adPass, vnc: vncPass, rustdesk_key: rdKey } })
    }).then(r => r.json()).then(data => {
      if (data.status === 'SUCCESS' || data.ok) {
        Notify.toast('💾 Settings', 'Remote settings berhasil disimpan', 'ok');
        LogStreamer.add('OK', 'CONFIG', 'Remote settings saved by operator');
        this.close();
      } else {
        Notify.toast('⚠️ Settings', data.message || 'Gagal menyimpan settings', 'warn');
      }
    }).catch(() => {
      try { localStorage.setItem('remote_settings', JSON.stringify(settings)); } catch (e) { }
      Notify.toast('💾 Settings', 'Settings disimpan secara lokal (server tidak tersedia)', 'warn');
      LogStreamer.add('WARN', 'CONFIG', 'Remote settings saved locally (server unavailable)');
      this.close();
    });
  },

  reset() {
    Modal.confirm('↩ Reset Settings', 'Reset semua Remote Access settings ke default?', () => {
      Modal.close();
      document.getElementById('rs-anydesk-path').value = 'C:\\Program Files (x86)\\AnyDesk\\AnyDesk.exe';
      document.getElementById('rs-rustdesk-path').value = 'C:\\Program Files\\RustDesk\\rustdesk.exe';
      document.getElementById('rs-vnc-path').value = 'C:\\Program Files\\UltraVNC\\vncviewer.exe';
      document.getElementById('rs-vnc-port').value = '5900';
      document.getElementById('rs-rd-relay').value = 'relay.rustdesk.com';
      document.getElementById('rs-rd-api').value = 'api.rustdesk.com';
      document.getElementById('rs-timeout').value = '30';
      document.getElementById('rs-retry').value = '3';
      Notify.toast('↩ Reset', 'Settings direset ke default', 'ok');
    });
  },

  autoDetect(tool) {
    const safeTool = encodeURIComponent(tool);
    Notify.toast('🔍 Auto Detect', 'Mencari executable ' + this._esc(tool) + '...', 'info');
    fetch('/api/remote/detect?tool=' + safeTool, { headers: this._authHeaders() })
      .then(r => r.json())
      .then(data => {
        if (data.found && data.path) {
          const pathEl = document.getElementById('rs-' + tool + '-path');
          if (pathEl) pathEl.value = data.path;
          Notify.toast('✅ Auto Detect', this._esc(tool) + ' ditemukan: ' + this._esc(data.path), 'ok');
        } else {
          Notify.toast('⚠️ Auto Detect', this._esc(tool) + ' tidak ditemukan di sistem', 'warn');
        }
      })
      .catch(() => {
        Notify.toast('⚠️ Auto Detect', 'Launcher Service tidak tersedia. Periksa path secara manual.', 'warn');
      });
  },

  testTool(tool) {
    const resultId = 'rs-' + tool + '-test-result';
    const resultEl = document.getElementById(resultId);
    if (resultEl) resultEl.textContent = '⏳ Testing...';
    fetch('/api/remote/test/' + encodeURIComponent(tool), { method: 'POST', headers: this._authHeaders() })
      .then(r => {
        if (!r.ok) throw new Error("HTTP error " + r.status);
        return r.json();
      })
      .then(data => {
        if (resultEl) resultEl.innerHTML = data.found
          ? `<span style="color:var(--green2)">✅ ${this._esc(data.version || 'Found')} - READY</span>`
          : `<span style="color:var(--red2)">❌ Not found</span>`;
      })
      .catch(() => {
        if (resultEl) resultEl.innerHTML = `<span style="color:var(--orange2)">⚠️ Gagal menguji tool</span>`;
      });
  },

  testAllConnections() {
    ['anydesk', 'rustdesk', 'vnc', 'rdp'].forEach(tool => {
      const tag = document.getElementById('rs-' + tool + '-status-tag');
      const detail = document.getElementById('rs-' + tool + '-status-detail');
      if (tag) { tag.textContent = 'TESTING...'; tag.className = 'tag tag-orange'; }
      if (detail) detail.textContent = 'Menguji koneksi...';
      const endpoint = tool === 'rdp' ? '/api/remote/test/rdp' : '/api/remote/test/' + encodeURIComponent(tool);
      fetch(endpoint, { method: 'POST', headers: this._authHeaders() })
        .then(r => {
          if (!r.ok) throw new Error("HTTP error " + r.status);
          return r.json();
        })
        .then(data => {
          if (tag) {
            tag.textContent = data.found ? 'READY' : 'NOT FOUND';
            tag.className = 'tag ' + (data.found ? 'tag-green' : 'tag-red');
          }
          if (detail) detail.textContent = data.found
            ? '✅ ' + (data.version || 'Executable found') + (data.path ? ' — ' + data.path : '')
            : '❌ Tidak ditemukan di sistem';
        })
        .catch(() => {
          if (tag) { tag.textContent = 'OFFLINE'; tag.className = 'tag tag-gray'; }
          if (detail) detail.textContent = '⚠️ Launcher Service tidak tersedia';
        });
    });
    Notify.toast('🔄 Test', 'Menguji semua remote tools...', 'info');
  },

  _reconnectAttempts: 0,

  _reconnectTimer: null,

  _isConnecting: false,

  _reconnectFailed: false,

  _statusInterval: null
};

  window.RemoteSettings = RemoteSettings;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.RemoteSettings = RemoteSettings;
})();
