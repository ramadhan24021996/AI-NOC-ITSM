/* m-notify.js
 * Molecule: Notify — browser notification & toast system.
 * Extracted from data.service.js (lines 440-471) — Phase 5.2 Atomic Design refactor.
 *
 * Layer: Components > Molecules
 * Depends on: Modal (molecule), DOM toast-container element
 */
(function () {
  'use strict';

  const sanitizeInline = function (v) {
    const s = v === null || v === undefined ? '' : String(v);
    if (window.DOMPurify && typeof window.DOMPurify.sanitize === 'function') {
      return window.DOMPurify.sanitize(s);
    }
    return window._esc ? window._esc(s) : s.replace(/[&<>"']/g, function (ch) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch];
    });
  };

  const Notify = {
    _supported: ('Notification' in window),
    _sounds: true,
    show: function(title, msg, type, duration) {
      if (type === undefined) type = 'info';
      if (duration === undefined) duration = 5000;
      let types = { crit: { css: 'crit-toast', icon: '🚨', color: 'var(--red)' }, warn: { css: 'warn-toast', icon: '⚠️', color: 'var(--orange)' }, ok: { css: 'ok-toast', icon: '✅', color: 'var(--green)' }, info: { css: 'info-toast', icon: 'ℹ️', color: 'var(--blue)' } };
      let t = types[type] || types.info;
      let id = 'toast-' + Date.now() + '-' + Math.floor(Math.random() * 10000);
      let safeDuration = Math.max(0, parseInt(duration, 10) || 0);
      let safeTitle = sanitizeInline(title);
      let safeMsg = sanitizeInline(msg);
      let el = document.createElement('div');
      el.className = 'toast ' + t.css;
      el.id = id;
      el.style.setProperty('--toast-color', t.color);
      el.innerHTML = '<span class="toast-icon">' + t.icon + '</span><div class="toast-content"><div class="toast-title">' + safeTitle + '</div><div class="toast-body">' + safeMsg + '</div><div class="toast-progress"><div class="toast-progress-bar" style="width:100%;transition-duration:' + safeDuration + 'ms"></div></div></div><button class="toast-close" type="button">×</button>';
      const closeBtn = el.querySelector('.toast-close');
      if (closeBtn) closeBtn.addEventListener('click', function() { Notify.remove(id); });
      document.getElementById('toast-container').appendChild(el);
      setTimeout(function() { const bar = el.querySelector('.toast-progress-bar'); if (bar) bar.style.width = '0%'; }, 50);
      if (safeDuration > 0) setTimeout(function() { Notify.remove(id); }, safeDuration + 300);
      return id;
    },
    remove: function(id) { let el = document.getElementById(id); if (el) { el.classList.add('removing'); setTimeout(function() { el.remove(); }, 250); } },
    toast: function(title, msg, type, duration) { if (type === undefined) type = 'info'; if (duration === undefined) duration = 4000; return this.show(title, msg, type, duration); },
    critical: function(title, msg) {
      this.show(title, msg, 'crit', 0);
      const safeTitle = sanitizeInline(title);
      const safeMsg = sanitizeInline(msg);
      Modal.show(title, '<div style="text-align:center;padding:10px"><div style="font-size:40px;margin-bottom:12px">🚨</div><div style="font-size:14px;font-weight:600;color:var(--txt);margin-bottom:8px">' + safeTitle + '</div><div style="font-size:12px;color:var(--txt2)">' + safeMsg + '</div></div>',
        [{ label: 'Acknowledge', cls: 'btn-danger', fn: function() { Modal.close(); } }]);
      if (this._supported && Notification.permission === 'granted') { new Notification(String(title || ''), { body: String(msg || ''), icon: '' }).onclick = function() { }; }
    },
    requestBrowserPermission: function() {
      if (this._supported && Notification.permission === 'default') Notification.requestPermission();
    }
  };

  window.__osiToastHandled = true;
  window.addEventListener('osi:toast', function (ev) {
    const d = (ev && ev.detail) || {};
    Notify.toast(d.title || 'System Notification', d.msg || '', d.type || 'info', d.duration || 4000);
  });

  window.Notify = Notify;
  window.UI = window.UI || {};
  window.UI.Molecules = window.UI.Molecules || {};
  window.UI.Molecules.Notify = Notify;
})();
