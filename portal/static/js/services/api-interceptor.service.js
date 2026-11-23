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

      async function refreshJwtToken() {
        if (sessionStorage.getItem('explicit_logout') === '1') return null;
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
          if (resp.headers && resp.headers.get && resp.headers.get('X-Token-Expired') === 'true') {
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
