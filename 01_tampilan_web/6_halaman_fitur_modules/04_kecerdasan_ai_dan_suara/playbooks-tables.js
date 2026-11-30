/* modules/4_ai_lifecycle/playbooks-tables.js — Playbooks tables, preview & export */
(function () {
  'use strict';
  if (window.Panels && window.Panels.playbooks) {
    Object.assign(window.Panels.playbooks, {
  _renderExecTable(playbooks) {
          const tbody = document.getElementById('tbody-playbooks');
          if (!tbody) return;

          if (!playbooks || playbooks.length === 0) {
            tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:25px;color:var(--txt3)"><i class="fa-solid fa-folder-open" style="font-size:24px;margin-bottom:8px;display:block"></i>Belum ada Playbook sesuai filter</td></tr>';
            return;
          }

          tbody.innerHTML = playbooks.map(p => {
            const id = parseInt(p.playbook_id, 10) || 0;
            const succ = parseInt(p.success_count, 10) || 0;
            const fail = parseInt(p.fail_count, 10) || 0;
            const bayesianPct = Math.round(((succ + 1) / (succ + fail + 2)) * 100);
            const rawConf = Number(p.confidence_score || 0);
            const status = String(p.status || 'ACTIVE').toUpperCase();
            const statusCls = status === 'ACTIVE' ? 'tag-green' : status === 'DISABLED' ? 'tag-red' : 'tag-orange';
            const scriptLine = this._esc(String(p.script || '').replace(/\s+/g, ' ').trim());
            const lowerScript = String(p.script || '').toLowerCase();
            const guardrailHit = ['rm -rf', 'rm -fr', 'mkfs', 'dd if=', 'shutdown', 'reboot', 'killall', 'eval '].find(tok => lowerScript.includes(tok));
            const guardrailTag = guardrailHit
              ? ` <span class="tag tag-orange" style="font-size:9px" title="Mengandung token berisiko (${this._esc(guardrailHit)}); diblokir Threat Gate sampai script diperbaiki">⚠️ Guardrail</span>`
              : '';

            return `<tr style="border-bottom:1px solid rgba(255,255,255,0.05)">
              <td><b>#${id}</b></td>
              <td><div style="font-weight:600;color:var(--txt1)">${this._esc(p.name)}${guardrailTag}</div></td>
              <td>
                <div style="font-size:11px;color:var(--txt2);max-width:300px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="${this._esc(p.description || '')}">${this._esc(p.description || '-')}</div>
                <code style="font-size:10px;color:var(--cyan2);display:block;max-width:300px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;margin-top:2px" title="${scriptLine}">${scriptLine || '-'}</code>
              </td>
              <td style="text-align:center"><span class="tag tag-cyan">L${parseInt(p.target_layer, 10) || 1}</span></td>
              <td style="text-align:center">
                <div style="font-size:11px;font-weight:700;color:${bayesianPct >= 75 ? 'var(--green2)' : 'var(--orange2)'}">${bayesianPct}% Reliabilitas</div>
                <div style="font-size:9.5px;color:var(--txt3)" title="Stored decay score: ${rawConf.toFixed(2)}">${succ} ok · ${fail} fail</div>
              </td>
              <td style="text-align:center"><span class="tag ${statusCls}">${this._esc(status)}</span></td>
              <td style="text-align:right;white-space:nowrap">
                <button type="button" class="btn btn-ghost btn-xs" data-pb-action="preview" data-pb-id="${id}" title="Preview Script"><i class="fa-solid fa-eye"></i></button>
                <button type="button" class="btn btn-ghost btn-xs" data-pb-action="dryrun" data-pb-id="${id}" style="color:var(--cyan2)" title="Dry-Run Sandbox Check"><i class="fa-solid fa-flask"></i> Dry</button>
                <button type="button" class="btn btn-ghost btn-xs" data-pb-action="run" data-pb-id="${id}" style="color:var(--green2)" title="Dispatch Playbook (Rule #6)"><i class="fa-solid fa-bolt"></i> Run</button>
                <button type="button" class="btn btn-ghost btn-xs" data-pb-action="edit" data-pb-id="${id}" title="Edit Playbook"><i class="fa-solid fa-pen"></i></button>
                <button type="button" class="btn btn-ghost btn-xs" data-pb-action="delete" data-pb-id="${id}" style="color:var(--red)" title="Hapus Playbook"><i class="fa-solid fa-trash"></i></button>
              </td>
            </tr>`;
          }).join('');
        },

  _renderCatalogTable(rows) {
          const tbody = document.getElementById('tbody-playbooks-catalog');
          const infoEl = document.getElementById('pb-cat-page-info');
          const prevBtn = document.getElementById('pb-cat-prev-btn');
          const nextBtn = document.getElementById('pb-cat-next-btn');

          if (infoEl) {
            if (!rows || rows.length === 0) {
              infoEl.textContent = 'Menampilkan 0 katalog';
            } else {
              const start = this._catOffset + 1;
              const end = this._catOffset + rows.length;
              infoEl.textContent = `Menampilkan ${start}–${end} dari ${this._catTotal.toLocaleString('id-ID')} katalog`;
            }
          }
          if (prevBtn) prevBtn.disabled = this._catOffset <= 0;
          if (nextBtn) nextBtn.disabled = (this._catOffset + 50) >= this._catTotal;

          if (!tbody) return;
          if (!rows || rows.length === 0) {
            tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:25px;color:var(--txt3)">Tidak ada katalog playbook AI sesuai filter.</td></tr>';
            return;
          }

          tbody.innerHTML = rows.map(c => {
            const id = parseInt(c.id, 10) || 0;
            const status = String(c.status || 'ACTIVE').toUpperCase();
            const statusCls = status === 'ACTIVE' ? 'tag-green' : 'tag-orange';
            const clsTag = c.hitl_approved
              ? '<span class="tag tag-green">GOLDEN · HITL ✓</span>'
              : `<span class="tag tag-purple">${this._esc(c.classification || c.risk_level || 'DRAFT')}</span>`;

            return `<tr style="border-bottom:1px solid rgba(255,255,255,0.05)">
              <td><b>#${id}</b></td>
              <td><div style="font-weight:600;color:var(--txt1)">${this._esc(c.name)}</div><div style="font-size:9.5px;color:var(--txt3)">${this._esc(c.source_vector_id || '')}</div></td>
              <td>
                <div style="font-size:11px;color:var(--txt2);max-width:300px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="${this._esc(c.description || '')}">${this._esc(c.description || '-')}</div>
                <div style="font-size:9.5px;color:var(--cyan2)">${this._esc(c.category || 'General')}</div>
              </td>
              <td style="text-align:center"><span class="tag tag-cyan">L${parseInt(c.target_layer, 10) || 4}</span></td>
              <td style="text-align:center">${clsTag}</td>
              <td style="text-align:center"><span class="tag ${statusCls}">${this._esc(status)}</span></td>
              <td style="text-align:right;white-space:nowrap">
                <button type="button" class="btn btn-ghost btn-xs" data-cat-action="preview" data-cat-id="${id}" title="Lihat SOP & Script"><i class="fa-solid fa-eye"></i> Detail</button>
                <button type="button" class="btn btn-primary btn-xs" data-cat-action="promote" data-cat-id="${id}" title="Promosikan ke Executable Playbooks Studio"><i class="fa-solid fa-arrow-up-right-from-square" style="margin-right:3px"></i>Promote</button>
              </td>
            </tr>`;
          }).join('');
        },

  previewScript(id, source = 'exec') {
          const item = source === 'catalog'
            ? (this._catalogData || []).find(x => Number(x.id) === Number(id))
            : (this._data || []).find(x => Number(x.playbook_id) === Number(id));
          if (!item) return;

          const bodyHtml = `
            <div style="display:flex;flex-direction:column;gap:10px;font-size:12px">
              <div style="color:var(--txt2)">${this._esc(item.description || 'Tidak ada deskripsi')}</div>
              <div>
                <div style="font-size:11px;font-weight:600;color:var(--cyan2);margin-bottom:4px">Script / Instruksi Remediasi:</div>
                <pre style="background:#090d16;border:1px solid var(--bd);border-radius:6px;padding:10px;font-size:11px;color:#a7f3d0;max-height:260px;overflow:auto;white-space:pre-wrap;margin:0">${this._esc(item.script || item.steps || '-')}</pre>
              </div>
            </div>
          `;
          Modal.show(`Preview Playbook #${parseInt(id, 10)} — ${this._esc(item.name)}`, bodyHtml, [
            { label: 'Tutup', cls: 'btn-ghost', fn: () => Modal.close() }
          ], '📖');
        },

  async promoteCatalog(catId) {
          Modal.confirm(
            `Promosikan Katalog #${parseInt(catId, 10)}`,
            `Salin playbook katalog #${parseInt(catId, 10)} menjadi Executable Playbook aktif di Playbook Studio?`,
            async () => {
              Modal.close();
              try {
                const resp = await this._authFetch(`/api/playbooks/promote/${parseInt(catId, 10)}`, { method: 'POST' });
                const res = await resp.json().catch(() => ({}));
                if (resp.ok && res.status === 'success') {
                  Notify.toast('✅ Promoted', res.message || 'Playbook berhasil dipromosikan', 'ok');
                  this.switchTab('exec');
                } else {
                  Notify.toast('❌ Gagal Promote', res.message || res.error || `HTTP ${resp.status}`, 'err');
                }
              } catch (err) {
                Notify.toast('❌ Error', err.message, 'err');
              }
            }
          );
        },

  async export(format) {
          const fmt = format === 'json' ? 'json' : 'csv';
          const qs = this._getFilterQueryString(false);
          const source = this._activeTab === 'catalog' ? 'catalog' : 'exec';
          Notify.toast('📥 Exporting', `Mengunduh Playbooks (${fmt.toUpperCase()})...`, 'info', 2000);
          try {
            const resp = await this._authFetch(`/api/playbooks/export?format=${fmt}&source=${source}${qs ? '&' + qs : ''}`);
            if (!resp.ok) {
              const errJson = await resp.json().catch(() => ({}));
              throw new Error(errJson.message || errJson.error || `HTTP ${resp.status}`);
            }
            const checksum = resp.headers.get('X-Audit-Checksum-SHA256') || 'UNKNOWN';
            const blob = await resp.blob();
            const url = window.URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `playbooks_${source}_${Date.now()}.${fmt}`;
            document.body.appendChild(a);
            a.click();
            a.remove();
            setTimeout(() => window.URL.revokeObjectURL(url), 1500);
            Notify.toast('✅ Export Selesai', `SHA256: ${checksum.substring(0, 16)}...`, 'ok', 3500);
          } catch (e) {
            Notify.toast('❌ Export Gagal', e.message, 'err', 3500);
          }
        }
    });
  }
})();
