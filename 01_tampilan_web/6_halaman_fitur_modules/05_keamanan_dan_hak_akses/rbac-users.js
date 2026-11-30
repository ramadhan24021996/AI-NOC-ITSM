/* modules/5_security_governance/rbac-users.js — User CRUD & Role Matrix Save */
Object.assign(window.Panels.rbac, {
    async loadUsers() {
      const tbody = document.getElementById('rbac-users-tbody');
      if (!tbody) return;
      tbody.innerHTML = '<tr><td colspan="6" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Loading users...</td></tr>';

      try {
        const resp = await this._request('/api/rbac/users');
        if (!resp.ok || !Array.isArray(resp.data)) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat daftar pengguna'));
          tbody.innerHTML = `<tr><td colspan="6" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }

        this._usersCache = resp.data;
        this.filterUsers();
      } catch (err) {
        console.error(err);
        tbody.innerHTML = `<tr><td colspan="6" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${this._esc(err.message)}</td></tr>`;
      }
    },

    filterUsers() {
      const tbody = document.getElementById('rbac-users-tbody');
      if (!tbody) return;
      const allUsers = this._usersCache || [];
      const q = (document.getElementById('rbac-users-search')?.value || '').trim().toLowerCase();

      const filtered = allUsers
        .map((u, idx) => ({ user: u, origIdx: idx }))
        .filter(({ user }) => {
          if (!q) return true;
          return [user.username, user.display_name, user.role_name]
            .some(v => String(v || '').toLowerCase().includes(q));
        });

      const countEl = document.getElementById('rbac-users-count');
      if (countEl) {
        countEl.textContent = q ? `Menampilkan ${filtered.length} dari ${allUsers.length} pengguna` : `Total: ${allUsers.length} pengguna`;
      }

      if (filtered.length === 0) {
        tbody.innerHTML = '<tr><td colspan="6" style="color:var(--txt3);font-size:11.5px;padding:12px;text-align:center">Tidak ada pengguna yang cocok dengan pencarian.</td></tr>';
        return;
      }

      tbody.innerHTML = filtered.map(({ user: u, origIdx }) => {
        let settings = {};
        try {
          settings = JSON.parse(u.dashboard_settings || '{}');
        } catch (e) { settings = {}; }

        const theme = settings.theme || 'dark';
        const panels = Array.isArray(settings.visible_panels) ? settings.visible_panels : ['all'];
        const landing = settings.landing_panel || 'overview';
        const panelsStr = panels.includes('all') ? 'Semua Panel' : panels.join(', ');

        const isSuper = u.role_name === 'superadmin';
        const isSelf = u.username === window.currentUserId;
        const showDelete = !isSuper && !isSelf;
        const mfaBadge = u.mfa_enabled ? '<span class="tag tag-green" style="font-size:9px;margin-left:4px" title="TOTP 2FA Aktif">🔒 2FA</span>' : '';
        const dispNote = u.display_name ? `<div style="font-size:10px;color:var(--txt3)">${this._esc(u.display_name)}</div>` : '';

        return `<tr>
          <td style="padding-left:12px"><b>${this._esc(u.username)}</b>${mfaBadge}${dispNote}</td>
          <td><span class="tag tag-blue">${this._esc(u.role_name)}</span></td>
          <td><span class="tag ${theme === 'light' ? 'tag-gray' : 'tag-purple'}">${this._esc(theme.toUpperCase())}</span></td>
          <td style="font-size:11px;color:var(--txt2);max-width:200px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${this._esc(panelsStr)}">${this._esc(panelsStr)}</td>
          <td><span class="tag tag-cyan">${this._esc(landing)}</span></td>
          <td style="text-align:center">
            <button class="btn btn-ghost btn-xs" onclick="Panels.rbac.editUserByIdx(${origIdx})">✏️ Edit</button>
            ${showDelete ? `<button class="btn btn-danger btn-xs" onclick="Panels.rbac.deleteUserByIdx(${origIdx})">🗑️ Hapus</button>` : ''}
          </td>
        </tr>`;
      }).join('');
    },

    editUserByIdx(idx) {
      const u = (this._usersCache || [])[idx];
      if (!u) return;
      let settings = {};
      try { settings = JSON.parse(u.dashboard_settings || '{}'); } catch (e) { settings = {}; }
      const theme = settings.theme || 'dark';
      const panels = settings.visible_panels || ['all'];
      const landing = settings.landing_panel || 'overview';
      this.showUserFormModal(u.username, u.role_name, theme, landing, panels, true, u.display_name || '', u.avatar || '');
    },

    deleteUserByIdx(idx) {
      const u = (this._usersCache || [])[idx];
      if (u) this.deleteUser(u.username);
    },

    newUserModal() {
      this.showUserFormModal('', 'viewer', 'dark', 'overview', ['overview'], false, '', '');
    },

    showUserFormModal(username, role, theme, landing, panels, isEdit, displayName, avatar) {
      window.toggleAllUserPanels = function(masterCb) {
        document.querySelectorAll('.user-panel-chk').forEach(c => { c.checked = masterCb.checked; });
      };

      window.updateUserPanelAllState = function() {
        const chks = Array.from(document.querySelectorAll('.user-panel-chk'));
        const master = document.getElementById('user-panel-all');
        if (master && chks.length > 0) {
          master.checked = chks.every(c => c.checked);
        }
      };

      const safePanels = Array.isArray(panels) ? panels : [];
      const roleOptions = ['superadmin', 'admin', 'noc_engineering', 'operator', 'viewer'];
      const isAllChecked = safePanels.includes('all');

      let panelsHtml = `<div style="display:grid;grid-template-columns:1fr 1fr;gap:6px;max-height:220px;overflow-y:auto;border:1px solid var(--bd2);padding:10px;border-radius:6px;background:var(--bg3)">`;
      panelsHtml += `<label style="display:flex;align-items:center;gap:6px;font-size:11.5px;grid-column:1/-1;border-bottom:1px solid var(--bd);padding-bottom:6px;margin-bottom:4px;cursor:pointer;font-weight:700;color:var(--blue2)">
        <input type="checkbox" id="user-panel-all" ${isAllChecked ? 'checked' : ''} onchange="window.toggleAllUserPanels(this)">
        <span>✨ Semua Panel (Full Access)</span>
      </label>`;

      RBAC_PANEL_OPTIONS.forEach(p => {
        const isChecked = isAllChecked || safePanels.includes(p.key);
        panelsHtml += `<label style="display:flex;align-items:center;gap:6px;font-size:11.5px;cursor:pointer;user-select:none">
          <input type="checkbox" class="user-panel-chk" value="${this._esc(p.key)}" ${isChecked ? 'checked' : ''} onchange="window.updateUserPanelAllState()">
          <span>${this._esc(p.label)}</span>
        </label>`;
      });
      panelsHtml += `</div>`;

      const optionsHtml = roleOptions.map(r => {
        const disabled = (r === 'superadmin' && window.currentUserRole !== 'superadmin') ? 'disabled' : '';
        return `<option value="${this._esc(r)}" ${r === role ? 'selected' : ''} ${disabled}>${this._esc(r.toUpperCase())}</option>`;
      }).join('');

      const bodyHTML = `
        <div style="display:flex;flex-direction:column;gap:12px;padding:12px 20px;text-align:left">
          <div>
            <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Username</label>
            <input type="text" id="user-username" class="inp" value="${this._esc(username)}" placeholder="Masukkan username..." style="width:100%">
          </div>
          <div>
            <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Nama Tampilan (Display Name)</label>
            <input type="text" id="user-displayname" class="inp" value="${this._esc(displayName || '')}" placeholder="Nama lengkap..." style="width:100%">
          </div>
          <div>
            <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Avatar (Emoji/Initial)</label>
            <input type="text" id="user-avatar" class="inp" value="${this._esc(avatar || '')}" placeholder="Emoji atau inisial..." style="width:100%">
          </div>
          <div>
            <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">${isEdit ? 'Password Baru (kosongkan jika tidak diubah)' : 'Password'}</label>
            <input type="password" id="user-password" class="inp" placeholder="Min 8 char: huruf besar, kecil, angka, simbol..." style="width:100%">
          </div>
          <div>
            <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Role Akses</label>
            <select id="user-role" class="inp" style="width:100%">
              ${optionsHtml}
            </select>
          </div>
          <div style="border-top:1px solid var(--bd2);padding-top:10px;margin-top:6px">
            <h4 style="font-size:12px;font-weight:700;margin-bottom:8px;color:var(--blue2)"><i class="fa-solid fa-desktop"></i> Konfigurasi Tampilan Dashboard</h4>
            <div style="margin-bottom:8px">
              <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Dashboard Theme</label>
              <select id="user-theme" class="inp" style="width:100%">
                <option value="dark" ${theme === 'dark' ? 'selected' : ''}>DARK MODE (Sleek Dark)</option>
                <option value="light" ${theme === 'light' ? 'selected' : ''}>LIGHT MODE (Classic Light)</option>
              </select>
            </div>
            <div style="margin-bottom:8px">
              <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Landing Panel Default</label>
              <select id="user-landing" class="inp" style="width:100%">
                ${RBAC_PANEL_OPTIONS.map(p => `<option value="${this._esc(p.key)}" ${p.key === landing ? 'selected' : ''}>${this._esc(p.label)}</option>`).join('')}
              </select>
            </div>
            <div>
              <label class="inp-label" style="font-weight:600;margin-bottom:4px;display:block">Panel yang Terlihat di Menu</label>
              ${panelsHtml}
            </div>
          </div>
        </div>
      `;

      Modal.show(
        isEdit ? '✏️ Edit Pengguna' : '➕ Tambah Pengguna Baru',
        bodyHTML,
        [
          { label: 'Simpan', cls: 'btn-primary', fn: () => Panels.rbac.saveUser(username, isEdit) },
          { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() }
        ],
        '👤'
      );
      if (typeof window.updateUserPanelAllState === 'function') {
        window.updateUserPanelAllState();
      }
    },

    _isStrongPassword(pw) {
      return typeof pw === 'string' && pw.length >= 8 && /[A-Z]/.test(pw) && /[a-z]/.test(pw) && /[0-9]/.test(pw) && /[^A-Za-z0-9]/.test(pw);
    },

    async saveUser(origUsername, isEdit) {
      const newUsername = document.getElementById('user-username').value.trim();
      const displayName = document.getElementById('user-displayname').value.trim();
      const avatar = document.getElementById('user-avatar').value.trim();
      const password = document.getElementById('user-password').value;
      const roleName = document.getElementById('user-role').value;
      const theme = document.getElementById('user-theme').value;
      const landing_panel = document.getElementById('user-landing').value;

      if (!newUsername) {
        Notify.toast('⚠️ Input Error', 'Username wajib diisi', 'warn', 3000);
        return;
      }
      if (!isEdit && !password) {
        Notify.toast('⚠️ Input Error', 'Password wajib diisi untuk pengguna baru', 'warn', 3000);
        return;
      }
      if (password && !this._isStrongPassword(password)) {
        Notify.toast('⚠️ Password Lemah', 'Password minimal 8 karakter dan wajib mengandung huruf besar, huruf kecil, angka, dan simbol.', 'warn', 4500);
        return;
      }

      let visible_panels = [];
      const allMaster = document.getElementById('user-panel-all')?.checked;
      const chks = document.querySelectorAll('.user-panel-chk');
      const checkedChks = Array.from(chks).filter(c => c.checked).map(c => c.value);

      if (allMaster || checkedChks.length === chks.length) {
        visible_panels = ['all'];
      } else if (checkedChks.length > 0) {
        visible_panels = checkedChks;
      } else {
        visible_panels = ['overview'];
      }

      const settingsObj = {
        theme: theme,
        visible_panels: visible_panels,
        landing_panel: landing_panel
      };

      try {
        const resp = await this._request('/api/rbac/users', {
          method: 'POST',
          body: JSON.stringify({
            orig_username: isEdit ? origUsername : '',
            username: newUsername,
            password: password,
            role_name: roleName,
            display_name: displayName,
            avatar: avatar,
            dashboard_settings: JSON.stringify(settingsObj)
          })
        });

        if (this._isMutationSuccess(resp)) {
          Notify.toast('✅ Sukses', 'Pengguna berhasil disimpan', 'ok', 2500);
          Modal.close();
          await this.loadUsers();
          if (typeof loadUserProfile === 'function') loadUserProfile();
        } else {
          Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menyimpan pengguna'), 'warn', 4500);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },

    deleteUser(username) {
      const safeUser = this._esc(username);
      Modal.confirm(
        '🗑️ Hapus Pengguna',
        `Apakah Anda yakin ingin menghapus pengguna "${safeUser}"?`,
        async () => {
          try {
            const resp = await this._request(`/api/rbac/users/${encodeURIComponent(username)}`, { method: 'DELETE' });
            if (this._isMutationSuccess(resp)) {
              Notify.toast('✅ Sukses', `Pengguna ${safeUser} berhasil dihapus`, 'ok', 2500);
              Modal.close();
              Panels.rbac.loadUsers();
            } else {
              Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menghapus pengguna'), 'warn', 4500);
            }
          } catch (e) {
            Notify.toast('❌ Error', e.message, 'error', 3500);
          }
        }
      );
    },

    async save() {
      Notify.toast('💾 Saving', 'Menyimpan kebijakan RBAC...', 'info', 1500);

      const rows = {};
      document.querySelectorAll('.rbac-chk').forEach(chk => {
        const role = chk.getAttribute('data-role');
        const perm = chk.getAttribute('data-perm');
        if (!rows[role]) rows[role] = {};
        rows[role][perm] = chk.checked;
      });

      let successCount = 0;
      let totalCount = 0;
      const errors = [];

      try {
        for (const role of Object.keys(rows)) {
          if (role === 'admin' || role === 'superadmin') continue;
          totalCount++;

          const resp = await this._request('/api/rbac/policies', {
            method: 'POST',
            body: JSON.stringify({
              role_name: role,
              permissions: rows[role]
            })
          });

          if (this._isMutationSuccess(resp)) {
            successCount++;
          } else {
            errors.push(`${role}: ${this._extractError(resp, 'gagal disimpan')}`);
          }
        }

        if (successCount === totalCount) {
          Notify.toast('✅ RBAC', 'Semua kebijakan RBAC berhasil disimpan', 'ok', 2500);
          if (window.LogStreamer) LogStreamer.add('OK', 'RBAC', 'RBAC policies updated by operator');
          this.loadPolicies();
        } else {
          Notify.toast('⚠️ Gagal Simpan RBAC', errors.join(' | ') || 'Beberapa kebijakan gagal disimpan', 'warn', 5000);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },
});
