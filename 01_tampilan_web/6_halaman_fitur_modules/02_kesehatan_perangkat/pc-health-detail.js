/* modules/2_fleet_health/pc-health-detail.js — PC Deep Diagnostics detail controller & CSV export */
(function () {
  'use strict';
  if (!window.Panels || !window.Panels.pchealth) return;
  Object.assign(window.Panels.pchealth, {
        async showDetail(name, isSilent = false) {
          if (!name && (window.Services.Data || DataService)._devices && (window.Services.Data || DataService)._devices.length > 0) {
            name = (window.Services.Data || DataService)._devices[0].name;
          }
          if (!name) return;
          const d = ((window.Services.Data || DataService)._devices || []).find(x => x.name === name) || { name: name, status: 'ONLINE', ip: '' };
          const card = document.getElementById('pc-detail-card');
          const body = document.getElementById('pc-detail-body');
          const title = document.getElementById('pc-detail-title');
          if (!card || !body) return;

          if (window._pcDetailFetching && isSilent) return;
          window._pcDetailFetching = true;

          window._activeDetailDevice = name;

          const escName = _esc(name);
          title.innerHTML = `<i class="fa-solid fa-desktop" style="margin-right:8px;color:var(--blue)"></i>Detail: ${escName} ${d.status === 'ONLINE' ? '<span class="tag tag-green">ONLINE</span>' : '<span class="tag tag-orange">OFFLINE</span>'}`;
          card.style.display = 'block';
          if (!isSilent && typeof card.scrollIntoView === 'function') {
            card.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
          }

          if (!window._pcDetailTimer) {
            window._pcDetailTimer = setInterval(() => {
              const panel = document.getElementById('p-pchealth');
              const activeCard = document.getElementById('pc-detail-card');
              if (panel && panel.classList.contains('active') && activeCard && activeCard.style.display !== 'none' && window._activeDetailDevice) {
                Panels.pchealth.showDetail(window._activeDetailDevice, true);
              } else if (!activeCard || activeCard.style.display === 'none') {
                clearInterval(window._pcDetailTimer);
                window._pcDetailTimer = null;
              }
            }, 8000);
          }

          if (!isSilent) {
            body.innerHTML = `
        <div style="text-align:center;padding:40px;color:var(--txt2)">
          <i class="fa-solid fa-spinner fa-spin" style="font-size:24px;margin-bottom:12px;color:var(--blue)"></i>
          <div>Menjalankan Deep Diagnostics pada ${escName}...</div>
          <div style="font-size:11px;color:var(--txt3);margin-top:4px">Menghubungkan ke Agent via TCP Socket port 10000...</div>
        </div>
      `;
          }

          const meta = d.metadata || {};
          let itemsHtml = '<div style="text-align:center;padding:8px;color:var(--txt3);font-size:11px">Memuat data telemetry...</div>';

          try {
            const resp = await (window.Services.Data || DataService).fetch('/api/agent_deep_diagnostics/' + encodeURIComponent(name), {
              signal: AbortSignal.timeout(15000)
            });

            if (!resp || !resp.agent_data) {
              throw new Error((resp && resp.error) || 'Gagal mengambil data agent dari server.');
            }

      const diag = resp.agent_data;
      const topHtml = this._renderDetailHardwareBase(d, diag, resp, meta);
      const midHtml = this._renderDetailWorkspace(diag, name, d);
      const tailHtml = this._renderDetailServicesAndLogs(diag, name);
      body.innerHTML = topHtml + midHtml + tailHtml;
          } catch (err) {
            if (isSilent) {
              console.warn("Background Deep Diagnostics refresh skipped due to network/timeout:", err);
              return;
            }
            body.innerHTML = `<div style="background:rgba(239,68,68,.08);border:1px solid rgba(239,68,68,.2);border-radius:6px;padding:12px;margin-top:15px;color:var(--red2);font-size:11.5px">
          <i class="fa-solid fa-circle-exclamation" style="margin-right:8px;color:var(--red)"></i>
          <strong>Deep Diagnostics Error:</strong> ${_esc(err.message || String(err))}
          <div style="font-size:10px;color:var(--txt3);margin-top:6px;line-height:1.4">
            Kemungkinan penyebab:<br>
            1. Agent PC offline atau tidak terjangkau dari server.<br>
            2. Port command agent (10000) diblokir firewall.<br>
            3. Data belum tersedia di database — coba kirim telemetry dari agent.
          </div>
        </div>`;
          } finally {
            window._pcDetailFetching = false;
          }

    },

exportCSV() {
          // Filter out printers to export only PCs
          const allDevs = (window.Services.Data || DataService)._devices || [];
          const devices = allDevs.filter(d => !(d.name || '').toLowerCase().includes('printer') && !(d.metadata && d.metadata.type === 'printer'));
          if (devices.length === 0) {
            Notify.toast('WARNING: Export', 'Tidak ada data PC untuk diekspor', 'warn');
            return;
          }
          const headers = ['Nama', 'IP', 'Gateway', 'Layer', 'Site', 'Status', 'CPU %', 'RAM %', 'Last Seen', 'Hostname'];
          const rows = devices.map(d => {
            const site = getSite(d.ip) || d.location || '---';
            const gw = (d.ip && d.ip.includes('.')) ? (d.ip.split('.').slice(0, 3).join('.') + '.1') : (d.gateway || '—');
            const meta = d.metadata || {};
            const hw = (() => { try { return (typeof d.hardware_info === 'string') ? JSON.parse(d.hardware_info) : (d.hardware_info || {}); } catch (e) { return {}; } })();
            const cpu = Math.round(d.cpu || hw.cpu_usage || hw.cpu_percent || meta.cpu || 0);
            const ram = Math.round(d.ram || hw.ram_usage || hw.mem_percent || meta.ram || 0);
            const hostname = meta.hostname || '';
            return [
              d.name,
              d.ip || '',
              gw,
              d.layer ? 'L' + d.layer : '',
              site,
              d.status || '',
              String(cpu),
              String(ram),
              timeSince(d.last_seen),
              hostname
            ];
          });
          const csvText = [headers.join(','), ...rows.map(r => r.map(val => `"${String(val || '').replace(/"/g, '""')}"`).join(','))].join('\n');
          const blob = new Blob([csvText], { type: 'text/csv;charset=utf-8;' });
          const url = URL.createObjectURL(blob);
          const link = document.createElement('a');
          link.setAttribute('href', url);
          link.setAttribute('download', 'pc_health_fleet.csv');
          document.body.appendChild(link);
          link.click();
          document.body.removeChild(link);
          URL.revokeObjectURL(url);
          Notify.toast('SUCCESS: Export', `${devices.length} PC berhasil diekspor ke CSV`, 'ok');
        }
  });
})();
