/* modules/5_security_governance/security-policies.js — Core Security Rules CRUD */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
Object.assign(window.Panels, {

      security_policies: {
        _rulesById: {},
        _permissions: {},
        _escapeHtml(str) {
          return String(str ?? '')
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
        },
        _formatTimestamp(ts) {
          if (!ts) return '-';
          try {
            const d = new Date(ts);
            if (isNaN(d.getTime())) return this._escapeHtml(ts);
            return d.toLocaleString('id-ID', { dateStyle: 'short', timeStyle: 'short' });
          } catch (_) {
            return this._escapeHtml(ts);
          }
        },
        _dataSvc() {
          return (window.Services && window.Services.Data) || window.DataService || null;
        },
        async _request(url, options) {
          const svc = this._dataSvc();
          if (!svc) {
            return { ok: false, status: 0, data: null, message: 'DataService tidak tersedia' };
          }
          if (typeof svc.fetchWithStatus === 'function') {
            return await svc.fetchWithStatus(url, options);
          }
          const data = await svc.fetch(url, options);
          return {
            ok: Boolean(data),
            status: data ? 200 : 500,
            data,
            message: data ? '' : 'Request gagal'
          };
        },
        _extractError(resp, fallback) {
          if (!resp) return fallback || 'Terjadi kesalahan';
          if (resp.data && typeof resp.data === 'object') {
            if (resp.data.message) return String(resp.data.message);
            if (resp.data.error) return String(resp.data.error);
          }
          return resp.message || fallback || 'Terjadi kesalahan';
        },
        _isMutationSuccess(resp) {
          return Boolean(resp && resp.ok && resp.data && (resp.data.status === 'success' || resp.data.status === 'SUCCESS' || resp.data.success === true));
        },
        canModify() {
          const role = String(window.currentUserRole || '').toLowerCase().trim();
          if (role === 'superadmin' || role === 'admin') return true;
          const p = this._permissions || {};
          return Boolean(p.all || p.access_config || p.access_governance);
        },
        applyRoleVisibility() {
          const editable = this.canModify();
          document.querySelectorAll('#p-security_policies [data-sec-admin="1"]').forEach(el => {
            el.style.display = editable ? '' : 'none';
          });
          document.querySelectorAll('#p-security_policies .sec-constraint-inp').forEach(el => {
            el.disabled = !editable;
          });
          const badge = document.getElementById('sec-access-badge');
          if (badge) {
            const roleLabel = String(window.currentUserRole || 'viewer').toUpperCase();
            badge.className = `tag ${editable ? 'tag-blue' : 'tag-gray'}`;
            badge.textContent = editable ? `${roleLabel} • Config & Policy Access` : `${roleLabel} • Read-Only Audit View`;
          }
        },
        async load() {
          const ver = await this._request('/api/auth/verify');
          if (ver.ok && ver.data && ver.data.valid) {
            window.currentUserRole = ver.data.role || window.currentUserRole;
            window.currentUserId = ver.data.user_id || window.currentUserId;
            this._permissions = (ver.data.permissions && typeof ver.data.permissions === 'object') ? ver.data.permissions : {};
          }
          this.applyRoleVisibility();
          this.loadAiConstraints();

          const tbody = document.getElementById('security-policies-tbody');
          if (!tbody) return;
          tbody.innerHTML = '<tr><td colspan="6" style="text-align:center;padding:20px;color:var(--txt2)"><i class="fa-solid fa-spinner fa-spin"></i> Memuat kebijakan keamanan...</td></tr>';
          try {
            const resp = await this._request('/api/security/policies');
            if (!resp.ok) {
              this._rulesById = {};
              const errMsg = this._escapeHtml(this._extractError(resp, 'Gagal memuat kebijakan keamanan'));
              tbody.innerHTML = `<tr><td colspan="6" style="text-align:center;padding:20px;color:var(--red2)">🔒 ${errMsg}</td></tr>`;
              return;
            }
            const rules = Array.isArray(resp.data) ? resp.data : [];
            if (rules.length === 0) {
              this._rulesById = {};
              tbody.innerHTML = '<tr><td colspan="6" style="text-align:center;padding:20px;color:var(--txt2)">Tidak ada aturan kebijakan keamanan aktif.</td></tr>';
              return;
            }
            this._rulesById = {};
            const editable = this.canModify();
            tbody.innerHTML = rules.map(rule => {
              this._rulesById[rule.id] = rule;
              const confVal = rule.min_confidence <= 1.0 ? rule.min_confidence * 100 : rule.min_confidence;
              const confPct = Math.round(confVal);
              const confColor = confPct >= 80 ? 'var(--green2)' : confPct >= 50 ? 'var(--orange2)' : 'var(--red2)';
              const rawAction = String(rule.action_allowed || 'REQUIRE_APPROVAL').toUpperCase();
              const normAction = rawAction === 'ALLOW' ? 'AUTO_EXECUTE' : rawAction;
              const actionTag = normAction === 'AUTO_EXECUTE' ? 'tag-green' : normAction === 'BLOCK' ? 'tag-red' : 'tag-orange';
              const safeRuleName = this._escapeHtml(rule.rule_name);
              const safeAction = this._escapeHtml(normAction);
              const updatedStr = this._formatTimestamp(rule.updated_at);
              const actionBtns = editable
                ? `<div style="display:flex;gap:6px;">
                    <button class="btn btn-sm btn-ghost" onclick="Panels.security_policies.editPolicyById(${Number(rule.id)})" title="Edit Security Rule">
                      <i class="fa-solid fa-pen-to-square"></i> Edit
                    </button>
                    <button class="btn btn-sm btn-ghost" style="color:var(--red2)" onclick="Panels.security_policies.deletePolicyById(${Number(rule.id)})" title="Hapus Security Rule">
                      <i class="fa-solid fa-trash"></i>
                    </button>
                  </div>`
                : `<span class="tag tag-gray" style="font-size:10px">Read-Only</span>`;
              return `
                <tr>
                  <td><b>#${Number(rule.id) || 0}</b></td>
                  <td><span class="tag tag-blue">${safeRuleName}</span></td>
                  <td><b style="color:${confColor}">${confPct}%</b></td>
                  <td><span class="tag ${actionTag}">${safeAction}</span></td>
                  <td style="font-size:12px;color:var(--txt2)">${updatedStr}</td>
                  <td>${actionBtns}</td>
                </tr>
              `;
            }).join('');
          } catch (e) {
            console.error('Failed to load security policies:', e);
            tbody.innerHTML = `<tr><td colspan="6" style="text-align:center;padding:20px;color:var(--red2)">Gagal memuat kebijakan keamanan: ${this._escapeHtml(e.message)}</td></tr>`;
          }
        },
        openAddModal() {
          if (!this.canModify()) {
            Notify.toast('🔒 Akses Ditolak', 'Role Anda hanya memiliki izin baca (Read-Only).', 'warn', 3000);
            return;
          }
          this._openPolicyModal({ isNew: true, ruleName: '', minConfPct: 80, actionAllowed: 'REQUIRE_APPROVAL' });
        },
        editPolicyById(id) {
          if (!this.canModify()) {
            Notify.toast('🔒 Akses Ditolak', 'Role Anda hanya memiliki izin baca (Read-Only).', 'warn', 3000);
            return;
          }
          const rule = this._rulesById[id];
          if (!rule) return;
          const confVal = rule.min_confidence <= 1.0 ? rule.min_confidence * 100 : rule.min_confidence;
          const rawAction = String(rule.action_allowed || 'REQUIRE_APPROVAL').toUpperCase();
          const normAction = rawAction === 'ALLOW' ? 'AUTO_EXECUTE' : rawAction;
          this._openPolicyModal({
            isNew: false,
            ruleName: rule.rule_name || '',
            minConfPct: Math.round(confVal),
            actionAllowed: normAction
          });
        },
        editPolicy(id, ruleName, minConfPct, actionAllowed) {
          if (!this.canModify()) {
            Notify.toast('🔒 Akses Ditolak', 'Role Anda hanya memiliki izin baca (Read-Only).', 'warn', 3000);
            return;
          }
          const normAction = String(actionAllowed || 'REQUIRE_APPROVAL').toUpperCase() === 'ALLOW' ? 'AUTO_EXECUTE' : String(actionAllowed || 'REQUIRE_APPROVAL').toUpperCase();
          this._openPolicyModal({ isNew: false, ruleName, minConfPct, actionAllowed: normAction });
        },
        _openPolicyModal({ isNew, ruleName, minConfPct, actionAllowed }) {
          const safeName = this._escapeHtml(ruleName);
          const bodyHTML = `
            <div style="font-size:13px">
              <div style="margin-bottom:12px">
                <label style="font-weight:600;display:block;margin-bottom:4px">Rule Name</label>
                <input id="edit-sec-rule-name" type="text" class="inp" value="${safeName}" ${isNew ? 'placeholder="contoh: RESTART_SPOOLER atau MEDIUM_SEVERITY"' : 'readonly'} style="width:100%;${isNew ? '' : 'opacity:0.8'}">
                <small style="color:var(--txt3);font-size:10.5px;display:block;margin-top:3px">2–64 karakter: A-Z, 0-9, underscore (_), hubung (-), atau titik (.).</small>
              </div>
              <div style="margin-bottom:12px">
                <label style="font-weight:600;display:block;margin-bottom:4px">Minimum Confidence (%)</label>
                <input id="edit-sec-min-conf" type="number" min="0" max="100" step="1" class="inp" value="${Number(minConfPct) || 0}" style="width:100%">
              </div>
              <div style="margin-bottom:12px">
                <label style="font-weight:600;display:block;margin-bottom:4px">Action Allowed</label>
                <select id="edit-sec-action-allowed" class="inp" style="width:100%">
                  <option value="AUTO_EXECUTE" ${actionAllowed === 'AUTO_EXECUTE' ? 'selected' : ''}>AUTO_EXECUTE</option>
                  <option value="REQUIRE_APPROVAL" ${actionAllowed === 'REQUIRE_APPROVAL' ? 'selected' : ''}>REQUIRE_APPROVAL</option>
                  <option value="BLOCK" ${actionAllowed === 'BLOCK' ? 'selected' : ''}>BLOCK</option>
                </select>
              </div>
            </div>
          `;
          Modal.show(
            isNew ? '➕ Tambah Security Policy Rule' : '⚙️ Edit Security Policy Rule',
            bodyHTML,
            [
              { label: 'Simpan Policy', cls: 'btn-primary', fn: () => Panels.security_policies.savePolicy(isNew ? null : ruleName) },
              { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() }
            ],
            '🛡️'
          );
        },
        async savePolicy(originalRuleName) {
          const ruleNameInput = document.getElementById('edit-sec-rule-name');
          const minConfInput = document.getElementById('edit-sec-min-conf');
          const actionAllowedInput = document.getElementById('edit-sec-action-allowed');
          if (!ruleNameInput || !minConfInput || !actionAllowedInput) return;

          const ruleName = (originalRuleName || ruleNameInput.value || '').trim().toUpperCase();
          if (!/^[A-Z0-9_.-]{2,64}$/.test(ruleName)) {
            Notify.toast('⚠️ Input Error', 'Rule Name harus 2–64 karakter menggunakan A-Z, 0-9, _, -, atau .', 'warn', 3500);
            return;
          }

          const confVal = parseFloat(minConfInput.value);
          if (!Number.isFinite(confVal) || confVal < 0 || confVal > 100) {
            Notify.toast('⚠️ Input Error', 'Minimum confidence harus antara 0 dan 100%', 'warn', 3000);
            return;
          }
          const minConfDec = Math.round(confVal) / 100.0;
          const actionAllowed = actionAllowedInput.value;

          try {
            const resp = await this._request('/api/security/policies/save', {
              method: 'POST',
              body: JSON.stringify({
                rule_name: ruleName,
                min_confidence: minConfDec,
                action_allowed: actionAllowed
              })
            });
            if (this._isMutationSuccess(resp)) {
              Notify.toast('✅ Kebijakan Keamanan Diperbarui', `Aturan ${this._escapeHtml(ruleName)} berhasil disimpan`, 'ok', 3000);
              Modal.close();
              this.load();
            } else {
              Notify.toast('❌ Gagal Menyimpan', this._escapeHtml(this._extractError(resp, 'Gagal memperbarui aturan kebijakan keamanan')), 'crit', 4500);
            }
          } catch (e) {
            console.error('Failed to save security policy:', e);
            Notify.toast('❌ Error', this._escapeHtml(e.message), 'crit', 4000);
          }
        },
        deletePolicyById(id) {
          if (!this.canModify()) {
            Notify.toast('🔒 Akses Ditolak', 'Role Anda hanya memiliki izin baca (Read-Only).', 'warn', 3000);
            return;
          }
          const rule = this._rulesById[id];
          if (!rule) return;
          const safeName = this._escapeHtml(rule.rule_name);
          Modal.show(
            '🗑️ Hapus Security Policy Rule',
            `<div style="font-size:13px">Apakah Anda yakin ingin menghapus aturan <b>${safeName}</b> (#${Number(id)})?</div>`,
            [
              {
                label: 'Ya, Hapus',
                cls: 'btn-danger',
                fn: async () => {
                  try {
                    const resp = await this._request(`/api/security/policies/${Number(id)}`, {
                      method: 'DELETE'
                    });
                    if (this._isMutationSuccess(resp)) {
                      Notify.toast('✅ Aturan Dihapus', `Aturan ${safeName} berhasil dihapus`, 'ok', 3000);
                      Modal.close();
                      this.load();
                    } else {
                      Notify.toast('❌ Gagal Menghapus', this._escapeHtml(this._extractError(resp, 'Gagal menghapus aturan')), 'crit', 4500);
                    }
                  } catch (e) {
                    Notify.toast('❌ Error', this._escapeHtml(e.message), 'crit', 4000);
                  }
                }
              },
              { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() }
            ],
            '⚠️'
          );
        },
      }
    });
