/* modules/4_ai_lifecycle/training-actions.js — Supervisor approval, rejection & teacher prompt */
(function () {
  'use strict';
  if (window.Panels && window.Panels.training) {
    Object.assign(window.Panels.training, {
  openSupervisorRejectModal(incidentId, flag = '') {
          const titleEl = document.getElementById('rej-modal-title');
          const subEl = document.getElementById('rej-modal-subtitle');
          const rcaGroup = document.getElementById('rej-human-rca-group');
          if (titleEl) {
            titleEl.innerHTML = '<i class="fa-solid fa-ban" style="margin-right:8px"></i>Penolakan Supervisor Four-Eyes (Reject Feedback)';
          }
          if (subEl) {
            subEl.textContent = `Incident #${incidentId} (${flag || 'Feedback Pending'}) — Feedback akan berstatus REJECTED dan tidak masuk ke RAG Vector Store.`;
          }
          if (rcaGroup) rcaGroup.style.display = 'none';
          document.getElementById('rej-mode').value = 'supervisor_reject';
          document.getElementById('rej-incident-id').value = incidentId;
          document.getElementById('rej-flag').value = flag;
          document.getElementById('rej-reason-text').value = '';
          document.getElementById('rej-human-rca').value = '';
          document.getElementById('modal-feedback-rejection').style.display = 'flex';
        },

  async markFeedback(incidentId, type, flag = '') {
          const card = document.getElementById('fb-' + incidentId);

          if (type === 'skip') {
            this._skippedIds.add(String(incidentId));
            if (card) card.remove();
            this._updateSkipButton();
            const remaining = document.querySelectorAll('#tr-feedback-list .li-row').length;
            setEl('tr-queue-count', remaining);
            Notify.toast('⟳ Skipped', `Feedback insiden #${incidentId} disembunyikan sementara`, 'info', 1800);
            return;
          }

          if (type === 'incorrect') {
            const titleEl = document.getElementById('rej-modal-title');
            const subEl = document.getElementById('rej-modal-subtitle');
            const rcaGroup = document.getElementById('rej-human-rca-group');
            if (titleEl) {
              titleEl.innerHTML = '<i class="fa-solid fa-triangle-exclamation" style="margin-right:8px"></i>Form Evaluasi Umpan Balik (Feedback Salah)';
            }
            if (subEl) {
              subEl.textContent = `Incident #${incidentId} (${flag || 'Incident'}) — Akan dikirim ke antrean Four-Eyes Supervisor sebelum pembelajaran RAG.`;
            }
            if (rcaGroup) rcaGroup.style.display = 'block';
            document.getElementById('rej-mode').value = 'submit';
            document.getElementById('rej-incident-id').value = incidentId;
            document.getElementById('rej-flag').value = flag;
            document.getElementById('rej-reason-text').value = '';
            document.getElementById('rej-human-rca').value = '';
            document.getElementById('modal-feedback-rejection').style.display = 'flex';
            return;
          }

          if (card) {
            card.style.opacity = '.5';
            card.style.pointerEvents = 'none';
          }

          try {
            const resp = await this._authFetch('/api/feedback', {
              method: 'POST',
              body: JSON.stringify({
                incident_id: parseInt(incidentId, 10),
                score: 1.0,
                ai_rca: flag,
                human_rca: 'Manual verification',
                reviewer: this._getOperatorName()
              })
            });
            const data = await resp.json().catch(() => ({}));
            if (resp.ok && (data.success || data.status === 'APPROVED')) {
              if (card) card.remove();
              Notify.toast('📚 Feedback Approved', `Ditandai BENAR · OTel Trace: ${data.trace_id || 'OK'}`, 'ok', 3000);
              if (typeof LogStreamer !== 'undefined' && LogStreamer.add) {
                LogStreamer.add('OK', 'TRAINING', `Feedback BENAR submitted for Incident ${incidentId} · Trace: ${data.trace_id || ''}`);
              }
              this._appendTerminal('OK', 'TRAINING', `Feedback BENAR submitted for Incident #${incidentId} · Trace: ${data.trace_id || 'OK'}`);
              this.load();
            } else {
              if (card) { card.style.opacity = '1'; card.style.pointerEvents = ''; }
              Notify.toast('❌ Gagal', data.error || data.message || `HTTP ${resp.status}`, 'error', 3500);
            }
          } catch (err) {
            if (card) { card.style.opacity = '1'; card.style.pointerEvents = ''; }
            Notify.toast('❌ Error API', err.message, 'error', 3500);
          }
        },

  async confirmRejection() {
          const incidentId = parseInt(document.getElementById('rej-incident-id').value || '0', 10);
          const flag = document.getElementById('rej-flag').value;
          const mode = document.getElementById('rej-mode')?.value || 'submit';
          const reason = (document.getElementById('rej-reason-text').value || '').trim();
          const humanRca = (document.getElementById('rej-human-rca').value || '').trim();

          if (!reason) {
            Notify.toast('⚠️ Input Wajib', 'Mohon isi Alasan / Catatan Evaluasi Manusia.', 'warn', 3000);
            return;
          }
          if (!incidentId) return;

          document.getElementById('modal-feedback-rejection').style.display = 'none';
          const card = document.getElementById('fb-' + incidentId);
          if (card) { card.style.opacity = '.5'; card.style.pointerEvents = 'none'; }

          const endpoint = mode === 'supervisor_reject' ? '/api/feedback/reject' : '/api/feedback';
          const payload = mode === 'supervisor_reject'
            ? {
                incident_id: incidentId,
                rejection_reason: reason,
                reviewer: this._getOperatorName()
              }
            : {
                incident_id: incidentId,
                score: 0.0,
                ai_rca: flag,
                human_rca: humanRca || reason,
                reviewer: this._getOperatorName(),
                rejection_reason: reason
              };

          try {
            const resp = await this._authFetch(endpoint, {
              method: 'POST',
              body: JSON.stringify(payload)
            });
            const res = await resp.json().catch(() => ({}));

            if (resp.ok && (res.success || res.status === 'success')) {
              if (mode === 'supervisor_reject') {
                Notify.toast('🚫 Feedback Rejected', `Evaluasi Insiden #${incidentId} ditolak Supervisor.`, 'warn', 3500);
                this._appendTerminal('WARN', 'HITL-GATE', `Supervisor menolak feedback Incident #${incidentId}: ${reason}`);
              } else {
                Notify.toast('🛡️ Feedback Evaluasi Tersimpan', `Dikirim ke Four-Eyes Reviewer Queue · Status: ${res.status}`, 'warn', 3500);
                this._appendTerminal('WARN', 'TRAINING', `Feedback SALAH submitted for Incident #${incidentId} · Status: ${res.status}`);
              }
              this.load();
            } else {
              if (card) { card.style.opacity = '1'; card.style.pointerEvents = ''; }
              Notify.toast('❌ Gagal', res.error || res.message || `HTTP ${resp.status}`, 'error', 3500);
            }
          } catch (err) {
            if (card) { card.style.opacity = '1'; card.style.pointerEvents = ''; }
            Notify.toast('❌ Error API', err.message, 'error', 3500);
          }
        },

  async approveFeedback(incidentId) {
          Notify.toast('⚡ Approving', `Reviewer memvalidasi RAG untuk Insiden ${incidentId}...`, 'info', 2000);
          try {
            const resp = await this._authFetch('/api/feedback/approve', {
              method: 'POST',
              body: JSON.stringify({ incident_id: parseInt(incidentId, 10), reviewer: this._getOperatorName() })
            });
            const res = await resp.json().catch(() => ({}));
            if (resp.ok && res.status === 'success') {
              Notify.toast('✅ RAG Ingested', 'Persetujuan Four-Eyes selesai · Data terpublikasi ke RAG', 'ok', 3000);
              this._appendTerminal('OK', 'HITL-GATE', `Four-Eyes Approval selesai untuk Incident #${incidentId} -> Published to RAG`);
              this.load();
            } else {
              Notify.toast('❌ Gagal', res.error || res.message || `HTTP ${resp.status}`, 'error', 3500);
            }
          } catch (e) {
            Notify.toast('❌ Error', e.message, 'error', 3500);
          }
        },

  async export(format) {
          const fmt = format === 'json' ? 'json' : 'csv';
          Notify.toast('📥 Exporting Audit', `Mengunduh riwayat feedback RAG (${fmt.toUpperCase()})...`, 'info', 2000);
          try {
            const resp = await this._authFetch(`/api/feedback/export?format=${encodeURIComponent(fmt)}`);
            if (!resp.ok) {
              const errJson = await resp.json().catch(() => ({}));
              throw new Error(errJson.error || errJson.message || `HTTP ${resp.status}`);
            }
            const checksum = resp.headers.get('X-Audit-Checksum-SHA256') || 'UNKNOWN';
            const blob = await resp.blob();
            const downloadUrl = window.URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = downloadUrl;
            a.download = `training_feedback_audit_${Date.now()}.${fmt}`;
            document.body.appendChild(a);
            a.click();
            a.remove();
            setTimeout(() => window.URL.revokeObjectURL(downloadUrl), 1500);
            Notify.toast('✅ Export Completed', `File downloaded. SHA256 Integrity: ${checksum.substring(0, 16)}...`, 'ok', 4000);
          } catch (e) {
            Notify.toast('❌ Export Error', e.message, 'err', 3500);
          }
        },

  async sendTeacherPrompt() {
          const inp = document.getElementById('tr-teacher-input');
          const term = document.getElementById('tr-live-log-terminal');
          if (!inp || !term) return;
          const promptText = inp.value.trim();
          if (!promptText) return;
          inp.value = '';

          this._appendTerminal('INFO', 'TEACHER-PROMPT', `"${promptText}"`);
          this._appendTerminal('WARN', 'AI-REASONING', 'Processing query via 7-Stage Security Gateway & RAG Engine...');

          try {
            const resp = await this._authFetch(`/api/enterprise/chat/ai_assist?client_id=SUPERADMIN_TEACHER&query=${encodeURIComponent(promptText)}`);
            if (resp.ok) {
              const data = await resp.json();
              const rawResult = String(data.suggestion || data.warning || 'AI Response Generated');
              const safeHtmlResult = this._esc(rawResult).replace(/\n/g, '<br>');
              this._appendTerminal('OK', 'AI-OUTPUT', `<br>${safeHtmlResult}`, true);

              const actionRow = document.createElement('div');
              actionRow.style.marginTop = '4px';
              actionRow.style.display = 'flex';
              actionRow.style.gap = '6px';
              actionRow.style.alignItems = 'center';
              actionRow.innerHTML = `<button class="btn btn-warning btn-xs" style="padding:2px 8px;font-size:10px;" data-teach-prompt="${this._esc(promptText)}"><i class="fa-solid fa-graduation-cap" style="margin-right:4px"></i>Ajarkan Solusi Benar ke AI</button>`;
              term.appendChild(actionRow);

              this._appendTerminal('DEBUG', 'SECURITY-GW', '7-Stage 0-Trust Evaluated · Gunakan tombol Ajarkan Solusi jika perlu koreksi ground truth.');
            } else {
              const errJson = await resp.json().catch(() => ({}));
              this._appendTerminal('ERR', 'API-ERROR', errJson.error || resp.statusText || `HTTP ${resp.status}`);
            }
          } catch (e) {
            this._appendTerminal('ERR', 'ERROR', e.message);
          }
          term.scrollTop = term.scrollHeight;
        },

  teachAIInteractive(problemStr) {
          let prob = problemStr || '';
          try {
            if (prob.includes('%')) prob = decodeURIComponent(prob);
          } catch (_) {}
          prob = prob.trim() || 'Insiden / gejala belum dispesifikasikan';

          if (!window.Modal || typeof Modal.show !== 'function') {
            return;
          }

          const bodyHtml = `
            <div style="font-size:12px;display:flex;flex-direction:column;gap:10px">
              <div>
                <label style="font-weight:600;display:block;margin-bottom:4px;color:var(--txt2)">Permasalahan / Gejala (Problem):</label>
                <input id="tr-teach-prob-input" class="inp" style="width:100%" value="${this._esc(prob)}" />
              </div>
              <div>
                <label style="font-weight:600;display:block;margin-bottom:4px;color:var(--txt2)">Kategori Pengetahuan (RAG Category):</label>
                <select id="tr-teach-cat-input" class="inp" style="width:100%">
                  <option value="SUPERADMIN_TEACHER_REVISION">SUPERADMIN_TEACHER_REVISION</option>
                  <option value="NOC_RUNBOOK">NOC_RUNBOOK</option>
                  <option value="INFRASTRUCTURE_FIX">INFRASTRUCTURE_FIX</option>
                  <option value="NETWORK_TROUBLESHOOTING">NETWORK_TROUBLESHOOTING</option>
                  <option value="PRINTER_PERIPHERAL">PRINTER_PERIPHERAL</option>
                </select>
              </div>
              <div>
                <label style="font-weight:600;display:block;margin-bottom:4px;color:var(--txt2)">Solusi Benar / Langkah Remediasi Ground Truth:</label>
                <textarea id="tr-teach-sol-input" class="inp" rows="4" style="width:100%" placeholder="Masukkan langkah perbaikan terverifikasi (satu langkah per baris)..."></textarea>
              </div>
            </div>
          `;

          Modal.show('Ajarkan Solusi Benar ke AI (RAG Store)', bodyHtml, [
            { label: 'Batal', cls: 'btn-ghost', fn: () => Modal.close() },
            {
              label: 'Simpan & Latih AI',
              cls: 'btn-primary',
              fn: async () => {
                const editedProb = (document.getElementById('tr-teach-prob-input')?.value || '').trim();
                const category = (document.getElementById('tr-teach-cat-input')?.value || '').trim();
                const solution = (document.getElementById('tr-teach-sol-input')?.value || '').trim();
                if (!editedProb || !solution) {
                  Notify.toast('⚠️ Input Wajib', 'Problem dan Solusi wajib diisi.', 'warn', 2500);
                  return;
                }
                Modal.close();
                Notify.toast('🎓 Teaching AI', 'Mengirimkan koreksi solusi ke RAG Engine...', 'info', 2000);
                try {
                  const resp = await this._authFetch('/api/enterprise/chat/teach_ai', {
                    method: 'POST',
                    body: JSON.stringify({ problem: editedProb, solution, category })
                  });
                  const res = await resp.json().catch(() => ({}));
                  if (resp.ok) {
                    Notify.toast('✅ AI Learned Solution!', res.message || 'Tersimpan ke RAG Knowledge Engine', 'ok', 4000);
                    this._appendTerminal(
                      'WARN',
                      'TEACHER-SAVE',
                      `Masalah: "${this._esc(editedProb)}"<br>✅ Solusi: "${this._esc(solution)}"<br>💾 Persisted Item: ${this._esc(res.item_id || 'OK')} (${this._esc(category)})`,
                      true
                    );
                    this.load();
                  } else {
                    Notify.toast('❌ Gagal Mengajar AI', res.error || res.message || `HTTP ${resp.status}`, 'error', 3500);
                  }
                } catch (err) {
                  Notify.toast('❌ Error API', err.message, 'error', 3500);
                }
              }
            }
          ], '🎓');
        }
    });
  }
})();
