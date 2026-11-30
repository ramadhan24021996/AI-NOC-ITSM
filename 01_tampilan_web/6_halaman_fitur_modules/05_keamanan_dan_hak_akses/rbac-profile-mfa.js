/* modules/5_security_governance/rbac-profile-mfa.js — Profile & OTP Channel Setup */
Object.assign(window.Panels.rbac, {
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
});
