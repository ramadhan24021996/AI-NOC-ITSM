/* modules/5_security_governance/governance-chaos.js — Chaos engineering, ORR readiness & explainability */
(function () {
  'use strict';
  if (window.Panels && window.Panels.gov) {
    Object.assign(window.Panels.gov, {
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
        }
    });
  }
})();
