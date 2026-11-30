/* o-remote-settings-status.js — Organism: RemoteSettings launcher & auto-reconnect polling. */
(function () {
  'use strict';
  if (window.RemoteSettings) {
    Object.assign(window.RemoteSettings, {
  startStatusMonitoring() {
    if (this._statusInterval) clearInterval(this._statusInterval);
    this._reconnectFailed = false;
    this._isConnecting = false;
    const badge = document.getElementById('launcher-status-badge');
    // Silent initial check for background monitoring
    this._startAutoReconnectFlow(badge, false);

    this._statusInterval = setInterval(() => {
      this._checkPeriodicStatus();
    }, 10000);
    window.ActiveIntervals.remote_status = this._statusInterval;
  },

  retryConnection() {
    this._reconnectFailed = false;
    const badge = document.getElementById('launcher-status-badge');
    // Explicit user click -> show Toast on result
    this._startAutoReconnectFlow(badge, true);
  },

  async _checkPeriodicStatus() {
    if (this._isConnecting || document.hidden) return;
    const modelsPanel = document.getElementById('p-models');
    const modal = document.getElementById('modal-remote-settings');
    const isVisible = (modelsPanel && modelsPanel.classList.contains('active')) || (modal && modal.style.display === 'block');
    if (!isVisible) return;

    const badge = document.getElementById('launcher-status-badge');
    try {
      const r = await fetch('/api/launcher/status', { headers: this._authHeaders() }).catch(() => null);
      if (r && r.ok) {
        const data = await r.json().catch(() => ({}));
        if (data.status === 'online' || data.running) {
          this._setLauncherOnline(badge);
          this._updateToolsStatus();
          this._reconnectFailed = false;
          return;
        }
      }
    } catch (err) {}
    this._setLauncherOffline(badge);
  },

  async _checkLauncherStatus() {
    this.startStatusMonitoring();
  },

  _setLauncherOnline(badge) {
    if (badge) {
      badge.innerHTML = '🟢 Launcher Online';
      badge.className = 'tag tag-green';
      badge.style.cursor = 'pointer';
      badge.title = 'Launcher Service Online (Local Relay Ready)';
    }
    this._isConnecting = false;
    this._reconnectFailed = false;
    if (this._reconnectTimer) {
      clearInterval(this._reconnectTimer);
      this._reconnectTimer = null;
    }
  },

  _setLauncherOffline(badge) {
    if (badge) {
      badge.innerHTML = '⚠️ Launcher Offline (Direct RDP Mode)';
      badge.className = 'tag tag-orange';
      badge.style.cursor = 'pointer';
      badge.title = 'Launcher local service offline. Remote tools will use Direct RDP/SSH protocol handler. Click to retry connection.';
    }
    Remote.updateButtonStates(true, null); // Keep remote buttons enabled via direct browser fallback!
  },

  async _startAutoReconnectFlow(badge, isManual = false) {
    if (this._reconnectTimer) {
      clearInterval(this._reconnectTimer);
      this._reconnectTimer = null;
    }
    if (this._isConnecting) return;
    this._isConnecting = true;
    this._reconnectAttempts = 0;

    if (badge) {
      badge.innerHTML = '⏳ Connecting...';
      badge.className = 'tag tag-orange';
      badge.style.cursor = 'default';
      badge.title = 'Mencoba menghubungkan ke Launcher Service';
    }

    try {
      await fetch('/api/launcher/start', { method: 'POST', headers: this._authHeaders() }).catch(() => null);
    } catch (err) {}

    // Shorter background timeout (max 3 attempts) vs manual (up to timeoutVal)
    const maxAttempts = isManual ? (Math.ceil((parseInt(document.getElementById('rs-timeout')?.value) || 30) / 3)) : 3;

    this._reconnectTimer = setInterval(async () => {
      window.ActiveIntervals.remote_reconnect = this._reconnectTimer;
      this._reconnectAttempts++;
      try {
        const r = await fetch('/api/launcher/status', { headers: this._authHeaders() }).catch(() => null);
        if (r && r.ok) {
          const data = await r.json().catch(() => ({}));
          if (data.status === 'online' || data.running) {
            clearInterval(this._reconnectTimer);
            this._reconnectTimer = null;
            this._setLauncherOnline(badge);
            this._updateToolsStatus();
            if (isManual) {
              Notify.toast('🟢 Launcher Online', 'Launcher Service berhasil terhubung!', 'ok', 3000);
            }
            return;
          }
        }
      } catch (e) {}

      if (this._reconnectAttempts >= maxAttempts) {
        clearInterval(this._reconnectTimer);
        this._reconnectTimer = null;
        this._isConnecting = false;
        this._reconnectFailed = true;
        this._setLauncherOffline(badge);
        // Only trigger popup notification if explicitly requested by manual user action
        if (isManual) {
          Notify.toast('⚠️ Launcher Offline', 'Launcher Service offline. Mode Direct RDP/SSH Browser diaktifkan secara otomatis.', 'info', 4000);
        }
      }
    }, 3000);
  },

  async _updateToolsStatus() {
    try {
      const r = await fetch('/api/remote/detect?tool=all', { headers: this._authHeaders() });
      if (r.ok) {
        const toolStatus = await r.json().catch(() => null);
        Remote.updateButtonStates(true, toolStatus);
      } else {
        Remote.updateButtonStates(true, null);
      }
    } catch (e) {
      Remote.updateButtonStates(true, null);
    }
  }
    });
  }
})();
