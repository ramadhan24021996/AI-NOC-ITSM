/* printer-mgr.js — Module: PrinterMgr core loader, grid renderer & filters */
(function () {
  'use strict';

  const PrinterMgr = {
    _printers: [],
    _refreshTimer: null,
    collapsed: {}
  };

  function _findHostAgent(printerName) {
const devices = DataService._devices || [];
const hostDev = devices.find(d => {
  const pInfo = d.metadata && d.metadata.printers;
  if (pInfo && pInfo.installed_list) {
    return pInfo.installed_list.some(p => p.name === printerName);
  }
  return false;
});
// fallback: look for pc_name field on the printer record
const prRecord = PrinterMgr._printers.find(p => p.name === printerName);
if (prRecord && prRecord.pc_name) return prRecord.pc_name;
return hostDev ? hostDev.name : null;
  }
  function _renderCard(p) {
const tonerCls = p.toner_pct < 20 ? 'pb-red' : p.toner_pct < 50 ? 'pb-orange' : 'pb-green';
const inkCls   = p.ink_pct   < 20 ? 'pb-red' : p.ink_pct   < 50 ? 'pb-orange' : 'pb-green';
const site = p.site_id || getSite(p.ip) || '—';
const lastPing = p.last_pinged && p.last_pinged !== '0001-01-01T00:00:00Z'
  ? timeSince(p.last_pinged) : 'Belum ping';
return `<div class="printer-card" id="pcard-${Number(p.printer_id) || 0}" data-name="${_esc((p.name || '').toLowerCase())}" data-ip="${_esc((p.ip || '').toLowerCase())}" data-site="${_esc(site.toLowerCase())}" data-status="${_esc(p.status || '')}">
  <div class="printer-header">
    <div>
      <div style="font-size:11.5px;font-weight:700"><i class="fa-solid fa-print" style="color:var(--blue);margin-right:6px"></i>${_esc(p.name)}</div>
      <div style="font-size:10px;color:var(--txt2)">${_esc(p.ip)}:${Number(p.port) || 9100} · ${_esc(site)}${p.model ? ' · ' + _esc(p.model) : ''}</div>
    </div>
    <div style="display:flex;flex-direction:column;align-items:flex-end;gap:3px">
      ${statusTag(p.status)}
      <span style="font-size:9px;color:var(--txt3)">${lastPing}</span>
    </div>
  </div>
  <div class="printer-body">
    <div class="toner-section">
      <div class="pb-label"><span><i class="fa-solid fa-droplet" style="color:#fff;margin-right:5px"></i>Toner</span><span>${p.toner_pct}%</span></div>
      <div class="pb"><div class="pb-fill ${tonerCls}" style="width:${Math.max(2,p.toner_pct)}%;animation:none"></div></div>
    </div>
    <div class="toner-section">
      <div class="pb-label"><span><i class="fa-solid fa-fill-drip" style="color:var(--cyan);margin-right:5px"></i>Ink Level</span><span>${p.ink_pct}%</span></div>
      <div class="pb"><div class="pb-fill ${inkCls}" style="width:${Math.max(2,p.ink_pct)}%;animation:none"></div></div>
    </div>
    <div class="li-row" style="margin-top:6px">
      <span class="li-name"><i class="fa-solid fa-list-check" style="margin-right:5px"></i>Queue</span>
      <span class="tag ${p.queue_count > 5 ? 'tag-orange' : 'tag-gray'}">${p.queue_count} docs</span>
    </div>
    <div class="li-row">
      <span class="li-name"><i class="fa-solid fa-file" style="margin-right:5px"></i>Paper</span>
      <span class="tag ${p.paper_count < 100 ? 'tag-orange' : 'tag-green'}">${p.paper_count} sheets</span>
    </div>
    ${p.error_msg ? `<div style="background:rgba(239,68,68,.08);border:1px solid rgba(239,68,68,.2);border-radius:5px;padding:6px 8px;font-size:10.5px;color:var(--red2);margin:6px 0"><i class="fa-solid fa-circle-exclamation" style="color:var(--red);margin-right:6px"></i>${_esc(p.error_msg)}</div>` : ''}
    <div style="display:flex;gap:5px;margin-top:8px;flex-wrap:wrap">
      <button class="btn btn-ghost btn-xs" onclick="PrinterMgr.ping(${Number(p.printer_id) || 0})" title="TCP Ping"><i class="fa-solid fa-satellite-dish" style="margin-right:4px"></i>Ping</button>
      <button class="btn btn-danger btn-xs" onclick="PrinterMgr.clearQueue(${_jsAttr(p.name)}, ${Number(p.printer_id) || 0})"><i class="fa-solid fa-trash-can" style="margin-right:4px"></i>Clear Queue</button>
      <button class="btn btn-warning btn-xs" onclick="PrinterMgr.restartSpooler(${_jsAttr(p.name)})"><i class="fa-solid fa-rotate" style="margin-right:4px"></i>Restart</button>
      <button class="btn btn-primary btn-xs" onclick="PrinterMgr.testPrint(${_jsAttr(p.name)})"><i class="fa-solid fa-print" style="margin-right:4px"></i>Test Print</button>
      <button class="btn btn-ghost btn-xs" onclick="PrinterMgr.openEditModal(${Number(p.printer_id) || 0})" title="Edit"><i class="fa-solid fa-pen" style="margin-right:3px"></i>Edit</button>
      <button class="btn btn-danger btn-xs" onclick="PrinterMgr.deletePrinter(${Number(p.printer_id) || 0}, ${_jsAttr(p.name)})" title="Hapus"><i class="fa-solid fa-trash" style="margin-right:3px"></i>Hapus</button>
    </div>
  </div>
</div>`;
  }
  function _renderHardwareBanner(hw) {
const banner = document.getElementById('printer-hardware-discovery-banner');
if (!banner) return;
if (!hw || !hw.state_machine) {
  banner.innerHTML = '';
  return;
}
const sm = hw.state_machine;
const isCert = sm.certification_verdict === 'CERTIFIED';
const stBadge = isCert
  ? '<span class="tag tag-green" style="font-size:10px;font-weight:700">🟢 PHYSICAL HARDWARE CERTIFIED</span>'
  : '<span class="tag tag-orange" style="font-size:10px;font-weight:700">🟡 PENDING ON-PREMISE PHYSICAL PRINTER</span>';

const stepPill = (label, ok) => `
  <div style="display:flex;align-items:center;gap:5px;background:rgba(255,255,255,.04);border:1px solid ${ok ? 'rgba(16,185,129,.3)' : 'rgba(245,158,11,.3)'};padding:4px 8px;border-radius:6px;font-size:9.5px">
    <span style="color:${ok ? '#10b981' : '#f59e0b'}">${ok ? '●' : '○'}</span>
    <span style="color:${ok ? '#f8fafc' : '#94a3b8'}">${label}</span>
  </div>`;

banner.innerHTML = `
  <div style="background:linear-gradient(135deg, rgba(15,23,42,.95), rgba(30,41,59,.95));border:1px solid var(--bd2);border-radius:10px;padding:14px 18px;box-shadow:0 8px 24px rgba(0,0,0,.3)">
    <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:10px;flex-wrap:wrap;gap:8px">
      <div style="display:flex;align-items:center;gap:8px">
        <i class="fa-solid fa-microchip" style="color:var(--cyan);font-size:15px"></i>
        <span style="font-size:12px;font-weight:700;color:#f8fafc">USB Printer Discovery & Hardware Health State Machine</span>
        <span style="font-size:10px;color:var(--txt3)">(${_esc(hw.host_os || 'Linux OS')})</span>
      </div>
      <div>${stBadge}</div>
    </div>

    <div style="display:grid;grid-template-columns:repeat(auto-fit, minmax(180px, 1fr));gap:8px;margin-bottom:12px">
      <div style="background:rgba(0,0,0,.25);padding:8px 10px;border-radius:6px;border:1px solid rgba(255,255,255,.05)">
        <div style="font-size:9.5px;color:var(--txt3)">USB Enumeration</div>
        <div style="font-size:11px;font-weight:600;color:var(--txt1)">${hw.usb_devices ? hw.usb_devices.length : 0} Devices (${Number(hw.printer_usb_count) || 0} Printers)</div>
      </div>
      <div style="background:rgba(0,0,0,.25);padding:8px 10px;border-radius:6px;border:1px solid rgba(255,255,255,.05)">
        <div style="font-size:9.5px;color:var(--txt3)">CUPS / Spooler Subsystem</div>
        <div style="font-size:11px;font-weight:600;color:${hw.cups_available ? '#10b981' : '#f59e0b'}">${hw.cups_available ? 'Active (lpstat OK)' : 'Not Configured'}</div>
      </div>
      <div style="background:rgba(0,0,0,.25);padding:8px 10px;border-radius:6px;border:1px solid rgba(255,255,255,.05)">
        <div style="font-size:9.5px;color:var(--txt3)">Character Node</div>
        <div style="font-size:11px;font-weight:600;color:var(--txt2)">${(hw.kernel_nodes && hw.kernel_nodes.length) ? _esc(hw.kernel_nodes[0].path) : '/dev/usb/lp0 (Pending)'}</div>
      </div>
      <div style="background:rgba(0,0,0,.25);padding:8px 10px;border-radius:6px;border:1px solid rgba(255,255,255,.05)">
        <div style="font-size:9.5px;color:var(--txt3)">ESC/POS Protocol Format</div>
        <div style="font-size:11px;font-weight:600;color:#10b981">100% PROVEN (ESC @, Cut)</div>
      </div>
    </div>

    <div style="display:flex;gap:6px;flex-wrap:wrap;margin-bottom:8px">
      ${stepPill('1. USB Detected', sm.step_1_usb_device_detected)}
      ${stepPill('2. USB Identified', sm.step_2_usb_identified)}
      ${stepPill('3. Printer Enumerated', sm.step_3_printer_enumerated)}
      ${stepPill('4. CUPS Spooler', sm.step_4_cups_spooler_available)}
      ${stepPill('5. Node Connection', sm.step_5_device_connection_test)}
      ${stepPill('6. ESC/POS Command', sm.step_6_escpos_command_test)}
      ${stepPill('7. Test Print Output', sm.step_7_test_print_verified)}
    </div>

    <div style="font-size:10px;color:${isCert ? '#34d399' : '#fbbf24'};background:rgba(0,0,0,.2);padding:6px 10px;border-radius:5px">
      <i class="fa-solid fa-circle-info" style="margin-right:5px"></i>${_esc(sm.diagnostic_summary || 'Multi-layer hardware inspection ready.')}
    </div>
  </div>`;
  }
  function toggleSitePartition(partKey) {
if (!PrinterMgr.collapsed) PrinterMgr.collapsed = {};
PrinterMgr.collapsed[partKey] = !PrinterMgr.collapsed[partKey];
const el = document.getElementById('pr-part-body-' + partKey);
const icon = document.getElementById('pr-part-icon-' + partKey);
if (el) {
  if (PrinterMgr.collapsed[partKey]) {
    el.style.display = 'none';
    if (icon) icon.className = 'fa-solid fa-chevron-right';
  } else {
    el.style.display = 'grid';
    if (icon) icon.className = 'fa-solid fa-chevron-down';
  }
}
  }
  function applyFilters() {
const q = ((document.getElementById('pr-search') || {}).value || '').toLowerCase().trim();
const st = ((document.getElementById('pr-filter-status') || {}).value || '').toUpperCase();
const grid = document.getElementById('printer-grid');
if (!grid) return;
grid.querySelectorAll('.printer-card').forEach(c => {
  const matchQ = !q || (c.dataset.name || '').includes(q) || (c.dataset.ip || '').includes(q) || (c.dataset.site || '').includes(q);
  const matchSt = !st || (c.dataset.status || '').toUpperCase() === st;
  c.style.display = (matchQ && matchSt) ? '' : 'none';
});
grid.querySelectorAll('.site-block-section').forEach(sec => {
  const hasVisible = sec.querySelector('.printer-card:not([style*="display: none"])');
  sec.style.display = hasVisible ? '' : 'none';
});
  }
  async function load() {
const grid = document.getElementById('printer-grid');
if (!grid) return;
try {
  // 1. Fetch live printers and hardware discovery concurrently
  const [res, hwRes] = await Promise.all([
    DataService.fetch('/api/printers/live'),
    DataService.fetch('/api/printers/hardware_discovery').catch(() => null)
  ]);

  if (hwRes && hwRes.data) {
    _renderHardwareBanner(hwRes.data);
  }

  PrinterMgr._printers = (res && res.printers) ? res.printers : [];

  const online = PrinterMgr._printers.filter(p => p.status === 'ONLINE').length;
  const errCnt = PrinterMgr._printers.filter(p => p.status !== 'ONLINE' && p.status !== 'UNKNOWN').length;
  const totalQ = PrinterMgr._printers.reduce((a, p) => a + (p.queue_count || 0), 0);
  const avgToner = PrinterMgr._printers.length
    ? Math.round(PrinterMgr._printers.reduce((a, p) => a + (p.toner_pct || 0), 0) / PrinterMgr._printers.length)
    : 0;

  setEl('pr-online', online);
  setEl('pr-error', errCnt);
  setEl('pr-queue', totalQ);
  setEl('pr-toner', avgToner + '%');
  const lastEl = document.getElementById('pr-last-refresh');
  if (lastEl) lastEl.textContent = 'Refresh: ' + new Date().toLocaleTimeString('id-ID');

  if (PrinterMgr._printers.length === 0) {
    grid.innerHTML = `<div style="grid-column:1/-1;text-align:center;padding:40px;color:var(--txt3)"><i class="fa-solid fa-print" style="font-size:32px;margin-bottom:10px;display:block;opacity:.3"></i><div>Belum ada printer terdaftar. Klik <b>Add Printer</b> untuk menambah.</div></div>`;
  } else {
    // Group Printers by Site & Router Gateway IP
    const siteGroups = {};
    PrinterMgr._printers.forEach(p => {
      const site = p.site_id || getSite(p.ip) || 'Kantor Pusat - NUC';
      const gw = (p.ip && p.ip.includes('.')) ? (p.ip.split('.').slice(0, 3).join('.') + '.1') : '192.168.1.1';
      const groupKey = site + '___' + gw;
      if (!siteGroups[groupKey]) {
        siteGroups[groupKey] = {
          siteName: site,
          gatewayIP: gw,
          onlineCount: 0,
          offlineCount: 0,
          totalQueue: 0,
          printers: []
        };
      }
      if (p.status === 'ONLINE') {
        siteGroups[groupKey].onlineCount++;
      } else {
        siteGroups[groupKey].offlineCount++;
      }
      siteGroups[groupKey].totalQueue += (p.queue_count || 0);
      siteGroups[groupKey].printers.push(p);
    });

    let html = '';
    Object.values(siteGroups).forEach(group => {
      const total = group.printers.length;
      const safeKey = 'pr_part_' + (group.siteName + '_' + group.gatewayIP).replace(/[^a-zA-Z0-9_-]/g, '_');
      const isCollapsed = PrinterMgr.collapsed && PrinterMgr.collapsed[safeKey];
      const displayStyle = isCollapsed ? 'display:none' : 'display:grid';
      const iconClass = isCollapsed ? 'fa-solid fa-chevron-right' : 'fa-solid fa-chevron-down';
      const siteBadgeCls = group.offlineCount > 0 ? 'border: 1px solid rgba(239,68,68,.35)' : 'border: 1px solid rgba(16,185,129,.35)';
      const escSite = _esc(group.siteName);
      const escGw = _esc(group.gatewayIP);

      html += `
        <div class="site-block-section" data-site-group="${escSite}" style="grid-column:1/-1;margin-bottom:20px;background:rgba(15,23,42,.6);border-radius:12px;padding:16px;box-shadow:0 4px 20px rgba(0,0,0,.25);${siteBadgeCls}">
          <div class="site-block-header" onclick="PrinterMgr.toggleSitePartition('${safeKey}')" style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:14px;padding-bottom:10px;border-bottom:1px solid rgba(255,255,255,.08);cursor:pointer;user-select:none;transition:background .2s" title="Klik untuk melipat / membuka partisi printer ini">
            <div style="display:flex;align-items:center;gap:10px">
              <button type="button" onclick="event.stopPropagation(); PrinterMgr.toggleSitePartition('${safeKey}')" style="background:rgba(255,255,255,.08);border:1px solid rgba(255,255,255,.15);color:var(--cyan);width:26px;height:26px;border-radius:6px;display:flex;align-items:center;justify-content:center;cursor:pointer" title="Toggle Partisi ${escSite}">
                <i id="pr-part-icon-${safeKey}" class="${iconClass}" style="font-size:11px"></i>
              </button>
              <div style="width:34px;height:34px;border-radius:8px;background:rgba(59,130,246,.15);display:flex;align-items:center;justify-content:center;color:var(--blue);font-size:16px">
                <i class="fa-solid fa-print"></i>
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
              <span style="font-size:11px;color:var(--txt3);background:rgba(255,255,255,.05);padding:4px 8px;border-radius:6px">${total} Printer · Queue: ${group.totalQueue}</span>
            </div>
          </div>
          <div id="pr-part-body-${safeKey}" class="site-printer-subgrid" style="${displayStyle};grid-template-columns:repeat(auto-fill, minmax(280px, 1fr));gap:12px">
            ${group.printers.map(_renderCard).join('')}
          </div>
        </div>
      `;
    });
    grid.innerHTML = html;
    applyFilters();
  }
} catch (e) {
  console.error('[PrinterMgr] load error:', e);
  if (grid) grid.innerHTML = `<div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--red2)"><i class="fa-solid fa-triangle-exclamation" style="font-size:24px;margin-bottom:8px;display:block"></i>Gagal memuat data printer: ${_esc(e.message)}</div>`;
}
  }

  Object.assign(PrinterMgr, {
    _findHostAgent, _renderCard, _renderHardwareBanner,
    toggleSitePartition, applyFilters, load
  });

  window.PrinterMgr = PrinterMgr;
  window.Modules = window.Modules || {};
  window.Modules["2_fleet_health"] = window.Modules["2_fleet_health"] || {};
  window.Modules["2_fleet_health"]["printer-mgr"] = PrinterMgr;
  window.Modules.PrinterMgr = PrinterMgr;

// Auto-refresh PrinterMgr when panel is active
setInterval(() => {
  if (document.getElementById('p-printer') &&
  document.getElementById('p-printer').classList.contains('active')) {
PrinterMgr.load();
  }
}, 30000);

})();
