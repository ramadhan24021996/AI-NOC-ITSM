/* o-unified-dag.js — Organism: UnifiedDAGEngine controller & data loaders. */
(function () {
  'use strict';

var UnifiedDAGEngine = {
  _scale: 1,

  _tx: 0,

  _ty: 0,

  _dragging: false,

  _sx: 0,

  _sy: 0,

  _currentInc: null,

  _cache: { causal: null, decision: null, evidence: null },

  _currentTab: 'causal',

  _collapsedNodes: new Set(),

  _incidentId: '',

  _selectedNodeId: null,

  _initialized: false,

  init() {
    if (this._initialized) return;
    const wrap = document.getElementById('unified-dag-svg-wrap');
    if (!wrap) return;
    this._initialized = true;
    wrap.addEventListener('mousedown', e => {
      if (e.target.closest('.dag-node')) return;
      this._dragging = true;
      this._sx = e.clientX - this._tx;
      this._sy = e.clientY - this._ty;
    });
    document.addEventListener('mouseup', () => this._dragging = false);
    document.addEventListener('mousemove', e => {
      if (!this._dragging) return;
      this._tx = e.clientX - this._sx; this._ty = e.clientY - this._sy;
      this._applyTransform();
    });
    wrap.addEventListener('wheel', e => {
      e.preventDefault();
      const delta = e.deltaY > 0 ? -.1 : .1;
      this._scale = Math.max(.3, Math.min(3, this._scale + delta));
      this._applyTransform();
    }, { passive: false });
  },

  _applyTransform() {
    const vp = document.getElementById('unified-dag-viewport');
    const t = `translate(${this._tx},${this._ty}) scale(${this._scale})`;
    if (vp) vp.setAttribute('transform', t);
  },

  zoomIn() { this._scale = Math.min(3, this._scale + .2); this._applyTransform(); },

  zoomOut() { this._scale = Math.max(.3, this._scale - .2); this._applyTransform(); },

  resetView() { this._scale = 1; this._tx = 0; this._ty = 0; this._applyTransform(); },

  searchNode(q) {
    document.querySelectorAll('.dag-node').forEach(n => {
      const lbl = n.querySelector('text') || { textContent: '' };
      const match = !q || lbl.textContent.toLowerCase().includes(q.toLowerCase());
      n.style.opacity = match ? '1' : '0.2';
    });
  },

  exportSVG() {
    const svg = document.getElementById('unified-dag-svg');
    if (!svg) return;
    const data = new XMLSerializer().serializeToString(svg);
    const blob = new Blob([data], { type: 'image/svg+xml;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${this._currentTab}-dag.svg`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    URL.revokeObjectURL(url);
    Notify.toast('📥 SVG', `Exported ${this._currentTab} DAG`, 'ok', 2500);
  },

  switchTab(tab) {
    this._currentTab = tab;
    this._selectedNodeId = null;
    document.getElementById('tab-causal').classList.remove('active');
    document.getElementById('tab-decision').classList.remove('active');
    document.getElementById('tab-evidence').classList.remove('active');
    
    document.getElementById('tab-causal').style.color = 'var(--txt2)';
    document.getElementById('tab-causal').style.borderBottom = 'none';
    document.getElementById('tab-decision').style.color = 'var(--txt2)';
    document.getElementById('tab-decision').style.borderBottom = 'none';
    document.getElementById('tab-evidence').style.color = 'var(--txt2)';
    document.getElementById('tab-evidence').style.borderBottom = 'none';
    
    const activeTab = document.getElementById(`tab-${tab}`);
    activeTab.classList.add('active');
    
    let color = 'var(--blue)';
    if(tab === 'decision') color = 'var(--pink)';
    if(tab === 'evidence') color = 'var(--green)';
    
    activeTab.style.color = color;
    activeTab.style.borderBottom = `2px solid ${color}`;
    
    if (this._incidentId) {
       this._renderFromCache(tab);
    }
  },

  _renderFromCache(tab) {
     const data = this._cache[tab];
     if (data) {
         this._rawNodes = data.nodes;
         this._rawEdges = data.edges;
         this._currentInc = data.incident_info || this._incidentId;
         this.resetView();
         this._renderGraph();
         this._updateInsight(tab, data);
     } else {
         this.fetchData(this._incidentId, tab);
     }
  },

  async loadIncident(id) {
     this._incidentId = id;
     // Clear cache on new incident
     this._cache = { causal: null, decision: null, evidence: null };
     if (!id) return;
     this._renderFromCache(this._currentTab);
     
     // Preload other tabs silently
     const otherTabs = ['causal', 'decision', 'evidence'].filter(t => t !== this._currentTab);
     for(let t of otherTabs) {
         this.fetchData(id, t, true);
     }
  },

  async fetchData(id, tab, silent=false) {
    if(!silent) { const _el = document.getElementById('unified-dag-insight-txt'); if (_el) _el.textContent = "Loading analysis..."; }
    
    let endpoint = '';
    if(tab === 'causal') endpoint = `/api/causal_dag/${encodeURIComponent(id)}`;
    if(tab === 'decision') endpoint = `/api/decision_graph/${encodeURIComponent(id)}`;
    if(tab === 'evidence') endpoint = `/api/incidents/${encodeURIComponent(id)}/evidence_dag`;
    
    try {
      const svc = (window.Services && window.Services.Data) || DataService;
      const res = await svc.fetch(endpoint);
      if (res && (res.status === 'success' || res.nodes)) {
          this._cache[tab] = res;
          if (this._currentTab === tab) {
              this._renderFromCache(tab);
          }
      } else {
          if(!silent) Notify.toast('❌ Error', `Gagal memuat ${tab} DAG`, 'err');
      }
    } catch (err) {
      console.error(err);
      if(!silent) Notify.toast('❌ Error', `Network Error loading ${tab}`, 'err');
    }
  },

  _escHtml(s) {
    if (typeof _esc === 'function') return _esc(s);
    return String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  },

  _updateInsight(tab, data) {
      const insight = document.getElementById('unified-dag-insight');
      const txt = document.getElementById('unified-dag-insight-txt');
      if(!insight || !txt || !data) return;
      insight.style.display = 'block';
      const esc = this._escHtml;
      
      if(tab === 'causal') {
          const info = data.incident_info || {};
          txt.innerHTML = `Insiden ${esc(this._incidentId)} · ${esc(info.device_name || 'Unknown')}: "${esc(info.flag || 'ANOMALY')}" terdeteksi. AI Analysis: ${esc(info.analysis || '-')}`;
      } else if(tab === 'decision') {
          const info = data.incident_info || {};
          txt.innerHTML = `AI Decision Logic for ${esc(this._incidentId)}: Policy rules evaluated with ${Number(info.confidence) || 0}% confidence`;
      } else if(tab === 'evidence') {
          const nCount = data.node_count !== undefined ? data.node_count : (data.nodes ? data.nodes.length : 0);
          const eCount = data.edge_count !== undefined ? data.edge_count : (data.edges ? data.edges.length : 0);
          txt.innerHTML = `Incident <b>${esc(this._incidentId)}</b> Trace Audit. Terdeteksi ${Number(nCount) || 0} nodes &amp; ${Number(eCount) || 0} edges. Klik salah satu node untuk menampilkan detail evidence.`;
      }
  },

  expandAll() {
    this._collapsedNodes.clear();
    this._renderGraph();
  },

  collapseAll() {
    if (!this._rawNodes) return;
    this._rawNodes.forEach(n => {
      const id = n.id || n.node_id;
      if (n.type === 'root_cause' || n.type === 'trigger') this._collapsedNodes.add(id);
    });
    this._renderGraph();
  },

  selectEvidenceNode(nodeId) {
    this._selectedNodeId = nodeId;
    const node = (this._rawNodes || []).find(n => n.node_id === nodeId);
    if (!node) return;
    const esc = this._escHtml;

    const contentSafe = esc(node.content || '').replace(/\n/g, '<br/>');
    const modalContent = `
      <div style="font-size:12px;color:var(--txt2)">
        <p><b>Node ID:</b> <span class="tag tag-gray">${esc(node.node_id)}</span></p>
        <p><b>Source:</b> <span class="tag tag-blue">${esc(node.source)}</span></p>
        <p><b>Event Type:</b> <span class="tag tag-orange">${esc(node.event_type)}</span></p>
        <p><b>Actor:</b> <span class="tag tag-green">${esc(node.actor)}</span></p>
        <p><b>Timestamp:</b> <span style="color:var(--txt)">${esc(node.timestamp)}</span></p>
        <div style="margin-top:10px;padding:10px;background:rgba(0,0,0,0.3);border:1px solid var(--bd);border-radius:4px;word-break:break-all;font-family:monospace;max-height:200px;overflow-y:auto">
          <b>Payload/Content:</b><br/>${contentSafe}
        </div>
      </div>
    `;
    Modal.show('🔍 Inspect Evidence Node', modalContent, [{ label: 'Close', cls: 'btn-secondary', fn: 'Modal.close()' }]);
    this._renderGraph();
  },

  toggleNode(id) {
      if (this._collapsedNodes.has(id)) this._collapsedNodes.delete(id);
      else this._collapsedNodes.add(id);
      this._renderGraph();
  }
};

  window.UnifiedDAGEngine = UnifiedDAGEngine;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.UnifiedDAGEngine = UnifiedDAGEngine;
  window.UI.Organisms.UnifiedDAG = UnifiedDAGEngine;
})();
