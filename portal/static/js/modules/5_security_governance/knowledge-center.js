/* modules/5_security_governance/knowledge-center.js
 * Atomic Design — 3. Modules Layer (5_security_governance / knowledge-center)
 * Contract: Consumes window.UI.{Atoms,Molecules,Organisms} & window.Services.{Data,WS,ApiInterceptor,JarvisAutoMic,JarvisDuplex}
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
          Panels.knowledge_center = {
            _filter: 'ALL',
            _esc(v) {
              return String(v === undefined || v === null ? '' : v)
                .replace(/&/g, '&amp;')
                .replace(/</g, '&lt;')
                .replace(/>/g, '&gt;')
                .replace(/"/g, '&quot;')
                .replace(/'/g, '&#39;');
            },
            _data() {
              return window.Services.Data || (typeof DataService !== 'undefined' ? DataService : null);
            },
            _notify() {
              return (window.UI && window.UI.Molecules && window.UI.Molecules.Notify) ||
                     (window.UI && window.UI.Atoms && window.UI.Atoms.Notify) ||
                     (typeof Notify !== 'undefined' ? Notify : null);
            },
            async _request(url, opts) {
              const svc = this._data();
              if (!svc) {
                return { ok: false, status: 0, data: null, message: 'DataService tidak tersedia' };
              }
              if (typeof svc.fetchWithStatus === 'function') {
                return await svc.fetchWithStatus(url, opts);
              }
              const data = await svc.fetch(url, opts);
              return {
                ok: Boolean(data),
                status: data ? 200 : 500,
                data,
                message: data ? '' : 'Tidak ada respons dari server'
              };
            },
            setFilter(f) {
              this._filter = String(f || 'ALL').toUpperCase();
              document.querySelectorAll('#kc-filter-pills [data-kc-filter]').forEach(el => {
                if (el.getAttribute('data-kc-filter') === this._filter) {
                  el.style.outline = '2px solid var(--cyan)';
                } else {
                  el.style.outline = 'none';
                }
              });
              this.search();
            },
            async load() {
              await Promise.all([
                this.loadStats(),
                this.loadActiveSOPs(),
                this.search()
              ]);
            },
            async loadStats() {
              try {
                const resp = await this._request('/api/knowledge/rag/status');
                if (resp.ok && resp.data) {
                  const d = resp.data;
                  setEl('kc-vec-count', d.sources_label || `${d.active_sources || 0} / ${d.total_sources || 14}`);
                  setEl('kc-chunk-count', Number(d.total_chunks || d.total_vectors || 0).toLocaleString());
                  setEl('kc-similarity', d.avg_similarity_pct || '—');
                  setEl('kc-freshness', d.sync_engine ? `${d.sync_engine} (${d.last_sync || 'live'})` : 'Federated RAG Active');
                  if (d.total_sops !== undefined) {
                    setEl('kc-sop-total', `${d.active_sops !== undefined ? d.active_sops : d.total_sops} Aktif / ${d.total_sops} Total`);
                  }
                  const grid = document.getElementById('kc-sources-grid');
                  if (grid && Array.isArray(d.sources) && d.sources.length > 0) {
                    grid.innerHTML = d.sources.map(src => {
                      const active = Number(src.count || 0) > 0;
                      const stColor = active ? 'var(--green)' : 'var(--txt3)';
                      return `
                        <div style="background:rgba(255,255,255,0.05); padding:8px 12px; border-radius:6px; display:flex; justify-content:space-between; align-items:center; gap:6px;">
                          <span><i class="fa-solid ${this._esc(src.icon || 'fa-database')}" style="color:${this._esc(src.color || 'var(--cyan)')}; margin-right:4px"></i> <b>${this._esc(src.name)}:</b></span>
                          <span style="color:${stColor}; font-weight:600; font-size:0.75rem">${this._esc(src.status)}</span>
                        </div>
                      `;
                    }).join('');
                  }
                }
              } catch (e) {
                console.error('Failed to load Knowledge Center status:', e);
              }
            },
            async loadActiveSOPs() {
              const el = document.getElementById('kc-active-sop-list');
              if (!el) return;
              try {
                const resp = await this._request('/api/governance/sops');
                if (!resp.ok || !resp.data) {
                  throw new Error(resp.message || ('HTTP ' + resp.status));
                }
                const res = resp.data;
                const activeList = Array.isArray(res) ? res : (res && Array.isArray(res.active) ? res.active : []);
                const draftList = (res && Array.isArray(res.drafts)) ? res.drafts : [];
                const sops = [...activeList, ...draftList];
                const sopBadge = document.getElementById('kc-sop-total');
                if (sopBadge && (!sopBadge.textContent || sopBadge.textContent === '—')) {
                  sopBadge.textContent = `${activeList.length} Aktif / ${sops.length} Total`;
                }
                if (sops.length > 0) {
                  el.innerHTML = sops.map(s => {
                    const name = s.name || s.title || ('SOP ' + (s.sop_id || s.id || ''));
                    const desc = s.description || s.desc || 'SOP pemulihan terverifikasi';
                    const status = String(s.status || 'ACTIVE').toUpperCase();
                    const tagCls = status === 'ACTIVE' ? 'tag-green' : 'tag-orange';
                    const safeNameArg = this._esc(String(name).replace(/\\/g, '\\\\').replace(/'/g, "\\'"));
                    return `
                      <div style="background:rgba(255,255,255,0.03); border:1px solid var(--bd); border-radius:6px; padding:10px 12px; margin-bottom:8px; display:flex; justify-content:space-between; align-items:center; gap:8px;">
                        <div style="min-width:0; flex:1;">
                          <div style="font-weight:600; color:var(--txt); font-size:12px"><i class="fa-solid fa-file-invoice" style="color:var(--orange); margin-right:6px"></i>${this._esc(name)}</div>
                          <div style="font-size:10.5px; color:var(--txt2); margin-top:2px; word-break:break-word">${this._esc(desc)}</div>
                        </div>
                        <div style="display:flex; align-items:center; gap:6px; flex-shrink:0;">
                          <span class="tag ${tagCls}">${this._esc(status)}</span>
                          <button class="btn btn-primary btn-xs" onclick="Panels.knowledge_center.executeSOP('${safeNameArg}')" title="Jalankan SOP (Rule #6 Compliant)"><i class="fa-solid fa-play"></i></button>
                        </div>
                      </div>
                    `;
                  }).join('');
                } else {
                  el.innerHTML = '<div style="text-align:center; padding:20px; color:var(--txt3)">Belum ada SOP terdaftar.</div>';
                }
              } catch (e) {
                el.innerHTML = `<div style="text-align:center; padding:20px; color:var(--red)">Gagal memuat SOP: ${this._esc(e.message)}</div>`;
              }
            },
            async search() {
              const inp = document.getElementById('kc-search-input');
              const query = inp ? inp.value.trim() : '';
              const el = document.getElementById('kc-search-results');
              const countEl = document.getElementById('kc-search-count');
              if (!el) return;

              el.innerHTML = '<div style="text-align:center; padding:20px; color:var(--txt2)"><i class="fa-solid fa-spinner fa-spin"></i> Mencari SOP, RCA Vector &amp; Playbook...</div>';
              try {
                const url = `/api/knowledge/rag/search?q=${encodeURIComponent(query)}&category=${encodeURIComponent(this._filter || 'ALL')}`;
                const resp = await this._request(url);
                if (!resp.ok || !resp.data) {
                  throw new Error(resp.message || ('HTTP ' + resp.status));
                }
                const results = Array.isArray(resp.data.results) ? resp.data.results : [];
                if (countEl) countEl.textContent = `${results.length} Ditemukan`;

                if (results.length > 0) {
                  const catBadge = { SOP: 'tag-green', RCA: 'tag-purple', PLAYBOOK: 'tag-orange' };
                  el.innerHTML = results.map(m => {
                    const title = m.title || m.id || 'Knowledge Item';
                    const cat = String(m.category || 'SOP').toUpperCase();
                    const matchPct = Number(m.match_pct || 95).toFixed(1);
                    const safeExecArg = this._esc(String(m.remediation || title).replace(/\\/g, '\\\\').replace(/'/g, "\\'"));
                    return `
                      <div style="background:rgba(6,182,212,0.06); border:1px solid rgba(6,182,212,0.2); border-radius:6px; padding:12px; margin-bottom:10px">
                        <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:4px; gap:8px; flex-wrap:wrap;">
                          <div style="display:flex; align-items:center; gap:6px;">
                            <span class="tag ${catBadge[cat] || 'tag-blue'}">${this._esc(cat)}</span>
                            <span style="font-weight:700; color:var(--cyan); font-size:12.5px">${this._esc(title)}</span>
                          </div>
                          <span class="tag tag-green">Match: ${this._esc(matchPct)}%</span>
                        </div>
                        <div style="font-size:10.5px; color:var(--txt3); margin-bottom:4px">Source: <code>${this._esc(m.source || 'knowledge_vectors')}</code> · Layer L${this._esc(m.layer || 7)} · Status: <b>${this._esc(m.status || 'ACTIVE')}</b></div>
                        <div style="font-size:11px; color:var(--txt2); margin-bottom:8px; word-break:break-word">${this._esc(m.description || '')}</div>
                        ${m.executable ? `
                          <div style="display:flex; gap:6px; justify-content:flex-end">
                            <button class="btn btn-primary btn-xs" onclick="Panels.knowledge_center.executeSOP('${safeExecArg}')"><i class="fa-solid fa-play" style="margin-right:4px"></i>Jalankan SOP</button>
                          </div>
                        ` : ''}
                      </div>
                    `;
                  }).join('');
                } else {
                  el.innerHTML = `
                    <div style="background:rgba(255,255,255,0.02); border:1px dashed var(--bd2); border-radius:6px; padding:20px; text-align:center">
                      <div style="color:var(--orange); font-weight:600; font-size:12px">Tidak ada dokumen ditemukan untuk kata kunci "${this._esc(query)}" pada kategori ${this._esc(this._filter)}.</div>
                      <div style="font-size:11px; color:var(--txt3); margin-top:4px">Coba ubah filter kategori ke <b>Semua (All)</b> atau klik <b>Reindex RAG Vectors</b> untuk menyinkronkan ulang indeks pengetahuan.</div>
                    </div>
                  `;
                }
              } catch (e) {
                el.innerHTML = `<div style="text-align:center; padding:20px; color:var(--red)">Error saat mencari SOP: ${this._esc(e.message)}</div>`;
              }
            },
            async executeSOP(sopName) {
              const n = this._notify();
              if (!sopName) return;
              try {
                if (n && n.toast) n.toast('🚀 Mengirim SOP', `Menjalankan '${this._esc(sopName)}' (Rule #6 Gate)...`, 'info', 2500);
                const resp = await this._request('/api/governance/sops/execute', {
                  method: 'POST',
                  body: JSON.stringify({ name: sopName, target: 'FLEET-DEFAULT' })
                });
                const res = resp.data;
                if (!resp.ok || !res || !res.success) {
                  throw new Error((res && (res.error || res.message)) || resp.message || 'Gagal menjalankan SOP');
                }
                if (n && n.toast) n.toast('🛡️ SOP Dispatched (Rule #6)', this._esc(res.message), 'ok', 4500);
              } catch (e) {
                if (n && n.toast) n.toast('❌ Eksekusi SOP Gagal', this._esc(e.message || 'Error'), 'crit', 4000);
              }
            },
            async reindex() {
              const n = this._notify();
              try {
                if (n && n.toast) n.toast('🔄 RAG Reindex', 'Memicu re-indexing vektor PostgreSQL knowledge_vectors & Golden SOP...', 'info', 2500);
                const resp = await this._request('/api/v1/enterprise/rag/reindex', { method: 'POST', body: JSON.stringify({}) });
                const res = resp.data;
                if (!resp.ok || !res || res.status !== 'success') {
                  throw new Error((res && (res.message || res.error)) || resp.message || 'Gagal melakukan re-indexing RAG');
                }
                if (n && n.toast) n.toast('✅ Reindex Selesai', this._esc(res.message || 'Seluruh vektor RAG telah diperbarui.'), 'ok', 4000);
                await this.load();
              } catch (e) {
                if (n && n.toast) n.toast('❌ Reindex Gagal', this._esc(e.message || 'Error'), 'crit', 4000);
              }
            },
            async triggerN8nSync() {
              const n = this._notify();
              try {
                if (n && n.toast) n.toast('🔄 14-Source Sync', 'Menyinkronkan 14 Enterprise Knowledge Sources ke RAG Vector Store...', 'info', 2500);
                const resp = await this._request('/api/knowledge/obsidian/sync', {
                  method: 'POST',
                  body: JSON.stringify({ action: 'SYNC_ALL_14_SOURCES' })
                });
                const res = resp.data;
                if (!resp.ok || !res || res.status !== 'success') {
                  throw new Error((res && (res.message || res.error)) || resp.message || 'Gagal menyinkronkan 14 sumber pengetahuan');
                }
                if (n && n.toast) n.toast('✅ 14-Source Sync Selesai', this._esc(res.message), 'ok', 4000);
                await this.load();
              } catch (e) {
                if (n && n.toast) n.toast('❌ Sync Gagal', this._esc(e.message || 'Error'), 'crit', 4000);
              }
            }
          };

window.Modules["5_security_governance"]["knowledge-center"] = window.Panels;
