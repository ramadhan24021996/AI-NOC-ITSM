/* organisms/o-ai-live-flow.js — Canvas Init, Pan & Zoom */
var AiLiveFlow = window.AiLiveFlow = {
  _scale: 0.70, _tx: 300, _ty: 120,
  _dragging: false, _sx: 0, _sy: 0,
  _dragNode: null, _dragSwimlane: null, _dragOffsetX: 0, _dragOffsetY: 0, _dragMoved: false,
  _activeMotion: true, _particleInterval: null, _initializedTransform: false, _initialized: false,
  swimlanePos: {},

  _authHeaders() {
    const token = localStorage.getItem('noc_token') || sessionStorage.getItem('noc_token') || '';
    const h = { 'Accept': 'application/json' };
    if (token) h['Authorization'] = 'Bearer ' + token;
    return h;
  },

  _isPanelActive() {
    if (document.hidden) return false;
    const p = document.getElementById('p-ai_lifecycle_topology');
    return !!(p && p.classList.contains('active'));
  },

  init() {
    const wrap = document.getElementById('ai-flow-wrap');
    if (!wrap) return;
    if (this._initialized) {
      this._pollLiveStatus();
      return;
    }
    this._initialized = true;

    wrap.addEventListener('mousedown', e => {
      if (e.target.closest('.ai-flow-node')) return;
      this._dragging = true;
      this._sx = e.clientX - this._tx;
      this._sy = e.clientY - this._ty;
      wrap.style.cursor = 'grabbing';
    });

    window.addEventListener('mouseup', () => {
      this._dragging = false;
      if (wrap) wrap.style.cursor = 'grab';
      if (this._dragNode) this._dragNode = null;
      if (this._dragSwimlane !== null) this._dragSwimlane = null;
    });

    window.addEventListener('mousemove', e => {
      if (this._dragNode) {
        const pt = this.getCanvasPoint(e);
        this._dragNode.x = pt.x - this._dragOffsetX;
        this._dragNode.y = pt.y - this._dragOffsetY;
        this._dragMoved = true;

        const g = document.getElementById('gtn-' + this._dragNode.id);
        if (g) g.setAttribute('transform', `translate(${this._dragNode.x},${this._dragNode.y})`);
        this.updateEdges();
        return;
      }

      if (this._dragSwimlane !== null && this._dragSwimlane !== undefined) {
        const pt = this.getCanvasPoint(e);
        this.swimlanePos[this._dragSwimlane] = this.swimlanePos[this._dragSwimlane] || { x: -560, y: 0 };
        this.swimlanePos[this._dragSwimlane].x = pt.x - this._dragOffsetX;
        this.swimlanePos[this._dragSwimlane].y = pt.y - this._dragOffsetY;
        this._dragMoved = true;

        const g = document.getElementById('gtn-swimlane-' + this._dragSwimlane);
        if (g) g.setAttribute('transform', `translate(${this.swimlanePos[this._dragSwimlane].x},${this.swimlanePos[this._dragSwimlane].y})`);
        return;
      }

      if (!this._dragging) return;
      this._tx = e.clientX - this._sx;
      this._ty = e.clientY - this._sy;
      this._applyTransform();
    });

    wrap.addEventListener('wheel', e => {
      e.preventDefault();
      const rect = wrap.getBoundingClientRect();
      const mouseX = e.clientX - rect.left;
      const mouseY = e.clientY - rect.top;

      const delta = e.deltaY > 0 ? -0.08 : 0.08;
      const newScale = Math.max(0.15, Math.min(3.0, this._scale + delta));
      const factor = newScale / this._scale;

      this._tx = mouseX - (mouseX - this._tx) * factor;
      this._ty = mouseY - (mouseY - this._ty) * factor;
      this._scale = newScale;
      this._applyTransform();
    }, { passive: false });

    this.render();
    this.startParticles();
    this.startLiveStatus();
  },

  getCanvasPoint(e) {
    const svg = document.getElementById('ai-flow-svg');
    const vp = document.getElementById('ai-flow-viewport');
    if (!svg || !vp) return { x: 0, y: 0 };
    const pt = svg.createSVGPoint();
    pt.x = e.clientX;
    pt.y = e.clientY;
    const ctm = vp.getScreenCTM();
    if (!ctm) return { x: 0, y: 0 };
    return pt.matrixTransform(ctm.inverse());
  },

  onNodeMouseDown(e, nodeId) {
    e.stopPropagation();
    const n = this.nodes.find(x => x.id === nodeId);
    if (!n) return;
    const pt = this.getCanvasPoint(e);
    this._dragNode = n;
    this._dragOffsetX = pt.x - n.x;
    this._dragOffsetY = pt.y - n.y;
    this._dragMoved = false;
  },

  onSwimlaneMouseDown(e, layerId) {
    e.stopPropagation();
    this.swimlanePos = this.swimlanePos || {};
    if (!this.swimlanePos[layerId]) {
      const layerNodes = (this.nodes || []).filter(n => n.level === layerId);
      let y = 0;
      if (layerNodes.length > 0) y = layerNodes.reduce((acc, n) => acc + n.y, 0) / layerNodes.length;
      this.swimlanePos[layerId] = { x: -560, y: y };
    }
    const pt = this.getCanvasPoint(e);
    this._dragSwimlane = layerId;
    this._dragOffsetX = pt.x - this.swimlanePos[layerId].x;
    this._dragOffsetY = pt.y - this.swimlanePos[layerId].y;
    this._dragMoved = false;
  },

  _applyTransform() {
    const vp = document.getElementById('ai-flow-viewport');
    if (vp) vp.setAttribute('transform', `translate(${this._tx},${this._ty}) scale(${this._scale})`);
    const lbl = document.getElementById('lbl-zoom-pct');
    if (lbl) lbl.textContent = Math.round(this._scale * 100) + '%';
  },

  zoomIn() {
    const wrap = document.getElementById('ai-flow-wrap');
    let cx = 500, cy = 300;
    if (wrap) { cx = wrap.clientWidth / 2; cy = wrap.clientHeight / 2; }

    const newScale = Math.min(3.0, this._scale + 0.15);
    const factor = newScale / this._scale;
    this._tx = cx - (cx - this._tx) * factor;
    this._ty = cy - (cy - this._ty) * factor;
    this._scale = newScale;
    this._applyTransform();
  },

  zoomOut() {
    const wrap = document.getElementById('ai-flow-wrap');
    let cx = 500, cy = 300;
    if (wrap) { cx = wrap.clientWidth / 2; cy = wrap.clientHeight / 2; }

    const newScale = Math.max(0.15, this._scale - 0.15);
    const factor = newScale / this._scale;
    this._tx = cx - (cx - this._tx) * factor;
    this._ty = cy - (cy - this._ty) * factor;
    this._scale = newScale;
    this._applyTransform();
  },

  resetZoom() {
    let w = 1000;
    let h = 600;
    const wrap = document.getElementById('ai-flow-wrap');
    if (wrap && wrap.clientWidth > 100) { w = wrap.clientWidth; h = wrap.clientHeight || 600; }
    this._tx = w / 2 - 320;
    this._ty = h / 2 - 20;
    this._scale = 0.35;
    this._applyTransform();
  },

  autoArrange() {
    this.swimlanePos = {};
    localStorage.removeItem('osi_ai_flow_custom_positions');
    this.render();
    Toast.show('✨ Tata letak 70 node diset ulang secara simetris & rapi dari Kiri ke Kanan!', 'info');
  },

  saveLayout() {
    const posMap = {};
    this.nodes.forEach(n => {
      posMap[n.id] = { x: Math.round(n.x), y: Math.round(n.y) };
    });
    if (this.swimlanePos) posMap['_swimlanes'] = this.swimlanePos;
    localStorage.setItem('osi_ai_flow_custom_positions', JSON.stringify(posMap));
    Toast.show('💾 Tata letak kanvas 70 node berhasil disimpan secara permanen!', 'success');
  },

  resetLayout() {
    this.swimlanePos = {};
    localStorage.removeItem('osi_ai_flow_custom_positions');
    this.render();
    Toast.show('🔄 Tata letak kanvas diset ulang ke posisi standar simetris!', 'info');
  },
};
window.UI = window.UI || {};
window.UI.Organisms = window.UI.Organisms || {};
window.UI.Organisms.AiLiveFlow = AiLiveFlow;
