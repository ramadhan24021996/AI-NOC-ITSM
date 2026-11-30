/* printer-mgr-actions.js — Module: PrinterMgr diagnostics, CRUD & spooler actions */
(function () {
  'use strict';
  if (!window.PrinterMgr) return;
  const PrinterMgr = window.PrinterMgr;

  async function runHardwareDiagnostics() {
Notify.toast('🔬 Hardware Diagnostics', 'Memeriksa perangkat USB dan character node...', 'info', 2000);
try {
  const res = await DataService.fetch('/api/printers/hardware_diagnostic_test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ target_type: 'DEVICE_NODE', endpoint: '/dev/usb/lp0' })
  });
  if (res && res.hardware_present) {
    Notify.toast('🟢 Hardware Detected', `ESC/POS test print berhasil ditransmisikan (${res.bytes_written} bytes)`, 'ok', 4000);
  } else if (res && res.bytes_generated) {
    Notify.toast('🟡 Hardware Pending', `Format ESC/POS siap (${res.bytes_generated} bytes). Perangkat fisik di ${res.endpoint} belum terpasang.`, 'warn', 4500);
  } else {
    Notify.toast('⚠️ Hardware Check', 'Pemeriksaan hardware selesai. Node printer fisik belum terhubung.', 'warn', 3500);
  }
  await PrinterMgr.load();
} catch (e) {
  Notify.toast('❌ Diagnostic Error', e.message || 'Gagal menjalankan diagnostik hardware', 'err', 3000);
}
  }

  async function ping(printerId) {
Notify.toast('📡 Pinging...', 'Menghubungi printer...', 'info', 1500);
try {
  const r = await DataService.fetch('/api/printers/ping/' + printerId, { method: 'POST' });
  const st = r && r.printer_status;
  Notify.toast(st === 'ONLINE' ? '🟢 Online' : '🔴 Offline',
    `Printer status: ${st}`, st === 'ONLINE' ? 'ok' : 'err', 2500);
  await PrinterMgr.load();
} catch (e) {
  Notify.toast('❌ Ping Failed', e.message, 'err', 3000);
}
  }

  async function pingAll() {
Notify.toast('📡 Ping All', 'Memping semua printer...', 'info', 2000);
try {
  const r = await DataService.fetch('/api/printers/ping_all', { method: 'POST' });
  const results = r && r.results ? r.results : [];
  const onlineC = results.filter(x => x.status === 'ONLINE').length;
  Notify.toast('✅ Ping Selesai', `${onlineC}/${results.length} printer online`, 'ok', 3000);
  await PrinterMgr.load();
} catch (e) {
  Notify.toast('❌ Ping Gagal', e.message, 'err', 3000);
}
  }

  function openAddModal() {
{ const _el = document.getElementById('printer-modal-title'); if (_el) _el.textContent = 'Add Printer'; }
document.getElementById('pr-edit-id').value = '';
document.getElementById('pr-name').value = '';
document.getElementById('pr-model').value = '';
document.getElementById('pr-ip').value = '';
document.getElementById('pr-port').value = '9100';
document.getElementById('pr-site-id').value = '';
document.getElementById('pr-pc-name').value = '';
const m = document.getElementById('printer-add-modal');
if (m) { m.style.display = 'flex'; }
  }

  function openEditModal(printerId) {
const p = PrinterMgr._printers.find(x => x.printer_id === printerId);
if (!p) return;
{ const _el = document.getElementById('printer-modal-title'); if (_el) _el.textContent = 'Edit Printer'; }
document.getElementById('pr-edit-id').value = p.printer_id;
document.getElementById('pr-name').value = p.name;
document.getElementById('pr-model').value = p.model || '';
document.getElementById('pr-ip').value = p.ip;
document.getElementById('pr-port').value = p.port || 9100;
document.getElementById('pr-site-id').value = p.site_id || '';
document.getElementById('pr-pc-name').value = p.pc_name || '';
const m = document.getElementById('printer-add-modal');
if (m) { m.style.display = 'flex'; }
  }

  function closeAddModal() {
const m = document.getElementById('printer-add-modal');
if (m) m.style.display = 'none';
  }

  async function savePrinter() {
const editId  = document.getElementById('pr-edit-id').value;
const name    = document.getElementById('pr-name').value.trim();
const model   = document.getElementById('pr-model').value.trim();
const ip      = document.getElementById('pr-ip').value.trim();
const port    = parseInt(document.getElementById('pr-port').value) || 9100;
const siteId  = document.getElementById('pr-site-id').value.trim();
const pcName  = document.getElementById('pr-pc-name').value.trim();

if (!name || !ip) { Notify.toast('⚠️ Validasi', 'Nama dan IP wajib diisi', 'warn', 2500); return; }

try {
  if (editId) {
    // Edit existing
    const body = { name, model, ip, port, site_id: siteId, pc_name: pcName };
    await DataService.fetch('/api/printers/' + editId, { method: 'PUT', body: JSON.stringify(body) });
    Notify.toast('✅ Disimpan', `Printer ${_esc(name)} berhasil diperbarui`, 'ok', 2500);
  } else {
    // Create new
    const body = { name, ip, port, site_id: siteId || undefined, pc_name: pcName || undefined };
    if (model) body.model = model;
    await DataService.fetch('/api/fleet/admin/printers', { method: 'POST', body: JSON.stringify(body) });
    Notify.toast('✅ Ditambahkan', `Printer ${_esc(name)} berhasil didaftarkan`, 'ok', 2500);
    LogStreamer.add('OK', 'PRINTER', `Printer ${name} (${ip}:${port}) registered`);
  }
  closeAddModal();
  await PrinterMgr.load();
} catch (e) {
  Notify.toast('❌ Gagal', 'Error: ' + e.message, 'err', 3000);
}
  }

  function deletePrinter(printerId, printerName) {
const escName = _esc(printerName);
Modal.confirm('🗑️ Hapus Printer', `Yakin menghapus printer <b>${escName}</b>? Tindakan ini tidak dapat dibatalkan.`, async () => {
  Modal.close();
  try {
    await DataService.fetch('/api/printers/' + printerId, { method: 'DELETE' });
    Notify.toast('🗑️ Dihapus', `Printer ${escName} berhasil dihapus`, 'ok', 2500);
    LogStreamer.add('WARN', 'PRINTER', `Printer ${printerName} (ID:${printerId}) deleted`);
    await PrinterMgr.load();
  } catch (e) {
    Notify.toast('❌ Gagal', 'Error: ' + e.message, 'err', 3000);
  }
});
  }

  function clearQueue(printerName, printerId) {
const escName = _esc(printerName);
Modal.confirm('🗑️ Clear Queue', `Hapus semua dokumen antrian pada <b>${escName}</b>?`, async () => {
  Modal.close();
  const host = PrinterMgr._findHostAgent(printerName);
  Notify.toast('🗑️ Clearing...', `Mengosongkan antrian ${escName}...`, 'warn', 2000);
  try {
    if (host) {
      const r = await DataService.sendCommand('CLEAR_SPOOLER', host, { printer_name: printerName });
      if (r.status === 'SUCCESS' || (r.message && !r.message.includes('FAILED'))) {
        Notify.toast('✅ Queue Cleared', `Antrian ${printerName} dikosongkan via ${host}`, 'ok', 2500);
        LogStreamer.add('OK', 'PRINTER', `Queue cleared: ${printerName} via ${host}`);
        // Update queue count in DB
        await DataService.fetch('/api/printers/update_metrics', {
          method: 'POST',
          body: JSON.stringify({ printer_id: printerId, queue_count: 0 })
        });
      } else {
        Notify.toast('⚠️ Partial', `${r.error || r.message || 'Lihat log agent'}`, 'warn', 3000);
      }
    } else {
      Notify.toast('⚠️ No Agent', `Tidak ada PC agent ditemukan untuk ${printerName}. Pastikan pc_name terdaftar.`, 'warn', 4000);
    }
    await PrinterMgr.load();
  } catch (e) {
    Notify.toast('❌ Error', e.message, 'err', 3000);
  }
});
  }

  function restartSpooler(printerName) {
const host = PrinterMgr._findHostAgent(printerName);
if (!host) { Notify.toast('⚠️ No Agent', `Tidak ada PC agent untuk ${printerName}`, 'warn', 3000); return; }
Notify.toast('🔄 Restarting...', `Merestart print spooler via ${host}...`, 'warn', 2000);
DataService.sendCommand('RESTART_SPOOLER', host, { printer_name: printerName })
  .then(r => {
    if (r.status === 'SUCCESS' || (r.message && !r.message.includes('FAILED'))) {
      Notify.toast('✅ Restarted', `Spooler ${printerName} berhasil direstart`, 'ok', 2500);
      LogStreamer.add('OK', 'PRINTER', `Spooler restarted: ${printerName} via ${host}`);
    } else {
      Notify.toast('❌ Failed', r.error || r.message || 'Gagal restart', 'err', 3000);
    }
  }).catch(e => Notify.toast('❌ Error', e.message, 'err', 3000));
  }

  function testPrint(printerName) {
const host = PrinterMgr._findHostAgent(printerName);
if (!host) { Notify.toast('⚠️ No Agent', `Tidak ada PC agent untuk ${printerName}`, 'warn', 3000); return; }
Notify.toast('🖨️ Test Print', `Mengirim halaman test via ${host}...`, 'info', 2000);
DataService.sendCommand('TEST_PRINT', host, { printer_name: printerName })
  .then(r => {
    if (r.status === 'SUCCESS' || (r.message && !r.message.includes('FAILED'))) {
      Notify.toast('✅ Test Sent', `Halaman test terkirim ke ${printerName}`, 'ok', 3000);
      LogStreamer.add('OK', 'PRINTER', `Test print sent: ${printerName} via ${host}`);
    } else {
      Notify.toast('❌ Failed', r.error || r.message || 'Gagal test print', 'err', 3000);
    }
  }).catch(e => Notify.toast('❌ Error', e.message, 'err', 3000));
  }

  Object.assign(PrinterMgr, {
    runHardwareDiagnostics, ping, pingAll, openAddModal, openEditModal,
    closeAddModal, savePrinter, deletePrinter, clearQueue, restartSpooler, testPrint
  });
})();
