/* atoms/a-dom-purify.js
 * Fail-closed offline DOM-based HTML sanitizer & XSS escaping primitives.
 * No external CDN dependency required; strips executable elements, event
 * handlers, unsafe CSS values, and dangerous URI schemes (javascript:, data:).
 */

/**
 * _esc — Global XSS-safe HTML entity encoder.
 * Usage in template literals: `<td>${_esc(userInput)}</td>`
 * Escapes &, <, >, ", ' to prevent injection in innerHTML assignments.
 */
function _esc(v) {
  if (v === null || v === undefined) return '';
  return String(v)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}
window._esc = _esc;

/**
 * _jsAttr — Safe JS string literal for use inside inline event-handler attributes.
 * Usage: onclick="doThing(${_jsAttr(name)})"  (NO surrounding quotes needed)
 * JSON.stringify produces a valid JS string literal; _esc protects the HTML attribute layer.
 */
function _jsAttr(v) {
  return _esc(JSON.stringify(v === null || v === undefined ? '' : String(v)));
}
window._jsAttr = _jsAttr;

/**
 * _sanitizeSafeUrl — Validates URLs for href/src attributes (blocks javascript:, data:text/html, vbscript:, //host).
 */
function _sanitizeSafeUrl(raw) {
  if (raw === null || raw === undefined) return '';
  const s = String(raw).trim();
  if (!s) return '';
  const compact = s.replace(/[\u0000-\u0020]+/g, '');
  if (/^(javascript|vbscript|file):/i.test(compact)) return '';
  if (compact.startsWith('//')) return '';
  if (/^data:/i.test(compact)) {
    return /^data:image\/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=]+$/i.test(compact) ? s : '';
  }
  if (s.startsWith('/') || /^https?:\/\//i.test(compact)) {
    return s;
  }
  if (!/^[a-z0-9+.-]+:/i.test(compact)) {
    return s;
  }
  return '';
}
window._sanitizeSafeUrl = _sanitizeSafeUrl;

