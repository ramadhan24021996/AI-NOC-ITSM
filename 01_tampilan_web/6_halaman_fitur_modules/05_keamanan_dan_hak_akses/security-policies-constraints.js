/* modules/5_security_governance/security-policies-constraints.js — AI Execution Constraints */
Object.assign(window.Panels.security_policies, {
        async loadAiConstraints() {
          const banner = document.getElementById('sec-constraints-status');
          if (banner) banner.style.display = 'none';
          try {
            const resp = await this._request('/api/security/ai_constraints');
            if (!resp.ok || !resp.data || typeof resp.data !== 'object') {
              document.querySelectorAll('#p-security_policies .sec-constraint-inp').forEach(el => {
                if (el.tagName === 'INPUT') el.value = '';
                el.disabled = true;
              });
              if (banner) {
                banner.style.display = 'block';
                banner.style.background = 'rgba(239,68,68,.10)';
                banner.style.border = '1px solid rgba(239,68,68,.3)';
                banner.style.color = 'var(--red2)';
                banner.textContent = '🔒 ' + this._extractError(resp, 'Gagal memuat AI Execution Constraints');
              }
              return;
            }
            const data = resp.data;
            const setVal = (id, val) => { const el = document.getElementById(id); if (el && val !== undefined) el.value = val; };
            setVal('sec-ai-conf', data.min_confidence ?? '85');
            setVal('sec-ai-retry', data.max_retry ?? '3');
            setVal('sec-ai-fresh', data.required_freshness_sec ?? '30');
            setVal('sec-ai-timeout', data.verification_timeout_sec ?? '120');
            setVal('sec-ai-evcount', data.min_evidence_count ?? '2');
            const sevEl = document.getElementById('sec-ai-sev');
            if (sevEl) sevEl.value = String(data.max_auto_severity || 'WARNING').toUpperCase();
          } catch (e) {
            console.warn('Failed to load AI constraints:', e.message);
            if (banner) {
              banner.style.display = 'block';
              banner.style.background = 'rgba(239,68,68,.10)';
              banner.style.border = '1px solid rgba(239,68,68,.3)';
              banner.style.color = 'var(--red2)';
              banner.textContent = '❌ Gagal memuat AI Constraints: ' + (e.message || 'Unknown error');
            }
          }
        },

        async applyAiConstraints() {
          if (!this.canModify()) {
            Notify.toast('🔒 Akses Ditolak', 'Role Anda hanya memiliki izin baca (Read-Only).', 'warn', 3000);
            return;
          }
          const getVal = (id) => { const el = document.getElementById(id); return el ? el.value.trim() : null; };
          const conf = getVal('sec-ai-conf');
          const retry = getVal('sec-ai-retry');
          const sev = (getVal('sec-ai-sev') || '').toUpperCase();
          const fresh = getVal('sec-ai-fresh');
          const timeout = getVal('sec-ai-timeout');
          const evcount = getVal('sec-ai-evcount');

          const confNum = parseInt(conf, 10);
          if (conf === '' || isNaN(confNum) || confNum < 0 || confNum > 100) {
            Notify.toast('⚠️ Validasi', 'Minimum Confidence harus antara 0 - 100', 'warn', 3000);
            return;
          }
          const retryNum = parseInt(retry, 10);
          if (retry === '' || isNaN(retryNum) || retryNum < 1 || retryNum > 20) {
            Notify.toast('⚠️ Validasi', 'Max Retry harus antara 1 - 20', 'warn', 3000);
            return;
          }
          if (!['INFO', 'LOW', 'WARNING', 'MEDIUM', 'HIGH', 'CRITICAL'].includes(sev)) {
            Notify.toast('⚠️ Validasi', 'Max Auto Severity tidak valid', 'warn', 3000);
            return;
          }
          const freshNum = parseInt(fresh, 10);
          if (fresh === '' || isNaN(freshNum) || freshNum < 1 || freshNum > 86400) {
            Notify.toast('⚠️ Validasi', 'Required Freshness harus antara 1 - 86400 detik', 'warn', 3000);
            return;
          }
          const timeoutNum = parseInt(timeout, 10);
          if (timeout === '' || isNaN(timeoutNum) || timeoutNum < 5 || timeoutNum > 86400) {
            Notify.toast('⚠️ Validasi', 'Verification Timeout harus antara 5 - 86400 detik', 'warn', 3000);
            return;
          }
          const evNum = parseInt(evcount, 10);
          if (evcount === '' || isNaN(evNum) || evNum < 1 || evNum > 100) {
            Notify.toast('⚠️ Validasi', 'Minimum Evidence Count harus antara 1 - 100', 'warn', 3000);
            return;
          }

          const payload = {
            min_confidence: String(confNum),
            max_retry: String(retryNum),
            max_auto_severity: sev,
            required_freshness_sec: String(freshNum),
            verification_timeout_sec: String(timeoutNum),
            min_evidence_count: String(evNum)
          };

          const btn = document.getElementById('btn-apply-ai-constraints');
          const origHtml = btn ? btn.innerHTML : '';
          if (btn) {
            btn.disabled = true;
            btn.innerHTML = '<i class="fa-solid fa-spinner fa-spin"></i> Menyimpan...';
          }

          try {
            const resp = await this._request('/api/security/ai_constraints', {
              method: 'POST',
              body: JSON.stringify(payload)
            });
            if (this._isMutationSuccess(resp)) {
              Notify.toast('✅ AI Constraints', 'Parameter AI Execution Constraints berhasil disimpan ke database.', 'ok', 3000);
              this.loadAiConstraints();
            } else {
              Notify.toast('❌ Gagal', this._escapeHtml(this._extractError(resp, 'Gagal menyimpan AI Constraints')), 'crit', 4500);
            }
          } catch (e) {
            Notify.toast('❌ Error', this._escapeHtml(e.message), 'crit', 4000);
          } finally {
            if (btn) {
              btn.disabled = false;
              btn.innerHTML = origHtml;
            }
          }
        }
});
