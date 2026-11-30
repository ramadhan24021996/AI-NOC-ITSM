/* modules/5_security_governance/rbac-templates-overrides.js — Dashboard Layouts & Overrides */
Object.assign(window.Panels.rbac, {
    _collectRoleTemplateWidgets(listEl) {
      const rows = listEl ? listEl.querySelectorAll('.li-row') : [];
      const widgets = [];
      rows.forEach(row => {
        const spanSel = row.querySelector('.template-widget-span');
        const visChk = row.querySelector('.template-widget-visible');
        if (spanSel && visChk) {
          widgets.push({
            id: spanSel.getAttribute('data-widget-id'),
            col_span: parseInt(spanSel.value, 10) || 1,
            visible: visChk.checked,
            favorite: row.getAttribute('data-favorite') === '1'
          });
        }
      });
      return widgets;
    },

    _renderRoleTemplateWidgets(listEl, role, widgets) {
      listEl.innerHTML = widgets.map((w, idx) => {
        const safeId = this._esc(w.id);
        const label = this._esc(String(w.id || '').replace(/^widget-/, '').toUpperCase());
        return `<div class="li-row" data-favorite="${w.favorite ? '1' : '0'}" style="display:flex; justify-content:space-between; align-items:center; background:var(--glass); border-radius:6px; padding:8px 12px; margin-bottom:4px">
          <div style="display:flex; align-items:center; gap:8px">
            <span style="color:var(--txt3); font-size:10px; font-weight:700">#${idx + 1}</span>
            <span style="font-size:12.5px; font-weight:600; color:var(--txt)">${label}</span>
            ${w.favorite ? '<span title="Pinned Favorite" style="font-size:11px">⭐</span>' : ''}
          </div>
          <div style="display:flex; align-items:center; gap:12px">
            <label style="font-size:11px; color:var(--txt2); display:flex; align-items:center; gap:4px">
              Col Span:
              <select class="inp template-widget-span" data-widget-id="${safeId}" style="width:50px; padding:2px">
                <option value="1" ${Number(w.col_span) === 1 ? 'selected' : ''}>1</option>
                <option value="2" ${Number(w.col_span) === 2 ? 'selected' : ''}>2</option>
                <option value="3" ${Number(w.col_span) === 3 ? 'selected' : ''}>3</option>
                <option value="4" ${Number(w.col_span) === 4 ? 'selected' : ''}>4</option>
              </select>
            </label>
            <label style="font-size:11px; color:var(--txt2); display:flex; align-items:center; gap:4px">
              <input type="checkbox" class="template-widget-visible" data-widget-id="${safeId}" ${w.visible ? 'checked' : ''}> Visible
            </label>
            <button class="btn btn-ghost btn-xs" onclick="Panels.rbac.moveTemplateWidgetByIdx(${idx}, -1)" ${idx === 0 ? 'disabled' : ''}>▲</button>
            <button class="btn btn-ghost btn-xs" onclick="Panels.rbac.moveTemplateWidgetByIdx(${idx}, 1)" ${idx === widgets.length - 1 ? 'disabled' : ''}>▼</button>
          </div>
        </div>`;
      }).join('');
    },

    async loadRoleTemplate() {
      const role = document.getElementById('template-role-select')?.value;
      const listEl = document.getElementById('role-template-widgets-list');
      if (!listEl || !role) return;
      listEl.innerHTML = '<div style="color:var(--txt2);font-size:11px;padding:8px">Loading template widgets...</div>';

      try {
        const resp = await this._request(`/api/dashboard/layout?role_name=${encodeURIComponent(role)}`);
        if (!resp.ok || !resp.data || !resp.data.layout) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat template layout'));
          listEl.innerHTML = `<div style="color:var(--red);font-size:11px;padding:8px">❌ ${msg}</div>`;
          return;
        }

        const widgets = typeof resp.data.layout === 'string' ? JSON.parse(resp.data.layout) : resp.data.layout;
        this._renderRoleTemplateWidgets(listEl, role, Array.isArray(widgets) ? widgets : []);
      } catch (err) {
        listEl.innerHTML = `<div style="color:var(--red);font-size:11px;padding:8px">Error: ${this._esc(err.message)}</div>`;
      }
    },

    moveTemplateWidgetByIdx(idx, dir) {
      const role = document.getElementById('template-role-select')?.value || '';
      this.moveTemplateWidget(role, idx, dir);
    },

    moveTemplateWidget(role, idx, dir) {
      const listEl = document.getElementById('role-template-widgets-list');
      if (!listEl) return;
      const widgets = this._collectRoleTemplateWidgets(listEl);
      const targetIdx = idx + dir;
      if (targetIdx < 0 || targetIdx >= widgets.length) return;
      const temp = widgets[idx];
      widgets[idx] = widgets[targetIdx];
      widgets[targetIdx] = temp;
      this._renderRoleTemplateWidgets(listEl, role, widgets);
    },

    async saveRoleTemplate() {
      const role = document.getElementById('template-role-select')?.value;
      try {
        const listEl = document.getElementById('role-template-widgets-list');
        if (!listEl) return;
        const widgets = this._collectRoleTemplateWidgets(listEl);
        if (widgets.length === 0) return;

        const resp = await this._request('/api/dashboard/layout/save', {
          method: 'POST',
          body: JSON.stringify({
            target_type: 'role',
            target_name: role,
            layout: JSON.stringify(widgets)
          })
        });
        if (this._isMutationSuccess(resp)) {
          Notify.toast('✅ Sukses', 'Template role berhasil diperbarui', 'ok', 2500);
          this.loadRoleTemplate();
        } else {
          Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menyimpan template'), 'warn', 4000);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },

    async resetRoleTemplate() {
      const role = document.getElementById('template-role-select')?.value || '';
      const safeRole = this._esc(role);
      Modal.confirm(
        '🔄 Reset Template',
        `Apakah Anda yakin ingin mereset layout template role "${safeRole}" ke default system?`,
        async () => {
          try {
            const resp = await this._request('/api/dashboard/layout/reset', {
              method: 'POST',
              body: JSON.stringify({
                target_type: 'role',
                target_name: role
              })
            });
            if (this._isMutationSuccess(resp)) {
              Notify.toast('✅ Sukses', 'Template berhasil di-reset', 'ok', 2500);
              Modal.close();
              this.loadRoleTemplate();
            } else {
              Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal mereset template'), 'warn', 4000);
            }
          } catch (e) {
            Notify.toast('❌ Error', e.message, 'error', 3500);
          }
        }
      );
    },

    async loadOverrides() {
      const tbody = document.getElementById('rbac-overrides-tbody');
      if (!tbody) return;
      tbody.innerHTML = '<tr><td colspan="3" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Loading overrides...</td></tr>';

      try {
        const resp = await this._request('/api/dashboard/layout/overrides');
        if (!resp.ok) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat overrides'));
          tbody.innerHTML = `<tr><td colspan="3" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }
        const overrides = Array.isArray(resp.data) ? resp.data : [];
        this._overridesCache = overrides;
        if (overrides.length === 0) {
          tbody.innerHTML = '<tr><td colspan="3" style="color:var(--txt3);font-size:11.5px;padding:12px;text-align:center">ℹ️ Tidak ada user override aktif saat ini. Semua user menggunakan fallback role template.</td></tr>';
          return;
        }

        tbody.innerHTML = overrides.map((o, idx) => {
          const t = o.updated_at ? new Date(o.updated_at).toLocaleString() : '-';
          return `<tr>
            <td style="padding-left:12px"><b>${this._esc(o.username)}</b></td>
            <td>${this._esc(t)}</td>
            <td style="text-align:center">
              <button class="btn btn-danger btn-xs" onclick="Panels.rbac.deleteOverrideByIdx(${idx})">🗑️ Reset Override</button>
            </td>
          </tr>`;
        }).join('');
      } catch (err) {
        tbody.innerHTML = `<tr><td colspan="3" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${this._esc(err.message)}</td></tr>`;
      }
    },

    deleteOverrideByIdx(idx) {
      const o = (this._overridesCache || [])[idx];
      if (o && o.username) {
        this.deleteOverride(o.username);
      }
    },

    async deleteOverride(username) {
      const safeUser = this._esc(username);
      Modal.confirm(
        '🗑️ Hapus Override',
        `Apakah Anda yakin ingin menghapus kustomisasi layout user "${safeUser}"? Tampilan akan kembali mengikuti default template dari rolenya.`,
        async () => {
          try {
            const resp = await this._request('/api/dashboard/layout/reset', {
              method: 'POST',
              body: JSON.stringify({
                target_type: 'user',
                target_name: username
              })
            });
            if (this._isMutationSuccess(resp)) {
              Notify.toast('✅ Sukses', 'Kustomisasi layout user berhasil di-reset', 'ok', 2500);
              Modal.close();
              this.loadOverrides();
            } else {
              Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal mereset layout'), 'warn', 4000);
            }
          } catch (err) {
            Notify.toast('❌ Error', err.message, 'error', 3500);
          }
        }
      );
    },
});
