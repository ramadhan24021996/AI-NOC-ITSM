/* modules/1_overview/exec-timeline-actions.js — Timeline Approve, Reject & SOP Actions */
Object.assign(window.Panels.exec_timeline, {
      async approve(incId, appID) {
        try {
          const resp = await fetch('/api/timeline/approve', {
            method: 'POST',
            headers: {
              'Content-Type': 'application/json',
              'Authorization': 'Bearer ' + this._getToken()
            },
            body: JSON.stringify({ incident_id: Number(incId), approval_id: Number(appID) || 0 })
          });
          const data = await resp.json();
          if (resp.ok && data.status === 'SUCCESS') {
            Notify.toast('✅ HITL Approved (Rule #6)', `Incident #${incId} transitioned to IN_PROGRESS awaiting execution & post-remediation evidence`, 'ok');
            this.refreshLive();
            if (typeof Panels.approval_queue !== 'undefined') Panels.approval_queue.load();
            if (typeof Panels.incident !== 'undefined') Panels.incident.load();
            if (typeof Panels.overview !== 'undefined' && typeof Panels.overview.refreshLive === 'function') Panels.overview.refreshLive();
          } else {
            Notify.toast('❌ Approval Failed', data.message || 'Error approving incident', 'err');
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err');
        }
      },

      openRejectModal(incId, appID) {
        document.getElementById('reject-modal-inc-id').value = incId;
        document.getElementById('reject-modal-app-id').value = appID || 0;
        document.getElementById('modal-timeline-reject').style.display = 'flex';
      },

      async submitReject() {
        const incId = parseInt(document.getElementById('reject-modal-inc-id').value) || 0;
        const appID = parseInt(document.getElementById('reject-modal-app-id').value) || 0;
        const reason = document.getElementById('reject-modal-reason').value;
        const missing = document.getElementById('reject-modal-evidence-missing').checked;

        try {
          const resp = await fetch('/api/timeline/reject', {
            method: 'POST',
            headers: {
              'Content-Type': 'application/json',
              'Authorization': 'Bearer ' + this._getToken()
            },
            body: JSON.stringify({ incident_id: incId, approval_id: appID, reason: reason, evidence_missing: missing })
          });
          const data = await resp.json();
          document.getElementById('modal-timeline-reject').style.display = 'none';
          if (resp.ok && data.status === 'SUCCESS') {
            Notify.toast('❌ Rejected', `Incident #${incId} action rejected & safety rollback recorded`, 'warn');
            this.refreshLive();
            if (typeof Panels.approval_queue !== 'undefined') Panels.approval_queue.load();
            if (typeof Panels.incident !== 'undefined') Panels.incident.load();
            if (typeof Panels.overview !== 'undefined' && typeof Panels.overview.refreshLive === 'function') Panels.overview.refreshLive();
          } else {
            Notify.toast('❌ Rejection Failed', data.message || 'Error rejecting incident', 'err');
          }
        } catch (e) {
          Notify.toast('❌ Error', e.message, 'err');
        }
      },

      async viewSOP(incId) {
        document.getElementById('modal-sop-viewer').style.display = 'flex';
        const bodyEl = document.getElementById('sop-modal-body');
        bodyEl.innerHTML = '<div style="text-align:center;padding:20px">Loading SOP Protocol details...</div>';

        try {
          const data = await (window.Services.Data || DataService).fetch(`/api/sop/detail?incident_id=${encodeURIComponent(incId)}`);
          if (data) {
            { const _el = document.getElementById('sop-modal-title'); if (_el) _el.textContent = data.sop_title || 'SOP Protocol Viewer'; }
            { const _el = document.getElementById('sop-modal-sub'); if (_el) _el.textContent = `${data.category || ''} · ${data.policy_reference || ''}`; }

            const allowedActions = Array.isArray(data.allowed_actions) ? data.allowed_actions : [];
            const prohibitedActions = Array.isArray(data.prohibited_actions) ? data.prohibited_actions : [];
            const actionLogs = Array.isArray(data.action_logs) ? data.action_logs : [];
            const sopSteps = Array.isArray(data.sop_steps) ? data.sop_steps : [];

            bodyEl.innerHTML = `
          <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-bottom:14px;background:var(--bg3);padding:12px;border-radius:8px;border:1px solid var(--border)">
            <div><b>Rule Name:</b> <code>${this._esc(data.rule_name || 'AIOPS-POL-DEFAULT-01')}</code></div>
            <div><b>Version:</b> ${this._esc(data.version || 'v2.4.1')} (${this._esc(data.revision || 'Rule #6 Enforced')})</div>
            <div><b>Owner:</b> ${this._esc(data.owner || 'Enterprise AIOps Governance Committee')}</div>
            <div><b>Last Updated:</b> ${this._esc(data.last_updated || '—')}</div>
          </div>

          <div style="margin-bottom:14px">
            <div style="font-weight:700;color:var(--cyan);margin-bottom:4px"><i class="fa-solid fa-compass" style="margin-right:6px"></i>Decision Guidance</div>
            <div style="background:rgba(2,132,199,0.08);border:1px solid rgba(2,132,199,0.2);padding:10px;border-radius:6px">${this._esc(data.decision_guide || '—')}</div>
          </div>

          <!-- Matriks Instruksi: Boleh (DOs) vs Tidak Boleh (DONTs) -->
          <div style="display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-bottom:14px">
            <div style="background:rgba(16,185,129,0.08);border:1px solid rgba(16,185,129,0.25);border-radius:8px;padding:12px">
              <div style="font-weight:700;color:#10b981;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                <i class="fa-solid fa-circle-check"></i> Instruksi DIBOLEHKAN (Pre-Approved DOs)
              </div>
              <div style="display:flex;flex-direction:column;gap:6px">
                ${allowedActions.map(act => `
                  <div style="font-size:11px;background:rgba(16,185,129,0.12);color:#a7f3d0;padding:6px 10px;border-radius:4px;border-left:3px solid #10b981">
                    ✓ ${this._esc(act)}
                  </div>
                `).join('')}
              </div>
            </div>

            <div style="background:rgba(239,68,68,0.08);border:1px solid rgba(239,68,68,0.25);border-radius:8px;padding:12px">
              <div style="font-weight:700;color:#ef4444;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                <i class="fa-solid fa-circle-xmark"></i> Instruksi DILARANG (Prohibited DONTs)
              </div>
              <div style="display:flex;flex-direction:column;gap:6px">
                ${prohibitedActions.map(act => `
                  <div style="font-size:11px;background:rgba(239,68,68,0.12);color:#fca5a5;padding:6px 10px;border-radius:4px;border-left:3px solid #ef4444">
                    ✕ ${this._esc(act)}
                  </div>
                `).join('')}
              </div>
            </div>
          </div>

          <!-- Real-Time SOP Action Log Table -->
          <div style="margin-bottom:14px">
            <div style="font-weight:700;color:var(--purple);margin-bottom:6px;display:flex;align-items:center;gap:6px">
              <i class="fa-solid fa-list-check"></i> Histori Log Aksi Real-Time (SOP Action Audit Log)
            </div>
            <div style="background:var(--bg3);border:1px solid var(--border);border-radius:8px;overflow:hidden">
              <table style="width:100%;font-size:11px;border-collapse:collapse">
                <thead>
                  <tr style="background:rgba(15,23,42,0.8);color:var(--txt2);text-align:left;border-bottom:1px solid var(--border)">
                    <th style="padding:8px 12px">Waktu</th>
                    <th style="padding:8px 12px">Aksi Diperintahkan</th>
                    <th style="padding:8px 12px">Pelaksana</th>
                    <th style="padding:8px 12px">Evaluasi PDP</th>
                  </tr>
                </thead>
                <tbody>
                  ${actionLogs.length > 0 ? actionLogs.map(log => {
                    const safeColor = /^#[0-9a-fA-F]{6}$/.test(log.color || '') ? log.color : '#06b6d4';
                    return `
                    <tr style="border-bottom:1px solid rgba(255,255,255,0.05)">
                      <td style="padding:8px 12px;font-family:monospace">${this._esc(log.time)}</td>
                      <td style="padding:8px 12px;font-family:monospace;font-weight:700;color:var(--txt1)">${this._esc(log.action)}</td>
                      <td style="padding:8px 12px">${this._esc(log.executor)}</td>
                      <td style="padding:8px 12px">
                        <span style="background:${safeColor}22;color:${safeColor};border:1px solid ${safeColor}66;padding:2px 8px;border-radius:4px;font-weight:700;font-size:10px">
                          ${this._esc(log.status)}
                        </span>
                      </td>
                    </tr>
                  `;}).join('') : `
                    <tr>
                      <td colspan="4" style="padding:12px;text-align:center;color:var(--txt3)">Belum ada log eksekusi SOP tercatat untuk insiden ini.</td>
                    </tr>
                  `}
                </tbody>
              </table>
            </div>
          </div>

          <div>
            <div style="font-weight:700;color:var(--txt1);margin-bottom:6px"><i class="fa-solid fa-list-ol" style="margin-right:6px"></i>Tahapan Eksekusi SOP</div>
            <div style="display:flex;flex-direction:column;gap:6px">
              ${sopSteps.map(step => `
                <div style="background:var(--bg3);padding:8px 12px;border-radius:6px;border:1px solid rgba(255,255,255,0.05)">${this._esc(step)}</div>
              `).join('')}
            </div>
          </div>
        `;
          }
        } catch (e) {
          bodyEl.innerHTML = `<div style="color:var(--red)">Failed to load SOP: ${this._esc(e.message)}</div>`;
        }
      }
});
