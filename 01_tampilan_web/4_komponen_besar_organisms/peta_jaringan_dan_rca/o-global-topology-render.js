/* o-global-topology-render.js — Organism: GlobalTopology dynamic fleet graph & SVG renderer. */
(function () {
  'use strict';
  const esc = (v) => (window._esc ? window._esc(v) : String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;'));
  const jsAttr = (v) => (window._jsAttr ? window._jsAttr(v) : esc(JSON.stringify(v == null ? '' : String(v))));
  if (window.GlobalTopology) {
    Object.assign(window.GlobalTopology, {
  buildDynamicTopology(devices, preserveCamera = false) {
    this.nodes = [];
    this.edges = [];

    const svc = (window.Services && window.Services.Data) || window.DataService;
    const sitesRegistry = (svc && Array.isArray(svc._sites)) ? svc._sites : [];

    // 0: Server Root
    let serverIP = window.location.hostname || '127.0.0.1';
    this.nodes.push({ id: 'Server', label: 'Core Server\n(' + serverIP + ')', type: 'gateway', status: 'ONLINE', level: 0, navTarget: 'server' });

    if (!devices || devices.length === 0) {
      this._render();
      this._updateDOM();
      if (!preserveCamera) this._fitToViewport();
      return;
    }

    // 1: Group by location/site to form site routers with real gateway IPs
    let locations = {};
    devices.forEach(d => {
      let loc = d.location || d.site_name || d.site_id || d.site || 'Main Site';
      if (!locations[loc]) locations[loc] = [];
      locations[loc].push(d);
    });

    let locKeys = Object.keys(locations);
    locKeys.forEach(loc => {
      const siteDevs = locations[loc];
      let routerId = 'RTR-' + loc.replace(/[^a-zA-Z0-9]/g, '_');
      let shortLoc = loc.replace(/_/g, ' ');
      if (shortLoc.length > 18) shortLoc = shortLoc.substring(0, 16) + '..';

      // Resolve real gateway IP from site registry, device site_gateway/hardware_info, or device subnet .1
      let routerIp = '';
      const matchedSite = sitesRegistry.find(s => {
        if (!s || typeof s !== 'object') return false;
        const sid = String(s.site_id || '').toLowerCase();
        const sname = String(s.site_name || '').toLowerCase();
        const locLower = loc.toLowerCase();
        return (sid && sid === locLower) || (sname && sname === locLower);
      });
      if (matchedSite && (matchedSite.gateway || matchedSite.ip || matchedSite.gw)) {
        routerIp = matchedSite.gateway || matchedSite.ip || matchedSite.gw;
      }
      if (!routerIp) {
        for (const d of siteDevs) {
          if (d.site_gateway) { routerIp = d.site_gateway; break; }
          if (d.hardware_info) {
            try {
              const hw = typeof d.hardware_info === 'string' ? JSON.parse(d.hardware_info) : d.hardware_info;
              if (hw && (hw.gateway || hw.default_gateway || (hw.network && hw.network.gateway))) {
                routerIp = hw.gateway || hw.default_gateway || hw.network.gateway;
                break;
              }
            } catch (e) {}
          }
        }
      }
      if (!routerIp) {
        const firstWithIp = siteDevs.find(d => d.ip && /^\d+\.\d+\.\d+\.\d+$/.test(d.ip));
        if (firstWithIp) {
          const parts = firstWithIp.ip.split('.');
          routerIp = `${parts[0]}.${parts[1]}.${parts[2]}.1`;
        } else {
          routerIp = 'Gateway';
        }
      }

      const anyOnline = siteDevs.some(d => d.status === 'ONLINE' || d.online);
      const rtrStatus = anyOnline ? 'ONLINE' : 'OFFLINE';

      this.nodes.push({ id: routerId, label: 'RTR ' + shortLoc + '\n(' + routerIp + ')', type: 'gateway', status: rtrStatus, level: 1, navTarget: 'fleet' });
      this.edges.push({ source: 'Server', target: routerId });

      siteDevs.forEach(d => {
        let name = d.name || d.pc_name || 'Unknown Device';
        let labelName = name.length > 25 ? name.substring(0, 23) + '..' : name;

        let devIp = d.ip || '';
        if (!devIp && d.hardware_info) {
          try {
            let hw = typeof d.hardware_info === 'string' ? JSON.parse(d.hardware_info) : d.hardware_info;
            devIp = hw.ip || hw.networkAdvanced?.ip || '';
          } catch (e) {}
        }
        if (!devIp) devIp = d.site_gateway || '—';

        let status = (d.status === 'ONLINE' || d.online) ? 'ONLINE' : (d.status || 'OFFLINE');
        let dType = 'pc';
        if (name.toLowerCase().includes('print') || name.toLowerCase().includes('prn') || (d.metadata && d.metadata.type === 'printer')) {
          dType = 'printer';
        }

        this.nodes.push({ id: name, label: labelName + '\n(' + devIp + ')', type: dType, status: status, level: 2, isDevice: true });
        this.edges.push({ source: routerId, target: name });
      });
    });

    // Layout algorithm
    let levelGroups = { 0: [], 1: [], 2: [] };
    this.nodes.forEach(n => {
      if (levelGroups[n.level]) levelGroups[n.level].push(n);
    });

    let yStep = 155;
    Object.keys(levelGroups).forEach(lvl => {
      let l = parseInt(lvl, 10);
      let y = l * yStep;
      let nodesInLevel = levelGroups[l];
      let count = nodesInLevel.length;
      if (count === 0) return;

      let xSpacing = l === 2 ? 150 : (l === 1 ? 260 : 0);
      let totalWidth = (count - 1) * xSpacing;
      let startX = -(totalWidth / 2);

      nodesInLevel.forEach((n, idx) => {
        n.x = startX + (idx * xSpacing);
        n.y = y;

        // Vertical staggering for leaf nodes to save horizontal space and prevent overlap
        if (l === 2 && idx % 2 !== 0) {
          n.y += 65;
        }
      });
    });

    this._render();
    this._updateDOM();
    if (!preserveCamera) {
      this._fitToViewport();
    }
  },

  _render() {
    const elNodes = document.getElementById('gt-nodes');
    const elEdges = document.getElementById('gt-edges');
    if (!elNodes || !elEdges) return;

    // Draw edges with right angles to simulate Visio lines perfectly and add animation
    elEdges.innerHTML = this.edges.map((e, i) => {
      let n1 = this.nodes.find(n => n.id === e.source);
      let n2 = this.nodes.find(n => n.id === e.target);
      if (!n1 || !n2) return '';
      let midY = n1.y + (n2.y - n1.y) / 2;
      let path = `M ${n1.x} ${n1.y} L ${n1.x} ${midY} L ${n2.x} ${midY} L ${n2.x} ${n2.y}`;
      const isOfflineTarget = n2.status && n2.status !== 'ONLINE';
      const strokeBase = isOfflineTarget ? 'rgba(239, 68, 68, 0.35)' : 'rgba(14, 165, 233, 0.38)';
      const strokeFlow = isOfflineTarget ? '#ef4444' : '#38bdf8';
      return `
        <path id="gte-${i}" d="${path}" fill="none" stroke="${strokeBase}" stroke-width="2.5" filter="url(#gt-glow-line)" />
        <path d="${path}" fill="none" stroke="${strokeFlow}" stroke-width="1.8" stroke-dasharray="8 12">
           <animate attributeName="stroke-dashoffset" values="20;0" dur="0.8s" repeatCount="indefinite" />
        </path>
      `;
    }).join('');

    elNodes.innerHTML = this.nodes.map((n) => {
      const isOnline = !n.status || n.status === 'ONLINE';
      const statusColor = isOnline ? '#10b981' : '#ef4444';
      const color = n.type === 'gateway' ? (isOnline ? '#0ea5e9' : '#ef4444')
                  : n.type === 'ai_engine' ? (isOnline ? '#a855f7' : '#ef4444')
                  : n.type === 'database' ? (isOnline ? '#06b6d4' : '#ef4444')
                  : statusColor;
      const filter = 'filter="url(#gt-glow)"';

      let svgGraphic = '';
      if (n.level === 0) { // Core Server / User Gateway
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <rect x="10" y="5" width="40" height="50" rx="4" fill="#0f172a" stroke="#38bdf8" stroke-width="2" ${filter}/>
            <rect x="14" y="12" width="32" height="8" rx="1" fill="#1e293b"/>
            <circle cx="20" cy="16" r="1.5" fill="#10b981"/>
            <circle cx="25" cy="16" r="1.5" fill="#10b981"/>
            <rect x="14" y="26" width="32" height="8" rx="1" fill="#1e293b"/>
            <circle cx="20" cy="30" r="1.5" fill="#10b981"/>
            <circle cx="25" cy="30" r="1.5" fill="#0ea5e9"/>
            <rect x="14" y="40" width="32" height="8" rx="1" fill="#1e293b"/>
            <circle cx="20" cy="44" r="1.5" fill="#10b981"/>
            <circle cx="25" cy="44" r="1.5" fill="#f59e0b"/>
          </g>
        `;
      } else if (n.type === 'gateway') { // Router / Gateway
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <line x1="15" y1="30" x2="10" y2="10" stroke="#94a3b8" stroke-width="3" stroke-linecap="round"/>
            <line x1="45" y1="30" x2="50" y2="10" stroke="#94a3b8" stroke-width="3" stroke-linecap="round"/>
            <rect x="8" y="25" width="44" height="20" rx="4" fill="#1e293b" stroke="${color}" stroke-width="2" ${filter}/>
            <rect x="8" y="33" width="44" height="12" rx="0" fill="#0f172a"/>
            <circle cx="16" cy="39" r="2" fill="${statusColor}"/>
            <circle cx="24" cy="39" r="2" fill="${statusColor}"/>
            <circle cx="32" cy="39" r="2" fill="#0ea5e9"/>
            <circle cx="40" cy="39" r="2" fill="${statusColor}"/>
          </g>
        `;
      } else if (n.type === 'ai_engine') { // Neural AI Microchip Core
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <line x1="18" y1="3" x2="18" y2="10" stroke="#a855f7" stroke-width="2"/>
            <line x1="30" y1="3" x2="30" y2="10" stroke="#06b6d4" stroke-width="2"/>
            <line x1="42" y1="3" x2="42" y2="10" stroke="#a855f7" stroke-width="2"/>
            <line x1="18" y1="46" x2="18" y2="53" stroke="#a855f7" stroke-width="2"/>
            <line x1="30" y1="46" x2="30" y2="53" stroke="#06b6d4" stroke-width="2"/>
            <line x1="42" y1="46" x2="42" y2="53" stroke="#a855f7" stroke-width="2"/>
            <line x1="3" y1="18" x2="10" y2="18" stroke="#a855f7" stroke-width="2"/>
            <line x1="3" y1="28" x2="10" y2="28" stroke="#06b6d4" stroke-width="2"/>
            <line x1="3" y1="38" x2="10" y2="38" stroke="#a855f7" stroke-width="2"/>
            <line x1="50" y1="18" x2="57" y2="18" stroke="#a855f7" stroke-width="2"/>
            <line x1="50" y1="28" x2="57" y2="28" stroke="#06b6d4" stroke-width="2"/>
            <line x1="50" y1="38" x2="57" y2="38" stroke="#a855f7" stroke-width="2"/>
            <rect x="10" y="10" width="40" height="36" rx="6" fill="#0f172a" stroke="${color}" stroke-width="2" ${filter}/>
            <rect x="17" y="17" width="26" height="22" rx="3" fill="#1e1b4b" stroke="#06b6d4" stroke-width="1.2"/>
            <circle cx="30" cy="28" r="5" fill="${statusColor}"/>
          </g>
        `;
      } else if (n.type === 'database') { // Database Storage Cylinder
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <path d="M 12 14 C 12 8, 48 8, 48 14 L 48 42 C 48 48, 12 48, 12 42 Z" fill="#0f172a" stroke="${color}" stroke-width="2" ${filter}/>
            <ellipse cx="30" cy="14" rx="18" ry="5" fill="#1e293b" stroke="${color}" stroke-width="1.8"/>
            <path d="M 12 24 C 12 29, 48 29, 48 24" fill="none" stroke="${color}" stroke-width="1.4"/>
            <path d="M 12 33 C 12 38, 48 38, 48 33" fill="none" stroke="${color}" stroke-width="1.4"/>
            <circle cx="41" cy="20" r="1.8" fill="${statusColor}"/>
            <circle cx="41" cy="29" r="1.8" fill="${statusColor}"/>
            <circle cx="41" cy="38" r="1.8" fill="${statusColor}"/>
          </g>
        `;
      } else if (n.type === 'printer') { // Physical Printer Device
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <rect x="20" y="5" width="20" height="15" fill="#f1f5f9"/>
            <line x1="24" y1="10" x2="36" y2="10" stroke="#cbd5e1" stroke-width="1"/>
            <path d="M 10 20 L 50 20 L 55 40 L 5 40 Z" fill="#334155" stroke="${color}" stroke-width="2" ${filter}/>
            <rect x="15" y="23" width="30" height="8" rx="2" fill="#0f172a"/>
            <circle cx="10" cy="35" r="2" fill="${color}"/>
            <rect x="18" y="40" width="24" height="12" fill="#f1f5f9" stroke="#cbd5e1" stroke-width="1"/>
            <line x1="22" y1="44" x2="38" y2="44" stroke="#94a3b8" stroke-width="1"/>
            <line x1="22" y1="48" x2="34" y2="48" stroke="#94a3b8" stroke-width="1"/>
          </g>
        `;
      } else { // PC / Agent / Portal Node
        svgGraphic = `
          <g transform="translate(-30, -30)">
            <rect x="5" y="10" width="50" height="32" rx="3" fill="#1e293b" stroke="${color}" stroke-width="2" ${filter}/>
            <rect x="8" y="13" width="44" height="26" fill="#0ea5e9" opacity="0.15"/>
            <line x1="12" y1="18" x2="25" y2="18" stroke="${statusColor}" stroke-width="2" stroke-linecap="round"/>
            <line x1="12" y1="24" x2="35" y2="24" stroke="${statusColor}" stroke-width="2" stroke-linecap="round"/>
            <line x1="12" y1="30" x2="20" y2="30" stroke="${statusColor}" stroke-width="2" stroke-linecap="round"/>
          </g>
        `;
      }

      let labelLines = String(n.label || n.id).split('\n');
      let textSvg = labelLines.map((l, idx) => `<tspan x="0" dy="${idx === 0 ? 0 : 15}">${esc(l)}</tspan>`).join('');
      const safeDomId = 'gtn-' + String(n.id).replace(/[^a-zA-Z0-9_-]/g, '_');

      return `<g id="${safeDomId}" data-node-id="${esc(n.id)}" class="gt-node" style="cursor:pointer" onclick="GlobalTopology.handleNodeClick(${jsAttr(n.id)})">
    ${svgGraphic}
    <text y="38" text-anchor="middle" fill="#f8fafc" font-size="11" font-weight="600" font-family="Inter, sans-serif" style="text-shadow: 0px 2px 4px rgba(0,0,0,0.9);">${textSvg}</text>
  </g>`;
    }).join('');
  }
    });
  }
})();
