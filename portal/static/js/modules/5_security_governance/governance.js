/* modules/5_security_governance/governance.js
 * Atomic Design — 3. Modules Layer (5_security_governance / governance)
 * Contract: Consumes window.UI.{Atoms,Molecules,Organisms} & window.Services.{Data,WS,ApiInterceptor,JarvisAutoMic,JarvisDuplex}
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["5_security_governance"] = window.Modules["5_security_governance"] || {};

if (!window.Panels) window.Panels = {};
Object.assign(window.Panels, {

      gov: {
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

        _renderAuditHistory(audits) {
          const tbody = document.getElementById('tbody-gov-audit');
          if (!tbody) return;
          const list = Array.isArray(audits) ? audits : [];
          if (list.length === 0) {
            tbody.innerHTML = '<tr><td colspan="4" style="text-align:center;padding:12px;color:var(--txt3)">Tidak ada riwayat audit</td></tr>';
            return;
          }
          tbody.innerHTML = list.map(a => {
            let timeFormatted = '—';
            if (a.timestamp) {
              const dt = new Date(a.timestamp);
              timeFormatted = isNaN(dt.getTime())
                ? this._esc(String(a.timestamp).slice(0, 16))
                : this._esc(dt.toLocaleString('id-ID', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' }));
            }
            const sc = Number(a.health_score || 0);
            const durMs = Number(a.audit_duration_ms || 0);
            const dur = durMs > 0 ? ` <span style="font-size:9px;color:var(--txt3)">(${durMs}ms)</span>` : '';
            const rawStatus = String(a.status || 'UNKNOWN').toUpperCase();
            const stCls = (rawStatus === 'HEALTHY' || rawStatus === 'PASS' || rawStatus === 'OK')
              ? 'tag-green'
              : (rawStatus === 'DEGRADED' || rawStatus === 'WARNING' ? 'tag-orange' : 'tag-red');
            const failed = a.failed_components && a.failed_components !== 'None'
              ? `<span style="color:var(--red2)">${this._esc(a.failed_components)}</span>`
              : '<span style="color:var(--green2)">None</span>';
            return `<tr>
              <td style="font-size:10px;color:var(--txt2);white-space:nowrap">${timeFormatted}${dur}</td>
              <td><b style="color:${sc >= 80 ? 'var(--green2)' : sc >= 50 ? 'var(--orange2)' : 'var(--red2)'}">${sc}%</b></td>
              <td><span class="tag ${stCls}">${this._esc(rawStatus)}</span></td>
              <td style="font-size:10px;color:var(--txt2)">${failed}</td>
            </tr>`;
          }).join('');
        },

        _renderChaosRunSnapshots(latestRun, liveSnap) {
          const base = (latestRun && latestRun.baseline_snapshot) || liveSnap || this._lastBaselineSnap;
          const after = (latestRun && latestRun.after_snapshot) || null;
          if (liveSnap) this._lastBaselineSnap = liveSnap;

          if (base) {
            setEl('chaos-snap-queue', `${base.pending_approvals ?? 0} pending / ${base.dlq_count ?? 0} DLQ`);
            setEl('chaos-snap-decisions', Number(base.autonomous_decisions ?? 0).toLocaleString());
            setEl('chaos-snap-incidents', String(base.pending_verification ?? 0));
            setEl('chaos-snap-agents', `${base.agents_online ?? 0} / ${base.agents_total ?? 4}`);
          }

          if (after && Object.keys(after).length > 0) {
            setEl('chaos-after-queue', `${after.pending_approvals ?? 0} pending / ${after.dlq_count ?? 0} DLQ`);
            setEl('chaos-after-decisions', Number(after.autonomous_decisions ?? 0).toLocaleString());
            setEl('chaos-after-incidents', String(after.pending_verification ?? 0));
            setEl('chaos-after-agents', `${after.agents_online ?? 0} / ${after.agents_total ?? 4}`);

            const fmtDelta = (d) => (d > 0 ? '+' + d : String(d));
            if (base) {
              setEl('chaos-delta-queue', `${fmtDelta((after.pending_approvals ?? 0) - (base.pending_approvals ?? 0))} app / ${fmtDelta((after.dlq_count ?? 0) - (base.dlq_count ?? 0))} DLQ`);
              setEl('chaos-delta-decisions', fmtDelta((after.autonomous_decisions ?? 0) - (base.autonomous_decisions ?? 0)));
              setEl('chaos-delta-incidents', fmtDelta((after.pending_verification ?? 0) - (base.pending_verification ?? 0)));
              setEl('chaos-delta-agents', fmtDelta((after.agents_online ?? 0) - (base.agents_online ?? 0)));
            }
          } else {
            ['queue', 'decisions', 'incidents', 'agents'].forEach(k => {
              setEl('chaos-after-' + k, '—');
              setEl('chaos-delta-' + k, '—');
            });
          }
        },

        _renderChaosBreakdown(score, breakdown) {
          const scoreEl = document.getElementById('chaos-readiness-score');
          if (scoreEl) {
            const num = Number(score ?? 0);
            scoreEl.textContent = num.toFixed(0) + '%';
            scoreEl.style.color = num >= 85 ? 'var(--green)' : num >= 60 ? 'var(--orange)' : 'var(--red)';
          }
          const box = document.getElementById('chaos-readiness-breakdown');
          if (!box) return;
          const items = Array.isArray(breakdown) ? breakdown : [];
          if (items.length === 0) {
            box.innerHTML = '<div style="color:var(--txt3);text-align:center;font-size:11px;">Data readiness tidak tersedia</div>';
            return;
          }
          box.innerHTML = items.map(item => {
            const sc = Number(item.score ?? 0);
            const mx = Number(item.max ?? 25);
            const stCls = sc >= mx * 0.8 ? 'st-ok' : (sc >= mx * 0.5 ? 'st-warn' : 'st-bad');
            return `<div class="li-row"><span class="li-name">${this._esc(item.label)}</span><span class="li-status ${stCls}">${sc} / ${mx}</span></div>`;
          }).join('');
        },

        async loadChaos() {
          try {
            const resp = await this._api('/api/governance/chaos_status');
            if (!resp.ok || !resp.data) {
              const box = document.getElementById('chaos-readiness-breakdown');
              if (box) box.innerHTML = `<div style="color:var(--red2);text-align:center;font-size:11px;">${this._esc(resp.message)}</div>`;
              return;
            }
            const data = resp.data;
            const statusEl = document.getElementById('chaos-status');
            const descEl = document.getElementById('chaos-status-desc');
            const runInp = document.getElementById('chaos-run-id');
            const isActive = String(data.status || '').toUpperCase() === 'ACTIVE';

            if (statusEl) {
              statusEl.textContent = isActive ? 'ACTIVE' : 'INACTIVE';
              statusEl.className = 'tag ' + (isActive ? 'tag-green' : 'tag-red');
            }
            if (descEl) {
              const latest = data.latest_run;
              if (isActive && latest) {
                descEl.textContent = `Eksperimen aktif: ${latest.scenario} (Run ID: ${latest.run_id}) oleh ${latest.started_by || 'operator'}`;
              } else if (latest && latest.stopped_at) {
                descEl.textContent = `Terakhir dijalankan: ${latest.run_id} (${latest.scenario}) · Dihentikan oleh ${latest.stopped_by || 'operator'}.`;
              } else {
                descEl.textContent = 'Sistem sedang tidak dalam injeksi kegagalan.';
              }
            }
            if (runInp) {
              runInp.value = (data.latest_run && data.latest_run.run_id) ? data.latest_run.run_id : '';
            }
            this._renderChaosBreakdown(data.readiness_score, data.breakdown);
            this._renderChaosRunSnapshots(data.latest_run, data.live_snapshot);
          } catch (e) {
            console.warn('Chaos load status:', e);
          }
        },

        async takeChaosSnapshot(silent = false) {
          try {
            const [mResp, aResp] = await Promise.all([
              this._api('/api/governance_metrics'),
              this._api('/api/agent_health'),
            ]);
            const m = mResp.ok ? mResp.data : null;
            const agents = aResp.ok && Array.isArray(aResp.data) ? aResp.data : [];
            const onlineCount = agents.filter(a => String(a.status || '').toUpperCase() === 'ONLINE').length;

            const liveSnap = {
              pending_approvals: m ? (m.pending_approvals ?? 0) : 0,
              dlq_count: m ? (m.dlq_count ?? 0) : 0,
              autonomous_decisions: m ? (m.autonomous_decisions ?? 0) : 0,
              pending_verification: m ? (m.pending_verification ?? 0) : 0,
              agents_online: onlineCount,
              agents_total: agents.length || 4,
            };
            this._lastBaselineSnap = liveSnap;

            setEl('chaos-snap-queue', `${liveSnap.pending_approvals} pending / ${liveSnap.dlq_count} DLQ`);
            setEl('chaos-snap-decisions', liveSnap.autonomous_decisions.toLocaleString());
            setEl('chaos-snap-incidents', String(liveSnap.pending_verification));
            setEl('chaos-snap-agents', `${liveSnap.agents_online} / ${liveSnap.agents_total}`);

            if (!silent) {
              Notify.toast('📸 Snapshot', 'Live baseline snapshot telemetri & agent diperbarui.', 'ok', 2500);
            }
          } catch (e) {
            if (!silent) Notify.toast('❌ Snapshot Error', e.message, 'err', 3000);
          }
        },

        async stopAllChaos() {
          try {
            const resp = await this._api('/api/governance/chaos/stop', {
              method: 'POST',
              body: JSON.stringify({})
            });
            if (!resp.ok || !resp.data) {
              Notify.toast('❌ Gagal Abort Chaos', resp.message || 'Gagal menghubungi server', 'err', 3500);
              return;
            }
            Notify.toast('🛑 Chaos Stopped', resp.data.message || 'Semua injeksi chaos dihentikan & audit dicatat.', 'warn', 3500);
            LogStreamer.add('WARN', 'CHAOS', 'Emergency Abort Switch triggered: ' + (resp.data.run_id || 'ALL'));
            await this.loadChaos();
          } catch (e) {
            Notify.toast('❌ Error', e.message, 'err', 3000);
          }
        },

        async injectChaos() {
          const sel = document.getElementById('chaos-scenario-select');
          const runInp = document.getElementById('chaos-run-id');
          const scenario = sel ? sel.value : 'Heartbeat Loss (Canary Agent)';
          const customRun = runInp && runInp.value && !runInp.hasAttribute('readonly') ? runInp.value.trim() : '';

          try {
            const resp = await this._api('/api/governance/chaos/inject', {
              method: 'POST',
              body: JSON.stringify({ scenario, run_id: customRun })
            });
            if (!resp.ok || !resp.data) {
              Notify.toast('❌ Gagal Inject Chaos', resp.message || 'Ditolak oleh server', 'err', 3500);
              return;
            }
            if (runInp && resp.data.run_id) runInp.value = resp.data.run_id;
            Notify.toast('🚀 Chaos Experiment Active', resp.data.message || `Simulasi "${scenario}" tercatat & aktif.`, 'ok', 3500);
            LogStreamer.add('WARN', 'CHAOS', `Chaos Run ${resp.data.run_id} ACTIVE: ${scenario}`);
            await this.loadChaos();
          } catch (e) {
            Notify.toast('❌ Error', e.message, 'err', 3000);
          }
        },

        async loadORR() {
          const grid = document.getElementById('orr-pillars-grid');
          const badge = document.getElementById('orr-overall-badge');
          const checkedEl = document.getElementById('orr-checked-at');
          if (!grid) return;
          try {
            const resp = await this._api('/api/governance/orr_status');
            if (!resp.ok || !resp.data) {
              if (badge) {
                badge.textContent = 'UNAVAILABLE';
                badge.className = 'tag tag-red';
              }
              grid.innerHTML = `<div style="grid-column:1/-1;text-align:center;padding:16px;color:var(--red2)">${this._esc(resp.message)}</div>`;
              return;
            }
            const d = resp.data;
            const overallSt = String(d.overall_status || 'DEGRADED').toUpperCase();
            if (badge) {
              badge.textContent = `${overallSt} · ${Number(d.overall_score ?? 0).toFixed(1)}%`;
              badge.className = 'tag ' + (overallSt === 'READY' ? 'tag-green' : (overallSt === 'DEGRADED' ? 'tag-orange' : 'tag-red'));
            }
            if (checkedEl && d.checked_at) {
              const dt = new Date(d.checked_at);
              checkedEl.textContent = isNaN(dt.getTime()) ? '' : 'Evaluasi: ' + dt.toLocaleTimeString('id-ID');
            }
            const pillars = Array.isArray(d.pillars) ? d.pillars : [];
            if (pillars.length === 0) {
              grid.innerHTML = '<div style="grid-column:1/-1;text-align:center;padding:16px;color:var(--txt3)">Data ORR kosong</div>';
              return;
            }
            grid.innerHTML = pillars.map(p => {
              const st = String(p.status || 'WARNING').toUpperCase();
              const color = st === 'PASSED' ? 'var(--green)' : (st === 'WARNING' ? 'var(--orange)' : 'var(--red)');
              const icon = st === 'PASSED' ? 'fa-circle-check' : (st === 'WARNING' ? 'fa-triangle-exclamation' : 'fa-circle-xmark');
              const tagCls = st === 'PASSED' ? 'tag-green' : (st === 'WARNING' ? 'tag-orange' : 'tag-red');
              return `<div class="card" style="padding:12px; background:var(--bg2); border-left:3px solid ${color};">
                <div style="display:flex; justify-content:space-between; align-items:center; margin-bottom:6px;">
                  <h4 style="margin:0; color:var(--blue)">${this._esc(p.name)}</h4>
                  <span class="tag ${tagCls}" style="font-size:10px"><i class="fa-solid ${icon}" style="margin-right:4px"></i>${this._esc(st)}</span>
                </div>
                <div style="color:${color}; font-weight:700; font-size:16px; margin-bottom:4px;">${Number(p.score ?? 0).toFixed(1)}%</div>
                <div style="font-size:11px; color:var(--txt2); line-height:1.4;">${this._esc(p.detail)}</div>
              </div>`;
            }).join('');
          } catch (e) {
            grid.innerHTML = `<div style="grid-column:1/-1;text-align:center;padding:16px;color:var(--red2)">Gagal mengevaluasi ORR: ${this._esc(e.message)}</div>`;
          }
        },

        async loadExplainability(silent = false) {
          const box = document.getElementById('explainability-trace-box');
          const ragBox = document.getElementById('explainability-rag-box');
          try {
            const svc = this._dataSvc();
            const [logs, statsResp] = await Promise.all([
              svc.loadAIDecisionLogs(5, '', 'rca_only=true'),
              this._api('/api/ai/stats'),
            ]);
            const aiStats = statsResp.ok ? statsResp.data : null;

            if (Array.isArray(logs) && logs.length > 0) {
              const latest = logs[0];
              const rawConf = Number(latest.confidence_score ?? 0);
              const conf = Math.round(rawConf <= 1 ? rawConf * 100 : rawConf);
              if (box) {
                box.innerHTML = `
                  <b>[JEJAK AUDIT ANALISIS ROOT CAUSE AI - INC-${this._esc(latest.incident_id || 'SYS')}]</b><br>
                  1. Diagnosa Hipotesis Awal: <span style="color:var(--txt)">${this._esc(latest.first_hypothesis || '—')}</span><br>
                  2. Hipotesis Sekunder: <span style="color:var(--txt2)">${this._esc(latest.second_hypothesis || '—')}</span><br>
                  3. Ensembel LLM: <span style="color:var(--purple2)">${this._esc(latest.ai_models_used || '—')}</span><br>
                  4. Latensi Waktu Keputusan: <span style="color:var(--cyan2)">${Number(latest.decision_time_ms || 0)} ms</span><br>
                  5. Skor Keyakinan AI: <b style="color:var(--green2)">${conf}%</b><br>
                  6. Keputusan Remediasi Akhir: <b style="color:var(--green2)">${this._esc(latest.final_decision || '—')}</b>
                `;
              }
              if (ragBox) {
                const vecCount = (aiStats && aiStats.rag_count !== undefined && aiStats.rag_count !== null)
                  ? Number(aiStats.rag_count).toLocaleString()
                  : '0';
                ragBox.innerHTML = `
                  <div style="margin-bottom:8px"><b>Knowledge Vector Store:</b> <span class="tag tag-blue">${this._esc(vecCount)} Vectors (pgvector)</span></div>
                  <div style="margin-bottom:8px"><b>Trace ID / Span:</b> <code style="color:var(--txt)">${this._esc(latest.trace_id || 'N/A')}</code></div>
                  <div style="margin-bottom:8px"><b>Confidence / Similarity:</b> <b style="color:var(--green2)">${conf}%</b></div>
                  <div><b>Matched Remediation Action:</b> <code style="color:var(--cyan2)">${this._esc(latest.final_decision || 'N/A')}</code></div>
                `;
              }
              if (!silent) {
                Notify.toast('🧠 Explainability', 'Jejak penalaran AI & skor kemiripan vektor RAG diperbarui.', 'ok', 2000);
              }
            } else {
              if (box) box.innerHTML = '<span style="color:var(--txt3)">Belum ada trace RCA insiden teknis di database.</span>';
              if (ragBox) {
                const vecCount = (aiStats && aiStats.rag_count !== undefined && aiStats.rag_count !== null)
                  ? Number(aiStats.rag_count).toLocaleString()
                  : '0';
                ragBox.innerHTML = `<div style="margin-bottom:8px"><b>Knowledge Vector Store:</b> <span class="tag tag-blue">${this._esc(vecCount)} Vectors (pgvector)</span></div><div style="color:var(--txt3)">Belum ada matched remediation trace terbaru.</div>`;
              }
            }
          } catch (e) {
            if (box) box.innerHTML = `<span style="color:var(--red2)">Gagal memuat explainability: ${this._esc(e.message)}</span>`;
            if (ragBox) ragBox.innerHTML = '<span style="color:var(--red2)">Gagal memuat vector RAG context.</span>';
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
        },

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
      },

      /* ---- LIVE CHAT PANEL ---- */
      chat: {
        load() {
          if (window.NocChat && typeof window.NocChat.init === 'function') {
            window.NocChat.init();
          }
        }
      }
});

window.Gov = window.Panels.gov;
window.Modules["5_security_governance"]["governance"] = window.Panels;
