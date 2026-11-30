/* o-global-topology.js — Organism: GlobalTopology core viewport & events. */
(function () {
  'use strict';

  const esc = (v) => (window._esc ? window._esc(v) : String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;'));
  const jsAttr = (v) => (window._jsAttr ? window._jsAttr(v) : esc(JSON.stringify(v == null ? '' : String(v))));

var GlobalTopology = {
  _esc: esc,
  _jsAttr: jsAttr,

  nodes: [],

  edges: [],

  mode: 'fleet',

  _scale: 0.85,

  _tx: 0,

  _ty: 0,

  _dragging: false,

  _sx: 0,

  _sy: 0,

  _busBound: false,

  _docDragBound: false,

  _hasFittedOnce: false,

  init() {
    this._bindWrapEvents();
    this._bindBusEvents();
  },

  _bindWrapEvents() {
    const wrap = document.getElementById('gt-wrap');
    if (wrap && !wrap._gtEventsBound) {
      wrap._gtEventsBound = true;
      wrap.addEventListener('mousedown', e => {
        if (e.button !== 0) return;
        if (e.target.closest('button')) return;
        this._dragging = true;
        this._dragMoved = false;
        this._sx = e.clientX - this._tx;
        this._sy = e.clientY - this._ty;
        wrap.style.cursor = 'grabbing';
      });

      wrap.addEventListener('wheel', e => {
        if (!e.ctrlKey && !e.metaKey) return;
        e.preventDefault();
        const rect = wrap.getBoundingClientRect();
        const mouseX = e.clientX - rect.left;
        const mouseY = e.clientY - rect.top;
        const prevScale = this._scale || 0.85;
        const delta = e.deltaY > 0 ? -0.1 : 0.1;
        const nextScale = Math.max(0.18, Math.min(3.0, +(prevScale + delta).toFixed(2)));
        if (nextScale !== prevScale) {
          const ratio = nextScale / prevScale;
          this._tx = mouseX - (mouseX - this._tx) * ratio;
          this._ty = mouseY - (mouseY - this._ty) * ratio;
          this._scale = nextScale;
          this._applyTransform();
          this._updateZoomLabel();
        }
      }, { passive: false });
    }

    if (!this._docDragBound) {
      this._docDragBound = true;
      document.addEventListener('mouseup', () => {
        if (this._dragging) {
          this._dragging = false;
          const w = document.getElementById('gt-wrap');
          if (w) w.style.cursor = 'grab';
        }
      });
      document.addEventListener('mousemove', e => {
        if (!this._dragging) return;
        this._dragMoved = true;
        this._tx = e.clientX - this._sx;
        this._ty = e.clientY - this._sy;
        this._applyTransform();
      });
    }
  },

  _bindBusEvents() {
    if (this._busBound) return;
    const bus = (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
    if (!bus || typeof bus.on !== 'function') return;
    this._busBound = true;

    bus.on('devices:loaded', (devices) => {
      this._updateDevices(devices);
    });
    bus.on('health:loaded', () => {
      if (this.mode === 'ai_lifecycle') {
        const svc = (window.Services && window.Services.Data) || window.DataService;
        const prevCount = this.nodes.length;
        this.buildEnterpriseAiTopology((svc && svc._devices) || [], prevCount > 0);
      }
    });
  },

  zoomIn() {
    const wrap = document.getElementById('gt-wrap');
    const cx = wrap ? wrap.clientWidth / 2 : 400;
    const cy = wrap ? wrap.clientHeight / 2 : 275;
    const prev = this._scale || 0.85;
    const next = Math.min(3.0, +(prev + 0.15).toFixed(2));
    const ratio = next / prev;
    this._tx = cx - (cx - this._tx) * ratio;
    this._ty = cy - (cy - this._ty) * ratio;
    this._scale = next;
    this._applyTransform();
    this._updateZoomLabel();
  },

  zoomOut() {
    const wrap = document.getElementById('gt-wrap');
    const cx = wrap ? wrap.clientWidth / 2 : 400;
    const cy = wrap ? wrap.clientHeight / 2 : 275;
    const prev = this._scale || 0.85;
    const next = Math.max(0.18, +(prev - 0.15).toFixed(2));
    const ratio = next / prev;
    this._tx = cx - (cx - this._tx) * ratio;
    this._ty = cy - (cy - this._ty) * ratio;
    this._scale = next;
    this._applyTransform();
    this._updateZoomLabel();
  },

  _fitToViewport() {
    const wrap = document.getElementById('gt-wrap');
    const w = (wrap && wrap.clientWidth > 100) ? wrap.clientWidth : 900;
    const h = (wrap && wrap.clientHeight > 100) ? wrap.clientHeight : 550;

    if (!this.nodes || this.nodes.length === 0) {
      this._scale = 0.85;
      this._tx = w / 2;
      this._ty = 80;
      this._applyTransform();
      this._updateZoomLabel();
      return;
    }

    let minX = Infinity, maxX = -Infinity, minY = Infinity, maxY = -Infinity;
    this.nodes.forEach(n => {
      const nx = Number(n.x) || 0;
      const ny = Number(n.y) || 0;
      if (nx - 85 < minX) minX = nx - 85;
      if (nx + 85 > maxX) maxX = nx + 85;
      if (ny - 45 < minY) minY = ny - 45;
      if (ny + 70 > maxY) maxY = ny + 70;
    });

    const graphW = Math.max(200, maxX - minX);
    const graphH = Math.max(160, maxY - minY);
    const padX = 70;
    const padY = 80;
    const scaleX = (w - padX) / graphW;
    const scaleY = (h - padY) / graphH;
    const minScale = this.mode === 'ai_lifecycle' ? 0.34 : 0.45;
    const maxScale = this.mode === 'ai_lifecycle' ? 0.85 : 1.05;
    this._scale = +Math.max(minScale, Math.min(maxScale, Math.min(scaleX, scaleY))).toFixed(2);

    const centerX = (minX + maxX) / 2;
    const centerY = (minY + maxY) / 2;
    this._tx = Math.round((w / 2) - (centerX * this._scale));
    this._ty = Math.round((h / 2) - (centerY * this._scale) - 8);
    this._applyTransform();
    this._updateZoomLabel();
  },

  resetZoom() {
    this._fitToViewport();
  },

  _updateZoomLabel() {
    const pct = `${Math.round(this._scale * 100)}%`;
    const lbl = document.getElementById('gt-zoom-lbl');
    if (lbl) lbl.textContent = pct;
    const lblHdr = document.getElementById('gt-zoom-lbl-hdr');
    if (lblHdr) lblHdr.textContent = pct;
  },

  _updateDevices(devices) {
    this._bindWrapEvents();
    const prevCount = this.nodes.length;
    if (this.mode === 'ai_lifecycle') {
      this.buildEnterpriseAiTopology(devices, prevCount > 0);
      return;
    }
    this.buildDynamicTopology(devices, prevCount > 0);
  },

  _applyTransform() {
    const vp = document.getElementById('gt-viewport');
    if (vp) vp.setAttribute('transform', `translate(${this._tx},${this._ty}) scale(${this._scale})`);
  },

  async load(devicesOverride) {
    this.init();
    const svc = (window.Services && window.Services.Data) || window.DataService;
    const isManualRefresh = (devicesOverride === undefined);

    let rawDevices = (Array.isArray(devicesOverride) && devicesOverride.length > 0)
      ? devicesOverride
      : (!isManualRefresh && svc && Array.isArray(svc._devices) && svc._devices.length > 0 ? svc._devices : []);

    if ((isManualRefresh || !rawDevices || rawDevices.length === 0) && svc && typeof svc.loadDevices === 'function') {
      try {
        rawDevices = await svc.loadDevices();
      } catch (e) {
        rawDevices = (svc && svc._devices) || [];
      }
    }

    const preserveCamera = this._hasFittedOnce && !isManualRefresh;
    if (this.mode === 'ai_lifecycle') {
      this.buildEnterpriseAiTopology(rawDevices, preserveCamera);
    } else {
      this.buildDynamicTopology(rawDevices, preserveCamera);
    }
    if (!preserveCamera) {
      this._fitToViewport();
      this._hasFittedOnce = true;
    }
  },

  switchMode(mode) {
    this.init();
    this.mode = mode;
    const btnFleet = document.getElementById('btn-topo-fleet');
    const btnAi = document.getElementById('btn-topo-ai');
    if (btnFleet && btnAi) {
      if (mode === 'ai_lifecycle') {
        btnFleet.className = 'btn btn-ghost btn-xs';
        btnAi.className = 'btn btn-primary btn-xs';
      } else {
        btnFleet.className = 'btn btn-primary btn-xs';
        btnAi.className = 'btn btn-ghost btn-xs';
      }
    }
    const svc = (window.Services && window.Services.Data) || window.DataService;
    const rawDevices = (svc && svc._devices) ? svc._devices : [];
    if (mode === 'ai_lifecycle') {
      this.buildEnterpriseAiTopology(rawDevices, false);
    } else {
      this.buildDynamicTopology(rawDevices, false);
    }
    this._fitToViewport();
  },

  handleNodeClick(nodeId) {
    if (this._dragMoved) return;
    const node = this.nodes.find(n => n.id === nodeId);
    if (!node) return;
    if (node.isDevice && typeof showDeviceDiagnosticsDetail === 'function') {
      showDeviceDiagnosticsDetail(node.id);
      return;
    }
    if (node.navTarget && typeof Nav !== 'undefined' && typeof Nav.go === 'function') {
      const cleanLabel = String(node.label || node.id).replace(/\n/g, ' ');
      if (typeof Notify !== 'undefined' && Notify.toast) {
        Notify.toast('🧭 Topology Node', `${cleanLabel} (${node.status || 'ONLINE'}) — Membuka panel ${node.navTarget}`, 'info', 2500);
      }
      Nav.go(node.navTarget, document.querySelector(`[data-panel="${node.navTarget}"]`));
    }
  },

  _updateDOM() {
    this.nodes.forEach((n) => {
      const safeDomId = 'gtn-' + String(n.id).replace(/[^a-zA-Z0-9_-]/g, '_');
      let g = document.getElementById(safeDomId);
      if (g) g.setAttribute('transform', `translate(${n.x},${n.y})`);
    });
  }
};

  window.GlobalTopology = GlobalTopology;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.GlobalTopology = GlobalTopology;
})();
