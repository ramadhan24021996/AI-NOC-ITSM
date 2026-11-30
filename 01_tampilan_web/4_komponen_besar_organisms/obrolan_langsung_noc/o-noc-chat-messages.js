/* organisms/o-noc-chat-messages.js — Messages, Suggestions & Device Context */
Object.assign(window.NocChat, {
  renderIncidentDetectedCard(raw, m) {
    const incIdMatch = raw.match(/Incident ID:\s*<\/b>\s*(\d+)/i) || raw.match(/Incident ID:\s*(\d+)/i) || raw.match(/#INC-(\d+)/i);
    const incId = this.escapeHTML(incIdMatch ? incIdMatch[1] : '');

    const sevMatch = raw.match(/Severity:\s*<\/b>\s*(\w+)/i) || raw.match(/Severity:\s*(\w+)/i);
    const rawSev = sevMatch ? sevMatch[1].toUpperCase() : 'CRITICAL';
    const severity = this.escapeHTML(rawSev);

    const diagMatch = raw.match(/Analisa AI:\s*<\/b>\s*([\s\S]*?)(?=<b>Rekomendasi:|$)/i) || raw.match(/Analisa AI:\s*([\s\S]*?)(?=Rekomendasi:|$)/i);
    const diagText = this.escapeHTML(diagMatch ? diagMatch[1].replace(/<[^>]*>/g, '').trim() : raw.replace(/<[^>]*>/g, '').trim());

    const recMatch = raw.match(/Rekomendasi:\s*<\/b>\s*([\s\S]*?)$/i) || raw.match(/Rekomendasi:\s*([\s\S]*?)$/i);
    const recText = this.escapeHTML(recMatch ? recMatch[1].replace(/<[^>]*>/g, '').trim() : 'Inspeksi telemetri NATS & verifikasi kesiapan bukti Rule #6');

    const isCrit = rawSev === 'CRITICAL';
    const badgeColor = isCrit ? '#ef4444' : '#f59e0b';
    const badgeBg = isCrit ? 'rgba(239, 68, 68, 0.15)' : 'rgba(245, 158, 11, 0.15)';

    return `
      <div class="ai-analysis-card ${isCrit ? 'crit' : 'warn'}" style="padding:14px">
        <div class="ai-card-header" style="margin-bottom:8px;padding-bottom:8px">
          <div class="ai-card-title" style="color:#ef4444;font-size:13px">
            <i class="fa-solid fa-triangle-exclamation"></i>
            <span>INCIDENT TERDETEKSI (${incId ? '#INC-' + incId : 'Telemetry Alert'})</span>
          </div>
          <span style="background:${badgeBg};color:${badgeColor};border:1px solid ${badgeColor};padding:2px 8px;border-radius:4px;font-weight:700;font-size:10.5px">
            ${severity}
          </span>
        </div>

        <div style="font-size:12px;margin-bottom:8px">
          <b>Analisa AI:</b> <span style="color:#cbd5e1">${diagText}</span>
        </div>

        <div style="font-size:11.5px;background:rgba(255,255,255,0.03);padding:8px;border-radius:6px;margin-bottom:10px">
          <b style="color:#a78bfa"><i class="fa-solid fa-lightbulb"></i> Rekomendasi Mitigasi:</b>
          <div style="color:#94a3b8;margin-top:4px">${recText}</div>
        </div>

        ${incId ? `
        <div style="display:flex;gap:6px;justify-content:flex-end">
          <button class="btn btn-primary btn-xs" onclick="NocChat.escalateIncident('${incId}')"><i class="fa-solid fa-headset"></i> Laporkan ke NOC</button>
          <button class="btn btn-success btn-xs" onclick="NocChat.resolveIncident('${incId}')"><i class="fa-solid fa-circle-check"></i> Ajukan Verifikasi Self-Healing (Rule #6)</button>
        </div>
        ` : ''}
      </div>
    `;
  },

  renderAISuggestionCard(raw, m) {
    let cleanText = raw.replace(/<[^>]*>/g, '').trim();
    cleanText = cleanText.replace(/Saran-Jawaban AI/i, '').trim();
    const safeText = this.escapeHTML(cleanText);

    return `
      <div style="background:rgba(139, 92, 246, 0.1);border:1px solid rgba(139, 92, 246, 0.3);border-radius:8px;padding:12px;color:#e2e8f0;font-size:12px">
        <div style="font-weight:700;color:#a78bfa;margin-bottom:6px;display:flex;align-items:center;gap:6px">
          <i class="fa-solid fa-wand-magic-sparkles"></i> Saran Jawaban AI
        </div>
        <div style="color:#cbd5e1;line-height:1.4">${safeText}</div>
      </div>
    `;
  },

  renderMessages() {
    const container = document.getElementById('chat-bubbles-container');
    if (!container) return;
    container.innerHTML = '';

    (this.messages || []).forEach(m => {
      const wrapper = document.createElement('div');
      const senderUpper = String(m.sender || 'SYSTEM').toUpperCase();
      let roleClass = 'system';
      if (senderUpper === 'CLIENT') roleClass = 'client';
      else if (senderUpper === 'OPERATOR') roleClass = 'operator';
      else if (senderUpper === 'AI_HYPOTHESIS' || senderUpper === 'AI') roleClass = 'ai';

      const rawMsg = m.message || '';
      if (rawMsg.includes('SYSTEM ROLE:') || rawMsg.includes('INCIDENT SUMMARY:') || rawMsg.includes('Analisa Selesai') || rawMsg.includes('INCIDENT TERDETEKSI')) {
        roleClass = 'ai';
      }

      wrapper.className = `chat-bubble-wrapper ${roleClass}`;

      const timestamp = m.created_at ? new Date(m.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '--:--';
      let readBadge = '';
      if (senderUpper === 'OPERATOR') {
        const rs = String(m.read_status || '').toUpperCase();
        if (rs === 'READ') readBadge = '✓✓ Read';
        else if (rs === 'DELIVERED') readBadge = '✓✓';
        else readBadge = '✓';
      }

      let content = this.formatAIMessageContent(m);
      const attachStr = m.attachment_path || m.attachment_url || '';

      if (attachStr) {
        const files = attachStr.split(',').filter(Boolean);
        let attachHTML = '<div style="margin-top:8px;display:flex;gap:6px;flex-wrap:wrap">';
        files.forEach(f => {
          const trimmed = f.trim();
          const ext = trimmed.split('.').pop().toLowerCase();
          const rawUrl = encodeURI(trimmed.startsWith('/') ? trimmed : '/' + trimmed);
          const safeF = (window._sanitizeSafeUrl ? window._sanitizeSafeUrl(rawUrl) : rawUrl);
          if (!safeF) return;
          const safeFAttr = this.escapeHTML(safeF);
          const safeName = this.escapeHTML(trimmed.split('/').pop());
          if (['png', 'jpg', 'jpeg', 'gif'].includes(ext)) {
            attachHTML += `<a href="${safeFAttr}" target="_blank" rel="noopener noreferrer"><img src="${safeFAttr}" style="max-width:150px;max-height:150px;border-radius:4px;border:1px solid rgba(255,255,255,0.1)"/></a>`;
          } else {
            attachHTML += `<a href="${safeFAttr}" target="_blank" rel="noopener noreferrer" class="chat-session-item-status chat-status-open" style="display:flex;align-items:center;gap:4px;text-decoration:none"><i class="fa-solid fa-file-arrow-down"></i> ${safeName}</a>`;
          }
        });
        attachHTML += '</div>';
        content += attachHTML;
      }

      const safeBubbleContent = (window.DOMPurify && typeof window.DOMPurify.sanitize === 'function')
        ? window.DOMPurify.sanitize(content)
        : content;
      wrapper.innerHTML = `
        <div class="chat-bubble">
          ${safeBubbleContent}
        </div>
        <div class="chat-bubble-meta">
          <span>${this.escapeHTML(timestamp)}</span>
          ${readBadge ? `<span style="color:var(--blue)">${readBadge}</span>` : ''}
        </div>
      `;
      container.appendChild(wrapper);
    });

    container.scrollTop = container.scrollHeight;
  },

  async loadSuggestions(client_id, pc_name) {
    try {
      const targetPC = pc_name || (this.activeSession && this.activeSession.pc_name) || client_id;
      const [respAssist, respSuggest] = await Promise.all([
        this._authFetch(`/api/enterprise/chat/ai_assist?client_id=${encodeURIComponent(client_id)}`).catch(() => null),
        this._authFetch(`/api/dashboard_chat/suggest?client_id=${encodeURIComponent(targetPC)}&limit=4`).catch(() => null)
      ]);

      const combined = [];
      const seen = new Set();
      const addChip = (text) => {
        const clean = String(text || '').trim();
        if (!clean || clean.includes('No client messages') || clean.startsWith('###')) return;
        // Strip multi-line checklist if it's a long block; take first actionable line or keep concise chip
        const singleLine = clean.includes('\n')
          ? clean.split('\n').map(l => l.trim()).filter(l => l && !l.startsWith('🛠') && !l.startsWith('✅') && !l.startsWith('□'))[0] || ''
          : clean;
        if (!singleLine || seen.has(singleLine.toLowerCase())) return;
        seen.add(singleLine.toLowerCase());
        combined.push(singleLine);
      };

      if (respAssist && respAssist.ok) {
        const d1 = await respAssist.json().catch(() => ({}));
        if (Array.isArray(d1.suggestions)) d1.suggestions.forEach(addChip);
        else if (d1.suggestion) addChip(d1.suggestion);
      }
      if (respSuggest && respSuggest.ok) {
        const d2 = await respSuggest.json().catch(() => ({}));
        if (Array.isArray(d2.suggestions)) d2.suggestions.forEach(addChip);
      }

      const chips = document.getElementById('chat-suggest-chips');
      if (!chips) return;
      chips.innerHTML = '';

      combined.slice(0, 5).forEach(s => {
        const chip = document.createElement('div');
        chip.className = 'chat-suggest-chip';
        chip.title = 'Klik untuk menyalin ke kolom pesan (atau tekan Enter untuk mengirim)';
        chip.textContent = s;
        chip.onclick = () => {
          const inp = document.getElementById('chat-text-input');
          if (inp) {
            inp.value = s;
            inp.focus();
          }
        };
        chips.appendChild(chip);
      });
    } catch (err) {
      console.error('Failed to load suggested replies:', err);
    }
  },

  async loadDeviceContext(client_id) {
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/device_context/${encodeURIComponent(client_id)}`);
      if (!resp.ok) return;
      const data = await resp.json().catch(() => ({}));

      const incList = document.getElementById('ctx-incidents-list');
      if (incList) {
        incList.innerHTML = '';
        if (Array.isArray(data.incidents) && data.incidents.length > 0) {
          data.incidents.forEach(inc => {
            const incId = inc.incident_id || inc.id || 0;
            const item = document.createElement('div');
            item.className = 'chat-context-item';
            item.style.cursor = 'pointer';
            item.title = 'Klik untuk membuka Popup Diagnostic AI & Telemetry';
            item.onclick = () => this.openIncidentDetailPopup(incId);
            const safeSev = this.escapeHTML(inc.severity || 'HIGH');
            const safeSt = this.escapeHTML(inc.status || 'OPEN');
            const safeDesc = this.escapeHTML(inc.description || 'Anomali Telemetri');
            const safeTime = inc.created_at ? this.escapeHTML(new Date(inc.created_at).toLocaleString('id-ID')) : '—';
            item.innerHTML = `
              <div style="font-weight:600;color:var(--red);display:flex;justify-content:space-between;align-items:center">
                <span>#${this.escapeHTML(incId)} · ${safeSev} - ${safeSt}</span>
                <i class="fa-solid fa-up-right-from-square" style="font-size:10px;color:var(--blue)"></i>
              </div>
              <div style="margin-top:2px">${safeDesc}</div>
              <div style="font-size:9px;color:#64748b;margin-top:2px">${safeTime}</div>
            `;
            incList.appendChild(item);
          });
        } else {
          incList.innerHTML = `<div style="color:#64748b;font-size:11px">Tidak ada insiden aktif.</div>`;
        }
      }

      const remoteList = document.getElementById('ctx-remote-list');
      if (remoteList) {
        remoteList.innerHTML = '';
        if (Array.isArray(data.remote_sessions) && data.remote_sessions.length > 0) {
          data.remote_sessions.forEach(sess => {
            const item = document.createElement('div');
            item.className = 'chat-context-item';
            const safeOp = this.escapeHTML(sess.operator || 'Remote Agent');
            const safeSt = this.escapeHTML(sess.status || 'ONLINE');
            const safeReason = this.escapeHTML(sess.reason || 'Remote Access');
            const safeTime = sess.start_time ? this.escapeHTML(new Date(sess.start_time).toLocaleString('id-ID')) : '—';
            item.innerHTML = `
              <div style="font-weight:600;color:var(--blue)">${safeOp} (${safeSt})</div>
              <div>Detail: ${safeReason}</div>
              <div style="font-size:9px;color:#64748b">${safeTime}</div>
            `;
            remoteList.appendChild(item);
          });
        } else {
          remoteList.innerHTML = `<div style="color:#64748b;font-size:11px">Tidak ada log remote.</div>`;
        }
      }

      const grid = document.getElementById('ctx-screenshots-grid');
      if (grid) {
        grid.innerHTML = '';
        if (Array.isArray(data.screenshots) && data.screenshots.length > 0) {
          data.screenshots.forEach(sc => {
            const files = String(sc.attachment_path || '').split(',').filter(Boolean);
            files.forEach(f => {
              const thumb = document.createElement('div');
              thumb.className = 'chat-context-img-thumb';
              const rawUrl = encodeURI(f.startsWith('/') ? f : '/' + f);
              const safeUrl = window._sanitizeSafeUrl ? window._sanitizeSafeUrl(rawUrl) : rawUrl;
              if (safeUrl) {
                const a = document.createElement('a');
                a.href = safeUrl;
                a.target = '_blank';
                a.rel = 'noopener noreferrer';
                const img = document.createElement('img');
                img.src = safeUrl;
                a.appendChild(img);
                thumb.appendChild(a);
                grid.appendChild(thumb);
              }
            });
          });
        } else {
          grid.innerHTML = `<div style="color:#64748b;font-size:11px;grid-column: span 3">Tidak ada screenshot.</div>`;
        }
      }
    } catch (err) {
      console.error('Failed to load device context:', err);
    }
  },
});
