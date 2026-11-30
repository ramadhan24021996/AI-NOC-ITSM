/* modules/5_security_governance/governance-approvals.js — HITL approvals, policies, DLQ & chat */
(function () {
  'use strict';
  if (window.Panels && window.Panels.gov) {
    Object.assign(window.Panels.gov, {
  async loadPolicies() {
          const tbody = document.getElementById('tbody-gov-policy');
          if (!tbody) return;
          try {
            const resp = await this._api('/api/security/policies');
            if (!resp.ok) {
              tbody.innerHTML = `<tr><td colspan="4" style="text-align:center;padding:14px;color:var(--red2)">${this._esc(resp.message)}</td></tr>`;
              return;
            }
            const rules = Array.isArray(resp.data) ? resp.data : [];
            if (rules.length > 0) {
              tbody.innerHTML = rules.map(r => {
                const rawConf = Number(r.min_confidence || 0);
                const confPct = Math.round(rawConf <= 1 ? rawConf * 100 : rawConf);
                const act = String(r.action_allowed || '').toUpperCase();
                const isAuto = act === 'AUTO_EXECUTE';
                const isBlock = act === 'BLOCK';
                const tagCls = isAuto ? 'tag-green' : (isBlock ? 'tag-red' : 'tag-orange');
                const enforcement = isAuto
                  ? 'Autonomous Execution Enabled'
                  : (isBlock ? 'Execution Blocked by Policy' : 'Human Operator / HITL Approval Required');
                return `<tr>
                  <td><span class="tag tag-blue">${this._esc(r.rule_name)}</span></td>
                  <td><b style="color:${confPct >= 75 ? 'var(--green2)' : 'var(--orange2)'}">${confPct}%</b></td>
                  <td><span class="tag ${tagCls}">${this._esc(act || 'REQUIRE_APPROVAL')}</span></td>
                  <td>${this._esc(enforcement)}</td>
                </tr>`;
              }).join('');
            } else {
              tbody.innerHTML = '<tr><td colspan="4" style="text-align:center;padding:14px;color:var(--txt3)">Belum ada rule security policy terdaftar.</td></tr>';
            }
          } catch (e) {
            tbody.innerHTML = `<tr><td colspan="4" style="text-align:center;padding:14px;color:var(--red2)">Gagal memuat policy: ${this._esc(e.message)}</td></tr>`;
          }
        },

  async loadAgentHealth() {
          const tbody = document.getElementById('tbody-agent-health');
          const badge = document.getElementById('gov-agent-health-badge');
          if (!tbody) return;
          try {
            const resp = await this._api('/api/agent_health');
            const agents = (resp.ok && Array.isArray(resp.data)) ? resp.data : [];
            if (agents.length > 0) {
              const roleMap = {
                'agent.incident': ['Incident Agent', 'Diagnostic'],
                'agent.security': ['Security Agent', 'Policy Checker'],
                'agent.recovery': ['Recovery Agent', 'Remediation Selector'],
                'agent.verify': ['Verification Agent', 'Post-Action Validator'],
              };
              let onlineCnt = 0;
              tbody.innerHTML = agents.map(a => {
                const subj = String(a.subject || '');
                const info = roleMap[subj] || [subj, 'AI Worker'];
                const stUpper = String(a.status || 'UNKNOWN').toUpperCase();
                const isOnline = stUpper === 'ONLINE';
                if (isOnline) onlineCnt++;
                return `<tr>
                  <td>${this._esc(info[0])}</td>
                  <td>${this._esc(info[1])}</td>
                  <td><code>${this._esc(subj)}</code></td>
                  <td><span class="tag ${isOnline ? 'tag-green' : 'tag-red'}">${this._esc(stUpper)}</span></td>
                </tr>`;
              }).join('');
              if (badge) {
                if (onlineCnt === agents.length) {
                  badge.textContent = `All Systems Operational (${onlineCnt}/${agents.length})`;
                  badge.className = 'tag tag-green';
                } else if (onlineCnt > 0) {
                  badge.textContent = `Degraded (${onlineCnt}/${agents.length} Online)`;
                  badge.className = 'tag tag-orange';
                } else {
                  badge.textContent = `All Offline (0/${agents.length})`;
                  badge.className = 'tag tag-red';
                }
              }
            } else {
              if (badge) {
                badge.textContent = 'Unavailable';
                badge.className = 'tag tag-red';
              }
              tbody.innerHTML = '<tr><td colspan="4" style="text-align:center;padding:12px;color:var(--txt3)">Data agent heartbeat tidak tersedia</td></tr>';
            }
          } catch (e) {
            if (badge) {
              badge.textContent = 'Error';
              badge.className = 'tag tag-red';
            }
          }
        },

  async loadApprovals() {
          const tbody = document.getElementById('tbody-hitl-queue');
          if (!tbody) return;
          try {
            const resp = await this._api('/api/approval_queue');
            if (!resp.ok) {
              tbody.innerHTML = `<tr><td colspan="5" style="text-align:center;color:var(--red2)">${this._esc(resp.message)}</td></tr>`;
              return;
            }
            const res = Array.isArray(resp.data) ? resp.data : [];
            if (res.length > 0) {
              tbody.innerHTML = res.map(app => {
                const risk = String(app.risk_level || 'MEDIUM').toUpperCase();
                const riskCls = (risk === 'HIGH' || risk === 'CRITICAL') ? 'tag-red' : 'tag-orange';
                const id = Number(app.id || 0);
                const ver = Number(app.version || 1);
                return `<tr>
                  <td><b>#${id}</b> <span style="font-size:10px;color:var(--txt3)">v${ver}</span></td>
                  <td>${app.incident_id ? `<span class="tag tag-blue">ID: ${this._esc(app.incident_id)}</span>` : '<span class="tag tag-gray">System Task</span>'}</td>
                  <td><span class="tag ${riskCls}">${this._esc(risk)}</span></td>
                  <td><code style="background:var(--bg3);padding:2px 6px;border-radius:4px;color:var(--txt)">${this._esc(app.action_name)}</code></td>
                  <td>
                    <button class="btn btn-success btn-sm" style="padding: 2px 8px; margin-right: 4px;" onclick="Panels.gov.approveAction(${id}, ${ver})"><i class="fa-solid fa-check"></i> Approve</button>
                    <button class="btn btn-danger btn-sm" style="padding: 2px 8px;" onclick="Panels.gov.openRejectModal(${id}, ${ver})"><i class="fa-solid fa-xmark"></i> Reject</button>
                  </td>
                </tr>`;
              }).join('');
            } else {
              tbody.innerHTML = '<tr><td colspan="5" style="text-align:center;color:var(--txt3)">Queue is empty. No pending actions require approval.</td></tr>';
            }
          } catch (err) {
            tbody.innerHTML = `<tr><td colspan="5" style="text-align:center;color:var(--red2)">Gagal memuat antrean: ${this._esc(err.message)}</td></tr>`;
          }
        },

  async approveAction(id, version = 1) {
          if (!confirm(`Setujui dan kirim aksi HITL #${id} (v${version}) ke orkestrator?`)) return;
          try {
            const resp = await this._api('/api/hitl/approve', {
              method: 'POST',
              body: JSON.stringify({ id: Number(id), version: Number(version || 1) })
            });
            if (resp.ok && resp.data && (resp.data.status === 'success' || resp.data.status === 'SUCCESS')) {
              Notify.toast('✅ Approved', resp.data.message || 'Mitigasi disetujui (IN_PROGRESS menunggu verifikasi Rule #6).', 'ok', 3500);
              await this.loadApprovals();
              this._dataSvc().refreshGovernanceMetrics();
              if (typeof updateGlobalBadges === 'function') updateGlobalBadges();
            } else {
              Notify.toast('❌ Gagal Approve', resp.message || 'Unknown error', 'err', 4000);
              if (resp.status === 409) await this.loadApprovals();
            }
          } catch (err) {
            Notify.toast('❌ Error', 'Failed to approve: ' + err.message, 'err');
          }
        },

  openRejectModal(id, version = 1) {
          this._pendingRejectItem = { id: Number(id), version: Number(version || 1) };
          const modal = document.getElementById('gov-reject-modal');
          const reasonInp = document.getElementById('gov-reject-reason');
          const altInp = document.getElementById('gov-reject-alt');
          if (reasonInp) reasonInp.value = '';
          if (altInp) altInp.value = 'Manual triage & change review';
          if (modal) {
            modal.style.display = 'flex';
            if (reasonInp) reasonInp.focus();
          } else {
            const reason = prompt(`Alasan penolakan untuk HITL #${id}:`);
            if (reason !== null) this.rejectAction(id, version, reason, 'Manual triage & change review');
          }
        },

  closeRejectModal() {
          this._pendingRejectItem = null;
          const modal = document.getElementById('gov-reject-modal');
          if (modal) modal.style.display = 'none';
        },

  async submitRejectModal() {
          if (!this._pendingRejectItem) return;
          const { id, version } = this._pendingRejectItem;
          const reason = (document.getElementById('gov-reject-reason')?.value || '').trim();
          const alt = (document.getElementById('gov-reject-alt')?.value || '').trim();
          if (!reason) {
            Notify.toast('⚠️ Alasan Wajib Diisi', 'Masukkan alasan penolakan untuk audit trail ITIL.', 'warn', 2500);
            return;
          }
          this.closeRejectModal();
          await this.rejectAction(id, version, reason, alt || 'Manual triage & change review');
        },

  async rejectAction(id, version = 1, whyRejected = 'Rejected by operator', alternativeChosen = 'Manual triage & change review') {
          try {
            const resp = await this._api('/api/hitl/reject', {
              method: 'POST',
              body: JSON.stringify({
                id: Number(id),
                version: Number(version || 1),
                why_rejected: whyRejected,
                alternative_chosen: alternativeChosen
              })
            });
            if (resp.ok && resp.data && (resp.data.status === 'success' || resp.data.status === 'SUCCESS')) {
              Notify.toast('⚠️ Rejected & Escalated', resp.data.message || 'Mitigasi ditolak & dieskalasi ke manual review.', 'warn', 3500);
              await this.loadApprovals();
              this._dataSvc().refreshGovernanceMetrics();
              if (typeof updateGlobalBadges === 'function') updateGlobalBadges();
            } else {
              Notify.toast('❌ Gagal Reject', resp.message || 'Unknown error', 'err', 4000);
              if (resp.status === 409) await this.loadApprovals();
            }
          } catch (err) {
            Notify.toast('❌ Error', 'Failed to reject: ' + err.message, 'err');
          }
        },

  async loadDLQ() {
          const tbody = document.getElementById('tbody-dlq-logs');
          if (!tbody) return;
          try {
            const resp = await this._api('/api/hitl/failed_actions');
            if (!resp.ok) {
              tbody.innerHTML = `<tr><td colspan="4" style="text-align:center;color:var(--red2)">${this._esc(resp.message)}</td></tr>`;
              return;
            }
            const res = resp.data;
            const rows = Array.isArray(res) ? res : (res && res.data ? res.data : []);
            if (rows.length > 0) {
              tbody.innerHTML = rows.map(log => {
                const st = String(log.status || 'PENDING').toUpperCase();
                const stCls = (st === 'RESOLVED' || st === 'SUCCESS')
                  ? 'tag-green'
                  : ((st === 'REPLAYED' || st === 'PROCESSING') ? 'tag-blue' : 'tag-red');
                const dt = new Date(log.last_attempt || log.created_at);
                const dtStr = isNaN(dt.getTime()) ? '—' : dt.toLocaleString('id-ID');
                return `<tr>
                  <td><b>#${this._esc(log.dlq_id)}</b></td>
                  <td style="max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${this._esc(log.reason)}">${this._esc(log.reason)}</td>
                  <td><span class="tag ${stCls}">${this._esc(st)}</span></td>
                  <td><small>${this._esc(dtStr)}</small></td>
                </tr>`;
              }).join('');
            } else {
              tbody.innerHTML = '<tr><td colspan="4" style="text-align:center;color:var(--txt3)">No failures in queue</td></tr>';
            }
          } catch (err) {
            tbody.innerHTML = `<tr><td colspan="4" style="text-align:center;color:var(--red2)">Gagal memuat DLQ: ${this._esc(err.message)}</td></tr>`;
          }
        }
    });
  }

  window.Panels.chat = window.Panels.chat || {};
  Object.assign(window.Panels.chat, {
  load() {
          if (window.NocChat && typeof window.NocChat.init === 'function') {
            window.NocChat.init();
          }
        }
  });
})();
