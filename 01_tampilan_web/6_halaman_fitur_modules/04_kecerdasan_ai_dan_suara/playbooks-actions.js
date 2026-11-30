/* modules/4_ai_lifecycle/playbooks-actions.js — Playbooks execution, editor & deletion */
(function () {
  'use strict';
  if (window.Panels && window.Panels.playbooks) {
    Object.assign(window.Panels.playbooks, {
  openExecuteModal(id) {
          const pb = (this._data || []).find(x => Number(x.playbook_id) === Number(id));
          if (!pb) return;

          const html = `
            <div style="display:flex;flex-direction:column;gap:10px;font-size:12px">
              <div style="background:rgba(59,130,246,.08);border:1px solid rgba(59,130,246,.25);border-radius:6px;padding:8px 10px;color:var(--txt2)">
                <i class="fa-solid fa-shield-halved" style="color:var(--cyan2);margin-right:4px"></i>
                <b>Governance Rule #6:</b> Dispatch nyata memerlukan broker NATS aktif dan otomatis mengunci status target ke <code>PENDING_VERIFICATION</code> sampai bukti post-remediation terverifikasi.
              </div>
              <div>
                <label class="inp-label">Script yang Akan Dikirim:</label>
                <pre style="background:#090d16;border:1px solid var(--bd);border-radius:6px;padding:8px;font-size:11px;color:#a7f3d0;max-height:140px;overflow:auto;white-space:pre-wrap;margin:0">${this._esc(pb.script)}</pre>
              </div>
              <div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">
                <div>
                  <label class="inp-label">Incident ID (Opsional · Closed-Loop)</label>
                  <input type="number" class="inp" style="width:100%" id="pb-exec-incident" min="1" placeholder="Contoh: 366">
                </div>
                <div>
                  <label class="inp-label">Target Host / Device (Opsional)</label>
                  <input type="text" class="inp" style="width:100%" id="pb-exec-device" placeholder="Default: FLEET-BROADCAST">
                </div>
              </div>
            </div>
          `;

          Modal.show(`⚡ Dispatch Playbook #${pb.playbook_id} — ${this._esc(pb.name)}`, html, [
            { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() },
            {
              label: 'Dry-Run (Simulasi Aman)',
              cls: 'btn-outline',
              fn: () => {
                const incId = parseInt(document.getElementById('pb-exec-incident')?.value || '0', 10) || 0;
                const dev = (document.getElementById('pb-exec-device')?.value || '').trim();
                Modal.close();
                this.execute(pb.playbook_id, true, incId, dev);
              }
            },
            {
              label: 'Kirim Live Dispatch',
              cls: 'btn-primary',
              fn: () => {
                const incId = parseInt(document.getElementById('pb-exec-incident')?.value || '0', 10) || 0;
                const dev = (document.getElementById('pb-exec-device')?.value || '').trim();
                Modal.close();
                this.execute(pb.playbook_id, false, incId, dev);
              }
            }
          ], '⚡');
        },

  async execute(id, dryRun = false, incidentId = 0, deviceName = '') {
          try {
            const resp = await this._authFetch(`/api/playbooks/${parseInt(id, 10)}/execute`, {
              method: 'POST',
              body: JSON.stringify({
                dry_run: Boolean(dryRun),
                incident_id: incidentId || 0,
                device_name: deviceName || ''
              })
            });
            const res = await resp.json().catch(() => ({}));
            if (resp.ok && (res.status === 'DRY_RUN_PASSED' || res.status === 'PENDING_VERIFICATION' || res.status === 'success')) {
              const title = dryRun ? '🧪 Dry-Run Lulus' : '📡 Dispatched (Rule #6)';
              Notify.toast(title, res.message || 'Berhasil diproses', 'ok', 4000);
              this.load(false);
            } else {
              Notify.toast('❌ Ditolak / Gagal', res.message || res.error || `HTTP ${resp.status}`, 'err', 4500);
            }
          } catch (err) {
            Notify.toast('❌ Error API', err.message, 'err', 4000);
          }
        },

  openEditor(id = null) {
          let p = { name: '', description: '', script: '', target_layer: 1, status: 'ACTIVE' };
          if (id && this._data) {
            p = this._data.find(x => Number(x.playbook_id) === Number(id)) || p;
          }

          const currentStatus = String(p.status || 'ACTIVE').toUpperCase();
          const html = `
            <div style="display:flex;flex-direction:column;gap:12px;padding:4px">
              <div>
                <label class="inp-label">Nama Playbook *</label>
                <input class="inp" style="width:100%" id="pb-name" value="${this._esc(p.name)}" placeholder="e.g. L5 - Restart Spooler Service">
              </div>
              <div>
                <label class="inp-label">Deskripsi &amp; Tujuan SOP</label>
                <input class="inp" style="width:100%" id="pb-desc" value="${this._esc(p.description)}" placeholder="e.g. SOP pemulihan antrean cetak macet">
              </div>
              <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px">
                <div>
                  <label class="inp-label">Target OSI Layer (1–7) *</label>
                  <input class="inp" style="width:100%" type="number" id="pb-layer" value="${parseInt(p.target_layer, 10) || 1}" min="1" max="7">
                </div>
                <div>
                  <label class="inp-label">Status Playbook</label>
                  <select class="inp" style="width:100%" id="pb-status">
                    <option value="ACTIVE" ${currentStatus === 'ACTIVE' ? 'selected' : ''}>ACTIVE</option>
                    <option value="DRAFT" ${currentStatus === 'DRAFT' ? 'selected' : ''}>DRAFT</option>
                    <option value="DISABLED" ${currentStatus === 'DISABLED' ? 'selected' : ''}>DISABLED</option>
                  </select>
                </div>
              </div>
              <div>
                <label class="inp-label">Shell Script / Instruksi Remediasi *</label>
                <textarea class="inp" id="pb-script" style="width:100%;height:150px;font-family:monospace;font-size:12px">${this._esc(p.script)}</textarea>
              </div>
            </div>
          `;

          Modal.show(id ? `Edit Playbook #${parseInt(id, 10)}` : 'Buat Playbook Baru', html, [
            { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() },
            {
              label: 'Simpan Playbook',
              cls: 'btn-primary',
              fn: async () => {
                const name = (document.getElementById('pb-name')?.value || '').trim();
                const description = (document.getElementById('pb-desc')?.value || '').trim();
                const targetLayer = parseInt(document.getElementById('pb-layer')?.value || '0', 10);
                const status = (document.getElementById('pb-status')?.value || 'ACTIVE').trim();
                const script = (document.getElementById('pb-script')?.value || '').trim();

                if (!name || !script) {
                  Notify.toast('⚠️ Input Wajib', 'Nama Playbook dan Script tidak boleh kosong.', 'warn', 3000);
                  return;
                }
                if (!Number.isFinite(targetLayer) || targetLayer < 1 || targetLayer > 7) {
                  Notify.toast('⚠️ Layer Tidak Valid', 'Target OSI Layer harus antara 1 sampai 7.', 'warn', 3000);
                  return;
                }

                try {
                  const resp = await this._authFetch('/api/playbooks', {
                    method: 'POST',
                    body: JSON.stringify({
                      playbook_id: id ? parseInt(id, 10) : 0,
                      name,
                      description,
                      target_layer: targetLayer,
                      status,
                      script
                    })
                  });
                  const res = await resp.json().catch(() => ({}));
                  if (resp.ok && res.status === 'success') {
                    Notify.toast('✅ Tersimpan', res.message || 'Playbook berhasil disimpan', 'ok');
                    Modal.close();
                    this.load(false);
                  } else {
                    Notify.toast('❌ Gagal Simpan', res.message || res.error || `HTTP ${resp.status}`, 'err', 4000);
                  }
                } catch (err) {
                  Notify.toast('❌ Error API', err.message, 'err', 4000);
                }
              }
            }
          ], '📝');
        },

  edit(id) {
          this.openEditor(id);
        },

  confirmDelete(id) {
          const pb = (this._data || []).find(x => Number(x.playbook_id) === Number(id));
          const label = pb ? `#${parseInt(id, 10)} (${this._esc(pb.name)})` : `#${parseInt(id, 10)}`;
          Modal.confirm(
            'Hapus Playbook',
            `Apakah Anda yakin ingin menghapus Playbook <b>${label}</b>? Tindakan ini tercatat dalam Immutable Audit Log.`,
            async () => {
              Modal.close();
              try {
                const resp = await this._authFetch(`/api/playbooks/${parseInt(id, 10)}`, { method: 'DELETE' });
                const res = await resp.json().catch(() => ({}));
                if (resp.ok && res.status === 'success') {
                  Notify.toast('✅ Dihapus', res.message || `Playbook #${id} telah dihapus`, 'ok');
                  this.load(false);
                } else {
                  Notify.toast('❌ Gagal Hapus', res.message || res.error || `HTTP ${resp.status}`, 'err', 3500);
                }
              } catch (err) {
                Notify.toast('❌ Error API', err.message, 'err', 3500);
              }
            }
          );
        },

  delete(id) {
          this.confirmDelete(id);
        }
    });
  }
})();
