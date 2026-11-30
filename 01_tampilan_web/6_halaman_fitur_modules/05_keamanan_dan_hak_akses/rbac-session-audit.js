/* modules/5_security_governance/rbac-session-audit.js — Session Policies & Audit Logs */
Object.assign(window.Panels.rbac, {
    async loadSessionPolicies() {
      const tbody = document.getElementById('rbac-sessions-tbody');
      if (!tbody) return;
      tbody.innerHTML = '<tr><td colspan="5" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Loading session policies...</td></tr>';

      try {
        const resp = await this._request('/api/rbac/session_policies');
        if (!resp.ok || !Array.isArray(resp.data)) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat kebijakan sesi'));
          tbody.innerHTML = `<tr><td colspan="5" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }

        this._sessionPoliciesCache = resp.data;
        tbody.innerHTML = resp.data.map((p, idx) => {
          const safeRole = this._esc(p.role_name);
          const timeoutVal = Number(p.session_timeout_minutes) || 60;
          const maxVal = Number(p.max_concurrent_sessions) || 1;
          return `<tr>
            <td style="padding-left:12px"><b style="color:var(--blue2);text-transform:uppercase">${safeRole}</b></td>
            <td>
              <input type="number" min="1" class="inp session-timeout-val" data-role-idx="${idx}" value="${timeoutVal}" style="width:80px; padding:4px"> Menit
            </td>
            <td>
              <input type="number" min="1" class="inp session-max-val" data-role-idx="${idx}" value="${maxVal}" style="width:80px; padding:4px"> Sesi
            </td>
            <td style="text-align:center">
              <input type="checkbox" class="session-mfa-val" data-role-idx="${idx}" ${p.enforce_mfa ? 'checked' : ''}>
            </td>
            <td style="text-align:center">
              <button class="btn btn-primary btn-xs" onclick="Panels.rbac.saveSessionPolicyByIdx(${idx})">💾 Simpan</button>
            </td>
          </tr>`;
        }).join('');
      } catch (err) {
        tbody.innerHTML = `<tr><td colspan="5" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${this._esc(err.message)}</td></tr>`;
      }
    },

    saveSessionPolicyByIdx(idx) {
      const p = (this._sessionPoliciesCache || [])[idx];
      if (!p) return;
      const timeoutInput = document.querySelector(`.session-timeout-val[data-role-idx="${idx}"]`);
      const maxInput = document.querySelector(`.session-max-val[data-role-idx="${idx}"]`);
      const mfaInput = document.querySelector(`.session-mfa-val[data-role-idx="${idx}"]`);
      this._saveSessionPolicyValues(p.role_name, timeoutInput, maxInput, mfaInput);
    },

    async saveSessionPolicy(roleName) {
      const idx = (this._sessionPoliciesCache || []).findIndex(p => p.role_name === roleName);
      if (idx >= 0) {
        return this.saveSessionPolicyByIdx(idx);
      }
      return null;
    },

    async _saveSessionPolicyValues(roleName, timeoutInput, maxInput, mfaInput) {
      if (!timeoutInput || !maxInput || !mfaInput) return;

      const timeout = parseInt(timeoutInput.value, 10);
      const maxSessions = parseInt(maxInput.value, 10);
      const enforceMfa = mfaInput.checked;

      if (!Number.isFinite(timeout) || timeout < 1 || !Number.isFinite(maxSessions) || maxSessions < 1) {
        Notify.toast('⚠️ Validasi', 'Timeout dan Max Concurrent Session harus bernilai minimal 1.', 'warn', 3500);
        return;
      }

      try {
        const resp = await this._request('/api/rbac/session_policies', {
          method: 'POST',
          body: JSON.stringify({
            role_name: roleName,
            session_timeout_minutes: timeout,
            max_concurrent_sessions: maxSessions,
            enforce_mfa: enforceMfa
          })
        });

        if (this._isMutationSuccess(resp)) {
          Notify.toast('✅ Sukses', `Kebijakan sesi untuk ${String(roleName || '').toUpperCase()} berhasil diperbarui.`, 'ok', 2500);
          this.loadSessionPolicies();
        } else {
          Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menyimpan kebijakan sesi'), 'warn', 4500);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },

    async loadAuditLogs() {
      const tbody = document.getElementById('rbac-audit-tbody');
      if (!tbody) return;
      tbody.innerHTML = '<tr><td colspan="6" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Loading audit logs...</td></tr>';

      try {
        const resp = await this._request('/api/rbac/audit_logs');
        if (!resp.ok || !Array.isArray(resp.data)) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat audit log'));
          tbody.innerHTML = `<tr><td colspan="6" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }
        this._auditLogsCache = resp.data;
        this.filterAuditLogs();
      } catch (err) {
        tbody.innerHTML = `<tr><td colspan="6" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${this._esc(err.message)}</td></tr>`;
      }
    },

    filterAuditLogs() {
      const tbody = document.getElementById('rbac-audit-tbody');
      if (!tbody) return;
      const allLogs = this._auditLogsCache || [];
      const q = (document.getElementById('rbac-audit-search')?.value || '').trim().toLowerCase();

      const filtered = q
        ? allLogs.filter(l => [l.username, l.action, l.target, l.details, l.ip_address]
          .some(v => String(v || '').toLowerCase().includes(q)))
        : allLogs;

      const countEl = document.getElementById('rbac-audit-count');
      if (countEl) {
        countEl.textContent = q ? `Menampilkan ${filtered.length} dari ${allLogs.length} log` : `Total: ${allLogs.length} log terbaru`;
      }

      if (filtered.length === 0) {
        tbody.innerHTML = '<tr><td colspan="6" style="color:var(--txt3);font-size:11px;padding:12px;text-align:center">Tidak ada catatan aktivitas audit yang cocok.</td></tr>';
        return;
      }

      tbody.innerHTML = filtered.map(l => {
        const t = l.created_at ? new Date(l.created_at).toLocaleString() : '-';
        return `<tr>
          <td style="padding-left:12px; font-size:11px; color:var(--txt2)">${this._esc(t)}</td>
          <td><b style="color:var(--blue2)">${this._esc(l.username)}</b></td>
          <td><span class="tag tag-purple">${this._esc(l.action)}</span></td>
          <td><b>${this._esc(l.target)}</b></td>
          <td style="font-size:11.5px; color:var(--txt2)">${this._esc(l.details)}</td>
          <td style="font-size:11px; color:var(--txt3)">${this._esc(l.ip_address)}</td>
        </tr>`;
      }).join('');
    }
});
window.Modules["5_security_governance"]["rbac"] = window.Panels;
