/* modules/2_fleet_health/fleet-table.js — Fleet flat table & site health gauges */
(function () {
  'use strict';
  if (!window.Panels || !window.Panels.fleet) return;
  Object.assign(window.Panels.fleet, {
    _renderFlatTable() {
          // 2. Render Flat Fleet table
          const filteredFlat = this._searchQ
            ? this._devices.filter(d => this._matchesSearch(d))
            : this._devices;
          const tbody = document.getElementById('tbody-fleet');
          if (tbody) tbody.innerHTML = filteredFlat.map(d => {
            const devAttr = _jsAttr(d.name);
            return `<tr style="cursor:pointer" onclick="Nav.go('pchealth'); setTimeout(() => { if (window.Panels && window.Panels.pchealth) Panels.pchealth.showDetail('${devAttr}'); }, 150);">
        <td><b>${_esc(d.name)}</b></td><td style="font-family:'JetBrains Mono',monospace;font-size:10px">${_esc(d.ip || '—')}</td>
        <td><span class="tag tag-blue">L${_esc(d.layer || '?')}</span></td>
        <td>${_esc(d.site || getSite(d.ip) || d.location || '—')}</td>
        <td style="font-size:10.5px;color:var(--purple2)">${_esc(d.version || d.agent_version || d.os_version || 'v2.0.0-Go')}</td>
        <td>${statusTag(d.status)}</td>
        <td style="font-size:10px;color:var(--txt2)">${timeSince(d.last_seen)}</td>
        <td onclick="event.stopPropagation()">
          <div style="display:flex;gap:6px;align-items:center">
            <button class="btn btn-ghost btn-xs" onclick="event.stopPropagation(); RemoteSettings.open(); RemoteSettings.switchTab('devicelist'); RemoteSettings.editDevice('${devAttr}');" title="Edit Device"><i class="fa-solid fa-pen"></i></button>
            <button class="btn btn-warning btn-xs" onclick="event.stopPropagation(); Panels.fleet.pushOTA('${devAttr}')" title="Push OTA Update"><i class="fa-solid fa-cloud-arrow-up"></i> OTA</button>
            <button class="btn btn-xs" style="background:rgba(239,68,68,.15);border:1px solid rgba(239,68,68,.4);color:var(--red2);padding:2px 6px;border-radius:4px;cursor:pointer" onclick="event.stopPropagation(); Panels.fleet.deleteDevice('${devAttr}')" title="Hapus Device"><i class="fa-solid fa-trash-can" style="font-size:9px"></i> Hapus</button>
          </div>
        </td>
      </tr>`;}).join('');
          setEl('fl-count-txt', filteredFlat.length + ' devices');
    },

    _renderHealthGauges() {
          // 3. Render per-site Health Gauge Bars (custom SVG)
          const siteMap = {};
          this._devices.forEach(d => {
            const s = d.site || getSite(d.ip) || d.location || 'Other';
            if (!siteMap[s]) siteMap[s] = { total: 0, online: 0, devices: [] };
            siteMap[s].total++;
            if (d.status === 'ONLINE') siteMap[s].online++;
            siteMap[s].devices.push(d);
          });

          const gaugeContainer = document.getElementById('fleet-health-gauges');
          if (!gaugeContainer) return;

          const paletteColors = ['#3b82f6', '#22c55e', '#f59e0b', '#a855f7', '#06b6d4', '#ec4899'];
          const siteNames = Object.keys(siteMap);

          if (siteNames.length === 0) {
            gaugeContainer.innerHTML = '<div style="text-align:center;color:var(--txt3);font-size:12px;padding:20px">Tidak ada data perangkat</div>';
            return;
          }

          gaugeContainer.innerHTML = siteNames.map((siteName, idx) => {
            const info = siteMap[siteName];
            const pct = info.total > 0 ? Math.round((info.online / info.total) * 100) : 0;
            const color = pct >= 80 ? '#22c55e' : pct >= 50 ? '#f59e0b' : '#ef4444';
            const paletteColor = paletteColors[idx % paletteColors.length];

            // SVG half-donut gauge parameters
            const r = 36, cx = 50, cy = 50, stroke = 7;
            const circumference = Math.PI * r; // half circle circumference
            const dashOffset = circumference * (1 - pct / 100);

            // Status badge
            const statusBadge = pct === 100
              ? `<span style="background:rgba(34,197,94,.18);color:#22c55e;border:1px solid rgba(34,197,94,.35);border-radius:4px;font-size:9px;padding:1px 6px;font-weight:700">ALL OK</span>`
              : pct === 0
                ? `<span style="background:rgba(239,68,68,.18);color:#ef4444;border:1px solid rgba(239,68,68,.3);border-radius:4px;font-size:9px;padding:1px 6px;font-weight:700">OFFLINE</span>`
                : `<span style="background:rgba(245,158,11,.18);color:#f59e0b;border:1px solid rgba(245,158,11,.3);border-radius:4px;font-size:9px;padding:1px 6px;font-weight:700">PARTIAL</span>`;

            return `
          <div style="display:flex;align-items:center;gap:14px;background:var(--glass);border-radius:10px;padding:10px 14px;border:1px solid rgba(255,255,255,.05)">
            <!-- SVG half-donut gauge -->
            <div style="position:relative;flex-shrink:0;width:80px;height:48px;overflow:hidden">
              <svg viewBox="0 0 100 55" width="80" height="48" style="overflow:visible">
                <!-- Track arc (gray) -->
                <path
                  d="M ${cx - r} ${cy} A ${r} ${r} 0 0 1 ${cx + r} ${cy}"
                  fill="none"
                  stroke="rgba(255,255,255,.08)"
                  stroke-width="${stroke}"
                  stroke-linecap="round"
                />
                <!-- Value arc (colored) -->
                <path
                  d="M ${cx - r} ${cy} A ${r} ${r} 0 0 1 ${cx + r} ${cy}"
                  fill="none"
                  stroke="${color}"
                  stroke-width="${stroke}"
                  stroke-linecap="round"
                  stroke-dasharray="${circumference}"
                  stroke-dashoffset="${dashOffset}"
                  style="filter:drop-shadow(0 0 4px ${color}60)"
                />
                <!-- Center percentage text -->
                <text x="${cx}" y="${cy + 2}" text-anchor="middle" font-size="13" font-weight="700" fill="${color}">${pct}%</text>
              </svg>
            </div>
            <!-- Site info -->
            <div style="flex:1;min-width:0">
              <div style="display:flex;align-items:center;gap:6px;margin-bottom:4px">
                <span style="width:8px;height:8px;border-radius:50%;background:${paletteColor};flex-shrink:0"></span>
                <span style="font-size:11.5px;font-weight:700;color:var(--txt);white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="${_esc(siteName)}">${_esc(siteName)}</span>
                ${statusBadge}
              </div>
              <div style="display:flex;align-items:center;gap:10px;margin-bottom:6px">
                <span style="font-size:10px;color:var(--txt3)"><i class="fa-solid fa-desktop" style="margin-right:3px;color:${paletteColor}"></i>${info.total} perangkat</span>
                <span style="font-size:10px;color:#22c55e"><i class="fa-solid fa-circle" style="font-size:7px;margin-right:3px"></i>${info.online} online</span>
                <span style="font-size:10px;color:#ef4444"><i class="fa-solid fa-circle" style="font-size:7px;margin-right:3px"></i>${info.total - info.online} offline</span>
              </div>
              <!-- Progress bar -->
              <div style="height:4px;background:rgba(255,255,255,.06);border-radius:9999px;overflow:hidden">
                <div style="height:100%;width:${pct}%;background:linear-gradient(90deg,${color}88,${color});border-radius:9999px;transition:width .6s cubic-bezier(.4,0,.2,1)"></div>
              </div>
            </div>
          </div>`;
          }).join('');
    },

        _render(devices) {
          this._devices = devices || [];
          let sites = (window.Services.Data || DataService)._sites || [];
          if (!sites || !Array.isArray(sites) || sites.length === 0) {
            const siteNames = [...new Set(this._devices.map(d => d.site || d.site_id || d.location || getSite(d.ip) || 'Kantor Pusat - NUC').filter(Boolean))];
            sites = siteNames.map((name, idx) => ({
              site_id: name === 'Kantor Pusat - NUC' ? 'HQ' : 'SITE-' + (idx + 1),
              site_name: name,
              router_ip: '10.20.0.1',
              criticality: 'HIGH'
            }));
          }

          setEl('fl-sites', sites.length);
          setEl('fl-total', this._devices.length);
          const offlineCount = this._devices.filter(d => d.status !== 'ONLINE').length;
          setEl('fl-offline', offlineCount);

      this._renderSitesPanel(sites);
      this._renderSiteTree(sites);
      this._renderFlatTable();
      this._renderHealthGauges();
    }
  });
})();
