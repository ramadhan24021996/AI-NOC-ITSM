/* o-remote.js — Organism: Remote select controls & inline commands. */
(function () {
  'use strict';

var Remote = {
  _selectedTarget: '',

  _fleetDevices: null,

  _fleetDevicesFetchedAt: 0,

  _escHtml(s) {
    if (typeof _esc === 'function') return _esc(s);
    return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  },

  async populateSelect(devices) {
    const sel = document.getElementById('remote-target-select');
    if (!sel) return;

    // Cache current selected value or use existing selected target
    const currentVal = sel.value || Remote._selectedTarget;

    // Fetch fleet devices if cache missing or older than 30s
    const now = Date.now();
    if (!Remote._fleetDevices || (now - Remote._fleetDevicesFetchedAt) > 30000) {
      try {
        const svc = (window.Services && window.Services.Data) || DataService;
        const data = await svc.fetch('/api/fleet/admin/devices');
        if (data && Array.isArray(data.devices)) {
          Remote._fleetDevices = data.devices;
          Remote._fleetDevicesFetchedAt = now;
        }
      } catch (e) {
        console.warn("Failed to load fleet devices registry for remote select: ", e);
      }
    }

    // Populate select
    sel.innerHTML = '<option value="">Pilih device target...</option>';
    if (devices && Array.isArray(devices)) {
      devices.forEach(d => {
        const opt = document.createElement('option');
        opt.value = d.name;
        opt.textContent = `${d.name} (${d.ip || '—'})`;
        sel.appendChild(opt);
      });
    }

    // Restore selection
    if (currentVal && devices && devices.some(d => d.name === currentVal)) {
      sel.value = currentVal;
      Remote._selectedTarget = currentVal;
    }

    // Define the update function for target details display
    const updateDisplay = () => {
      const selectedName = sel.value;
      const d = (DataService._devices || []).find(x => x.name === selectedName);
      setEl('remote-tools-target-ip', d ? (d.ip || '—') : '—');

      const adEl = document.getElementById('remote-anydesk-id-display');
      const rdEl = document.getElementById('remote-rustdesk-id-display');

      if (!selectedName) {
        if (adEl) adEl.innerHTML = '';
        if (rdEl) rdEl.innerHTML = '';
        return;
      }

      // Lookup in fleet devices cache for AnyDesk & RustDesk IDs
      const fleetDev = (Remote._fleetDevices || []).find(fd =>
        fd.pc_name && (fd.pc_name.toLowerCase() === selectedName.toLowerCase() || fd.pc_name.toLowerCase() === selectedName.toLowerCase().replace('pc-', ''))
      );

      let anydeskId = '';
      let rustdeskId = '';

      if (fleetDev) {
        rustdeskId = fleetDev.rustdesk_id || '';
        let hw = {};
        try {
          hw = (typeof fleetDev.hardware_info === 'string') ? JSON.parse(fleetDev.hardware_info) : (fleetDev.hardware_info || {});
        } catch (e) { hw = {}; }
        anydeskId = (hw && hw.anydesk_id) || '';
      }

      if (adEl) {
        adEl.innerHTML = anydeskId ? `<span class="tag tag-gray" style="border: 1px solid var(--red2); padding: 2px 6px; font-size: 10px;"><i class="fa-solid fa-tower-broadcast" style="margin-right:4px; color:var(--red2)"></i>AnyDesk ID: <b>${Remote._escHtml(anydeskId)}</b></span>` : '';
      }
      if (rdEl) {
        rdEl.innerHTML = rustdeskId ? `<span class="tag tag-gray" style="border: 1px solid var(--orange2); padding: 2px 6px; font-size: 10px;"><i class="fa-solid fa-desktop" style="margin-right:4px; color:var(--orange2)"></i>RustDesk ID: <b>${Remote._escHtml(rustdeskId)}</b></span>` : '';
      }
    };

    sel.onchange = function () {
      Remote._selectedTarget = this.value;
      updateDisplay();
    };

    // Initial display update
    updateDisplay();
  },

  updateButtonStates(launcherOnline, toolStatus) {
    const tools = ['rustdesk', 'anydesk', 'vnc', 'rdp', 'explorer', 'logs', 'settings', 'detect'];
    tools.forEach(tool => {
      const btn = document.getElementById('remote-btn-' + tool);
      if (!btn) return;

      btn.style.opacity = '1';
      btn.style.cursor = 'pointer';

      if (!launcherOnline) {
        btn.title = 'Launcher Service Offline (Click to retry connection)';
        btn.style.border = '1px solid var(--bd)';
      } else {
        btn.title = 'Launcher Online';

        if (tool === 'rustdesk') {
          const installed = toolStatus && toolStatus.rustdesk && toolStatus.rustdesk.installed;
          if (installed) {
            btn.style.border = '1px solid var(--orange2)';
            btn.title = 'RustDesk - Detected (Ready)';
          } else {
            btn.title = 'RustDesk - Ready (Launch/Detect)';
            btn.style.border = '1px solid var(--bd)';
          }
        } else if (tool === 'anydesk') {
          const installed = toolStatus && toolStatus.anydesk && toolStatus.anydesk.installed;
          if (installed) {
            btn.style.border = '1px solid var(--red2)';
            btn.title = 'AnyDesk - Detected (Ready)';
          } else {
            btn.title = 'AnyDesk - Ready (Launch/Detect)';
            btn.style.border = '1px solid var(--bd)';
          }
        } else if (tool === 'vnc') {
          let installed = false;
          if (toolStatus && toolStatus.vnc) {
            for (const k in toolStatus.vnc) {
              if (toolStatus.vnc[k] && toolStatus.vnc[k].installed) {
                installed = true;
                break;
              }
            }
          }
          if (installed) {
            btn.style.border = '1px solid var(--purple2)';
            btn.title = 'VNC Viewer - Detected (Ready)';
          } else {
            btn.title = 'VNC Viewer - Ready (Launch/Detect)';
            btn.style.border = '1px solid var(--bd)';
          }
        } else if (tool === 'rdp') {
          btn.style.border = '1px solid var(--blue2)';
          btn.title = 'RDP (mstsc) - Ready';
        } else {
          btn.style.border = '1px solid var(--bd)';
        }
      }
    });
  },

  launchDefault(targetOverride) {
    const defaultTool = document.querySelector('[name=rs-default-tool]:checked')?.value 
                      || (window.RemoteSettings?._settings?.general?.defaultTool) 
                      || 'rustdesk';
    this.launch(defaultTool, targetOverride);
  },

  async _runCmd(target) {
    const esc = Remote._escHtml.bind(Remote);
    const cmd = document.getElementById('remote-cmd-input').value;
    if (!cmd) return;
    Modal.close();
    Notify.toast('⌨️ CMD', `Running "${esc(cmd)}" on ${esc(target)}...`, 'info');
    const r = await DataService.sendCommand('CMD', target, { command: cmd });
    Notify.toast('⌨️ CMD', r.status === 'SUCCESS' ? 'Execution successful' : 'Execution failed', r.status === 'SUCCESS' ? 'ok' : 'err');
    LogStreamer.add('OK', 'REMOTE', 'CMD "' + cmd + '" sent to ' + target);
    const el = document.getElementById('remote-result');
    if (el) {
      el.innerHTML = `<div class="li-row" style="flex-direction:column;align-items:flex-start;background:var(--glass);border-radius:6px;padding:8px 10px;gap:2px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase;letter-spacing:.5px">CMD Output on ${esc(target)}</div><pre style="font-size:10px;color:var(--green2);white-space:pre-wrap;width:100%;margin-top:5px">${esc(r.message || r.error || 'No output received')}</pre></div>`;
    }
  },

  async _runPs(target) {
    const esc = Remote._escHtml.bind(Remote);
    const cmd = document.getElementById('remote-ps-input').value;
    if (!cmd) return;
    Modal.close();
    Notify.toast('💙 PS', `Running script on ${esc(target)}...`, 'info');
    const r = await DataService.sendCommand('POWERSHELL', target, { command: cmd });
    Notify.toast('💙 PS', r.status === 'SUCCESS' ? 'Execution successful' : 'Execution failed', r.status === 'SUCCESS' ? 'ok' : 'err');
    LogStreamer.add('OK', 'REMOTE', 'PowerShell "' + cmd.slice(0, 30) + '" sent to ' + target);
    const el = document.getElementById('remote-result');
    if (el) {
      el.innerHTML = `<div class="li-row" style="flex-direction:column;align-items:flex-start;background:var(--glass);border-radius:6px;padding:8px 10px;gap:2px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase;letter-spacing:.5px">PowerShell Output on ${esc(target)}</div><pre style="font-size:10px;color:var(--green2);white-space:pre-wrap;width:100%;margin-top:5px">${esc(r.message || r.error || 'No output received')}</pre></div>`;
    }
  },

  async _addRoute(target) {
    const esc = Remote._escHtml.bind(Remote);
    const dest = document.getElementById('route-dest').value;
    const mask = document.getElementById('route-mask').value;
    const gw = document.getElementById('route-gw').value;
    if (!dest || !gw) { Notify.toast('⚠️ Input', 'Destination and Gateway are required', 'warn'); return; }
    Modal.close();
    Notify.toast('🌐 Add Route', 'Adding route...', 'info');
    const r = await DataService.sendCommand('ADD_ROUTE', target, { destination: dest, mask: mask, gateway: gw });
    Notify.toast('🌐 Add Route', r.status === 'SUCCESS' ? 'Route added' : 'Failed to add route', r.status === 'SUCCESS' ? 'ok' : 'err');
    const el = document.getElementById('remote-result');
    if (el) {
      el.innerHTML = `<div class="li-row" style="flex-direction:column;align-items:flex-start;background:var(--glass);border-radius:6px;padding:8px 10px;gap:2px"><div style="font-size:9.5px;color:var(--txt3);text-transform:uppercase;letter-spacing:.5px">Add Route Result on ${esc(target)}</div><pre style="font-size:10px;color:var(--green2);white-space:pre-wrap;width:100%;margin-top:5px">${esc(r.message || r.error || 'No output received')}</pre></div>`;
    }
  },

  async _fileTransfer(target) {
    const mode = document.getElementById('ft-mode')?.value || 'upload';
    const rpath = document.getElementById('ft-remote-path')?.value;
    if (!rpath) { Notify.toast('⚠️ Input', 'Remote path harus diisi', 'warn'); return; }
    Modal.close();
    Notify.toast('📁 File Transfer', 'Preparing ' + mode + ' to/from ' + target + '...', 'info');
    const r = await DataService.sendCommand('FILE_TRANSFER', target, { mode, remote_path: rpath });
    Notify.toast('📁 File Transfer', r.message || 'Transfer initiated', 'ok', 3000);
    LogStreamer.add('INFO', 'REMOTE', 'FILE_TRANSFER ' + mode + ' ' + rpath + ' on ' + target);
  }
};

  window.Remote = Remote;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.Remote = Remote;
})();
