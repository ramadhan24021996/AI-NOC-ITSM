/* organisms/o-noc-chat-events.js — Socket Events, Alert Sound & Incident Actions */
Object.assign(window.NocChat, {
  handleSocketEvent(event) {
    if (event.type === 'SESSION_DELETED') {
      const delId = event.client_id || (event.data && event.data.client_id);
      if (delId) {
        this.sessions = (this.sessions || []).filter(s => s.client_id !== delId && s.pc_name !== delId);
        if (this.activeSession && (this.activeSession.client_id === delId || this.activeSession.pc_name === delId)) {
          this.activeSession = null;
          { const _el = document.getElementById('chat-main-window'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-context-sidebar'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-main-empty'); if (_el) _el.style.display = 'flex'; }
        }
        this.renderSessions();
      }
      return;
    }

    if (event.type === 'RECEIVE_MESSAGE' || event.type === 'message') {
      const msg = event.data || {};
      const msgId = msg.message_id || msg.id;
      const msgText = msg.message;
      const attachUrl = msg.attachment_url || msg.attachment_path;

      if (this.activeSession && (event.client_id === this.activeSession.client_id || event.client_id === this.activeSession.pc_name)) {
        const idx = this.messages.findIndex(m => String(m.id) === String(msgId));
        const msgObj = {
          id: msgId,
          client_id: event.client_id,
          sender: event.sender_type || event.sender || msg.sender || 'CLIENT',
          message: msgText,
          attachment_path: attachUrl,
          read_status: msg.read_status || 'DELIVERED',
          created_at: msg.timestamp || msg.created_at || new Date().toISOString()
        };

        if (idx !== -1) {
          this.messages[idx] = msgObj;
        } else {
          this.messages.push(msgObj);
          if (String(msgObj.sender).toUpperCase() === 'CLIENT' && this.socket && this.socket.readyState === WebSocket.OPEN) {
            this.socket.send(JSON.stringify({
              type: 'MESSAGE_READ',
              client_id: event.client_id,
              data: { message_id: msgId }
            }));
          }
        }
        this.renderMessages();
      } else {
        this.playAlertSound();
        this.updateUnreadCount(1);
      }
      this.loadSessions();
    } else if (event.type === 'START_TYPING' || event.type === 'typing') {
      if (this.activeSession && event.client_id === this.activeSession.client_id && (event.sender === 'CLIENT' || event.sender_type === 'CLIENT')) {
        const label = document.getElementById('typing-indicator-label');
        if (label) label.textContent = 'Client sedang mengetik...';
        clearTimeout(this.typingTimer);
        this.typingTimer = setTimeout(() => {
          if (label) label.textContent = '';
        }, 3000);
      }
    } else if (event.type === 'STOP_TYPING') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const label = document.getElementById('typing-indicator-label');
        if (label) label.textContent = '';
      }
    } else if (event.type === 'MESSAGE_READ' || event.type === 'read_receipt') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const msgID = (event.data && event.data.message_id) || null;
        if (msgID !== null) {
          const idx = this.messages.findIndex(m => String(m.id) === String(msgID));
          if (idx !== -1) {
            this.messages[idx].read_status = 'READ';
            this.renderMessages();
          }
        }
      }
    } else if (event.type === 'SESSION_ASSIGNED' || event.type === 'SESSION_SOLVED' || event.type === 'operator_status' || event.type === 'CONNECT' || event.type === 'DISCONNECT') {
      this.loadSessions();
    } else if (event.type === 'AI_SUGGESTION') {
      if (this.activeSession && event.client_id === this.activeSession.client_id) {
        const aiText = event.data && event.data.summary ? event.data.summary : null;
        if (aiText) {
          const aiMsg = {
            id: 'ai-' + Date.now(),
            client_id: event.client_id,
            sender: 'AI_HYPOTHESIS',
            message: '🤖 AI ASSIST: ' + aiText,
            attachment_path: '',
            created_at: new Date().toISOString()
          };
          this.messages.push(aiMsg);
          this.renderMessages();
        }
      }
    }
  },

  playAlertSound() {
    try {
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      if (AudioCtx) {
        const ctx = new AudioCtx();
        const osc = ctx.createOscillator();
        const gain = ctx.createGain();
        osc.type = 'sine';
        osc.frequency.setValueAtTime(587.33, ctx.currentTime);
        gain.gain.setValueAtTime(0.05, ctx.currentTime);
        gain.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + 0.25);
        osc.connect(gain);
        gain.connect(ctx.destination);
        osc.start();
        osc.stop(ctx.currentTime + 0.25);
      }
    } catch (err) { }
  },

  async openIncidentDetailPopup(incidentId) {
    if (window.Notify && Notify.toast) Notify.toast('🔍', 'Memuat detail insiden #' + incidentId, 'info');
    try {
      const resp = await this._authFetch(`/api/incidents/${encodeURIComponent(incidentId)}/detail`).catch(() => null);
      let detail = null;
      if (resp && resp.ok) {
        detail = await resp.json().catch(() => null);
      }

      const incObj = (detail && detail.incident) ? detail.incident : {};
      const pcName = incObj.device_name || (this.activeSession ? this.activeSession.pc_name : 'PC Client');
      const sev = String(incObj.severity || 'HIGH').toUpperCase();
      const status = String(incObj.status || 'OPEN').toUpperCase();
      const flag = incObj.flag || 'TELEMETRY_ALERT';
      const evidence = incObj.evidence || 'Anomali telemetri terdeteksi pada perangkat.';
      const createdAt = incObj.timestamp ? new Date(incObj.timestamp).toLocaleString('id-ID') : '—';
      const firstHyp = (detail && detail.ai_reflection && detail.ai_reflection.first_hypothesis) || flag;
      const finalDec = (detail && detail.ai_reflection && detail.ai_reflection.final_decision && !String(detail.ai_reflection.final_decision).startsWith('###'))
        ? detail.ai_reflection.final_decision
        : 'Evaluasi SOP Remediasi & Verifikasi Dual-Evidence (Rule #6)';

      const sevColor = sev === 'CRITICAL' ? 'var(--red)' : sev === 'HIGH' ? 'var(--orange)' : 'var(--blue)';

      const content = `
        <div style="text-align:left;font-size:12.5px;color:var(--txt)">
          <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;padding-bottom:8px;border-bottom:1px solid var(--bd)">
            <div style="font-size:14px;font-weight:700;color:var(--txt)">
              <i class="fa-solid fa-triangle-exclamation" style="color:${sevColor};margin-right:6px"></i>
              Incident #${this.escapeHTML(incidentId)} &bull; ${this.escapeHTML(pcName)}
            </div>
            <div>
              <span class="badge" style="background:${sevColor};color:#fff;font-weight:700">${this.escapeHTML(sev)}</span>
              <span class="badge bd-bl" style="margin-left:4px">${this.escapeHTML(status)}</span>
            </div>
          </div>

          <div class="grid-2 mb-12" style="gap:10px">
            <div style="background:rgba(255,255,255,0.03);padding:10px;border-radius:6px;border:1px solid var(--bd)">
              <div style="font-size:10px;color:var(--txt3);text-transform:uppercase">Signature / Flag</div>
              <div style="font-weight:600;margin-top:2px;color:var(--cyan)">${this.escapeHTML(flag)}</div>
            </div>
            <div style="background:rgba(255,255,255,0.03);padding:10px;border-radius:6px;border:1px solid var(--bd)">
              <div style="font-size:10px;color:var(--txt3);text-transform:uppercase">Waktu Kejadian</div>
              <div style="font-weight:600;margin-top:2px">${this.escapeHTML(createdAt)}</div>
            </div>
          </div>

          <div style="margin-bottom:12px">
            <div style="font-weight:700;color:var(--purple2);margin-bottom:6px;font-size:12px">
              <i class="fa-solid fa-comments" style="margin-right:4px"></i> Diagnostik Telemetri & Bukti Nyata
            </div>
            <div style="background:rgba(15,23,42,0.6);border:1px solid rgba(139,92,246,0.3);padding:10px;border-radius:6px;font-size:11.5px">
              <div style="margin-bottom:6px"><b>🔴 Bukti Telemetri:</b> <span style="color:var(--txt)">${this.escapeHTML(evidence)}</span></div>
              <div style="margin-bottom:6px"><b>🔍 Hipotesis AI:</b> <span style="color:var(--txt2)">${this.escapeHTML(firstHyp)}</span></div>
              <div><b>🛡️ Gate Rule #6:</b> <span style="color:var(--orange2)">Status tetap PENDING_VERIFICATION hingga Execution Evidence & Post-Remediation Telemetry terpenuhi.</span></div>
            </div>
          </div>

          <div style="margin-bottom:12px">
            <div style="font-weight:700;color:var(--green2);margin-bottom:4px;font-size:12px">
              <i class="fa-solid fa-list-check" style="margin-right:4px"></i> Rekomendasi Remediasi
            </div>
            <div style="background:rgba(34,197,94,0.08);padding:10px;border-radius:6px;border:1px solid rgba(34,197,94,0.2);font-size:11.5px">
              <div>&bull; ${this.escapeHTML(finalDec)}</div>
              <div>&bull; Pastikan bukti eksekusi & metrik pemulihan tercatat pada Evidence Explorer (Rule #6)</div>
            </div>
          </div>
        </div>
      `;

      const safeId = this.escapeHTML(incidentId);
      Modal.show('🚨 Detail Insiden #' + safeId, content, [
        { label: 'Audit Bukti (Rule #6)', cls: 'btn-primary', fn: () => { Modal.close(); if (window.Panels?.smart_stream?.openEvidence) Panels.smart_stream.openEvidence(incidentId); } },
        { label: 'Escalate to NOC', cls: 'btn-danger', fn: () => { this.escalateIncident(incidentId); Modal.close(); } },
        { label: 'Ajukan Verifikasi Self-Healing', cls: 'btn-success', fn: () => { this.resolveIncident(incidentId); Modal.close(); } },
        { label: 'Tutup', cls: 'btn-secondary', fn: () => Modal.close() }
      ]);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memuat detail insiden: ' + err.message, 'error');
    }
  },

  async escalateIncident(incidentId) {
    if (!this.activeSession) return;
    const parsedId = parseInt(incidentId, 10);
    if (!parsedId) {
      if (window.Notify && Notify.toast) Notify.toast('⚠️', 'ID Insiden tidak valid untuk eskalasi.', 'warn');
      return;
    }
    if (window.Notify && Notify.toast) Notify.toast('🚀', 'Mengirim eskalasi ke NOC...', 'info');
    try {
      await DataService.fetch('/api/incident/escalate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ incident_id: parsedId, client_id: this.activeSession.client_id })
      });
      if (window.Notify && Notify.toast) Notify.toast('✅', 'Eskalasi ke NOC berhasil dikirim!', 'success');
      this.loadHistory(this.activeSession.client_id);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memuat eskalasi: ' + err.message, 'error');
    }
  },

  async resolveIncident(incidentId) {
    if (!this.activeSession) return;
    const parsedId = parseInt(incidentId, 10);
    if (!parsedId) {
      if (window.Notify && Notify.toast) Notify.toast('⚠️', 'ID Insiden tidak valid untuk verifikasi.', 'warn');
      return;
    }
    if (window.Notify && Notify.toast) Notify.toast('⏳', 'Mengajukan verifikasi Self-Healing (Rule #6)...', 'info');
    try {
      await DataService.resolveIncident(parsedId, this.activeSession.pc_name);
      if (window.Notify && Notify.toast) Notify.toast('✅', 'Status dialihkan ke PENDING_VERIFICATION menunggu bukti telemetri!', 'success');
      this.loadHistory(this.activeSession.client_id);
    } catch (err) {
      if (window.Notify && Notify.toast) Notify.toast('❌', 'Gagal memproses verifikasi insiden: ' + err.message, 'error');
    }
  },

  updateUnreadCount(delta) {
    const badge = document.getElementById('bdg-chat');
    if (!badge) return;
    let val = parseInt(badge.textContent || '0', 10) + delta;
    if (val < 0) val = 0;
    badge.textContent = val;
    badge.style.display = val > 0 ? 'inline-block' : 'none';
  }
});

document.addEventListener('DOMContentLoaded', () => {
  NocChat.init();
});
