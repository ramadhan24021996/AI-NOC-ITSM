/* modules/4_ai_lifecycle/ai-decision-logs-modal.js — Decision detail modal & timeline */
(function () {
  'use strict';
  if (window.Panels && window.Panels.ai_decision_logs) {
    Object.assign(window.Panels.ai_decision_logs, {
  _closeDetailModal() {
          const existing = document.getElementById('ai-log-modal-overlay');
          if (existing) existing.remove();
          if (this._escKeyHandler) {
            document.removeEventListener('keydown', this._escKeyHandler);
            this._escKeyHandler = null;
          }
          this._activeDetailPayload = null;
        },

  async showDetail(logId) {
          const log = (this._cachedLogs || []).find(x => Number(x.id) === Number(logId));
          if (!log) {
            Notify.toast('⚠️ Warning', 'Detail log tidak ditemukan', 'warn');
            return;
          }

          this._closeDetailModal();

          const id = parseInt(log.id, 10) || 0;
          const incId = parseInt(log.incident_id, 10) || 0;
          const conf = this._normConf(log.confidence_score);
          const ts = log.timestamp ? new Date(log.timestamp).toLocaleString('id-ID') : '—';
          const confColor = conf >= 80 ? '#10b981' : conf >= 50 ? '#f59e0b' : '#ef4444';

          const rawModels = String(log.ai_models_used || 'consensus-engine').trim();
          let modelsList = [];
          if (rawModels === 'consensus-engine' || rawModels === 'multi-agent-consensus' || rawModels === 'all') {
            modelsList = ['Multi-Agent Consensus Engine (configured ensemble)'];
          } else {
            modelsList = rawModels.split(/[\/,]/).map(m => m.trim()).filter(Boolean);
          }
          if (modelsList.length === 0) modelsList = ['AI Core Engine'];

          const modelSectionTitle = log.is_fallback
            ? `Model & Rule Fallback Aktif (${modelsList.length} komponen)`
            : `Model / Komponen Terlibat (${modelsList.length} entri)`;

          const confLabel = conf >= 80
            ? 'Tinggi (Menunggu / Cek Verifikasi Rule #6)'
            : conf >= 50
              ? 'Sedang (Perlu Tinjauan Operator HITL)'
              : 'Rendah (Fallback / Eskalasi HITL Disarankan)';

          const firstHypothesisHTML = this._formatHumanReadableSafe(log.first_hypothesis);
          const secondHypothesisHTML = this._formatHumanReadableSafe(log.second_hypothesis);
          const finalDecisionHTML = this._formatHumanReadableSafe(log.final_decision);

          this._activeDetailPayload = { reflection: log, audit: null };

          const html = `
            <div id="ai-log-modal-overlay" style="position:fixed;top:0;left:0;right:0;bottom:0;background:rgba(0,0,0,0.75);backdrop-filter:blur(4px);z-index:99999;display:flex;align-items:center;justify-content:center;padding:20px;animation:fadeIn .2s ease">
              <div style="background:var(--bg2,#121824);border:1px solid var(--border,#1e293b);border-radius:12px;width:100%;max-width:860px;max-height:90vh;overflow-y:auto;box-shadow:0 25px 50px -12px rgba(0,0,0,0.5);color:var(--txt1,#f8fafc)">
                <div style="padding:16px 20px;border-bottom:1px solid var(--border,#1e293b);display:flex;align-items:center;justify-content:space-between;background:rgba(124,58,237,0.08)">
                  <div style="display:flex;align-items:center;gap:10px">
                    <div style="width:36px;height:36px;border-radius:8px;background:rgba(124,58,237,0.2);display:flex;align-items:center;justify-content:center;color:#a855f7;font-size:18px">
                      <i class="fa-solid fa-brain"></i>
                    </div>
                    <div>
                      <h3 style="margin:0;font-size:16px;font-weight:700;color:#f8fafc">Detail Refleksi AI &amp; Audit Trail #${id}</h3>
                      <div style="font-size:11px;color:var(--txt2,#94a3b8);margin-top:2px">Incident ID: INC-${incId || 'SYS'}${log.device_name ? ` (${this._esc(log.device_name)})` : ''} · ${this._esc(ts)} · Source: <code>${this._esc(log.parent_span || 'root')}</code></div>
                    </div>
                  </div>
                  <button type="button" id="ai-log-modal-close-top" style="background:transparent;border:none;color:var(--txt2,#94a3b8);font-size:20px;cursor:pointer;padding:4px 8px"><i class="fa-solid fa-xmark"></i></button>
                </div>

                <div style="padding:20px;display:flex;flex-direction:column;gap:14px">
                  <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:12px">
                    <div style="background:rgba(255,255,255,0.03);border:1px solid var(--border,#1e293b);border-radius:8px;padding:12px">
                      <div style="font-size:11px;color:var(--txt2,#94a3b8);margin-bottom:4px"><i class="fa-solid fa-shield-halved" style="color:#38bdf8;margin-right:4px"></i>Skor Keyakinan AI</div>
                      <div style="font-size:20px;font-weight:800;color:${confColor}">${conf}%</div>
                      <div style="font-size:10px;color:var(--txt3,#64748b);margin-top:2px">${this._esc(confLabel)}</div>
                    </div>
                    <div style="background:rgba(255,255,255,0.03);border:1px solid var(--border,#1e293b);border-radius:8px;padding:12px">
                      <div style="font-size:11px;color:var(--txt2,#94a3b8);margin-bottom:4px"><i class="fa-solid fa-bolt" style="color:#f59e0b;margin-right:4px"></i>Waktu Analisis</div>
                      <div style="font-size:20px;font-weight:800;color:#38bdf8">${parseInt(log.decision_time_ms, 10) || 0} ms</div>
                      <div style="font-size:10px;color:var(--txt3,#64748b);margin-top:2px">${log.is_fallback ? 'Offline Rule Engine Path' : 'Cognitive Reasoning Path'}</div>
                    </div>
                    <div style="background:rgba(255,255,255,0.03);border:1px solid var(--border,#1e293b);border-radius:8px;padding:12px">
                      <div style="font-size:11px;color:var(--txt2,#94a3b8);margin-bottom:4px"><i class="fa-solid fa-layer-group" style="color:#a855f7;margin-right:4px"></i>Stage &amp; Rule #6 Status</div>
                      <div style="font-size:13px;font-weight:700;margin-top:4px"><span class="badge bd-pu">${this._esc(log.stage_version || 'v7_hitl')}</span></div>
                      <div id="dl-modal-rule6-sub" style="font-size:10px;color:var(--txt3,#64748b);margin-top:4px">Memuat status verifikasi &amp; audit trail...</div>
                    </div>
                  </div>

                  <div style="background:rgba(124,58,237,0.05);border:1px solid rgba(124,58,237,0.2);border-radius:8px;padding:12px 14px">
                    <div style="font-size:12px;font-weight:700;color:#c084fc;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                      <i class="fa-solid fa-layer-group"></i> ${this._esc(modelSectionTitle)}
                    </div>
                    <div style="display:flex;flex-wrap:wrap;gap:8px">
                      ${modelsList.map(m => `
                        <div style="background:rgba(15,23,42,0.6);border:1px solid rgba(168,85,247,0.3);border-radius:6px;padding:5px 12px;font-size:11.5px;display:flex;align-items:center;gap:6px">
                          <i class="fa-solid fa-microchip" style="color:#10b981"></i>
                          <span style="font-weight:600;color:#e2e8f0">${this._esc(m)}</span>
                        </div>
                      `).join('')}
                    </div>
                  </div>

                  <div style="background:rgba(255,255,255,0.02);border:1px solid var(--border,#1e293b);border-radius:8px;padding:14px">
                    <div style="font-size:12.5px;font-weight:700;color:#38bdf8;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                      <i class="fa-solid fa-stethoscope"></i> 1. Hipotesis Diagnosa Awal (First Hypothesis)
                    </div>
                    <div style="font-size:12.5px;line-height:1.6;color:var(--txt1,#f8fafc);background:rgba(0,0,0,0.25);padding:12px;border-radius:6px;border-left:3px solid #38bdf8">
                      ${firstHypothesisHTML}
                    </div>
                  </div>

                  <div style="background:rgba(255,255,255,0.02);border:1px solid var(--border,#1e293b);border-radius:8px;padding:14px">
                    <div style="font-size:12.5px;font-weight:700;color:#f59e0b;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                      <i class="fa-solid fa-code-compare"></i> 2. Evaluasi Sekunder &amp; Analisis Risiko (Second Hypothesis)
                    </div>
                    <div style="font-size:12.5px;line-height:1.6;color:var(--txt1,#f8fafc);background:rgba(0,0,0,0.25);padding:12px;border-radius:6px;border-left:3px solid #f59e0b">
                      ${secondHypothesisHTML}
                    </div>
                  </div>

                  <div style="background:rgba(16,185,129,0.05);border:1px solid rgba(16,185,129,0.2);border-radius:8px;padding:14px">
                    <div style="font-size:12.5px;font-weight:700;color:#10b981;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                      <i class="fa-solid fa-circle-check"></i> 3. Keputusan Akhir &amp; Tindakan Remediasi (Final Decision)
                    </div>
                    <div style="font-size:12.5px;line-height:1.6;color:#e2e8f0;background:rgba(0,0,0,0.3);padding:12px;border-radius:6px;border-left:3px solid #10b981">
                      ${finalDecisionHTML}
                    </div>
                  </div>

                  <div id="dl-modal-audit-trail" style="background:rgba(255,255,255,0.02);border:1px solid var(--border,#1e293b);border-radius:8px;padding:14px">
                    <div style="font-size:12.5px;font-weight:700;color:#c084fc;margin-bottom:8px;display:flex;align-items:center;gap:6px">
                      <i class="fa-solid fa-fingerprint"></i> 4. Audit Trail &amp; Korelasi OTel / Hash Ledger
                    </div>
                    <div id="dl-modal-audit-body" style="font-size:11.5px;color:var(--txt2,#94a3b8)">
                      Memuat korelasi <code>ai_audit_trail</code> dan <code>immutable_audit_log</code>...
                    </div>
                  </div>

                  <div style="font-size:11px;color:var(--txt3,#64748b);display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px;padding:4px 2px">
                    <span>Trace ID: <code style="color:#a855f7">${this._esc(log.trace_id || '—')}</code></span>
                    <span>Span ID: <code style="color:#38bdf8">${this._esc(log.span_id || '—')}</code></span>
                    <span>Parent Span: <code style="color:#f59e0b">${this._esc(log.parent_span || '—')}</code></span>
                  </div>
                </div>

                <div style="padding:14px 20px;border-top:1px solid var(--border,#1e293b);display:flex;justify-content:space-between;align-items:center;background:rgba(0,0,0,0.2)">
                  <button type="button" id="ai-log-modal-copy-btn" class="btn btn-ghost btn-sm" style="padding:6px 14px">
                    <i class="fa-solid fa-copy" style="margin-right:4px"></i> Salin Detail JSON
                  </button>
                  <button type="button" id="ai-log-modal-close-bottom" class="btn btn-primary btn-sm" style="padding:6px 18px">
                    Tutup
                  </button>
                </div>
              </div>
            </div>
          `;

          document.body.insertAdjacentHTML('beforeend', html);

          const overlay = document.getElementById('ai-log-modal-overlay');
          if (overlay) {
            overlay.addEventListener('click', (e) => {
              if (e.target === overlay) this._closeDetailModal();
            });
          }
          document.getElementById('ai-log-modal-close-top')?.addEventListener('click', () => this._closeDetailModal());
          document.getElementById('ai-log-modal-close-bottom')?.addEventListener('click', () => this._closeDetailModal());
          document.getElementById('ai-log-modal-copy-btn')?.addEventListener('click', async () => {
            try {
              const payloadStr = JSON.stringify(this._activeDetailPayload || log, null, 2);
              await navigator.clipboard.writeText(payloadStr);
              Notify.toast('📋 Copied', 'Detail refleksi & audit log disalin ke clipboard', 'ok');
            } catch (copyErr) {
              Notify.toast('❌ Gagal Copy', copyErr.message, 'warn');
            }
          });

          this._escKeyHandler = (ev) => {
            if (ev.key === 'Escape') this._closeDetailModal();
          };
          document.addEventListener('keydown', this._escKeyHandler);

          this._loadDetailAudit(id);
        },

  async _loadDetailAudit(logId) {
          const ruleSub = document.getElementById('dl-modal-rule6-sub');
          const auditBody = document.getElementById('dl-modal-audit-body');
          if (!auditBody) return;

          try {
            const resp = await this._authFetch(`/api/ai_decision_logs/${logId}/audit`);
            if (!resp.ok) {
              auditBody.textContent = `Gagal memuat korelasi audit trail (HTTP ${resp.status}).`;
              if (ruleSub) ruleSub.textContent = 'Status verifikasi tidak tersedia';
              return;
            }
            const data = await resp.json();
            if (!document.getElementById('ai-log-modal-overlay')) return;
            this._activeDetailPayload = data;

            if (ruleSub) {
              const vCount = Number(data.verification_count || 0);
              const aCount = Number(data.approval_count || 0);
              ruleSub.innerHTML = data.rule6_verified
                ? `<span style="color:#10b981;font-weight:600">Rule #6 Verified (${vCount} verify · ${aCount} HITL approval)</span>`
                : `<span style="color:#f59e0b">Belum Terverifikasi Rule #6 (${vCount} verify · ${aCount} HITL approval)</span>`;
            }

            const sections = [];
            const inc = data.incident || {};
            if (inc.incident_id) {
              sections.push(`
                <div style="margin-bottom:8px;padding:8px 10px;background:rgba(0,0,0,.22);border-radius:6px">
                  <b>Insiden Terkait #${parseInt(inc.incident_id, 10)}:</b>
                  <span style="color:var(--txt1)">${this._esc(inc.device_name || 'SYSTEM')}</span> ·
                  <code>${this._esc(inc.flag || 'UNKNOWN')}</code> ·
                  Layer ${parseInt(inc.layer, 10) || 0}
                  ${inc.evidence ? `<div style="margin-top:3px;color:var(--txt3)">${this._esc(inc.evidence.substring(0, 220))}</div>` : ''}
                </div>
              `);
            }

            const trail = Array.isArray(data.ai_audit_trail) ? data.ai_audit_trail : [];
            if (trail.length > 0) {
              sections.push(`<div style="margin-bottom:8px"><b>Pipeline Audit Trail (${trail.length}):</b>` + trail.map(t => `
                <div style="margin-top:4px;padding:6px 8px;background:rgba(0,0,0,.22);border-radius:6px;border-left:2px solid #a855f7">
                  <div><b>Audit #${parseInt(t.audit_id, 10)}</b> · Action: <code>${this._esc(t.action_executed)}</code> · State: <span class="badge bd-pu">${this._esc(t.worker_state || '-')}</span> · ${parseInt(t.execution_time_ms, 10) || 0}ms</div>
                </div>
              `).join('') + `</div>`);
            } else {
              sections.push(`<div style="margin-bottom:8px;color:var(--txt3)">• Belum ada entri <code>ai_audit_trail</code> terhubung untuk Trace/Incident ini.</div>`);
            }

            const imm = Array.isArray(data.immutable_audit_log) ? data.immutable_audit_log : [];
            if (imm.length > 0) {
              sections.push(`<div><b>Immutable Audit Ledger (${imm.length}):</b>` + imm.map(m => `
                <div style="margin-top:4px;padding:6px 8px;background:rgba(0,0,0,.22);border-radius:6px;border-left:2px solid #38bdf8;font-size:11px">
                  <b>#${parseInt(m.log_id, 10)}</b> · <code>${this._esc(m.action_type)}</code> · Actor: <b>${this._esc(m.actor)}</b> · Target: <code>${this._esc(m.target)}</code> · Hash: <code>${this._esc((m.hash_signature || '').substring(0, 14))}...</code>
                </div>
              `).join('') + `</div>`);
            } else {
              sections.push(`<div style="color:var(--txt3)">• Belum ada entri <code>immutable_audit_log</code> untuk Trace/Incident ini.</div>`);
            }

            auditBody.innerHTML = sections.join('');
          } catch (err) {
            if (auditBody) auditBody.textContent = `Gagal memuat korelasi audit trail: ${err.message}`;
          }
        }
    });
  }
})();
