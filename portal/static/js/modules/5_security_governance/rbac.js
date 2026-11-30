/* modules/5_security_governance/rbac.js
 * Atomic Design — 3. Modules Layer (5_security_governance / rbac)
 * Contract: Consumes window.UI.{Atoms,Molecules,Organisms} & window.Services.{Data,WS,ApiInterceptor,JarvisAutoMic,JarvisDuplex}
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
const RBAC_PERMISSION_COLUMNS = [
  { key: 'all', label: 'Full Access (all)' },
  { key: 'access_config', label: 'Config' },
  { key: 'remote_access', label: 'Remote' },
  { key: 'restart_containers', label: 'Containers' },
  { key: 'access_governance', label: 'Governance' },
  { key: 'approval', label: 'HITL Approval' },
  { key: 'policy_override', label: 'Override' },
  { key: 'user_management', label: 'User Mgmt' },
  { key: 'view_audit', label: 'Audit' },
  { key: 'view_evidence', label: 'Evidence' },
  { key: 'view_decision_record', label: 'Decisions' },
  { key: 'view_kgraph', label: 'K-Graph' },
  { key: 'run_chaos_test', label: 'Chaos' },
  { key: 'dlq_recovery', label: 'DLQ' }
];

const RBAC_PANEL_OPTIONS = [
  { key: 'overview', label: 'Dashboard Overview' },
  { key: 'jarvis_voice_overview', label: 'JARVIS Voice Overview' },
  { key: 'exec_timeline', label: 'Execution Timeline' },
  { key: 'logs', label: 'Live System Logs' },
  { key: 'storage', label: 'Storage Stats' },
  { key: 'monitoring', label: 'Monitoring Live' },
  { key: 'fleet', label: 'Fleet Management' },
  { key: 'server', label: 'Server Health' },
  { key: 'fleet_config', label: 'Fleet Global Config' },
  { key: 'pchealth', label: 'PC Health' },
  { key: 'printer', label: 'Printer Status' },
  { key: 'agent_health', label: 'AI Agent Health' },
  { key: 'incident', label: 'Incident Triage' },
  { key: 'rca', label: 'Ground Truth & RCA' },
  { key: 'event_correlation', label: 'Event Correlation' },
  { key: 'unified_dag', label: 'Unified Graphs' },
  { key: 'ai', label: 'AI Panel Overview' },
  { key: 'ai_lifecycle_topology', label: 'AI Lifecycle Topology' },
  { key: 'models', label: 'Model Config' },
  { key: 'training', label: 'Training Feedback' },
  { key: 'ai_decision_logs', label: 'AI Decision Logs' },
  { key: 'playbooks', label: 'Playbook Studio' },
  { key: 'gov', label: 'AI Governance Center' },
  { key: 'rbac', label: 'RBAC Policies' },
  { key: 'security_policies', label: 'Security Policies' },
  { key: 'evidence', label: 'Evidence Explorer' },
  { key: 'kgraph', label: 'Knowledge Graph' },
  { key: 'knowledge_center', label: 'Knowledge Center (RAG & SOP)' },
  { key: 'smart_stream', label: 'Smart Stream Logs' },
  { key: 'chat', label: 'Live Chat' },
  { key: 'nats_subjects', label: 'NATS Subjects Telemetry' },
  { key: 'sop', label: 'SOP Lifecycle' },
  { key: 'activity', label: 'User Activity & Browser Logs' },
  { key: 'approval_queue', label: 'Approval Queue (HITL)' },
  { key: 'pending_verification', label: 'Pending Verification' },
  { key: 'rollback_history', label: 'Rollback History' },
  { key: 'failed_actions', label: 'Failed Actions (DLQ)' },
  { key: 'runtime_monitor', label: 'Runtime Engine Monitor' },
  { key: 'recovery_mode_config', label: 'Recovery Mode Config' },
  { key: 'learning_gate_policy', label: 'Learning Gate Policy' },
  { key: 'learning_gate_logs', label: 'Learning Gate Audit' },
  { key: 'schema_validation_logs', label: 'Schema Validation Logs' }
];

Object.assign(window.Panels, {

  rbac: {
    activeTab: null,
    _rolesCache: [],
    _usersCache: [],
    _overridesCache: [],
    _sessionPoliciesCache: [],
    _auditLogsCache: [],
    _loadedUsername: '',
    _loadedApiToken: '',

    _esc(s) {
      return String(s ?? '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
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
        if (resp.data.error) return String(resp.data.error);
        if (resp.data.message) return String(resp.data.message);
      }
      return resp.message || fallback || 'Terjadi kesalahan';
    },

    _isMutationSuccess(resp) {
      return Boolean(resp && resp.ok && resp.data && (resp.data.status === 'SUCCESS' || resp.data.success === true));
    },

    isRbacAdmin() {
      const role = String(window.currentUserRole || '').toLowerCase().trim();
      return role === 'superadmin' || role === 'admin';
    },

    applyRoleVisibility() {
      const isAdmin = this.isRbacAdmin();
      document.querySelectorAll('#p-rbac [data-rbac-admin="1"]').forEach(el => {
        el.style.display = isAdmin ? '' : 'none';
      });
      const badge = document.getElementById('rbac-access-badge');
      if (badge) {
        const roleLabel = String(window.currentUserRole || 'viewer').toUpperCase();
        badge.className = `tag ${isAdmin ? 'tag-blue' : 'tag-gray'}`;
        badge.textContent = isAdmin ? `${roleLabel} • Admin Full Access` : `${roleLabel} • Profile & Roles (Read-Only)`;
      }
    },

    _roleStyle(roleName) {
      const r = String(roleName || '').toLowerCase();
      if (r === 'superadmin') return { color: 'var(--red2)', tag: 'tag-red' };
      if (r === 'admin') return { color: 'var(--blue2)', tag: 'tag-blue' };
      if (r === 'noc_engineering') return { color: 'var(--cyan2)', tag: 'tag-cyan' };
      if (r === 'operator') return { color: 'var(--orange2)', tag: 'tag-orange' };
      return { color: 'var(--txt2)', tag: 'tag-gray' };
    },

    async load() {
      const ver = await this._request('/api/auth/verify');
      if (ver.ok && ver.data && ver.data.valid) {
        window.currentUserRole = ver.data.role || window.currentUserRole;
        window.currentUserId = ver.data.user_id || window.currentUserId;
      }
      this.applyRoleVisibility();
      const isAdmin = this.isRbacAdmin();
      const allowedNonAdmin = ['roles', 'profile'];
      let tab = this.activeTab || (isAdmin ? 'roles' : 'profile');
      if (!isAdmin && !allowedNonAdmin.includes(tab)) {
        tab = 'profile';
      }
      this.setTab(tab);
    },

    setTab(tabId) {
      this.applyRoleVisibility();
      const isAdmin = this.isRbacAdmin();
      const allowedNonAdmin = ['roles', 'profile'];
      if (!isAdmin && !allowedNonAdmin.includes(tabId)) {
        tabId = 'profile';
      }

      this.activeTab = tabId;
      document.querySelectorAll('.rbac-tab-content').forEach(el => {
        el.style.display = 'none';
      });
      const target = document.getElementById('rbac-tab-' + tabId);
      if (target) target.style.display = 'block';

      document.querySelectorAll('.rbac-tab-btn').forEach(btn => {
        const btnTab = btn.getAttribute('data-rbac-tab') || '';
        const isActive = btnTab === tabId || (!btnTab && btn.getAttribute('onclick')?.includes(`'${tabId}'`));
        btn.classList.toggle('active', isActive);
      });

      if (tabId === 'roles' || tabId === 'landing') {
        this.loadRoles();
      } else if (tabId === 'policies') {
        this.loadPolicies();
        this.loadUsers();
      } else if (tabId === 'templates') {
        this.loadRoleTemplate();
      } else if (tabId === 'overrides') {
        this.loadOverrides();
      } else if (tabId === 'profile') {
        this.loadMyProfile();
      } else if (tabId === 'session') {
        this.loadSessionPolicies();
      } else if (tabId === 'audit') {
        this.loadAuditLogs();
      }
    },

    async loadRoles() {
      const rolesTbody = document.getElementById('rbac-roles-tbody');
      const landingTbody = document.getElementById('rbac-landing-tbody');
      if (rolesTbody) {
        rolesTbody.innerHTML = '<tr><td colspan="5" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Memuat daftar role...</td></tr>';
      }
      if (landingTbody) {
        landingTbody.innerHTML = '<tr><td colspan="4" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Memuat konfigurasi landing...</td></tr>';
      }

      try {
        const resp = await this._request('/api/rbac/roles');
        if (!resp.ok || !Array.isArray(resp.data)) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat daftar role'));
          if (rolesTbody) rolesTbody.innerHTML = `<tr><td colspan="5" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          if (landingTbody) landingTbody.innerHTML = `<tr><td colspan="4" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }

        this._rolesCache = resp.data;
        if (rolesTbody) {
          rolesTbody.innerHTML = resp.data.map(r => {
            const st = this._roleStyle(r.role_name);
            const safeRole = this._esc(r.role_name);
            const safeDesc = this._esc(r.description);
            const safePath = this._esc(r.default_landing_path || '-');
            const safePanel = this._esc(r.default_landing_panel || 'overview');
            const timeoutMin = Number(r.session_timeout_minutes) || 0;
            const maxSess = Number(r.max_concurrent_sessions) || 0;
            const userCnt = Number(r.user_count) || 0;
            const mfaTag = r.enforce_mfa
              ? '<span class="tag tag-red" style="font-size:9.5px;margin-left:4px">MFA Enforced</span>'
              : '<span class="tag tag-gray" style="font-size:9.5px;margin-left:4px">MFA Opsional</span>';
            return `<tr>
              <td style="padding-left:12px;white-space:nowrap"><b style="color:${st.color}">${safeRole}</b></td>
              <td style="font-size:11.5px;color:var(--txt2)">${safeDesc}</td>
              <td style="white-space:nowrap"><span class="tag ${st.tag}">${safePath}</span> <small style="color:var(--txt3)">(${safePanel})</small></td>
              <td style="font-size:11.5px;white-space:nowrap">${timeoutMin} mnt • max ${maxSess} sesi ${mfaTag}</td>
              <td style="text-align:center"><span class="tag tag-blue">${userCnt}</span></td>
            </tr>`;
          }).join('');
        }

        if (landingTbody) {
          landingTbody.innerHTML = resp.data.map(r => {
            const st = this._roleStyle(r.role_name);
            const safeRole = this._esc(String(r.role_name || '').toUpperCase());
            const safePanel = this._esc(r.default_landing_panel || 'overview');
            const safePath = this._esc(r.default_landing_path || '-');
            const safeDesc = this._esc(r.description);
            return `<tr>
              <td style="padding-left:12px;white-space:nowrap"><b style="color:${st.color}">${safeRole}</b></td>
              <td><span class="tag tag-cyan">${safePanel}</span></td>
              <td><span class="tag ${st.tag}">${safePath}</span></td>
              <td style="font-size:11.5px;color:var(--txt2)">${safeDesc}</td>
            </tr>`;
          }).join('');
        }
      } catch (err) {
        const msg = this._esc(err.message || 'Gagal memuat role');
        if (rolesTbody) rolesTbody.innerHTML = `<tr><td colspan="5" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${msg}</td></tr>`;
        if (landingTbody) landingTbody.innerHTML = `<tr><td colspan="4" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${msg}</td></tr>`;
      }
    },

    async loadPolicies() {
      const tbody = document.getElementById('rbac-policies-tbody');
      if (!tbody) return;
      const colSpan = RBAC_PERMISSION_COLUMNS.length + 1;
      const theadRow = document.getElementById('rbac-policies-thead-row');
      if (theadRow) {
        theadRow.innerHTML = `<th style="width:150px;text-align:left;padding-left:12px;white-space:nowrap">Role Name</th>` +
          RBAC_PERMISSION_COLUMNS.map(col => `<th style="text-align:center;font-size:10.5px;white-space:nowrap;padding:6px 8px">${this._esc(col.label)}</th>`).join('');
      }
      tbody.innerHTML = `<tr><td colspan="${colSpan}" style="color:var(--txt2);font-size:11px;padding:12px;text-align:center">🔄 Loading RBAC policies...</td></tr>`;

      try {
        const resp = await this._request('/api/rbac/policies');
        if (!resp.ok || !Array.isArray(resp.data)) {
          const msg = this._esc(this._extractError(resp, 'Gagal memuat kebijakan RBAC'));
          tbody.innerHTML = `<tr><td colspan="${colSpan}" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ ${msg}</td></tr>`;
          return;
        }

        tbody.innerHTML = resp.data.map(p => {
          const role = String(p.role_name || '').toLowerCase();
          const perms = p.permissions || {};
          const isSuperOrAdmin = role === 'admin' || role === 'superadmin';
          const disabledAttr = isSuperOrAdmin ? 'disabled checked' : '';
          const safeRole = this._esc(role);

          const cellsHtml = RBAC_PERMISSION_COLUMNS.map(col => {
            const checked = perms[col.key] ? 'checked' : '';
            return `<td style="text-align:center"><input type="checkbox" class="rbac-chk" data-role="${safeRole}" data-perm="${this._esc(col.key)}" ${checked} ${disabledAttr}></td>`;
          }).join('');

          return `<tr>
            <td style="padding-left:12px;white-space:nowrap"><b style="color:var(--blue2);text-transform:uppercase">${safeRole}</b></td>
            ${cellsHtml}
          </tr>`;
        }).join('');
      } catch (err) {
        console.error(err);
        tbody.innerHTML = `<tr><td colspan="${colSpan}" style="color:var(--red);font-size:11px;padding:12px;text-align:center">❌ Error: ${this._esc(err.message)}</td></tr>`;
      }
    },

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

    async loadMyProfile() {
      try {
        const resp = await this._request('/api/auth/verify');
        if (!resp.ok || !resp.data || !resp.data.valid) {
          Notify.toast('⚠️ Sesi', this._extractError(resp, 'Gagal memuat profil pengguna'), 'warn', 3500);
          return;
        }

        const v = resp.data;
        const usernameEl = document.getElementById('prof-username');
        const displayEl = document.getElementById('prof-displayname');
        const avatarEl = document.getElementById('prof-avatar');
        const emailEl = document.getElementById('prof-email');
        const phoneEl = document.getElementById('prof-phone');
        const tgEl = document.getElementById('prof-telegram-chat-id');
        const apiTokenEl = document.getElementById('prof-apitoken');

        this._loadedUsername = v.user_id || '';
        this._loadedEmail = v.email || '';
        this._loadedPhone = v.phone_number || '';
        this._loadedTelegramChatId = v.telegram_chat_id || '';
        this._loadedApiToken = '';
        if (usernameEl) {
          usernameEl.value = v.user_id || '';
          usernameEl.disabled = false;
        }
        if (displayEl) displayEl.value = v.display_name || '';
        if (avatarEl) avatarEl.value = v.avatar || '';
        if (emailEl) emailEl.value = v.email || '';
        if (phoneEl) phoneEl.value = v.phone_number || '';
        if (tgEl) tgEl.value = v.telegram_chat_id || '';
        if (apiTokenEl) apiTokenEl.value = '';

        // Populate token only if administrator can read /api/rbac/users safely
        if (this.isRbacAdmin() && apiTokenEl) {
          const usersResp = await this._request('/api/rbac/users');
          if (usersResp.ok && Array.isArray(usersResp.data)) {
            const me = usersResp.data.find(u => u.username === v.user_id);
            if (me && me.api_token) {
              apiTokenEl.value = me.api_token;
              this._loadedApiToken = me.api_token;
            }
          }
        }

        await this.loadMfaStatus(v);
      } catch (err) {
        Notify.toast('❌ Error', 'Gagal memuat profil: ' + err.message, 'error', 3500);
      }
    },

    _mfaChannelDisplay(ch) {
      const c = String(ch || 'totp').toLowerCase();
      if (c === 'email') return 'Email (SMTP)';
      if (c === 'phone') return 'No. HP / WhatsApp';
      if (c === 'telegram') return 'Telegram Bot';
      return 'Authenticator (TOTP)';
    },

    _renderMfaUi(mfaEnabledOrObj, roleEnforcedArg) {
      const info = (mfaEnabledOrObj && typeof mfaEnabledOrObj === 'object')
        ? mfaEnabledOrObj
        : { mfa_enabled: Boolean(mfaEnabledOrObj), role_enforced: Boolean(roleEnforcedArg) };

      const mfaEnabled = Boolean(info.mfa_enabled);
      const roleEnforced = Boolean(info.role_enforced || info.mfa_enforced);
      const activeCh = String(info.mfa_channel || 'totp').toLowerCase();
      const maskedDest = info.mfa_destination_masked || '';
      this._activeMfaChannel = activeCh;
      this._activeMfaDestMasked = maskedDest;
      if (info.available_channels) {
        this._availableMfaChannels = info.available_channels;
      }

      const badge = document.getElementById('prof-mfa-badge');
      const setupBtn = document.getElementById('prof-mfa-setup-btn');
      const disableToggleBtn = document.getElementById('prof-mfa-disable-toggle-btn');
      const setupPanel = document.getElementById('prof-mfa-setup-panel');
      const disablePanel = document.getElementById('prof-mfa-disable-panel');

      if (badge) {
        if (mfaEnabled) {
          badge.className = 'tag tag-green';
          const chSuffix = ' (' + activeCh.toUpperCase() + (maskedDest ? ' • ' + maskedDest : '') + ')';
          badge.textContent = '🔒 2FA Aktif' + chSuffix + (roleEnforced ? ' · Wajib Policy' : '');
        } else if (roleEnforced) {
          badge.className = 'tag tag-orange';
          badge.textContent = '⚠️ Belum Aktif (Wajib Role Policy)';
        } else {
          badge.className = 'tag tag-gray';
          badge.textContent = '🔓 2FA Nonaktif';
        }
      }

      if (setupBtn) setupBtn.style.display = mfaEnabled ? 'none' : '';
      if (disableToggleBtn) {
        disableToggleBtn.style.display = mfaEnabled ? '' : 'none';
        disableToggleBtn.disabled = Boolean(roleEnforced);
        disableToggleBtn.title = roleEnforced ? 'Tidak dapat dinonaktifkan karena Enforce MFA aktif pada role Anda.' : '';
      }
      if (mfaEnabled && setupPanel) setupPanel.style.display = 'none';
      if (!mfaEnabled && disablePanel) disablePanel.style.display = 'none';
    },

    async loadMfaStatus(fallbackVerify) {
      const resp = await this._request('/api/auth/mfa/status');
      if (resp.ok && resp.data) {
        if (typeof resp.data.email === 'string') this._loadedEmail = resp.data.email;
        if (typeof resp.data.phone_number === 'string') this._loadedPhone = resp.data.phone_number;
        if (typeof resp.data.telegram_chat_id === 'string') this._loadedTelegramChatId = resp.data.telegram_chat_id;
        this._renderMfaUi(resp.data);
        return;
      }
      if (fallbackVerify) {
        this._renderMfaUi(fallbackVerify);
      }
    },

    async selectMfaChannel(ch, skipFetch) {
      const channel = String(ch || 'email').toLowerCase();
      this._selectedMfaChannel = channel;

      document.querySelectorAll('.prof-mfa-ch-btn').forEach(btn => {
        const isSel = btn.getAttribute('data-mfa-ch') === channel;
        btn.classList.toggle('btn-primary', isSel);
        btn.classList.toggle('btn-ghost', !isSel);
      });

      const otpBox = document.getElementById('prof-mfa-otp-box');
      const totpBox = document.getElementById('prof-mfa-totp-box');
      const destLabel = document.getElementById('prof-mfa-dest-label');
      const destEl = document.getElementById('prof-mfa-destination');
      const statusEl = document.getElementById('prof-mfa-provider-status');
      const sentHint = document.getElementById('prof-mfa-otp-sent-hint');
      if (sentHint) { sentHint.style.display = 'none'; sentHint.textContent = ''; }

      if (channel === 'totp') {
        if (otpBox) otpBox.style.display = 'none';
        if (totpBox) totpBox.style.display = 'block';
        const secEl = document.getElementById('prof-mfa-secret');
        if (!skipFetch && (!secEl || !secEl.value)) {
          const resp = await this._request('/api/auth/mfa/setup', {
            method: 'POST',
            body: JSON.stringify({ channel: 'totp' })
          });
          if (resp.ok && resp.data && resp.data.secret) {
            if (secEl) secEl.value = resp.data.secret || '';
            const uriEl = document.getElementById('prof-mfa-uri');
            if (uriEl) uriEl.value = resp.data.otpauth_url || '';
          } else {
            Notify.toast('⚠️ Gagal Setup TOTP', this._extractError(resp, 'Gagal membuat secret TOTP'), 'warn', 4000);
          }
        }
        return;
      }

      if (otpBox) otpBox.style.display = 'block';
      if (totpBox) totpBox.style.display = 'none';

      let presetVal = '';
      if (channel === 'email') {
        if (destLabel) destLabel.textContent = 'Alamat Email Tujuan OTP';
        if (destEl) destEl.placeholder = 'operator@perusahaan.com';
        presetVal = (document.getElementById('prof-email')?.value || this._loadedEmail || '').trim();
      } else if (channel === 'phone') {
        if (destLabel) destLabel.textContent = 'Nomor HP / WhatsApp Tujuan OTP';
        if (destEl) destEl.placeholder = '+628123456789 atau 08123456789';
        presetVal = (document.getElementById('prof-phone')?.value || this._loadedPhone || '').trim();
      } else if (channel === 'telegram') {
        if (destLabel) destLabel.textContent = 'Telegram Chat ID Tujuan OTP';
        if (destEl) destEl.placeholder = 'Chat ID angka (misal 123456789)';
        presetVal = (document.getElementById('prof-telegram-chat-id')?.value || this._loadedTelegramChatId || '').trim();
      }
      if (destEl) destEl.value = presetVal;

      const avail = (this._availableMfaChannels && this._availableMfaChannels[channel]) === true;
      if (statusEl) {
        if (avail) {
          statusEl.style.color = 'var(--green)';
          statusEl.textContent = '✅ Provider ' + this._mfaChannelDisplay(channel) + ' siap. Masukkan tujuan di bawah lalu klik Kirim Kode OTP.';
        } else {
          statusEl.style.color = 'var(--orange2)';
          if (channel === 'email') {
            statusEl.textContent = '⚠️ SMTP Email belum dikonfigurasi di .env server (wajib SMTP_HOST, SMTP_USER, SMTP_PASS, SMTP_FROM). Anda tetap dapat memilih Telegram Bot atau TOTP jika sudah aktif.';
          } else if (channel === 'phone') {
            statusEl.textContent = '⚠️ Gateway WhatsApp/SMS belum dikonfigurasi di .env server (wajib WHATSAPP_API_URL & WHATSAPP_API_TOKEN).';
          } else {
            statusEl.textContent = '⚠️ TELEGRAM_BOT_TOKEN belum dikonfigurasi di .env server.';
          }
        }
      }
    },

    async setupMfa() {
      const ch = this._selectedMfaChannel || 'email';
      const resp = await this._request('/api/auth/mfa/setup', {
        method: 'POST',
        body: JSON.stringify({ channel: ch })
      });
      if (!resp.ok || !resp.data) {
        Notify.toast('⚠️ Gagal Setup 2FA', this._extractError(resp, 'Gagal memulai setup 2FA'), 'warn', 4000);
        return;
      }
      if (resp.data.available_channels) this._availableMfaChannels = resp.data.available_channels;
      if (typeof resp.data.email === 'string' && resp.data.email) this._loadedEmail = resp.data.email;
      if (typeof resp.data.phone_number === 'string' && resp.data.phone_number) this._loadedPhone = resp.data.phone_number;
      if (typeof resp.data.telegram_chat_id === 'string' && resp.data.telegram_chat_id) this._loadedTelegramChatId = resp.data.telegram_chat_id;

      const secEl = document.getElementById('prof-mfa-secret');
      const uriEl = document.getElementById('prof-mfa-uri');
      const codeEl = document.getElementById('prof-mfa-enable-code');
      const pwEl = document.getElementById('prof-mfa-enable-password');
      const setupPanel = document.getElementById('prof-mfa-setup-panel');
      const disablePanel = document.getElementById('prof-mfa-disable-panel');

      if (secEl) secEl.value = resp.data.secret || '';
      if (uriEl) uriEl.value = resp.data.otpauth_url || '';
      if (codeEl) codeEl.value = '';
      if (pwEl) pwEl.value = '';
      if (disablePanel) disablePanel.style.display = 'none';
      if (setupPanel) setupPanel.style.display = 'block';
      await this.selectMfaChannel(ch, ch === 'totp' && Boolean(resp.data.secret));
    },

    _startOtpButtonCooldown(btnEl, defaultLabel) {
      if (!btnEl) return;
      let sec = 30;
      btnEl.disabled = true;
      btnEl.textContent = defaultLabel + ' (' + sec + 's)';
      const iv = setInterval(() => {
        sec -= 1;
        if (sec <= 0 || !document.body.contains(btnEl)) {
          clearInterval(iv);
          btnEl.disabled = false;
          btnEl.textContent = defaultLabel;
        } else {
          btnEl.textContent = defaultLabel + ' (' + sec + 's)';
        }
      }, 1000);
    },

    async sendEnrollOtp() {
      const channel = this._selectedMfaChannel || 'email';
      if (channel === 'totp') {
        Notify.toast('ℹ️ Info', 'Untuk metode TOTP, ambil kode langsung dari Authenticator app.', 'info', 3000);
        return;
      }
      const destination = (document.getElementById('prof-mfa-destination')?.value || '').trim();
      if (!destination) {
        Notify.toast('⚠️ Validasi', 'Isi alamat Email, Nomor HP, atau Chat ID Telegram tujuan terlebih dahulu.', 'warn', 3500);
        return;
      }
      const btnEl = document.getElementById('prof-mfa-send-otp-btn');
      const sentHint = document.getElementById('prof-mfa-otp-sent-hint');
      if (btnEl) {
        btnEl.disabled = true;
        btnEl.textContent = 'Mengirim...';
      }
      const resp = await this._request('/api/auth/mfa/send-otp', {
        method: 'POST',
        body: JSON.stringify({ channel, destination, purpose: 'enroll' })
      });
      if (resp.ok && resp.data && resp.data.success) {
        const msg = resp.data.message || ('Kode OTP terkirim ke ' + (resp.data.destination_masked || destination));
        Notify.toast('📨 OTP Terkirim', msg, 'ok', 4500);
        if (sentHint) {
          sentHint.style.display = 'block';
          sentHint.textContent = '✅ ' + msg;
        }
        this._startOtpButtonCooldown(btnEl, '📨 Kirim Kode OTP');
        document.getElementById('prof-mfa-enable-code')?.focus();
      } else {
        if (btnEl) {
          btnEl.disabled = false;
          btnEl.textContent = '📨 Kirim Kode OTP';
        }
        if (sentHint) sentHint.style.display = 'none';
        Notify.toast('⚠️ Gagal Kirim OTP', this._extractError(resp, 'Gagal mengirim kode OTP'), 'warn', 5500);
      }
    },

    async sendDisableOtp() {
      const btnEl = document.getElementById('prof-mfa-send-disable-otp-btn');
      if (btnEl) {
        btnEl.disabled = true;
        btnEl.textContent = 'Mengirim...';
      }
      const resp = await this._request('/api/auth/mfa/send-otp', {
        method: 'POST',
        body: JSON.stringify({ purpose: 'disable' })
      });
      if (resp.ok && resp.data && resp.data.success) {
        Notify.toast('📨 OTP Terkirim', resp.data.message || 'Kode OTP penonaktifan telah dikirim.', 'ok', 4000);
        this._startOtpButtonCooldown(btnEl, '📨 Kirim OTP Penonaktifan');
      } else {
        if (btnEl) {
          btnEl.disabled = false;
          btnEl.textContent = '📨 Kirim OTP Penonaktifan';
        }
        Notify.toast('⚠️ Gagal Kirim OTP', this._extractError(resp, 'Gagal mengirim OTP penonaktifan'), 'warn', 4500);
      }
    },

    cancelSetupMfa() {
      const setupPanel = document.getElementById('prof-mfa-setup-panel');
      const secEl = document.getElementById('prof-mfa-secret');
      const uriEl = document.getElementById('prof-mfa-uri');
      const codeEl = document.getElementById('prof-mfa-enable-code');
      const pwEl = document.getElementById('prof-mfa-enable-password');
      const sentHint = document.getElementById('prof-mfa-otp-sent-hint');
      if (setupPanel) setupPanel.style.display = 'none';
      if (secEl) secEl.value = '';
      if (uriEl) uriEl.value = '';
      if (codeEl) codeEl.value = '';
      if (pwEl) pwEl.value = '';
      if (sentHint) { sentHint.style.display = 'none'; sentHint.textContent = ''; }
    },

    async enableMfa() {
      const channel = this._selectedMfaChannel || 'totp';
      const destination = channel === 'totp' ? '' : (document.getElementById('prof-mfa-destination')?.value || '').trim();
      const code = (document.getElementById('prof-mfa-enable-code')?.value || '').trim();
      const password = document.getElementById('prof-mfa-enable-password')?.value || '';
      if (!code || !password) {
        Notify.toast('⚠️ Validasi', 'Masukkan kode OTP 6-digit dan Password Anda saat ini.', 'warn', 3500);
        return;
      }

      const resp = await this._request('/api/auth/mfa/enable', {
        method: 'POST',
        body: JSON.stringify({ channel, destination, code, password })
      });
      if (this._isMutationSuccess(resp)) {
        const newToken = (resp && resp.data && resp.data.token) || (resp && resp.token);
        if (newToken) {
          sessionStorage.setItem('noc_jwt_token', newToken);
          sessionStorage.setItem('noc_auth', '1');
          localStorage.removeItem('noc_jwt_token');
        }
        window.__mfaEnrollmentLocked = false;
        const lockBanner = document.getElementById('mfa-enrollment-lock-banner');
        if (lockBanner) lockBanner.remove();
        Notify.toast('✅ 2FA Aktif', '2FA (' + this._mfaChannelDisplay(channel) + ') berhasil diaktifkan. Menghubungkan ulang WebSocket...', 'ok', 3500);
        this.cancelSetupMfa();
        await this.loadMyProfile();
        if (window.WSService && typeof window.WSService.reconnect === 'function') {
          window.WSService.reconnect();
        }
        if (window.NocChat && typeof window.NocChat.connectWS === 'function') {
          window.NocChat.connectWS();
        }
      } else {
        Notify.toast('⚠️ Gagal Aktivasi 2FA', this._extractError(resp, 'Kode OTP atau password tidak valid'), 'warn', 4500);
      }
    },

    toggleDisableMfaPanel(show) {
      const disablePanel = document.getElementById('prof-mfa-disable-panel');
      const setupPanel = document.getElementById('prof-mfa-setup-panel');
      const otpRow = document.getElementById('prof-mfa-disable-otp-row');
      const otpHint = document.getElementById('prof-mfa-disable-hint');
      const pwEl = document.getElementById('prof-mfa-disable-password');
      const codeEl = document.getElementById('prof-mfa-disable-code');
      if (pwEl) pwEl.value = '';
      if (codeEl) codeEl.value = '';
      if (otpRow) {
        const ch = this._activeMfaChannel || 'totp';
        if (ch !== 'totp') {
          otpRow.style.display = 'flex';
          if (otpHint) {
            otpHint.textContent = 'Kirim kode OTP konfirmasi ke ' + this._mfaChannelDisplay(ch) + (this._activeMfaDestMasked ? ' (' + this._activeMfaDestMasked + ')' : '') + '.';
          }
        } else {
          otpRow.style.display = 'none';
        }
      }
      if (show && setupPanel) setupPanel.style.display = 'none';
      if (disablePanel) disablePanel.style.display = show ? 'block' : 'none';
    },

    async disableMfa() {
      const password = document.getElementById('prof-mfa-disable-password')?.value || '';
      const code = (document.getElementById('prof-mfa-disable-code')?.value || '').trim();
      if (!password || !code) {
        Notify.toast('⚠️ Validasi', 'Masukkan Password saat ini dan kode OTP 6-digit untuk menonaktifkan 2FA.', 'warn', 4000);
        return;
      }

      const resp = await this._request('/api/auth/mfa/disable', {
        method: 'POST',
        body: JSON.stringify({ password, code })
      });
      if (this._isMutationSuccess(resp)) {
        Notify.toast('✅ 2FA Dinonaktifkan', 'Two-Factor Authentication telah dinonaktifkan.', 'ok', 3000);
        this.toggleDisableMfaPanel(false);
        await this.loadMfaStatus();
      } else {
        Notify.toast('⚠️ Gagal Nonaktifkan 2FA', this._extractError(resp, 'Gagal menonaktifkan 2FA'), 'warn', 4500);
      }
    },

    async saveMyProfile() {
      const usernameEl = document.getElementById('prof-username');
      const displayName = (document.getElementById('prof-displayname')?.value || '').trim();
      const username = (usernameEl?.value || '').trim();
      const avatar = (document.getElementById('prof-avatar')?.value || '').trim();
      const email = (document.getElementById('prof-email')?.value || '').trim();
      const phoneNumber = (document.getElementById('prof-phone')?.value || '').trim();
      const telegramChatId = (document.getElementById('prof-telegram-chat-id')?.value || '').trim();
      const oldPassword = document.getElementById('prof-oldpassword')?.value || '';
      const newPassword = document.getElementById('prof-newpassword')?.value || '';
      const apiTokenInput = document.getElementById('prof-apitoken');
      const apiTokenRaw = apiTokenInput ? apiTokenInput.value.trim() : '';

      if (!username) {
        Notify.toast('⚠️ Validasi', 'Username tidak boleh kosong.', 'warn', 3500);
        return;
      }

      const isChangingUsername = Boolean(this._loadedUsername && username !== this._loadedUsername);
      const isChangingPassword = newPassword.length > 0;
      const isChangingApiToken = Boolean(apiTokenRaw && apiTokenRaw !== this._loadedApiToken);

      if ((isChangingUsername || isChangingPassword || isChangingApiToken) && !oldPassword) {
        Notify.toast('⚠️ Validasi', 'Password Lama wajib diisi saat mengubah username, password, atau API Token.', 'warn', 4000);
        return;
      }
      if (isChangingPassword && !this._isStrongPassword(newPassword)) {
        Notify.toast('⚠️ Password Lemah', 'Password baru minimal 8 karakter dan wajib mengandung huruf besar, huruf kecil, angka, dan simbol.', 'warn', 4500);
        return;
      }

      try {
        const resp = await this._request('/api/auth/profile', {
          method: 'POST',
          body: JSON.stringify({
            display_name: displayName,
            username: username,
            avatar: avatar,
            email: email,
            phone_number: phoneNumber,
            telegram_chat_id: telegramChatId,
            old_password: oldPassword,
            new_password: newPassword,
            api_token: isChangingApiToken ? apiTokenRaw : ''
          })
        });

        if (this._isMutationSuccess(resp)) {
          const d = resp.data || {};
          if (d.token) {
            sessionStorage.setItem('noc_jwt_token', d.token);
          }
          if (d.user_id) {
            sessionStorage.setItem('user_id', d.user_id);
            window.currentUserId = d.user_id;
            this._loadedUsername = d.user_id;
          } else {
            this._loadedUsername = username;
          }
          if (isChangingApiToken) {
            this._loadedApiToken = apiTokenRaw;
          }
          Notify.toast('✅ Sukses', 'Profil berhasil disimpan.', 'ok', 2500);
          const oldEl = document.getElementById('prof-oldpassword');
          const newEl = document.getElementById('prof-newpassword');
          if (oldEl) oldEl.value = '';
          if (newEl) newEl.value = '';
          if (typeof loadUserProfile === 'function') loadUserProfile();
        } else {
          Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menyimpan profil'), 'warn', 4500);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },

    generateApiToken() {
      const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
      let token = 'NOC_AGENT_';
      if (window.crypto && typeof window.crypto.getRandomValues === 'function') {
        const bytes = new Uint8Array(32);
        window.crypto.getRandomValues(bytes);
        for (let i = 0; i < bytes.length; i++) {
          token += chars.charAt(bytes[i] % chars.length);
        }
      } else {
        Notify.toast('⚠️ Browser Error', 'Web Crypto API tidak tersedia untuk generate token aman.', 'warn', 4000);
        return;
      }
      const el = document.getElementById('prof-apitoken');
      if (el) el.value = token;
      Notify.toast('🔑 API Token', 'API Token aman berhasil di-generate. Masukkan Password Lama & klik Simpan Profil untuk mengaktifkan token.', 'ok', 4000);
    },

    logoutAllDevices() {
      Modal.confirm(
        '⚠️ Logout Semua Device',
        'Apakah Anda yakin ingin melakukan force logout ke seluruh device yang terhubung dengan akun Anda? Sesi saat ini juga akan berakhir.',
        async () => {
          try {
            await this._request('/api/auth/logout_all', { method: 'POST' });
          } catch (e) {
            console.error('Logout all error', e);
          }
          localStorage.setItem('explicit_logout', '1');
          sessionStorage.setItem('explicit_logout', '1');
          sessionStorage.clear();
          localStorage.removeItem('noc_jwt_token');
          localStorage.removeItem('noc_auth');
          window.currentUserRole = null;
          window.currentUserId = null;
          Notify.toast('🔒 Force Logout', 'Seluruh sesi device dihentikan, silakan login kembali...', 'info', 2000);
          setTimeout(() => window.location.reload(), 1200);
        }
      );
    },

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
  }

});

window.Modules["5_security_governance"]["rbac"] = window.Panels;
