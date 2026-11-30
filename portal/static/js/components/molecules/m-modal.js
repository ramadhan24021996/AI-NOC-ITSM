/* m-modal.js
 * Molecule: Modal — overlay dialog system.
 * Extracted from data.service.js (lines 473-504) — Phase 5.2 Atomic Design refactor.
 *
 * Layer: Components > Molecules
 * Depends on: DOM modal-overlay, modal-title, modal-icon, modal-body, modal-footer elements
 */
(function () {
  'use strict';

  const sanitizeModalHTML = function(html) {
    const raw = html === null || html === undefined ? '' : String(html);
    if (window.DOMPurify && typeof window.DOMPurify.sanitize === 'function') {
      return window.DOMPurify.sanitize(raw);
    }
    return window._esc ? window._esc(raw) : raw.replace(/[&<>"']/g, function(ch) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch];
    });
  };

  const escapeText = function(v) {
    const s = v === null || v === undefined ? '' : String(v);
    return window._esc ? window._esc(s) : s.replace(/[&<>"']/g, function(ch) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[ch];
    });
  };

  const Modal = {
    show: function(title, bodyHTML, buttons, icon) {
      if (!buttons) buttons = [];
      if (!icon) icon = '🔔';
      let _el;
      _el = document.getElementById('modal-title'); if (_el) _el.textContent = title;
      _el = document.getElementById('modal-icon'); if (_el) _el.textContent = icon;
      const bodyEl = document.getElementById('modal-body');
      if (bodyEl) bodyEl.innerHTML = sanitizeModalHTML(bodyHTML);
      let footer = document.getElementById('modal-footer');
      footer.innerHTML = '';
      if (buttons.length === 0) {
        buttons = [{ label: 'Tutup', cls: 'btn-ghost', fn: function() { Modal.close(); } }];
      }
      buttons.forEach(function(b) {
        let btn = document.createElement('button');
        btn.className = 'btn ' + String(b.cls || 'btn-ghost').replace(/[^A-Za-z0-9 _-]/g, '');
        btn.textContent = b.label;
        if (typeof b.fn === 'function') {
          btn.addEventListener('click', b.fn);
        } else if (b.fn === 'Modal.close()') {
          btn.addEventListener('click', function() { Modal.close(); });
        }
        footer.appendChild(btn);
      });
      document.getElementById('modal-overlay').classList.remove('hidden');
    },
    open: function(title, bodyHTML, buttons, icon) {
      return this.show(title, bodyHTML, buttons, icon);
    },
    close: function() { document.getElementById('modal-overlay').classList.add('hidden'); },
    confirm: function(title, msg, onOk) {
      this.show(title, '<p style="font-size:12px;color:var(--txt2)">' + escapeText(msg) + '</p>',
        [{ label: 'Konfirmasi', cls: 'btn-danger', fn: onOk }, { label: 'Batal', cls: 'btn-ghost', fn: function() { Modal.close(); } }]);
    }
  };

  window.Modal = Modal;
  window.UI = window.UI || {};
  window.UI.Molecules = window.UI.Molecules || {};
  window.UI.Molecules.Modal = Modal;
})();
