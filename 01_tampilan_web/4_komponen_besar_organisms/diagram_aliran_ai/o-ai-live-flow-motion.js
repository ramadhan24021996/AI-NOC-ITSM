/* organisms/o-ai-live-flow-motion.js — Edge Paths, Particles & Workflow Simulation */
Object.assign(window.AiLiveFlow, {
  updateEdges() {
    if (!this.edges || !this.nodes) return;
    this.edges.forEach(e => {
      const s = this.nodes.find(n => n.id === e.source);
      const t = this.nodes.find(n => n.id === e.target);
      if (!s || !t) return;
      const path = document.getElementById('edge-' + e.source + '-' + e.target);
      if (!path) return;
      const dy = Math.max(35, Math.abs(t.y - s.y) * 0.45);
      path.setAttribute('d', `M ${s.x} ${s.y + 20} C ${s.x} ${s.y + 20 + dy}, ${t.x} ${t.y - 20 - dy}, ${t.x} ${t.y - 20}`);
    });
  },

  toggleMotion() {
    this._activeMotion = !this._activeMotion;
    const lbl = document.getElementById('lbl-flow-motion');
    if (lbl) lbl.textContent = this._activeMotion ? 'Live Stream Motion (Active)' : 'Motion Paused';
    
    const elEdges = document.getElementById('ai-flow-edges');
    if (elEdges) {
      const paths = elEdges.querySelectorAll('path');
      paths.forEach(p => {
        if (this._activeMotion) p.classList.add('n8n-live-path');
        else p.classList.remove('n8n-live-path');
      });
    }

    if (this._activeMotion) {
      this.startParticles();
    } else if (this._particleInterval) {
      clearInterval(this._particleInterval);
      this._particleInterval = null;
    }
  },

  startParticles() {
    if (this._particleInterval) clearInterval(this._particleInterval);
    this._particleInterval = setInterval(() => {
      if (!this._activeMotion || !this._isPanelActive()) return;
      this.spawnParticle();
      this.spawnParticle();
    }, 450);
  },

  spawnParticle() {
    const pContainer = document.getElementById('ai-flow-particles');
    if (!pContainer || !this.edges || this.edges.length === 0) return;

    const edge = this.edges[Math.floor(Math.random() * this.edges.length)];
    const sNode = this.nodes.find(n => n.id === edge.source);
    const tNode = this.nodes.find(n => n.id === edge.target);
    if (!sNode || !tNode) return;

    const circle = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
    circle.setAttribute('r', '4.5');
    circle.setAttribute('fill', sNode.color || '#06b6d4');
    circle.setAttribute('filter', 'url(#glow-cyan)');

    const animX = document.createElementNS('http://www.w3.org/2000/svg', 'animate');
    animX.setAttribute('attributeName', 'cx');
    animX.setAttribute('from', sNode.x);
    animX.setAttribute('to', tNode.x);
    animX.setAttribute('dur', '1.2s');
    animX.setAttribute('repeatCount', '1');

    const animY = document.createElementNS('http://www.w3.org/2000/svg', 'animate');
    animY.setAttribute('attributeName', 'cy');
    animY.setAttribute('from', sNode.y);
    animY.setAttribute('to', tNode.y);
    animY.setAttribute('dur', '1.2s');
    animY.setAttribute('repeatCount', '1');

    circle.appendChild(animX);
    circle.appendChild(animY);
    pContainer.appendChild(circle);

    setTimeout(() => circle.remove(), 1200);
  },

  async executeWorkflowTest() {
    Toast.show('⚡ Dispatching Live n8n Workflow Execution across ' + this.nodes.length + ' Nodes...', 'info');

    let delay = 0;
    this.nodes.forEach((n) => {
      setTimeout(() => {
        const g = document.getElementById('gtn-' + n.id);
        if (g) {
          g.style.filter = 'drop-shadow(0 0 14px #ff6d5a)';
          setTimeout(() => g.style.filter = 'none', 600);
        }
      }, delay);
      delay += 25;
    });

    try {
      const svc = (window.Services && window.Services.Data) || DataService;
      const data = await svc.fetch('/api/n8n/trigger', {
        method: 'POST',
        body: JSON.stringify({
          workflow_id: "wf_n8n_ai_ops_master",
          event: "SUPERADMIN_MANUAL_TEST_EXECUTION",
          timestamp: new Date().toISOString()
        })
      });
      if (data && (data.status === "SUCCESS" || data.status === "success")) {
        Toast.show('✓ n8n Live Engine Connected (' + (data.correlation_id || 'OK') + ') — Execution Dispatched!', 'success');
      } else {
        Toast.show('⚠️ n8n Trigger: ' + ((data && (data.message || data.error)) || 'Respons tidak dikenal dari backend'), 'warn');
      }
    } catch (e) {
      Toast.show('❌ Gagal memicu n8n workflow: ' + (e.message || 'Network error'), 'err');
    }
  },

  pulseNode(nodeId) {
    const g = document.getElementById('gtn-' + nodeId);
    if (g) {
      g.style.filter = 'drop-shadow(0 0 18px #ff6d5a)';
      setTimeout(() => g.style.filter = 'none', 1000);
    }
    Toast.show('⚡ Test Run Triggered for node: ' + nodeId, 'success');
  },

  simulateNodeCrash(nodeId = 'L4_Executor') {
    const n = this.nodes.find(x => x.id === nodeId) || this.nodes[0];
    n.isCrashed = true;
    n.status = 'CRASHED_504_TIMEOUT';

    const g = document.getElementById('gtn-' + n.id);
    if (g) {
      g.style.filter = 'drop-shadow(0 0 24px #ef4444)';
      const textEl = g.querySelector('text');
      if (textEl) textEl.setAttribute('fill', '#ef4444');
    }

    Toast.show('🚨 CRITICAL ALERT: Node [' + n.title + '] TIMEOUT / CRASH (504 Gateway Timeout > 5000ms SLA). Circuit Breaker TRIPPED -> Traffic Fallback Active!', 'error');
    this.inspectNode(n.id);
  },
});
