/* modules/5_security_governance/failed-actions.js — Failed Actions DLQ & Runtime Policy Panels */
    // 6. Failed Actions / DLQ Management Engine
    Panels.failed_actions = {
      _page: 1,
      _limit: 50,
      _totalPages: 1,
      _cachedRows: {},
      _autoRefreshTimer: null,

      startAutoRefresh() {
        this.stopAutoRefresh();
        this.load(this._page);
        this._autoRefreshTimer = setInterval(() => {
          if (document.getElementById('p-failed_actions')?.classList.contains('active')) {
            this.load(this._page);
          }
        }, 5000);
      },

      stopAutoRefresh() {
        if (this._autoRefreshTimer) {
          clearInterval(this._autoRefreshTimer);
          this._autoRefreshTimer = null;
        }
      },

      async load(page = 1) {
        this._page = page;
        const tbody = document.getElementById('failed-actions-tbody');
        if (!tbody) return;

        const q = (document.getElementById('dlq-search-inp')?.value || '').trim();
        const status = (document.getElementById('dlq-status-select')?.value || '').trim();

        let url = `/api/hitl/failed_actions?page=${this._page}&limit=${this._limit}`;
        if (q) url += `&q=${encodeURIComponent(q)}`;
        if (status) url += `&status=${encodeURIComponent(status)}`;

        try {
          const res = await (window.Services.Data || DataService).fetch(url);
          let rows = [];
          let total = 0;

          if (Array.isArray(res)) {
            rows = res;
            total = res.length;
            this._totalPages = 1;
          } else if (res && res.data) {
            rows = res.data;
            total = res.total || rows.length;
            this._totalPages = res.total_pages || 1;
          }

          const paginationInfo = document.getElementById('dlq-pagination-info');
          const pageNumEl = document.getElementById('dlq-page-num');
          const prevBtn = document.getElementById('btn-dlq-prev');
          const nextBtn = document.getElementById('btn-dlq-next');

          if (paginationInfo) paginationInfo.innerText = `Showing ${rows.length} of ${total} entries (Total Pages: ${this._totalPages})`;
          if (pageNumEl) pageNumEl.innerText = `Page ${this._page} of ${this._totalPages}`;
          if (prevBtn) prevBtn.disabled = this._page <= 1;
          if (nextBtn) nextBtn.disabled = this._page >= this._totalPages;

          if (!rows || rows.length === 0) {
            tbody.innerHTML = '<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--txt3)">✓ Dead letter queue is empty.</td></tr>';
            return;
          }

          this._cachedRows = {};
          tbody.innerHTML = rows.map(row => {
            this._cachedRows[row.dlq_id] = row;
            const timeStr = new Date(row.last_attempt).toLocaleString();
            const attempts = row.retry_count || 0;
            const isPoison = row.is_poison || attempts >= 5;
            const poisonTag = isPoison ? `<span class="tag tag-red" style="font-size:9.5px;margin-left:4px" title="Poison Message: 5+ Failures"><i class="fa-solid fa-biohazard"></i> POISON</span>` : '';
            const statusClass = row.status === 'REPLAYED' || row.status === 'SUCCESS' ? 'tag-green' : (row.status === 'PROCESSING' ? 'tag-blue' : 'tag-red');

            // OTel Trace ID badge
            let traceHtml = '-';
            if (row.trace_id || row.correlation_id) {
              traceHtml = `<span style="color:var(--cyan);font-size:10px" title="Trace ID: ${row.trace_id}"><i class="fa-solid fa-network-wired"></i> TRC-${(row.trace_id || row.correlation_id).substring(0,8)}</span>`;
            }

            return `
              <tr>
                <td><b>#${row.dlq_id}</b></td>
                <td>
                  <div style="font-weight:600;color:var(--red)">${row.reason || 'Unhandled Exception'}</div>
                  ${row.error_code ? `<code style="font-size:9.5px;color:var(--txt3)">[${row.error_code}]</code>` : ''}
                </td>
                <td><b>${attempts}</b> ${poisonTag}</td>
                <td>${traceHtml}</td>
                <td><span class="tag ${statusClass}">${row.status || 'PENDING'}</span></td>
                <td><span style="font-size:10.5px;color:var(--txt2)">${row.replayed_by || '-'}</span></td>
                <td style="font-size:10.5px;white-space:nowrap">${timeStr}</td>
                <td>
                  <div style="display:flex;gap:4px">
                    <button class="btn btn-ghost btn-sm" onclick="Panels.failed_actions.viewPayload(${row.dlq_id})" style="padding:2px 6px;font-size:10px" title="View Payload"><i class="fa-solid fa-eye"></i></button>
                    <button class="btn btn-primary btn-sm" onclick="Panels.failed_actions.replay(${row.dlq_id}, ${isPoison})" style="padding:2px 8px;font-size:10px"><i class="fa-solid fa-play"></i> Replay</button>
                    <button class="btn btn-danger btn-sm" onclick="Panels.failed_actions.purge(${row.dlq_id})" style="padding:2px 6px;font-size:10px" title="Purge Item"><i class="fa-solid fa-trash"></i></button>
                  </div>
                </td>
              </tr>
            `;
          }).join('');
        } catch (e) {
          tbody.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--red2)">Failed to load DLQ events: ${e.message}</td></tr>`;
        }
      },

      viewPayload(id) {
        const item = this._cachedRows[id];
        if (!item) return;
        { const _el = document.getElementById('modal-dlq-id-title'); if (_el) _el.innerText = `#${item.dlq_id}`; }
        { const _el = document.getElementById('modal-dlq-reason'); if (_el) _el.innerText = item.reason || 'No error reason recorded'; }

        let prettyPayload = item.payload || '{}';
        try {
          prettyPayload = JSON.stringify(JSON.parse(item.payload), null, 2);
        } catch(e) {}
        { const _el = document.getElementById('modal-dlq-payload'); if (_el) _el.innerText = prettyPayload; }
        { const _el = document.getElementById('modal-dlq-trace'); if (_el) _el.innerText = item.trace_id || 'N/A'; }
        { const _el = document.getElementById('modal-dlq-corr'); if (_el) _el.innerText = item.correlation_id || 'N/A'; }

        const confirmBtn = document.getElementById('btn-modal-dlq-replay');
        if (confirmBtn) {
          confirmBtn.onclick = () => {
            document.getElementById('modal-dlq-payload-viewer').style.display = 'none';
            this.replay(id, item.is_poison || item.retry_count >= 5);
          };
        }

        document.getElementById('modal-dlq-payload-viewer').style.display = 'flex';
      },

      async replay(id, isPoison = false) {
        let forceParam = '';
        if (isPoison) {
          if (!confirm("⚠️ WARNING: Order is tagged as POISON_MESSAGE (5+ failures). Force replay anyway?")) return;
          forceParam = '?force=true';
        }
        Notify.toast('⚡ Replaying DLQ', `Replaying event #${id}...`, 'info', 2000);
        try {
          const res = await (window.Services.Data || DataService).fetch(`/api/hitl/replay/${id}${forceParam}`, { method: 'POST' });
          if (res && (res.status === 'success' || res.success)) {
            Notify.toast('✅ Replayed', `DLQ #${id} replayed successfully.`, 'ok', 3000);
            this.load(this._page);
          } else {
            Notify.toast('❌ Replay Blocked', res ? res.message : 'Failed', 'err', 3500);
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err', 3000);
        }
      },

      async purge(id) {
        if (!confirm(`Purge DLQ item #${id}? This cannot be undone.`)) return;
        Notify.toast('🗑️ Purging', `Purging DLQ item #${id}...`, 'warn', 2000);
        try {
          const res = await (window.Services.Data || DataService).fetch(`/api/hitl/purge/${id}`, { method: 'DELETE' });
          if (res && res.status === 'success') {
            Notify.toast('✅ Purged', `DLQ #${id} purged.`, 'ok', 3000);
            this.load(this._page);
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err', 3000);
        }
      },

      async replayAll() {
        if (!confirm("Execute chunked rate-limited replay for all pending DLQ items?")) return;
        Notify.toast('⚡ Batch Replay', 'Processing chunked rate-limited DLQ replay...', 'info', 3000);
        try {
          const res = await (window.Services.Data || DataService).fetch('/api/hitl/replay_all', { method: 'POST' });
          if (res && res.status === 'success') {
            Notify.toast('✅ Batch Completed', res.message || 'All items replayed', 'ok', 4000);
            this.load(1);
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err', 3000);
        }
      },

      nextPage() {
        if (this._page < this._totalPages) this.load(this._page + 1);
      },

      prevPage() {
        if (this._page > 1) this.load(this._page - 1);
      },

      async export(format = 'csv') {
        Notify.toast('📥 Exporting DLQ', `Generating ${format.toUpperCase()} DLQ audit log...`, 'info', 2500);
        try {
          const resp = await fetch(`/api/hitl/failed_actions/export?format=${format}`);
          if (!resp.ok) throw new Error("Export failed");
          const checksum = resp.headers.get("X-Audit-Checksum-SHA256") || "UNKNOWN";
          const blob = await resp.blob();
          const downloadUrl = window.URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = downloadUrl;
          a.download = `dlq_failed_actions_${Date.now()}.${format}`;
          document.body.appendChild(a);
          a.click();
          a.remove();
          Notify.toast('✅ Export Completed', `File downloaded. SHA256 Integrity: ${checksum.substring(0, 16)}...`, 'ok', 4000);
        } catch (e) {
          Notify.toast('❌ Export Error', e.message, 'err', 3000);
        }
      }
    };

      // 7. Recovery Mode Config
      Panels.recovery_mode_config = {
        async load() {
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/governance/recovery_mode');
            if (res && res.status === 'SUCCESS') {
              const sel = document.getElementById('recovery-mode-select');
              if (sel) sel.value = res.recovery_mode || 'Advisory';
              const disp = document.getElementById('current-recovery-mode-display');
              if (disp) disp.innerText = res.recovery_mode || 'Advisory';
              const cp = document.getElementById('consensus-pattern-select');
              if (cp) cp.value = res.consensus_pattern || 'WEIGHTED CONFIDENCE';
              const retry = document.getElementById('recovery-max-retries');
              if (retry) retry.value = res.max_retry_attempts || 3;
              const cd = document.getElementById('recovery-cooldown');
              if (cd) cd.value = res.cooldown_period_sec || 300;
            }
          } catch (e) {}
        },
        async save() {
          const mode = document.getElementById('recovery-mode-select').value;
          const cd = document.getElementById('recovery-cooldown')?.value || 300;
          const cp = document.getElementById('consensus-pattern-select')?.value || 'WEIGHTED CONFIDENCE';
          const retry = document.getElementById('recovery-max-retries')?.value || 3;
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/governance/recovery_mode', {
              method: 'POST',
              body: JSON.stringify({ recovery_mode: mode, consensus_pattern: cp, max_retry_attempts: parseInt(retry), cooldown_period_sec: parseInt(cd) })
            });
            if (res.status === 'SUCCESS') {
              Notify.toast('✓ Saved', 'Recovery Mode updated successfully.', 'info');
              this.load();
            } else {
              Notify.toast('❌ Error', 'Failed to save configuration.', 'err');
            }
          } catch (e) {
            Notify.toast('❌ Error', 'Network error while saving.', 'err');
          }
        }
      };

      // 8. Learning Gate Policy
      Panels.learning_gate_policy = {
        async load() {
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/governance/learning_gate_policy');
            if (res && (res.status === 'SUCCESS' || res.min_confidence !== undefined)) {
              const inp = document.getElementById('learning-gate-threshold-input');
              if (inp) inp.value = res.min_confidence ?? res.confidence_threshold ?? 0.75;
            }
          } catch (e) {
            console.error('Learning gate policy load error:', e);
          }
        },
        async save() {
          const inp = document.getElementById('learning-gate-threshold-input');
          const val = parseFloat(inp?.value || '0.75');
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/governance/learning_gate_policy', {
              method: 'POST',
              body: JSON.stringify({ min_confidence: val, confidence_threshold: val })
            });
            if (res && (res.status === 'SUCCESS' || res.status === 'success')) {
              Notify.toast('✓ Saved', 'Learning Gate threshold updated to ' + val, 'info');
              LogStreamer.add('OK', 'GOVERNANCE', 'Learning gate threshold updated to ' + val);
              this.load();
            } else {
              Notify.toast('❌ Error', 'Failed to save threshold', 'err');
            }
          } catch (e) {
            Notify.toast('❌ Error', 'Network error while updating threshold', 'err');
          }
        }
      };

      // Alias window.HITLPanels and window.Gov to window.Panels so legacy/template callers never fail
      window.HITLPanels = Panels;
      window.Gov = Panels.gov;
      setTimeout(() => { if (window.AiLiveFlow) AiLiveFlow.init(); }, 500);

      // Gap 7 / L1 UI: Adaptive Framerate Observer (Throttle to 10 FPS on tab blur)
      document.addEventListener('visibilitychange', () => {
        if (document.hidden) {
          window.__THROTTLE_FRAMERATE__ = 100; // 10 FPS delay (100ms) when hidden
        } else {
          window.__THROTTLE_FRAMERATE__ = 16;  // 60 FPS (16ms) when active
        }
      });


window.Modules["5_security_governance"]["security-policies"] = window.Panels;
