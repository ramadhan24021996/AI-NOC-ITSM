/* modules/5_security_governance/governance.js — Atomic Design Modules Layer (5_security_governance / gov core) */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
window.Panels.gov = window.Panels.gov || {};
Object.assign(window.Panels.gov, {
  activeTab: 'metrics',

  _autoRefreshTimer: null,

  _wsInitialized: false,

  _lastRecoveryMode: 'HITL',

  _pendingRejectItem: null,

  _lastBaselineSnap: null,

  _esc(val) {
          if (typeof window._esc === 'function') return window._esc(val);
          return String(val ?? '')
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
        },

  _dataSvc() {
          return (window.Services && window.Services.Data) || DataService;
        },

  async _api(endpoint, opts = {}) {
          const svc = this._dataSvc();
          if (svc && typeof svc.fetchWithStatus === 'function') {
            return svc.fetchWithStatus(endpoint, opts);
          }
          const data = await svc.fetch(endpoint, opts);
          return { ok: data !== null, status: data !== null ? 200 : 0, data, message: data ? 'OK' : 'Request failed' };
        },

  _updateSyncTime() {
          const el = document.getElementById('gov-last-sync');
          if (el) {
            el.textContent = 'Sync: ' + new Date().toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
          }
        },

  _initWSListeners() {
          if (this._wsInitialized) return;
          const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
          if (!bus || typeof bus.on !== 'function') return;
          this._wsInitialized = true;

          bus.on('ws:status', (s) => this._syncWsBadge(s));
          bus.on('ws:connected', () => this._syncWsBadge('online'));
          bus.on('ws:disconnected', () => this._syncWsBadge('offline'));

          const handleGovEvent = () => {
            if (!document.getElementById('p-gov')?.classList.contains('active')) return;
            const rejectModal = document.getElementById('gov-reject-modal');
            if (rejectModal && rejectModal.style.display === 'flex') return;
            this.load(false);
          };
          bus.on('governance:updated', handleGovEvent);
          bus.on('incident:verified', handleGovEvent);
          bus.on('incident:status_changed', handleGovEvent);
        },

  _syncWsBadge(explicitState) {
          const badge = document.getElementById('gov-ws-badge');
          if (!badge) return;
          let state = explicitState;
          if (!state) {
            const ws = (window.Services && window.Services.WS) || (typeof WSService !== 'undefined' ? WSService : null);
            const sock = ws && ws.socket;
            if (sock && sock.readyState === WebSocket.OPEN) state = 'online';
            else if (sock && sock.readyState === WebSocket.CONNECTING) state = 'connecting';
            else state = 'offline';
          }
          if (state === 'online') {
            badge.className = 'tag tag-green';
            badge.innerHTML = '<i class="fa-solid fa-signal"></i> WS Live Active';
          } else if (state === 'connecting') {
            badge.className = 'tag tag-orange';
            badge.innerHTML = '<i class="fa-solid fa-spinner fa-spin"></i> WS Connecting';
          } else {
            badge.className = 'tag tag-red';
            badge.innerHTML = '<i class="fa-solid fa-triangle-exclamation"></i> WS Offline';
          }
        },

  startAutoRefresh() {
          this._initWSListeners();
          this._syncWsBadge();
          this.stopAutoRefresh();
          this._autoRefreshTimer = setInterval(() => {
            if (document.hidden) return;
            if (!document.getElementById('p-gov')?.classList.contains('active')) return;
            const rejectModal = document.getElementById('gov-reject-modal');
            if (rejectModal && rejectModal.style.display === 'flex') return;
            this.load(false);
          }, 15000);
        },

  stopAutoRefresh() {
          if (this._autoRefreshTimer) {
            clearInterval(this._autoRefreshTimer);
            this._autoRefreshTimer = null;
          }
        },

  setTab(tabId) {
          const allowedTabs = ['metrics', 'explainability', 'hitl', 'policy', 'chaos', 'orr'];
          this.activeTab = allowedTabs.includes(tabId) ? tabId : 'metrics';

          const tabs = document.querySelectorAll('#p-gov .gov-tab-content');
          tabs.forEach(el => {
            el.style.setProperty('display', 'none', 'important');
          });
          const target = document.getElementById('gov-tab-' + this.activeTab);
          if (target) {
            target.style.setProperty('display', 'block', 'important');
          } else if (tabs.length > 0) {
            tabs[0].style.setProperty('display', 'block', 'important');
          }

          document.querySelectorAll('#p-gov .gov-tab-btn').forEach(btn => {
            const btnTab = btn.getAttribute('data-tab') || '';
            const onclickAttr = btn.getAttribute('onclick') || '';
            const isMatch = btnTab ? (btnTab === this.activeTab) : onclickAttr.includes(`'${this.activeTab}'`);
            if (isMatch) {
              btn.classList.add('active');
              btn.style.setProperty('background', 'var(--blue)', 'important');
              btn.style.setProperty('color', '#ffffff', 'important');
            } else {
              btn.classList.remove('active');
              btn.style.removeProperty('background');
              btn.style.removeProperty('color');
            }
          });

          if (this.activeTab === 'hitl') {
            this.loadApprovals();
            this.loadAgentHealth();
            this.loadDLQ();
          } else if (this.activeTab === 'policy') {
            this.loadPolicies();
          } else if (this.activeTab === 'chaos') {
            this.loadChaos();
            this.takeChaosSnapshot(true);
          } else if (this.activeTab === 'explainability') {
            this.loadExplainability(true);
          } else if (this.activeTab === 'orr') {
            this.loadORR();
          }
        },

  async load(showToast = false) {
          this._initWSListeners();
          this._syncWsBadge();
          this.setTab(this.activeTab || 'metrics');

          // 1. Top Resolusi Sukses (Real API)
          try {
            const topResp = await this._api('/api/governance/top_resolutions');
            const topRes = topResp.ok ? topResp.data : null;
            if (Array.isArray(topRes) && topRes.length > 0) {
              setEl('gov-res-tag', topRes.length + ' jenis');
              htmlEl('tbody-gov-res', topRes.map((r, i) =>
                `<tr><td style="color:var(--txt3)">${i + 1}</td><td><code style="font-size:10px">${this._esc(r.flag)}</code></td><td><b style="color:var(--green2)">${Number(r.count || 0)}x</b></td><td><span class="tag tag-blue">L${this._esc(r.layer || '?')}</span></td></tr>`
              ).join(''));
            } else {
              setEl('gov-res-tag', '0 jenis');
              htmlEl('tbody-gov-res', `<tr><td colspan="4" style="text-align:center;padding:12px;color:var(--txt3)">${topResp.ok ? 'Belum ada insiden RESOLVED' : this._esc(topResp.message)}</td></tr>`);
            }
          } catch (e) {
            setEl('gov-res-tag', '0 jenis');
            htmlEl('tbody-gov-res', '<tr><td colspan="4" style="text-align:center;padding:12px;color:var(--txt3)">Gagal memuat data resolusi</td></tr>');
          }

          // 2. Audit Log (Terbaru)
          try {
            const audits = await this._dataSvc().loadAudits();
            this._renderAuditHistory(audits);
          } catch (e) {
            this._renderAuditHistory([]);
          }

          // 3. Recovery Mode
          try {
            const modeResp = await this._api('/api/governance/recovery_mode');
            const modeData = modeResp.ok ? modeResp.data : null;
            if (modeData && (modeData.success || modeData.status === 'SUCCESS') && modeData.recovery_mode) {
              const sel = document.getElementById('gov-recovery-mode');
              if (sel && document.activeElement !== sel) {
                const optExists = Array.from(sel.options).some(o => o.value === modeData.recovery_mode);
                if (!optExists) {
                  const opt = document.createElement('option');
                  opt.value = modeData.recovery_mode;
                  opt.textContent = modeData.recovery_mode;
                  sel.appendChild(opt);
                }
                sel.value = modeData.recovery_mode;
                this._lastRecoveryMode = modeData.recovery_mode;
                this._updateRecoveryModeDesc(modeData.recovery_mode);
              }
            }
          } catch (e) {}

          // 4. SLA Compliance Chart (Real API - no fabricated 95% fallback)
          try {
            const slaResp = await this._api('/api/governance/sla_compliance');
            const slaData = (slaResp.ok && slaResp.data && typeof slaResp.data === 'object') ? slaResp.data : {};
            const labels = Object.keys(slaData);
            const noteEl = document.getElementById('gov-sla-note');
            const sumEl = document.getElementById('gov-sla-summary');

            if (document.getElementById('chart-sla')) {
              if (labels.length > 0) {
                const values = labels.map(k => Number(slaData[k] ?? 0));
                const avgSla = values.reduce((a, b) => a + b, 0) / values.length;
                if (sumEl) {
                  sumEl.textContent = `Avg: ${avgSla.toFixed(1)}%`;
                  sumEl.className = 'tag ' + (avgSla >= 95 ? 'tag-green' : (avgSla >= 70 ? 'tag-orange' : 'tag-red'));
                }
                if (noteEl) {
                  noteEl.textContent = `Menampilkan ${labels.length} grup perangkat riil dari fleet_devices (skala 0–100%).`;
                }
                const bgColors = values.map(v => v >= 95 ? 'rgba(34,197,94,.25)' : (v >= 70 ? 'rgba(245,158,11,.25)' : 'rgba(239,68,68,.25)'));
                const bdColors = values.map(v => v >= 95 ? '#22c55e' : (v >= 70 ? '#f59e0b' : '#ef4444'));
                Charts.create('chart-sla', 'bar', labels, [{
                  label: 'Uptime SLA %',
                  data: values,
                  backgroundColor: bgColors,
                  borderColor: bdColors,
                  borderWidth: 1.5,
                  borderRadius: 4
                }], { legend: false, yOpts: { max: 100, min: 0 } });
              } else {
                if (sumEl) {
                  sumEl.textContent = '0 Site';
                  sumEl.className = 'tag tag-gray';
                }
                if (noteEl) {
                  noteEl.textContent = slaResp.ok ? 'Belum ada perangkat terdaftar di fleet_devices.' : slaResp.message;
                }
                Charts.create('chart-sla', 'bar', ['No Data'], [{
                  label: 'Uptime SLA %',
                  data: [0],
                  backgroundColor: 'rgba(139,148,158,.2)',
                  borderColor: '#64748b',
                  borderWidth: 1.5,
                  borderRadius: 4
                }], { legend: false, yOpts: { max: 100, min: 0 } });
              }
            }
          } catch (e) {}

          // 5. Refresh 6 KPI Cards directly
          await this._dataSvc().refreshGovernanceMetrics();
          this._updateSyncTime();
          if (showToast) Notify.toast('🔄 Refreshed', 'Metrik & data AI Governance Center diperbarui.', 'ok', 2000);
        },

  async setRecoveryMode(mode) {
          const prev = this._lastRecoveryMode || 'HITL';
          const sel = document.getElementById('gov-recovery-mode');
          try {
            const resp = await this._api('/api/governance/recovery_mode', {
              method: 'POST',
              body: JSON.stringify({ recovery_mode: mode })
            });
            if (resp.ok && resp.data && (resp.data.success || resp.data.status === 'SUCCESS')) {
              const applied = resp.data.recovery_mode || mode;
              this._lastRecoveryMode = applied;
              if (sel) sel.value = applied;
              Notify.toast('⚙️ Recovery Mode', 'Mode diubah ke: ' + applied, 'warn', 3000);
              LogStreamer.add('WARN', 'CONF', 'Recovery mode changed to: ' + applied);
              this._updateRecoveryModeDesc(applied);
            } else {
              if (sel) sel.value = prev;
              this._updateRecoveryModeDesc(prev);
              Notify.toast('❌ Error', 'Gagal mengubah recovery mode: ' + (resp.message || 'Forbidden'), 'err', 3500);
            }
          } catch (e) {
            if (sel) sel.value = prev;
            Notify.toast('❌ Error', 'Gagal menghubungi server: ' + e.message, 'err', 3000);
          }
        },

  _updateRecoveryModeDesc(mode) {
          const descBox = document.getElementById('gov-recovery-desc') || document.querySelector('#p-gov .insight-box');
          if (!descBox) return;
          const m = String(mode || '').toUpperCase();
          let descText = '';
          if (m === 'HITL' || m === 'SEMI-AUTO') {
            descText = '<b>Aktif: HITL</b> · AI menganalisa & menyiapkan rekomendasi; operator wajib approve sebelum eksekusi.';
          } else if (m === 'ADVISORY') {
            descText = '<b>Aktif: Advisory</b> · AI menganalisa masalah & menyarankan SOP. Tidak ada eksekusi otomatis.';
          } else if (m === 'AUTONOMOUS' || m === 'FULL-AUTO') {
            descText = '<b>Aktif: Autonomous</b> · AI mengeksekusi playbook risiko rendah secara otonom sesuai security policy.';
          } else {
            descText = `<b>Aktif:</b> ${this._esc(mode)}`;
          }
          descBox.innerHTML = descText;
        }
});
window.Gov = window.Panels.gov;
window.Modules["5_security_governance"]["governance"] = window.Panels;
