/* modules/5_security_governance/approval-queue.js — HITL Approval Queue & SLA Ticker */
    // 3. Approval Queue (HITL Gate)
    Panels.approval_queue = {
      _currentRejectId: null,
      _currentRejectVersion: 1,
      _isBulkReject: false,
      _tickerInterval: null,

      startSLATicker() {
        if (this._tickerInterval) clearInterval(this._tickerInterval);
        this._tickerInterval = setInterval(() => {
          this.updateSLATimerBadges();
        }, 1000);
      },

      updateSLATimerBadges() {
        const now = Date.now();
        document.querySelectorAll('.sla-countdown-badge').forEach(el => {
          const createdMs = parseInt(el.getAttribute('data-created') || now);
          const slaLimit = createdMs + (15 * 60 * 1000);
          const remainingMs = Math.max(0, slaLimit - now);
          const remMin = Math.floor(remainingMs / 60000);
          const remSec = Math.floor((remainingMs % 60000) / 1000);
          if (remainingMs > 0) {
            el.className = 'badge bd-or sla-countdown-badge';
            el.innerHTML = `<i class="fa-solid fa-clock"></i> SLA: ${remMin}m ${remSec < 10 ? '0' + remSec : remSec}s left`;
          } else {
            el.className = 'badge bd-rd sla-countdown-badge';
            el.innerHTML = `<i class="fa-solid fa-triangle-exclamation"></i> SLA BREACHED`;
          }
        });
      },

      toggleSelectAll(el) {
        document.querySelectorAll('.chk-approval-item').forEach(c => c.checked = el.checked);
      },

      openRejectModal(id, version, isBulk=false) {
        this._currentRejectId = id;
        this._currentRejectVersion = version || 1;
        this._isBulkReject = isBulk;
        const modal = document.getElementById('modal-rejection-reason');
        if (modal) modal.style.display = 'flex';
      },

      async submitRejectionModal() {
        const category = document.getElementById('reject-category-select').value;
        const notes = document.getElementById('reject-notes-text').value.trim();
        const modal = document.getElementById('modal-rejection-reason');
        if (modal) modal.style.display = 'none';

        if (this._isBulkReject) {
          const selected = Array.from(document.querySelectorAll('.chk-approval-item:checked'));
          if (selected.length === 0) {
            Notify.toast('⚠️ Caution', 'Tidak ada item antrean yang dipilih.', 'warn', 2500);
            return;
          }
          Notify.toast('⚠️ Processing Bulk Rejection', `Menolak ${selected.length} item rekomendasi AI...`, 'warn', 3000);
          for (let item of selected) {
            const id = parseInt(item.value);
            const ver = parseInt(item.getAttribute('data-version') || 1);
            try {
              await (window.Services.Data || DataService).fetch('/api/hitl/reject', {
                method: 'POST',
                body: JSON.stringify({
                  id: id,
                  version: ver,
                  why_rejected: `Categorized: ${category} | Notes: ${notes || 'Bulk Operator Rejection'}`,
                  evidence_missing: category,
                  alternative_chosen: 'Manual operator triage & Change Management Control'
                })
              });
            } catch(e) {}
          }
          Notify.toast('✅ Bulk Rejection Complete', 'Seluruh item terpilih berhasil ditolak.', 'ok', 3000);
          this.load();
          updateGlobalBadges();
          return;
        }

        if (!this._currentRejectId) return;
        Notify.toast('⚠️ Rejecting', 'Mengirimkan penolakan terstruktur ke pipeline AI...', 'warn', 2000);
        try {
          const res = await (window.Services.Data || DataService).fetch('/api/hitl/reject', {
            method: 'POST',
            body: JSON.stringify({
              id: this._currentRejectId,
              version: this._currentRejectVersion,
              why_rejected: `Kategori: ${category} | Catatan: ${notes || 'Penolakan manual operator'}`,
              evidence_missing: category,
              alternative_chosen: 'Manual operator triage & ITIL Change Control'
            })
          });
          if (res && res.status === 'success') {
            Notify.toast('✅ Rejected', 'Rekomendasi AI ditolak dan dicatat di audit trail.', 'ok', 3000);
            this.load();
            updateGlobalBadges();
          } else {
            Notify.toast('❌ Failed', res ? res.message : 'Gagal menolak', 'err', 3500);
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err', 3000);
        }
      },

      async bulkApprove() {
        const selected = Array.from(document.querySelectorAll('.chk-approval-item:checked'));
        if (selected.length === 0) {
          Notify.toast('⚠️ Caution', 'Pilih minimal satu item untuk Bulk Approval.', 'warn', 2500);
          return;
        }
        Notify.toast('⚡ Processing Bulk Approval', `Mengeksekusi persetujuan ${selected.length} item...`, 'info', 3000);
        let successCount = 0;
        for (let item of selected) {
          const id = parseInt(item.value);
          const ver = parseInt(item.getAttribute('data-version') || 1);
          try {
            const res = await (window.Services.Data || DataService).fetch('/api/hitl/approve', {
              method: 'POST',
              body: JSON.stringify({ id: id, version: ver })
            });
            if (res && res.status === 'success') successCount++;
          } catch(e) {}
        }
        Notify.toast('✅ Bulk Approval Selesai', `${successCount} dari ${selected.length} instruksi berhasil disetujui.`, 'ok', 3000);
        this.load();
        updateGlobalBadges();
      },

      async load() {
        const tbody = document.getElementById('approval-queue-tbody');
        const outboxTbody = document.getElementById('approval-outbox-tbody');
        if (!tbody) return;
        try {
          const data = await (window.Services.Data || DataService).fetch('/api/approval_queue');
          if (!data || data.length === 0) {
            tbody.innerHTML = '<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--txt3)">✓ No pending approvals in queue. (Zero-Risk HITL Enforcement)</td></tr>';
          } else {
            const now = Date.now();
            tbody.innerHTML = data.map(row => {
              const createdTime = new Date(row.created_at).getTime();
              const timeStr = new Date(row.created_at).toLocaleTimeString();
              const slaLimit = createdTime + (15 * 60 * 1000); // 15 Mins SLA
              const remainingMs = Math.max(0, slaLimit - now);
              const remMin = Math.floor(remainingMs / 60000);
              const remSec = Math.floor((remainingMs % 60000) / 1000);
              const slaBadge = remainingMs > 0 
                ? `<span class="badge bd-or sla-countdown-badge" data-created="${createdTime}" style="font-size:10px; font-weight:700;"><i class="fa-solid fa-clock"></i> SLA: ${remMin}m ${remSec < 10 ? '0' + remSec : remSec}s left</span>`
                : `<span class="badge bd-rd sla-countdown-badge" data-created="${createdTime}" style="font-size:10px; font-weight:700;"><i class="fa-solid fa-triangle-exclamation"></i> SLA BREACHED</span>`;

              const riskClass = row.risk_level === 'CRITICAL' || row.risk_level === 'HIGH' ? 'tag-red' : 'tag-orange';
              let actionHtml = `<code style="color:var(--cyan2)">${row.action_name}</code>`;
              let pkg = null;
              try {
                if (row.action_name && (row.action_name.startsWith('{') || row.action_name.startsWith('['))) {
                  pkg = JSON.parse(row.action_name);
                  if (pkg && pkg.recommended_action) {
                    const recAction = Array.isArray(pkg.recommended_action) ? pkg.recommended_action[0] : pkg.recommended_action;
                    actionHtml = `
                  <div style="background:var(--bg1);padding:10px;border-radius:6px;border:1px solid var(--bd);margin:4px 0">
                    <div style="font-size:12px;font-weight:700;color:var(--cyan2);margin-bottom:6px"><i class="fa-solid fa-bolt"></i> ${recAction.action || 'Unknown Action'}</div>
                    <div style="font-size:11px;color:var(--txt2);margin-bottom:6px">${pkg.summary || ''}</div>
                    
                    <div style="display:flex;gap:10px;margin-bottom:6px">
                      <div style="flex:1"><span style="color:var(--txt3);font-size:10px">Risk:</span> <span class="tag ${pkg.risk_assessment?.overall === 'HIGH' || pkg.risk_assessment?.overall === 'CRITICAL' ? 'tag-red' : 'tag-orange'}">${pkg.risk_assessment?.overall || row.risk_level}</span></div>
                      <div style="flex:1"><span style="color:var(--txt3);font-size:10px">Confidence:</span> <b style="color:var(--green)">${pkg.confidence || 0}%</b></div>
                      <div style="flex:1"><span style="color:var(--txt3);font-size:10px">OSI Layer:</span> <b>${pkg.osi_layer || '-'}</b></div>
                    </div>
                    
                    <details style="font-size:11px;cursor:pointer;background:rgba(255,255,255,0.02);padding:6px;border-radius:4px;border:1px solid rgba(255,255,255,0.05)">
                      <summary style="color:var(--purple2);font-weight:600">Decision Package Details</summary>
                      <div style="margin-top:8px;display:flex;flex-direction:column;gap:8px">
                        <div><b style="color:var(--txt1)">Root Cause:</b> ${pkg.root_cause || '-'}</div>
                        <div><b style="color:var(--txt1)">Reason:</b> ${recAction.reason || '-'}</div>
                        <div>
                          <b style="color:var(--txt1)">Critical Evidence:</b>
                          <ul style="margin:2px 0;padding-left:16px;color:var(--txt2)">
                            ${(pkg.critical_evidence || []).map(e => `<li>${e.description} (${e.confidence}%)</li>`).join('')}
                          </ul>
                        </div>
                        <div><b style="color:var(--txt1)">Rollback Plan:</b> ${Array.isArray(pkg.rollback_plan) ? pkg.rollback_plan.join(', ') : pkg.rollback_plan}</div>
                      </div>
                    </details>
                  </div>
                `;
                  }
                }
              } catch (e) { }

              return `
            <tr id="approval-row-${row.id}">
              <td style="text-align:center"><input type="checkbox" class="chk-approval-item" value="${row.id}" data-version="${row.version || 1}"></td>
              <td><b>#${row.id}</b></td>
              <td><b>Incident #${row.incident_id}</b></td>
              <td>${actionHtml}</td>
              <td><span class="tag ${riskClass}">${pkg ? (pkg.risk_assessment?.overall || row.risk_level) : row.risk_level}</span></td>
              <td><span class="tag tag-orange">${row.status}</span></td>
              <td style="font-size:10.5px">
                <div>${timeStr}</div>
                <div style="margin-top:4px">${slaBadge}</div>
              </td>
              <td>
                <div style="display:flex;flex-direction:column;gap:6px">
                  <button class="btn btn-primary btn-sm" onclick="Panels.approval_queue.approve(${row.id}, ${row.version || 1})"><i class="fa-solid fa-check"></i> Approve</button>
                  <button class="btn btn-danger btn-sm" onclick="Panels.approval_queue.openRejectModal(${row.id}, ${row.version || 1})"><i class="fa-solid fa-xmark"></i> Reject</button>
                </div>
              </td>
            </tr>
          `;
            }).join('');
          }
        } catch (e) {
          tbody.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--red2)">Error: ${e.message}</td></tr>`;
        }

        if (!outboxTbody) return;
        try {
          const outboxData = await (window.Services.Data || DataService).fetch('/api/approval_outbox');
          if (!outboxData || outboxData.length === 0) {
            outboxTbody.innerHTML = '<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--txt3)">No outbox entries recorded.</td></tr>';
          } else {
            outboxTbody.innerHTML = outboxData.map(row => {
              const timeStr = new Date(row.created_at).toLocaleString();
              let eventName = row.event_type;
              if (eventName === 'remediation.execute') eventName = 'Auto-Remediation Execution';
              if (eventName === 'incident.resolved') eventName = 'Incident Auto-Resolution';
              if (eventName === 'device.reboot') eventName = 'Remote Fleet Reboot';
              const ackTag = row.publish_ack ? '<span class="tag tag-green">Delivered</span>' : '<span class="tag tag-orange">Pending Delivery</span>';
              let statusClass = 'tag-orange';
              let statusText = row.status === 'PENDING' ? 'Processing' : row.status;
              if (row.status === 'SENT') { statusClass = 'tag-green'; statusText = 'Completed'; }
              if (row.status === 'FAILED') { statusClass = 'tag-red'; statusText = 'Failed'; }

              return `
            <tr>
              <td><b>#TSK-${row.id}</b></td>
              <td><span style="color:var(--txt);font-weight:500">${eventName}</span></td>
              <td><b>INC-${row.aggregate_id}</b></td>
              <td><span class="tag ${statusClass}">${statusText}</span></td>
              <td>${ackTag}</td>
              <td><b>${row.retry_count}</b></td>
              <td style="max-width:200px;overflow:hidden;text-overflow:ellipsis;font-size:11px;color:var(--red2)">${row.last_error || '-'}</td>
              <td style="font-size:10.5px">${timeStr}</td>
            </tr>
          `;
            }).join('');
          }
        } catch (e) {
          outboxTbody.innerHTML = `<tr><td colspan="8" style="text-align:center;padding:20px;color:var(--red2)">Error: ${e.message}</td></tr>`;
        }
        this.startSLATicker();
      },
      async approve(id, version) {
        Notify.toast('⚡ Approving', 'Sending approval to orchestration engine...', 'info', 2000);
        try {
          const res = await (window.Services.Data || DataService).fetch('/api/hitl/approve', {
            method: 'POST',
            body: JSON.stringify({ id: id, version: version })
          });
          if (res && res.status === 'success') {
            Notify.toast('✅ Approved', 'Mitigation action dispatched.', 'ok', 3000);
            this.load();
            updateGlobalBadges();
          } else {
            Notify.toast('❌ Failed', res ? res.message : 'Unknown error', 'err', 3500);
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err', 3000);
        }
      }
    };
