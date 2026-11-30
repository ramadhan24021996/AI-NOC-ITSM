/* core/login.js
 * Login flow, clock, logout logic
 * Extracted from index.html - Phase 2 refactor
 */

/* LOGIN SCRIPTS */
    (function () {
      // Clock
      function _tick() { let e = document.getElementById('lk-clock'); if (e) e.textContent = new Date().toLocaleTimeString('id-ID'); }
      _tick(); setInterval(_tick, 1000);

      // Particle canvas
      let cv = document.getElementById('lk-canvas');
      if (!cv) return;
      let cx = cv.getContext('2d'), W, H, nd = [];
      function rsz() { W = cv.width = window.innerWidth; H = cv.height = window.innerHeight; }
      rsz(); window.addEventListener('resize', rsz);
      for (let i = 0; i < 75; i++) nd.push({ x: Math.random() * screen.width, y: Math.random() * screen.height, vx: (Math.random() - .5) * .4, vy: (Math.random() - .5) * .4, r: Math.random() * 2 + 1, c: Math.random() > .7 ? 'rgba(6,182,212,' : 'rgba(59,130,246,' });
      (function draw() {
        cx.clearRect(0, 0, W, H);
        for (let i = 0; i < nd.length; i++) { for (let j = i + 1; j < nd.length; j++) { let dx = nd[i].x - nd[j].x, dy = nd[i].y - nd[j].y, d = Math.sqrt(dx * dx + dy * dy); if (d < 140) { cx.beginPath(); cx.strokeStyle = 'rgba(59,130,246,' + (1 - d / 140) * .16 + ')'; cx.lineWidth = .6; cx.moveTo(nd[i].x, nd[i].y); cx.lineTo(nd[j].x, nd[j].y); cx.stroke(); } } }
        nd.forEach(function (n) { cx.beginPath(); cx.arc(n.x, n.y, n.r, 0, Math.PI * 2); cx.fillStyle = n.c + '.5)'; cx.fill(); n.x += n.vx; n.y += n.vy; if (n.x < 0 || n.x > W) n.vx *= -1; if (n.y < 0 || n.y > H) n.vy *= -1; });
        requestAnimationFrame(draw);
      })();

      // Counter animation
      function animCnt(id, target, dur) { let el = document.getElementById(id); if (!el) return; let s = 0, step = target / ((dur || 1400) / 16); const iv = setInterval(function () { s += step; if (s >= target) { s = target; clearInterval(iv); } el.textContent = Math.floor(s).toLocaleString('id-ID'); }, 16); }
      setTimeout(function () { animCnt('lk-v1', 128750, 1800); animCnt('lk-v2', 2345, 1400); animCnt('lk-v3', 4567, 1600); animCnt('lk-v4', 121838, 1800); }, 300);
    })();

    let _loginOtpCooldownTimer = null;

    function _renderLoginMfaPrompt(data) {
      const mfaWrap = document.getElementById('login-mfa-group');
      const mfaLabel = document.getElementById('login-mfa-label');
      const mfaHint = document.getElementById('login-mfa-hint');
      const resendBtn = document.getElementById('login-mfa-resend-btn');
      const mfaEl = document.getElementById('login-mfa');
      const ch = String((data && data.mfa_channel) || 'totp').toLowerCase();

      if (mfaWrap) mfaWrap.style.display = 'block';
      if (mfaLabel) {
        if (ch === 'email') mfaLabel.textContent = 'Kode OTP Email (2FA)';
        else if (ch === 'phone') mfaLabel.textContent = 'Kode OTP WhatsApp / No. HP (2FA)';
        else if (ch === 'telegram') mfaLabel.textContent = 'Kode OTP Telegram (2FA)';
        else mfaLabel.textContent = 'Authenticator OTP (2FA)';
      }
      if (mfaHint) {
        if (data && data.mfa_destination_masked && !data.mfa_delivery_failed) {
          mfaHint.style.display = 'block';
          mfaHint.textContent = '📨 Kode dikirim ke ' + data.mfa_destination_masked + ' (berlaku 5 menit).';
        } else {
          mfaHint.style.display = 'none';
          mfaHint.textContent = '';
        }
      }
      if (resendBtn) {
        resendBtn.style.display = (data && data.mfa_can_resend) ? 'inline-block' : 'none';
      }
      if (mfaEl) {
        mfaEl.placeholder = ch === 'totp' ? 'Kode 6 digit TOTP...' : 'Kode 6 digit OTP...';
        mfaEl.focus();
        mfaEl.style.borderColor = 'rgba(245,158,11,.8)';
        setTimeout(function () { mfaEl.style.borderColor = ''; }, 1500);
      }
    }

    async function resendLoginOtp() {
      const u = (document.getElementById('login-user')?.value || '').trim();
      const p = document.getElementById('login-pass')?.value || '';
      const resendBtn = document.getElementById('login-mfa-resend-btn');
      const mfaHint = document.getElementById('login-mfa-hint');
      const err = document.getElementById('lk-err');

      if (!u || !p) {
        if (err) {
          err.style.display = 'block';
          err.textContent = '⚠️ Masukkan Username dan Password sebelum mengirim ulang OTP.';
        }
        return;
      }
      if (resendBtn) {
        resendBtn.disabled = true;
        resendBtn.textContent = 'Mengirim...';
      }
      try {
        const resp = await fetch('/api/auth/login/send-otp', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ user_id: u, password: p })
        });
        let data = {};
        try { data = await resp.json(); } catch (_) {}
        if (resp.ok && data && data.success) {
          if (err) err.style.display = 'none';
          if (mfaHint) {
            mfaHint.style.display = 'block';
            mfaHint.textContent = '✅ ' + (data.message || ('OTP terkirim ke ' + (data.mfa_destination_masked || 'tujuan 2FA')));
          }
          if (resendBtn) {
            let sec = 30;
            if (_loginOtpCooldownTimer) clearInterval(_loginOtpCooldownTimer);
            resendBtn.textContent = 'Kirim Ulang (' + sec + 's)';
            _loginOtpCooldownTimer = setInterval(function () {
              sec -= 1;
              if (sec <= 0) {
                clearInterval(_loginOtpCooldownTimer);
                _loginOtpCooldownTimer = null;
                resendBtn.disabled = false;
                resendBtn.textContent = 'Kirim Ulang OTP';
              } else {
                resendBtn.textContent = 'Kirim Ulang (' + sec + 's)';
              }
            }, 1000);
          }
        } else {
          if (resendBtn) {
            resendBtn.disabled = false;
            resendBtn.textContent = 'Kirim Ulang OTP';
          }
          if (err) {
            err.style.display = 'block';
            err.textContent = '⚠️ ' + ((data && (data.message || data.error)) || 'Gagal mengirim ulang kode OTP.');
          }
        }
      } catch (e) {
        if (resendBtn) {
          resendBtn.disabled = false;
          resendBtn.textContent = 'Kirim Ulang OTP';
        }
        if (err) {
          err.style.display = 'block';
          err.textContent = '⚠️ Gagal terhubung ke server saat mengirim ulang OTP.';
        }
      }
    }

    async function doLoginNOC() {
      let u = document.getElementById('login-user').value.trim();
      let p = document.getElementById('login-pass').value;
      let mfaEl = document.getElementById('login-mfa');
      let mfaWrap = document.getElementById('login-mfa-group');
      let mfaHint = document.getElementById('login-mfa-hint');
      let resendBtn = document.getElementById('login-mfa-resend-btn');
      let mfaCode = mfaEl ? mfaEl.value.trim() : '';
      let btn = document.getElementById('lk-btn');
      let btnTx = document.getElementById('lk-btn-tx');
      let err = document.getElementById('lk-err');

      if (btn) btn.disabled = true;
      if (btnTx) btnTx.textContent = 'Memverifikasi...';
      if (err) err.style.display = 'none';

      try {
        const resp = await fetch('/api/auth/login', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ user_id: u, password: p, mfa_code: mfaCode })
        });

        let data = {};
        try { data = await resp.json(); } catch (_) {}

        if (resp.ok && data && data.token) {
          localStorage.removeItem('explicit_logout');
          sessionStorage.removeItem('explicit_logout');
          sessionStorage.setItem('noc_auth', '1');
          sessionStorage.setItem('noc_jwt_token', data.token);
          sessionStorage.setItem('role', data.role || 'viewer');
          sessionStorage.setItem('user_id', data.user_id || u);
          window.currentUserRole = data.role || 'viewer';
          window.currentUserId = data.user_id || u;
          if (mfaEl) mfaEl.value = '';
          if (mfaWrap) mfaWrap.style.display = 'none';
          if (mfaHint) { mfaHint.style.display = 'none'; mfaHint.textContent = ''; }
          if (resendBtn) resendBtn.style.display = 'none';
          if (_loginOtpCooldownTimer) { clearInterval(_loginOtpCooldownTimer); _loginOtpCooldownTimer = null; }
          if (btnTx) btnTx.textContent = '✅ Login Berhasil!';
          let overlayStyle = document.getElementById('overlay-dismiss-style');
          if (!overlayStyle) {
            overlayStyle = document.createElement('style');
            overlayStyle.id = 'overlay-dismiss-style';
            document.head.appendChild(overlayStyle);
          }
          overlayStyle.textContent = '#splash-overlay, #login-overlay { display: none !important; opacity: 0 !important; pointer-events: none !important; visibility: hidden !important; }';

          let ov = document.getElementById('login-overlay');
          if (ov) {
            ov.style.setProperty('display', 'none', 'important');
            ov.style.setProperty('opacity', '0', 'important');
            ov.style.setProperty('pointer-events', 'none', 'important');
          }
          if (btn) btn.disabled = false;
          if (btnTx) btnTx.textContent = 'Sign In ke Dashboard';
          if (window.Notify) {
            Notify.toast('✅ Login', 'Selamat datang ' + u.toUpperCase() + ' — NOC IT AI v3.0', 'ok', 3500);
            if (data.mfa_enrollment_required) {
              Notify.toast('🛡️ Kebijakan Keamanan MFA', 'Role Anda mewajibkan 2FA. Silakan aktifkan Authenticator TOTP di RBAC > Profile Settings.', 'warn', 6000);
            }
          }
          window.__mfaEnrollmentLocked = Boolean(data.mfa_enrollment_required);
          if (!data.mfa_enrollment_required) {
            const mfaBanner = document.getElementById('mfa-enrollment-lock-banner');
            if (mfaBanner) mfaBanner.remove();
          }
          if (window.loadUserProfile) loadUserProfile();
          if (window.applyDashboardSettings) applyDashboardSettings();
          if (window.updateRbacUi && window.currentUserRole) updateRbacUi(window.currentUserRole);
          if (window.WSService && typeof WSService.reconnect === 'function') WSService.reconnect();
          if (window.JarvisAutoMic) {
            if (typeof JarvisAutoMic.unlockAudio === 'function') JarvisAutoMic.unlockAudio();
            if (typeof JarvisAutoMic.safeRestart === 'function') JarvisAutoMic.safeRestart();
          }
          if (window.Nav && window.Nav.go) Nav.go('overview');
        } else {
          if (btn) btn.disabled = false;
          if (btnTx) btnTx.textContent = 'Sign In ke Dashboard';
          if (data && data.mfa_required) {
            _renderLoginMfaPrompt(data);
            if (err) {
              err.style.display = 'block';
              err.textContent = (data.mfa_delivery_failed ? '⚠️ ' : '🔐 ') + (data.message || 'Masukkan 6-digit kode OTP 2FA Anda.');
            }
          } else {
            if (err) { err.style.display = 'block'; err.textContent = '🔒 Kredensial tidak valid. Silakan periksa username dan password Anda.'; }
            let card = document.getElementById('lk-card');
            if (card) { card.style.transform = 'translateX(-7px)'; setTimeout(function () { card.style.transform = 'translateX(7px)'; }, 80); setTimeout(function () { card.style.transform = 'translateX(-3px)'; }, 160); setTimeout(function () { card.style.transform = 'translateX(0)'; }, 240); }
            let pe = document.getElementById('login-pass');
            if (pe) { pe.value = ''; pe.focus(); pe.style.borderColor = 'rgba(239,68,68,.8)'; setTimeout(function () { pe.style.borderColor = ''; }, 1200); }
          }
        }
      } catch (e) {
        if (btn) btn.disabled = false;
        if (btnTx) btnTx.textContent = 'Sign In ke Dashboard';
        if (err) { err.style.display = 'block'; err.textContent = '⚠️ Gagal terhubung ke server autentikasi.'; }
      }
    }

    async function doLogout() {
      try {
        const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token');
        if (token) {
          await fetch('/api/auth/logout', { 
            method: 'POST',
            headers: { 
              'Authorization': 'Bearer ' + token,
              'X-CSRF-Token': token,
              'Content-Type': 'application/json'
            }
          }).catch(() => {});
        }
      } catch(e) {
        console.error('Logout request failed', e);
      }
      localStorage.setItem('explicit_logout', '1');
      sessionStorage.setItem('explicit_logout', '1');
      sessionStorage.removeItem('noc_jwt_token');
      sessionStorage.removeItem('noc_auth');
      sessionStorage.removeItem('role');
      sessionStorage.removeItem('user_id');
      localStorage.removeItem('noc_jwt_token');
      localStorage.removeItem('noc_auth');
      window.currentUserRole = null;
      window.currentUserId = null;
      
      const overlayStyle = document.getElementById('overlay-dismiss-style');
      if (overlayStyle) {
        overlayStyle.textContent = '#splash-overlay { display: none !important; } #login-overlay { opacity: 1 !important; pointer-events: auto !important; display: flex !important; }';
      }
      const loginOverlay = document.getElementById('login-overlay');
      if (loginOverlay) {
        loginOverlay.style.display = 'flex';
        loginOverlay.style.opacity = '1';
        loginOverlay.style.pointerEvents = 'auto';
      }
      window.location.reload();
    }


/* Atomic Design registration — global names kept for inline HTML handlers */
window.UI = window.UI || {};
window.UI.Organisms = window.UI.Organisms || {};
window.UI.Organisms.Login = { doLoginNOC: doLoginNOC, doLogout: doLogout };
