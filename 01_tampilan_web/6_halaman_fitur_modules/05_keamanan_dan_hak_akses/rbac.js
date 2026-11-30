/* modules/5_security_governance/rbac.js — Core RBAC Config, Roles & Policies */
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
  }
});
