/* modules/4_ai_lifecycle/ai-decision-logs-render.js — Decision logs table & CSV export */
(function () {
  'use strict';
  if (window.Panels && window.Panels.ai_decision_logs) {
    Object.assign(window.Panels.ai_decision_logs, {
  async load(showSpinner = true) {
          this.init();
          const tbody = document.getElementById('ai-decision-logs-tbody');
          if (!tbody) return;

          if (showSpinner && this._cachedLogs.length === 0) {
            tbody.innerHTML = '<tr><td colspan="10" style="text-align:center;padding:20px;color:var(--txt2)"><div style="display:flex;align-items:center;justify-content:center;gap:8px"><div style="width:14px;height:14px;border:2px solid var(--blue);border-top-color:transparent;border-radius:50%;animation:spin .6s linear infinite"></div> Memuat Decision Logs...</div></td></tr>';
          }

          const qs = this._getFilterQueryString(true);
          const limit = parseInt(document.getElementById('dl-limit-select')?.value || '50', 10) || 50;

          try {
            const [logsResp] = await Promise.all([
              this._authFetch(`/api/ai_decision_logs?${qs}`),
              this.loadStats(qs)
            ]);
            if (!logsResp.ok) {
              throw new Error(`HTTP ${logsResp.status}`);
            }
            const hasTotalHeader = logsResp.headers.has('X-Total-Count');
            const totalHeader = parseInt(logsResp.headers.get('X-Total-Count') || '0', 10);
            const raw = await logsResp.json();
            const logs = Array.isArray(raw) ? raw : (raw && Array.isArray(raw.data) ? raw.data : []);
            this._totalCount = hasTotalHeader && Number.isFinite(totalHeader) ? totalHeader : logs.length;

            if (logs.length === 0 && this._offset > 0 && this._totalCount > 0) {
              this._offset = 0;
              return this.load(showSpinner);
            }
            this._cachedLogs = logs;

            this._updatePaginationUI(logs.length, limit);

            if (logs.length === 0) {
              tbody.innerHTML = '<tr><td colspan="10" style="text-align:center;padding:25px;color:var(--txt2)"><i class="fa-solid fa-folder-open" style="font-size:24px;margin-bottom:8px;display:block;color:var(--txt3)"></i>Tidak ada Decision Log sesuai filter.</td></tr>';
              return;
            }

            tbody.innerHTML = logs.map(l => {
              const id = parseInt(l.id, 10) || 0;
              const conf = this._normConf(l.confidence_score);
              const ts = l.timestamp ? new Date(l.timestamp).toLocaleString('id-ID') : '—';
              const confColor = conf >= 80 ? 'var(--green2)' : conf >= 50 ? 'var(--orange2)' : 'var(--red2)';
              const modelDisplay = this._esc((l.ai_models_used || 'consensus-engine').replace(/,/g, ' · '));

              const parentSpanVal = String(l.parent_span || '').trim();
              let parentSpanHTML = '<span class="badge bd-bl" style="font-size:9.5px">Root Trace</span>';
              if (parentSpanVal === 'ai-supervisor') {
                parentSpanHTML = '<span class="badge bd-pu" style="font-size:9.5px">ai-supervisor</span>';
              } else if (parentSpanVal === 'ai-panel-ui') {
                parentSpanHTML = '<span class="badge bd-or" style="font-size:9.5px">ai-panel-ui</span>';
              } else if (parentSpanVal === 'UNKNOWN_OFFLINE') {
                parentSpanHTML = '<span class="badge bd-or" style="font-size:9.5px">Root (Offline)</span>';
              } else if (parentSpanVal && parentSpanVal !== 'NONE' && parentSpanVal !== '—') {
                parentSpanHTML = `<code style="font-size:9.5px;color:var(--cyan2)">${this._esc(parentSpanVal.substring(0, 14))}</code>`;
              }

              const firstHypoRaw = String(l.first_hypothesis || '').trim();
              const firstHypoShort = this._esc(this._shortLabel(firstHypoRaw, '—'));
              const finalDecRaw = String(l.final_decision || '').trim();
              const finalDecShort = this._esc(this._shortLabel(finalDecRaw, '—'));

              const incLabel = `INC-${parseInt(l.incident_id, 10) || 'SYS'}`;
              const deviceTag = l.device_name ? `<div style="font-size:9.5px;color:var(--txt3);margin-top:2px">${this._esc(l.device_name)}</div>` : '';

              const traceFull = String(l.trace_id || '');
              const traceShort = traceFull ? `${this._esc(traceFull.substring(0, 14))}${traceFull.length > 14 ? '...' : ''}` : '—';
              const spanShort = this._esc(String(l.span_id || '—').substring(0, 8));

              const fallbackBadge = l.is_fallback ? ' <span class="badge bd-or" style="font-size:9px">Fallback</span>' : '';

              return `<tr style="cursor:pointer" data-log-id="${id}" title="Klik untuk melihat detail & audit trail AI #${id}">
                <td><b>#${id}</b></td>
                <td><span class="badge bd-bl">${this._esc(incLabel)}</span>${deviceTag}</td>
                <td>
                  <span style="font-size:10.5px;font-weight:600">${this._esc(ts)}</span><br>
                  <code style="font-size:9.5px;color:var(--purple2)" title="${this._esc(traceFull)}">${traceShort}</code> / <code style="font-size:9.5px;color:var(--cyan2)">${spanShort}</code>
                </td>
                <td>${parentSpanHTML}</td>
                <td style="font-size:11px;max-width:170px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--txt1)" title="${this._esc(this._stripMarkdown(firstHypoRaw))}">${firstHypoShort}</td>
                <td style="font-size:11px;max-width:180px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:700;color:var(--green2)" title="${this._esc(this._stripMarkdown(finalDecRaw))}">${finalDecShort}${fallbackBadge}</td>
                <td><b style="color:${confColor}">${conf}%</b></td>
                <td><span class="badge bd-pu" style="font-size:9.5px;max-width:150px;overflow:hidden;text-overflow:ellipsis;display:inline-block;vertical-align:middle" title="${modelDisplay}">${modelDisplay}</span></td>
                <td><span style="font-family:monospace;font-size:10.5px;color:var(--cyan)">${parseInt(l.decision_time_ms, 10) || 0} ms</span></td>
                <td><button type="button" class="btn btn-primary btn-xs" style="padding:2px 8px;font-size:10px" data-log-detail="${id}"><i class="fa-solid fa-brain" style="margin-right:3px"></i> Detail</button></td>
              </tr>`;
            }).join('');
          } catch (err) {
            tbody.innerHTML = `<tr><td colspan="10" style="text-align:center;padding:20px;color:var(--red)"><i class="fa-solid fa-circle-xmark" style="margin-right:6px"></i>Gagal memuat log: ${this._esc(err.message)}</td></tr>`;
          }
        },

  _updatePaginationUI(pageRows, limit) {
          const pageInfo = document.getElementById('dl-page-info');
          const prevBtn = document.getElementById('dl-prev-btn');
          const nextBtn = document.getElementById('dl-next-btn');
          if (pageInfo) {
            if (pageRows === 0) {
              pageInfo.textContent = 'Menampilkan 0 entri';
            } else {
              const start = this._offset + 1;
              const end = this._offset + pageRows;
              pageInfo.textContent = `Menampilkan ${start}–${end} dari ${this._totalCount.toLocaleString('id-ID')} entri`;
            }
          }
          if (prevBtn) prevBtn.disabled = this._offset <= 0;
          if (nextBtn) nextBtn.disabled = (this._offset + limit) >= this._totalCount;
        },

  async export(format) {
          const fmt = format === 'json' ? 'json' : 'csv';
          const qs = this._getFilterQueryString(false);
          Notify.toast('📥 Exporting', `Mengunduh AI Decision Logs (${fmt.toUpperCase()})...`, 'info', 2000);
          try {
            const resp = await this._authFetch(`/api/ai_decision_logs/export?format=${fmt}&${qs}`);
            if (!resp.ok) {
              const errJson = await resp.json().catch(() => ({}));
              throw new Error(errJson.error || `HTTP ${resp.status}`);
            }
            const checksum = resp.headers.get('X-Audit-Checksum-SHA256') || 'UNKNOWN';
            const blob = await resp.blob();
            const url = window.URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = `ai_decision_logs_${Date.now()}.${fmt}`;
            document.body.appendChild(a);
            a.click();
            a.remove();
            setTimeout(() => window.URL.revokeObjectURL(url), 1500);
            Notify.toast('✅ Export Selesai', `File berhasil diunduh. SHA256: ${checksum.substring(0, 16)}...`, 'ok', 3500);
          } catch (e) {
            Notify.toast('❌ Export Gagal', e.message, 'err', 3500);
          }
        }
    });
  }
})();
