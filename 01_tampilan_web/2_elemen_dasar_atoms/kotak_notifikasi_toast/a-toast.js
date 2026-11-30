/* a-toast.js
 * Atom: Toast — pure event-emitting toast atom (zero Molecule dependency).
 *
 * Layer: Components > Atoms
 * Emits: CustomEvent('osi:toast') listened to by higher layers (m-notify.js)
 */
(function () {
  'use strict';

  const Toast = window.Toast || {
    show: function (msg, type) {
      const normalized = type === 'success' ? 'ok' : (type === 'error' ? 'crit' : (type === 'warn' ? 'warn' : 'info'));
      const detail = { title: 'AI Flow Canvas', msg: String(msg ?? ''), type: normalized, duration: 3500 };
      if (typeof window.dispatchEvent === 'function' && typeof window.CustomEvent === 'function') {
        window.dispatchEvent(new window.CustomEvent('osi:toast', { detail: detail }));
      }
      const container = document.getElementById('toast-container');
      if (!container || window.__osiToastHandled) {
        return;
      }
      const el = document.createElement('div');
      el.className = 'toast ' + (normalized === 'crit' ? 'crit-toast' : normalized === 'warn' ? 'warn-toast' : normalized === 'ok' ? 'ok-toast' : 'info-toast');
      el.textContent = detail.msg;
      container.appendChild(el);
      setTimeout(function () { el.remove(); }, detail.duration);
    }
  };

  window.Toast = Toast;
  window.UI = window.UI || {};
  window.UI.Atoms = window.UI.Atoms || {};
  window.UI.Atoms.Toast = Toast;
})();
