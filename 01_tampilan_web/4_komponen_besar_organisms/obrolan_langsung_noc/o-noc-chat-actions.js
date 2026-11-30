/* organisms/o-noc-chat-actions.js — Input, Attachments, Send & Status */
Object.assign(window.NocChat, {
  handleKeyDown(event) {
    if (event.key === 'Enter') {
      this.sendMessage();
    }
  },

  handleInput() {
    if (this.socket && this.socket.readyState === WebSocket.OPEN && this.activeSession) {
      this.socket.send(JSON.stringify({
        type: 'typing',
        client_id: this.activeSession.client_id,
        sender: 'OPERATOR'
      }));
    }
  },

  async handleFileSelect(event) {
    const files = event.target.files;
    if (!files || files.length === 0) return;

    const container = document.getElementById('chat-preview-container');
    if (!container) return;
    container.innerHTML = '';
    container.style.display = 'flex';

    this.attachments = [];

    for (let i = 0; i < Math.min(files.length, 5); i++) {
      const file = files[i];
      this.attachments.push(file);

      const item = document.createElement('div');
      item.className = 'chat-preview-item';

      if (file.type.startsWith('image/') && file.type !== 'image/svg+xml') {
        const reader = new FileReader();
        reader.onload = (e) => {
          item.innerHTML = '';
          const safeSrc = window._sanitizeSafeUrl ? window._sanitizeSafeUrl(e.target.result) : '';
          if (safeSrc) {
            const img = document.createElement('img');
            img.src = safeSrc;
            item.appendChild(img);
          }
          const btn = document.createElement('button');
          btn.className = 'chat-preview-item-remove';
          btn.type = 'button';
          btn.textContent = '×';
          btn.addEventListener('click', () => this.removeAttachment(i));
          item.appendChild(btn);
        };
        reader.readAsDataURL(file);
      } else {
        item.innerHTML = '';
        const iconDiv = document.createElement('div');
        iconDiv.className = 'file-icon';
        iconDiv.innerHTML = '<i class="fa-solid fa-file"></i>';
        const nameDiv = document.createElement('div');
        nameDiv.style.cssText = 'font-size:8px;position:absolute;bottom:2px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;width:90%;text-align:center';
        nameDiv.textContent = file.name;
        const btn = document.createElement('button');
        btn.className = 'chat-preview-item-remove';
        btn.type = 'button';
        btn.textContent = '×';
        btn.addEventListener('click', () => this.removeAttachment(i));
        item.appendChild(iconDiv);
        item.appendChild(nameDiv);
        item.appendChild(btn);
      }
      container.appendChild(item);
    }
  },

  removeAttachment(idx) {
    this.attachments.splice(idx, 1);
    const container = document.getElementById('chat-preview-container');
    if (container && container.children[idx]) {
      container.children[idx].remove();
    }
    if (this.attachments.length === 0 && container) {
      container.style.display = 'none';
    }
  },

  async sendMessage() {
    const input = document.getElementById('chat-text-input');
    if (!input) return;
    const text = input.value.trim();

    if (text === '' && this.attachments.length === 0) return;
    if (!this.activeSession) return;

    const attachmentPaths = [];

    if (this.attachments.length > 0) {
      for (const file of this.attachments) {
        const formData = new FormData();
        formData.append('file', file);
        try {
          const resp = await this._authFetch('/api/enterprise/chat/upload', {
            method: 'POST',
            body: formData
          });
          if (resp.ok) {
            const resData = await resp.json();
            if (resData.attachment_path) attachmentPaths.push(resData.attachment_path);
          }
        } catch (err) {
          console.error('Failed to upload file:', err);
        }
      }
    }

    const attachJoined = attachmentPaths.join(',');

    try {
      const resp = await this._authFetch('/api/enterprise/chat/send', {
        method: 'POST',
        body: JSON.stringify({
          client_id: this.activeSession.client_id,
          pc_name: this.activeSession.pc_name,
          sender: 'OPERATOR',
          message: text,
          attachment_url: attachJoined
        })
      });

      if (resp.ok) {
        const resJson = await resp.json().catch(() => ({}));
        const saved = resJson.data || {
          id: Date.now(),
          client_id: this.activeSession.client_id,
          sender: 'OPERATOR',
          message: text,
          attachment_path: attachJoined,
          read_status: 'DELIVERED',
          created_at: new Date().toISOString()
        };
        const exists = this.messages.some(m => String(m.id) === String(saved.id));
        if (!exists) {
          this.messages.push(saved);
          this.renderMessages();
        }
      } else if (this.socket && this.socket.readyState === WebSocket.OPEN) {
        this.socket.send(JSON.stringify({
          type: 'SEND_MESSAGE',
          client_id: this.activeSession.client_id,
          sender: 'OPERATOR',
          data: {
            client_id: this.activeSession.client_id,
            message: text,
            attachment_url: attachJoined
          }
        }));
      }
    } catch (err) {
      console.error('Failed to send chat message:', err);
    }

    input.value = '';
    this.attachments = [];
    { const _el = document.getElementById('chat-preview-container'); if (_el) { _el.innerHTML = ''; _el.style.display = 'none'; } }
  },

  async deleteSession(clientId, pcName) {
    if (!clientId) return;
    const userRole = this._getCurrentRole();
    if (userRole !== 'superadmin') {
      alert('Akses ditolak. Fitur hapus sesi chat hanya untuk role SUPERADMIN.');
      return;
    }
    const displayName = pcName || clientId;
    if (!confirm(`Apakah Anda yakin ingin menghapus sesi chat PC '${displayName}'?\n\nSeluruh riwayat pesan & sesi ini akan dihapus permanen.`)) {
      return;
    }
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/sessions/${encodeURIComponent(clientId)}`, {
        method: 'DELETE'
      });
      if (resp.ok) {
        if (window.Notify && typeof window.Notify.toast === 'function') {
          window.Notify.toast('🗑️', `Sesi chat '${displayName}' berhasil dihapus.`, 'success');
        }
        this.sessions = (this.sessions || []).filter(s => s.client_id !== clientId && s.pc_name !== displayName);
        if (this.activeSession && (this.activeSession.client_id === clientId || this.activeSession.pc_name === displayName)) {
          this.activeSession = null;
          { const _el = document.getElementById('chat-main-window'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-context-sidebar'); if (_el) _el.style.display = 'none'; }
          { const _el = document.getElementById('chat-main-empty'); if (_el) _el.style.display = 'flex'; }
        }
        this.renderSessions();
      } else {
        const errData = await resp.json().catch(() => ({}));
        alert('Gagal menghapus sesi: ' + (errData.error || 'Server Error'));
      }
    } catch (err) {
      console.error('Failed to delete chat session:', err);
      alert('Gagal menghapus sesi: ' + err.message);
    }
  },

  async toggleSessionStatus() {
    if (!this.activeSession) return;
    const nextStatus = this.activeSession.status === 'CLOSED' ? 'ACTIVE' : 'CLOSED';
    try {
      const resp = await this._authFetch(`/api/enterprise/chat/sessions/status/${encodeURIComponent(this.activeSession.client_id)}`, {
        method: 'POST',
        body: JSON.stringify({ status: nextStatus })
      });
      if (resp.ok) {
        this.activeSession.status = nextStatus;
        this.renderSessions();
        { const _el = document.getElementById('btn-session-status-text'); if (_el) _el.textContent = nextStatus === 'CLOSED' ? 'Reopen Session' : 'Close Session'; }
      }
    } catch (err) {
      console.error('Failed to toggle session status:', err);
    }
  },
});
