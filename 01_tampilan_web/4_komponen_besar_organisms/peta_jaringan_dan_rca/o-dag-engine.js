/* o-dag-engine.js — Organism: DAGEngine core controller. */
(function () {
  'use strict';

var DAGEngine = {
  _scale: 1,

  _tx: 0,

  _ty: 0,

  _dragging: false,

  _sx: 0,

  _sy: 0,

  _currentInc: null,

  _rawNodes: null,

  _rawEdges: null,

  _collapsedNodes: new Set(),

  init() {
    const wrap = document.getElementById('dag-svg-wrap');
    if (!wrap) return;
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
    const vp = document.getElementById('dag-viewport');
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
    const svg = document.getElementById('dag-svg');
    const data = new XMLSerializer().serializeToString(svg);
    const a = document.createElement('a'); a.href = 'data:image/svg+xml,' + encodeURIComponent(data);
    a.download = 'causal-dag.svg'; a.click();
    Notify.toast('📥 SVG', 'Causal DAG diexport', 'ok', 2500);
  },

  async loadIncident(id) {
    const insightTxt = document.getElementById('dag-insight-txt');
    const insight = document.getElementById('dag-insight');

    if (!id) {
      this._currentInc = {
        incident_id: "1310",
        device_name: "PC-FNBCBD02",
        flag: "PORT_DOWN",
        timestamp: "2026-06-15 06:28:21",
        confidence: 0.95,
        analysis: 'Insiden "PORT_DOWN" terdeteksi Layer 1. AI merekomendasikan verifikasi koneksi fisik dan restart agent service.'
      };
      this._rawNodes = [
        { id: "PORT_DOWN", label: "PORT_DOWN", type: "root_cause", details: "Interface Ethernet status changed to DOWN" },
        { id: "Device", label: "Device", type: "device", details: "Core Network Switch Device" },
        { id: "degraded_perf", label: "Degraded Perf", type: "blast_radius", details: "Device performance degradation detected" },
        { id: "alert_triggered", label: "Alert Triggered", type: "blast_radius", details: "SNMP Alert Triggered" },
        { id: "noc_notified", label: "NOC Notified", type: "healthy", details: "NOC Team notified via alert channel" }
      ];
      this._rawEdges = [
        { from: "PORT_DOWN", to: "Device", label: "" },
        { from: "PORT_DOWN", to: "alert_triggered", label: "" },
        { from: "Device", to: "degraded_perf", label: "" },
        { from: "Device", to: "noc_notified", label: "" }
      ];
      this._collapsedNodes = new Set();
      this.resetView();
      this._renderGraph();

      if (insight) insight.style.display = 'block';
      if (insightTxt) {
        insightTxt.textContent = `Insiden 1310 - PC-FNBCBD02: "PORT_DOWN" terdeteksi Layer 1. AI merekomendasikan verifikasi koneksi fisik dan restart agent service.`;
      }
      return;
    }

    if (insightTxt) insightTxt.textContent = "Loading causal analysis...";

    try {
      const resp = await fetch(`/api/causal_dag/${id}`);
      const res = await resp.json();
      if (!res || res.status !== 'success') {
        Notify.toast('❌ Error', 'Gagal memuat Causal DAG', 'err');
        return;
      }

      this._currentInc = res.incident_info;
      this._rawNodes = res.nodes;
      this._rawEdges = res.edges;
      this._collapsedNodes = new Set();
      this.resetView();
      this._renderGraph();

      if (insight) insight.style.display = 'block';
      if (insightTxt) {
        const info = res.incident_info;
        const devName = info.device_name || 'Unknown';
        insightTxt.textContent = `Insiden ${id} · ${devName}: "${info.flag || 'ANOMALY'}" terdeteksi. AI Analysis: ${info.analysis || 'No analysis available'}`;
      }
    } catch (err) {
      console.error(err);
      Notify.toast('❌ Error', 'Gagal memuat Causal DAG dari server', 'err');
    }
  },

  toggleNode(nodeId) {
    if (!this._rawNodes) return;
    if (this._collapsedNodes.has(nodeId)) {
      this._collapsedNodes.delete(nodeId);
      Notify.toast('⊞ DAG', `Node expanded`, 'info', 1000);
    } else {
      this._collapsedNodes.add(nodeId);
      Notify.toast('⊟ DAG', `Node collapsed`, 'info', 1000);
    }
    this._renderGraph();
  },

  expandAll() {
    if (!this._rawNodes) return;
    this._collapsedNodes.clear();
    this._renderGraph();
    Notify.toast('⊞ DAG', 'All nodes expanded', 'ok', 1500);
  },

  collapseAll() {
    if (!this._rawNodes) return;
    const adj = {};
    this._rawNodes.forEach(n => adj[n.id] = []);
    this._rawEdges.forEach(e => {
      if (adj[e.from]) adj[e.from].push(e.to);
    });

    this._collapsedNodes.clear();
    this._rawNodes.forEach(n => {
      if ((adj[n.id] || []).length > 0) {
        this._collapsedNodes.add(n.id);
      }
    });
    this._renderGraph();
    Notify.toast('⊟ DAG', 'All non-leaf nodes collapsed', 'warn', 1500);
  }
};

  window.DAGEngine = DAGEngine;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.DAGEngine = DAGEngine;
})();
