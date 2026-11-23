/* core/error-handler.js
 * Global error handler & fetch interceptor
 * Extracted from index.html - Phase 2 refactor
 */

window.onerror = function (msg, url, lineNo, columnNo, error) {
      let errDiv = document.createElement('div');
      errDiv.style.position = 'fixed';
      errDiv.style.top = '10px';
      errDiv.style.left = '10px';
      errDiv.style.background = 'red';
      errDiv.style.color = 'white';
      errDiv.style.padding = '10px';
      errDiv.style.zIndex = '99999';
      errDiv.textContent = 'ERROR: ' + String(msg || '') + ' (Line: ' + String(lineNo || '') + ')';
      document.body ? document.body.appendChild(errDiv) : window.addEventListener('DOMContentLoaded', () => document.body.appendChild(errDiv));
      return false;
    };
    window.addEventListener('unhandledrejection', function (event) {
      let errDiv = document.createElement('div');
      errDiv.style.position = 'fixed';
      errDiv.style.top = '50px';
      errDiv.style.left = '10px';
      errDiv.style.background = 'orange';
      errDiv.style.color = 'black';
      errDiv.style.padding = '10px';
      errDiv.style.zIndex = '99999';
      errDiv.textContent = 'PROMISE REJECTION: ' + (event.reason ? event.reason.message || String(event.reason) : 'Unknown error');
      document.body ? document.body.appendChild(errDiv) : window.addEventListener('DOMContentLoaded', () => document.body.appendChild(errDiv));
    });

    // Intercept window.fetch globally to inject Bearer JWT credentials & auto-refresh expired tokens
    (function () {
      const originalFetch = window.fetch.bind(window);
      let _refreshPromise = null;

      function isLocalApiUrl(urlStr) {
        return urlStr.startsWith('/') || urlStr.startsWith(window.location.origin) || !urlStr.match(/^[a-z0-9]+:\/\//i);
      }

      function promptReLogin() {
        sessionStorage.removeItem('noc_auth');
        sessionStorage.removeItem('noc_jwt_token');
        localStorage.removeItem('noc_jwt_token');
        const dismissStyle = document.getElementById('overlay-dismiss-style');
        if (dismissStyle) dismissStyle.remove();
        const ov = document.getElementById('login-overlay');
        if (ov) {
          ov.classList.remove('hidden');
          ov.style.display = 'flex';
          ov.style.opacity = '1';
          ov.style.pointerEvents = 'auto';
        }
      }

      function showMfaEnrollmentBanner(message) {
        window.__mfaEnrollmentLocked = true;
        if (document.getElementById('mfa-enrollment-lock-banner')) return;
        const bar = document.createElement('div');
        bar.id = 'mfa-enrollment-lock-banner';
        bar.style.cssText = 'position:fixed;top:0;left:0;right:0;z-index:99998;background:#7c2d12;color:#ffedd5;border-bottom:2px solid #f59e0b;padding:10px 16px;display:flex;align-items:center;justify-content:space-between;gap:12px;font-size:13px;box-shadow:0 4px 16px rgba(0,0,0,.45);';

        const msgSpan = document.createElement('span');
        msgSpan.textContent = '🔐 ' + (message || 'Sesi Anda terkunci (WS & API nonaktif) hingga aktivasi 2FA TOTP selesai.');

        const actions = document.createElement('div');
        actions.style.cssText = 'display:flex;gap:8px;flex-shrink:0;';

        const setupBtn = document.createElement('button');
        setupBtn.type = 'button';
        setupBtn.textContent = 'Buka Setup 2FA';
        setupBtn.style.cssText = 'background:#f59e0b;color:#111827;border:none;border-radius:6px;padding:6px 12px;font-weight:600;cursor:pointer;';
        setupBtn.addEventListener('click', function () {
          if (window.Nav && typeof window.Nav.go === 'function') window.Nav.go('rbac');
          setTimeout(function () {
            if (window.Panels && window.Panels.rbac && typeof window.Panels.rbac.setTab === 'function') {
              window.Panels.rbac.setTab('profile');
            }
          }, 150);
        });

        const logoutBtn = document.createElement('button');
        logoutBtn.type = 'button';
        logoutBtn.textContent = 'Logout / Ganti Akun';
        logoutBtn.style.cssText = 'background:#334155;color:#f8fafc;border:1px solid #64748b;border-radius:6px;padding:6px 12px;cursor:pointer;';
        logoutBtn.addEventListener('click', function () {
          window.__mfaEnrollmentLocked = false;
          bar.remove();
          if (typeof window.doLogout === 'function') {
            window.doLogout();
          } else {
            promptReLogin();
          }
        });

        actions.appendChild(setupBtn);
        actions.appendChild(logoutBtn);
        bar.appendChild(msgSpan);
        bar.appendChild(actions);
        if (document.body) document.body.appendChild(bar);
      }

      async function refreshJwtToken() {
        if (sessionStorage.getItem('explicit_logout') === '1') return null;
        if (window.__mfaEnrollmentLocked) return null;
        const currentToken = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || localStorage.getItem('token') || '';
        if (!currentToken) return null;
        if (_refreshPromise) return _refreshPromise;

        _refreshPromise = (async () => {
          try {
            const base = (window.CFG && window.CFG.API) ? window.CFG.API : '';
            const resp = await originalFetch(base + '/api/auth/refresh', {
              method: 'POST',
              headers: {
                'Content-Type': 'application/json',
                'Authorization': 'Bearer ' + currentToken,
                'X-CSRF-Token': currentToken
              },
              body: JSON.stringify({ token: currentToken })
            });
            if (!resp.ok) {
              if (resp.status === 401) {
                promptReLogin();
              }
              return null;
            }
            const data = await resp.json().catch(() => null);
            if (data && data.token) {
              sessionStorage.setItem('noc_jwt_token', data.token);
              sessionStorage.setItem('noc_auth', '1');
              localStorage.removeItem('noc_jwt_token');
              if (data.role) sessionStorage.setItem('noc_role', data.role);
              if (window.WSService && typeof window.WSService.reconnect === 'function') {
                window.WSService.reconnect();
              }
              if (window.NocChat && typeof window.NocChat.connectWS === 'function') {
                window.NocChat.connectWS();
              }
              return data.token;
            }
            return null;
          } catch (_) {
            return null;
          } finally {
            _refreshPromise = null;
          }
        })();

        return _refreshPromise;
      }

      window.fetch = async function (url, options) {
        options = options ? { ...options } : {};
        const rawHeaders = options.headers || {};

        let headersObj = {};
        if (rawHeaders instanceof Headers) {
          rawHeaders.forEach((value, key) => {
            headersObj[key] = value;
          });
        } else {
          headersObj = { ...rawHeaders };
        }

        const urlStr = String(url);
        const isLocal = isLocalApiUrl(urlStr);
        const isAuthEndpoint = urlStr.includes('/api/auth/login') || urlStr.includes('/api/auth/refresh');
        const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || localStorage.getItem('token');

        if (token && isLocal) {
          headersObj['Authorization'] = 'Bearer ' + token;
          if (options.method && options.method.toUpperCase() !== 'GET' && options.method.toUpperCase() !== 'HEAD') {
            headersObj['X-CSRF-Token'] = token;
          }
        }

        options.headers = headersObj;
        const resp = await originalFetch(url, options);

        if (isLocal && !isAuthEndpoint) {
          if (resp.status === 403) {
            resp.clone().json().then(function (d) {
              if (d && d.mfa_enrollment_required) {
                showMfaEnrollmentBanner(d.message);
              }
            }).catch(function () {});
          } else if (resp.headers && resp.headers.get && resp.headers.get('X-Token-Expired') === 'true') {
            refreshJwtToken();
          } else if (resp.status === 401 && token && sessionStorage.getItem('explicit_logout') !== '1') {
            const newToken = await refreshJwtToken();
            if (newToken) {
              const retryHeaders = { ...headersObj, 'Authorization': 'Bearer ' + newToken };
              if (options.method && options.method.toUpperCase() !== 'GET' && options.method.toUpperCase() !== 'HEAD') {
                retryHeaders['X-CSRF-Token'] = newToken;
              }
              return originalFetch(url, { ...options, headers: retryHeaders });
            }
          }
        }

        return resp;
      };

      window.Services = window.Services || {};
      window.Services.ApiInterceptor = {
        fetch: window.fetch,
        refreshToken: refreshJwtToken
      };
    })();