(function (global) {
  'use strict';

  const DROP_SUBTREE_TAGS = new Set([
    'SCRIPT', 'STYLE', 'IFRAME', 'OBJECT', 'EMBED', 'APPLET', 'SVG', 'MATH',
    'TEMPLATE', 'BASE', 'META', 'LINK', 'NOSCRIPT', 'NOEMBED', 'FORM', 'FRAME', 'FRAMESET'
  ]);
  const ALLOWED_TAGS = new Set([
    'DIV', 'SPAN', 'P', 'BR', 'HR', 'B', 'STRONG', 'I', 'EM', 'U', 'S', 'DEL',
    'CODE', 'PRE', 'KBD', 'UL', 'OL', 'LI', 'A', 'IMG', 'TABLE', 'THEAD', 'TBODY',
    'TFOOT', 'TR', 'TH', 'TD', 'CAPTION', 'LABEL', 'INPUT', 'TEXTAREA', 'SELECT',
    'OPTION', 'OPTGROUP', 'BUTTON', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'SMALL',
    'SUB', 'SUP', 'BLOCKQUOTE', 'DETAILS', 'SUMMARY'
  ]);
  const ALLOWED_ATTRS = new Set([
    'id', 'class', 'title', 'role', 'style', 'type', 'name', 'value', 'placeholder',
    'rows', 'cols', 'min', 'max', 'step', 'disabled', 'readonly', 'selected',
    'checked', 'multiple', 'colspan', 'rowspan', 'href', 'src', 'alt', 'target',
    'rel', 'width', 'height', 'for', 'tabindex', 'aria-label', 'aria-hidden'
  ]);

  function sanitizeStyle(cssText) {
    const raw = String(cssText || '');
    if (!raw) return '';
    if (/expression\s*\(|javascript\s*:|vbscript\s*:|-moz-binding|@import|behavior\s*:|url\s*\(/i.test(raw)) {
      return '';
    }
    return raw;
  }

  function sanitizeDOMNode(node, doc) {
    if (!node) return null;
    if (node.nodeType === 3) { // TEXT_NODE
      return doc.createTextNode(node.nodeValue || '');
    }
    if (node.nodeType !== 1) { // ELEMENT_NODE
      return null;
    }
    const tag = String(node.tagName || '').toUpperCase();
    if (DROP_SUBTREE_TAGS.has(tag)) {
      return null;
    }
    if (!ALLOWED_TAGS.has(tag)) {
      const frag = doc.createDocumentFragment();
      Array.from(node.childNodes || []).forEach(ch => {
        const cleanChild = sanitizeDOMNode(ch, doc);
        if (cleanChild) frag.appendChild(cleanChild);
      });
      return frag;
    }

    const out = doc.createElement(tag.toLowerCase());
    Array.from(node.attributes || []).forEach(attr => {
      const name = String(attr.name || '').toLowerCase();
      if (!name || name.startsWith('on')) return;
      if (!ALLOWED_ATTRS.has(name) && !name.startsWith('data-') && !name.startsWith('aria-')) {
        return;
      }
      if (name.startsWith('data-') && !/^data-[a-z0-9-]+$/.test(name)) return;
      if (name === 'href' || name === 'src') {
        const safeUrl = _sanitizeSafeUrl(attr.value);
        if (!safeUrl) return;
        out.setAttribute(name, safeUrl);
        return;
      }
      if (name === 'style') {
        const safeCss = sanitizeStyle(attr.value);
        if (safeCss) out.setAttribute('style', safeCss);
        return;
      }
      out.setAttribute(name, attr.value);
    });

    if (tag === 'A' && out.getAttribute('target') === '_blank') {
      out.setAttribute('rel', 'noopener noreferrer');
    }

    Array.from(node.childNodes || []).forEach(ch => {
      const cleanChild = sanitizeDOMNode(ch, doc);
      if (cleanChild) out.appendChild(cleanChild);
    });
    return out;
  }

  function sanitizeHTML(dirty) {
    if (dirty === null || dirty === undefined) return '';
    const input = String(dirty);
    if (!input) return '';
    if (typeof DOMParser !== 'undefined' && typeof document !== 'undefined') {
      try {
        const parser = new DOMParser();
        const parsed = parser.parseFromString(input, 'text/html');
        const container = document.createElement('div');
        Array.from((parsed && parsed.body && parsed.body.childNodes) || []).forEach(ch => {
          const clean = sanitizeDOMNode(ch, document);
          if (clean) container.appendChild(clean);
        });
        return container.innerHTML;
      } catch (_) {
        return _esc(input);
      }
    }
    // Fail-closed outside browser DOM environments (never pass raw HTML through)
    return _esc(input);
  }

  const localDOMPurify = {
    isSupported: true,
    sanitize: sanitizeHTML
  };

  // Enforce our fail-closed offline sanitizer instead of an unverified no-op fallback
  if (!global.DOMPurify || typeof global.DOMPurify.sanitize !== 'function' || global.DOMPurify.sanitize('<script>1</script>') === '<script>1</script>') {
    global.DOMPurify = localDOMPurify;
  }
  global._localSanitizeHTML = sanitizeHTML;
})(typeof window !== 'undefined' ? window : globalThis);


/* Atomic Design UI Primitives (Atoms Registry) */
window.UI = window.UI || {};
window.UI.Atoms = Object.assign(window.UI.Atoms || {}, {
  DOMPurify: window.DOMPurify,
  Badge({ text, variant = "info", icon = "" }) {
    const map = { critical: "tag-red", high: "tag-orange", warn: "tag-yellow", ok: "tag-green", info: "tag-cyan", purple: "tag-purple" };
    const cls = map[String(variant).toLowerCase()] || "tag-cyan";
    const safeIcon = icon ? String(icon).replace(/[^A-Za-z0-9_-]/g, '') : '';
    const ic = safeIcon ? `<i class="fa-solid ${safeIcon}" style="margin-right:4px"></i>` : "";
    return `<span class="badge ${cls}" style="font-weight:700">${ic}${_esc(text)}</span>`;
  },
  Button({ label, onClick = "", variant = "primary", size = "sm", icon = "" }) {
    const safeVariant = String(variant || "primary").replace(/[^A-Za-z0-9_-]/g, '');
    const safeSize = String(size || "sm").replace(/[^A-Za-z0-9_-]/g, '');
    const safeIcon = icon ? String(icon).replace(/[^A-Za-z0-9_-]/g, '') : '';
    const ic = safeIcon ? `<i class="fa-solid ${safeIcon}" style="margin-right:4px"></i>` : "";
    return `<button class="btn btn-${safeVariant} btn-${safeSize}" onclick="${_esc(onClick)}">${ic}${_esc(label)}</button>`;
  },
  StatusDot({ online = true }) {
    const color = online ? "#22c55e" : "#ef4444";
    return `<span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:${color};box-shadow:0 0 6px ${color}"></span>`;
  }
});
window.UI.Atoms.DOMPurify = window.DOMPurify;
