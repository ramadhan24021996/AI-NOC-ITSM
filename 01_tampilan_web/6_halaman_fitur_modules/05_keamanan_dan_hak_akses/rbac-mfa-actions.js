/* modules/5_security_governance/rbac-mfa-actions.js — MFA Enable/Disable & Profile Save */
Object.assign(window.Panels.rbac, {
    async enableMfa() {
      const channel = this._selectedMfaChannel || 'totp';
      const destination = channel === 'totp' ? '' : (document.getElementById('prof-mfa-destination')?.value || '').trim();
      const code = (document.getElementById('prof-mfa-enable-code')?.value || '').trim();
      const password = document.getElementById('prof-mfa-enable-password')?.value || '';
      if (!code || !password) {
        Notify.toast('⚠️ Validasi', 'Masukkan kode OTP 6-digit dan Password Anda saat ini.', 'warn', 3500);
        return;
      }

      const resp = await this._request('/api/auth/mfa/enable', {
        method: 'POST',
        body: JSON.stringify({ channel, destination, code, password })
      });
      if (this._isMutationSuccess(resp)) {
        const newToken = (resp && resp.data && resp.data.token) || (resp && resp.token);
        if (newToken) {
          sessionStorage.setItem('noc_jwt_token', newToken);
          sessionStorage.setItem('noc_auth', '1');
          localStorage.removeItem('noc_jwt_token');
        }
        window.__mfaEnrollmentLocked = false;
        const lockBanner = document.getElementById('mfa-enrollment-lock-banner');
        if (lockBanner) lockBanner.remove();
        Notify.toast('✅ 2FA Aktif', '2FA (' + this._mfaChannelDisplay(channel) + ') berhasil diaktifkan. Menghubungkan ulang WebSocket...', 'ok', 3500);
        this.cancelSetupMfa();
        await this.loadMyProfile();
        if (window.WSService && typeof window.WSService.reconnect === 'function') {
          window.WSService.reconnect();
        }
        if (window.NocChat && typeof window.NocChat.connectWS === 'function') {
          window.NocChat.connectWS();
        }
      } else {
        Notify.toast('⚠️ Gagal Aktivasi 2FA', this._extractError(resp, 'Kode OTP atau password tidak valid'), 'warn', 4500);
      }
    },

    toggleDisableMfaPanel(show) {
      const disablePanel = document.getElementById('prof-mfa-disable-panel');
      const setupPanel = document.getElementById('prof-mfa-setup-panel');
      const otpRow = document.getElementById('prof-mfa-disable-otp-row');
      const otpHint = document.getElementById('prof-mfa-disable-hint');
      const pwEl = document.getElementById('prof-mfa-disable-password');
      const codeEl = document.getElementById('prof-mfa-disable-code');
      if (pwEl) pwEl.value = '';
      if (codeEl) codeEl.value = '';
      if (otpRow) {
        const ch = this._activeMfaChannel || 'totp';
        if (ch !== 'totp') {
          otpRow.style.display = 'flex';
          if (otpHint) {
            otpHint.textContent = 'Kirim kode OTP konfirmasi ke ' + this._mfaChannelDisplay(ch) + (this._activeMfaDestMasked ? ' (' + this._activeMfaDestMasked + ')' : '') + '.';
          }
        } else {
          otpRow.style.display = 'none';
        }
      }
      if (show && setupPanel) setupPanel.style.display = 'none';
      if (disablePanel) disablePanel.style.display = show ? 'block' : 'none';
    },

    async disableMfa() {
      const password = document.getElementById('prof-mfa-disable-password')?.value || '';
      const code = (document.getElementById('prof-mfa-disable-code')?.value || '').trim();
      if (!password || !code) {
        Notify.toast('⚠️ Validasi', 'Masukkan Password saat ini dan kode OTP 6-digit untuk menonaktifkan 2FA.', 'warn', 4000);
        return;
      }

      const resp = await this._request('/api/auth/mfa/disable', {
        method: 'POST',
        body: JSON.stringify({ password, code })
      });
      if (this._isMutationSuccess(resp)) {
        Notify.toast('✅ 2FA Dinonaktifkan', 'Two-Factor Authentication telah dinonaktifkan.', 'ok', 3000);
        this.toggleDisableMfaPanel(false);
        await this.loadMfaStatus();
      } else {
        Notify.toast('⚠️ Gagal Nonaktifkan 2FA', this._extractError(resp, 'Gagal menonaktifkan 2FA'), 'warn', 4500);
      }
    },

    async saveMyProfile() {
      const usernameEl = document.getElementById('prof-username');
      const displayName = (document.getElementById('prof-displayname')?.value || '').trim();
      const username = (usernameEl?.value || '').trim();
      const avatar = (document.getElementById('prof-avatar')?.value || '').trim();
      const email = (document.getElementById('prof-email')?.value || '').trim();
      const phoneNumber = (document.getElementById('prof-phone')?.value || '').trim();
      const telegramChatId = (document.getElementById('prof-telegram-chat-id')?.value || '').trim();
      const oldPassword = document.getElementById('prof-oldpassword')?.value || '';
      const newPassword = document.getElementById('prof-newpassword')?.value || '';
      const apiTokenInput = document.getElementById('prof-apitoken');
      const apiTokenRaw = apiTokenInput ? apiTokenInput.value.trim() : '';

      if (!username) {
        Notify.toast('⚠️ Validasi', 'Username tidak boleh kosong.', 'warn', 3500);
        return;
      }

      const isChangingUsername = Boolean(this._loadedUsername && username !== this._loadedUsername);
      const isChangingPassword = newPassword.length > 0;
      const isChangingApiToken = Boolean(apiTokenRaw && apiTokenRaw !== this._loadedApiToken);

      if ((isChangingUsername || isChangingPassword || isChangingApiToken) && !oldPassword) {
        Notify.toast('⚠️ Validasi', 'Password Lama wajib diisi saat mengubah username, password, atau API Token.', 'warn', 4000);
        return;
      }
      if (isChangingPassword && !this._isStrongPassword(newPassword)) {
        Notify.toast('⚠️ Password Lemah', 'Password baru minimal 8 karakter dan wajib mengandung huruf besar, huruf kecil, angka, dan simbol.', 'warn', 4500);
        return;
      }

      try {
        const resp = await this._request('/api/auth/profile', {
          method: 'POST',
          body: JSON.stringify({
            display_name: displayName,
            username: username,
            avatar: avatar,
            email: email,
            phone_number: phoneNumber,
            telegram_chat_id: telegramChatId,
            old_password: oldPassword,
            new_password: newPassword,
            api_token: isChangingApiToken ? apiTokenRaw : ''
          })
        });

        if (this._isMutationSuccess(resp)) {
          const d = resp.data || {};
          if (d.token) {
            sessionStorage.setItem('noc_jwt_token', d.token);
          }
          if (d.user_id) {
            sessionStorage.setItem('user_id', d.user_id);
            window.currentUserId = d.user_id;
            this._loadedUsername = d.user_id;
          } else {
            this._loadedUsername = username;
          }
          if (isChangingApiToken) {
            this._loadedApiToken = apiTokenRaw;
          }
          Notify.toast('✅ Sukses', 'Profil berhasil disimpan.', 'ok', 2500);
          const oldEl = document.getElementById('prof-oldpassword');
          const newEl = document.getElementById('prof-newpassword');
          if (oldEl) oldEl.value = '';
          if (newEl) newEl.value = '';
          if (typeof loadUserProfile === 'function') loadUserProfile();
        } else {
          Notify.toast('⚠️ Gagal', this._extractError(resp, 'Gagal menyimpan profil'), 'warn', 4500);
        }
      } catch (err) {
        Notify.toast('❌ Error', err.message, 'error', 3500);
      }
    },

    generateApiToken() {
      const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
      let token = 'NOC_AGENT_';
      if (window.crypto && typeof window.crypto.getRandomValues === 'function') {
        const bytes = new Uint8Array(32);
        window.crypto.getRandomValues(bytes);
        for (let i = 0; i < bytes.length; i++) {
          token += chars.charAt(bytes[i] % chars.length);
        }
      } else {
        Notify.toast('⚠️ Browser Error', 'Web Crypto API tidak tersedia untuk generate token aman.', 'warn', 4000);
        return;
      }
      const el = document.getElementById('prof-apitoken');
      if (el) el.value = token;
      Notify.toast('🔑 API Token', 'API Token aman berhasil di-generate. Masukkan Password Lama & klik Simpan Profil untuk mengaktifkan token.', 'ok', 4000);
    },

    logoutAllDevices() {
      Modal.confirm(
        '⚠️ Logout Semua Device',
        'Apakah Anda yakin ingin melakukan force logout ke seluruh device yang terhubung dengan akun Anda? Sesi saat ini juga akan berakhir.',
        async () => {
          try {
            await this._request('/api/auth/logout_all', { method: 'POST' });
          } catch (e) {
            console.error('Logout all error', e);
          }
          localStorage.setItem('explicit_logout', '1');
          sessionStorage.setItem('explicit_logout', '1');
          sessionStorage.clear();
          localStorage.removeItem('noc_jwt_token');
          localStorage.removeItem('noc_auth');
          window.currentUserRole = null;
          window.currentUserId = null;
          Notify.toast('🔒 Force Logout', 'Seluruh sesi device dihentikan, silakan login kembali...', 'info', 2000);
          setTimeout(() => window.location.reload(), 1200);
        }
      );
    },
});
