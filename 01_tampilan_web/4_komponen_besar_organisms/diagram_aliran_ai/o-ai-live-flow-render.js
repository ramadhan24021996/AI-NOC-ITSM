/* organisms/o-ai-live-flow-render.js — SVG Graph Renderer & Panel Entry */
Object.assign(window.AiLiveFlow, {
  render() {
    this.nodes = this._buildFlowNodes();
    this.edges = [...this._buildCoreFlowEdges(), ...this._buildGovFlowEdges()];
    const layerXOffsets = this._computeFlowLayout();
    const elNodes = document.getElementById('ai-flow-nodes');
    const elEdges = document.getElementById('ai-flow-edges');
    if (!elNodes || !elEdges) return;

    const ns = 'http://www.w3.org/2000/svg';
    elNodes.innerHTML = '';
    elEdges.innerHTML = '';

    // Render swimlane layer headers above each column
    Object.keys(layerXOffsets).forEach(lStr => {
      const l = parseInt(lStr);
      const layerNodes = this.nodes.filter(n => n.level === l);
      let defaultX = layerXOffsets[l];
      let minY = layerNodes.length > 0 ? Math.min(...layerNodes.map(n => n.y)) - 50 : -300;

      this.swimlanePos = this.swimlanePos || {};
      if (!this.swimlanePos[l]) {
        this.swimlanePos[l] = { x: defaultX, y: minY };
      }
      const posX = this.swimlanePos[l].x;
      const posY = this.swimlanePos[l].y;

      const color = layerColors[l] || '#3b82f6';
      const name = layerNames[l] || `Layer ${l}`;

      const gLvl = document.createElementNS(ns, 'g');
      gLvl.setAttribute('id', 'gtn-swimlane-' + l);
      gLvl.setAttribute('class', 'ai-flow-node');
      gLvl.setAttribute('style', 'cursor:grab; transition: filter 0.3s ease');
      gLvl.setAttribute('transform', `translate(${posX}, ${posY})`);
      gLvl.onmousedown = (e) => AiLiveFlow.onSwimlaneMouseDown(e, l);

      const rectLvl = document.createElementNS(ns, 'rect');
      rectLvl.setAttribute('x', '-80');
      rectLvl.setAttribute('y', '-17');
      rectLvl.setAttribute('width', '160');
      rectLvl.setAttribute('height', '34');
      rectLvl.setAttribute('rx', '6');
      rectLvl.setAttribute('fill', color);
      rectLvl.setAttribute('fill-opacity', '0.18');
      rectLvl.setAttribute('stroke', color);
      rectLvl.setAttribute('stroke-width', '1.5');

      const textLvl = document.createElementNS(ns, 'text');
      textLvl.setAttribute('x', '0');
      textLvl.setAttribute('y', '4');
      textLvl.setAttribute('text-anchor', 'middle');
      textLvl.setAttribute('fill', '#ffffff');
      textLvl.setAttribute('font-size', '10.5');
      textLvl.setAttribute('font-weight', '700');
      textLvl.setAttribute('font-family', "'JetBrains Mono', sans-serif");
      textLvl.textContent = name;

      gLvl.appendChild(rectLvl);
      gLvl.appendChild(textLvl);
      elNodes.appendChild(gLvl);
    });

    // Edge color-coding system per flow type
    const edgeColorMap = {
      // Telemetry push/pull (Agent <-> NATS) — coklat tembaga
      'L7_WinAgent-L5_NATS':   { stroke: 'rgba(194,120,40,0.90)',  width: '2.2' },
      'L7_LinuxAgent-L5_NATS': { stroke: 'rgba(194,120,40,0.90)',  width: '2.2' },
      'L5_NATS-L7_WinAgent':   { stroke: 'rgba(194,120,40,0.90)',  width: '2.2' },
      'L5_NATS-L7_LinuxAgent': { stroke: 'rgba(194,120,40,0.90)',  width: '2.2' },
      'L4_PresenceDaemon-L5_NATS': { stroke: 'rgba(194,120,40,0.85)',  width: '2.0' },
      'L5_NATS-L4_PresenceDaemon': { stroke: 'rgba(194,120,40,0.85)',  width: '2.0' },
    };

    // Classify edge by source/target layer for default coloring
    const getEdgeStyle = (src, tgt) => {
      const key = src + '-' + tgt;
      if (edgeColorMap[key]) return edgeColorMap[key];
      // Sandbox Knowledge Pipeline Flow — Ungu bercahaya khas Sandbox
      if (src.startsWith('SB_') || tgt.startsWith('SB_'))
        return { stroke: 'rgba(168,85,247,0.95)', width: '2.5' };
      // AI Planning Engine flow (L4_Planner input/output) — ungumagenta berkilau
      if (src === 'L4_Planner' || tgt === 'L4_Planner')
        return { stroke: 'rgba(168,85,247,0.95)', width: '2.4' };
      // AI Execution Engine flow (L4_Executor input/output) — hijau zamrud berkilau
      if (src === 'L4_Executor' || tgt === 'L4_Executor')
        return { stroke: 'rgba(16,185,129,0.95)', width: '2.4' };
      // Execution Verification Engine flow (L4_Verifier input/output) — cyan zamrud berkilau
      if (src === 'L4_Verifier' || tgt === 'L4_Verifier')
        return { stroke: 'rgba(6,182,212,0.95)', width: '2.4' };
      // Dedicated Rollback Manager flow (L4_RollbackManager input/output) — merah coral berkilau
      if (src === 'L4_RollbackManager' || tgt === 'L4_RollbackManager')
        return { stroke: 'rgba(239,68,68,0.95)', width: '2.4' };
      // AI Reflector Engine flow (L4_Reflector input/output) — emas amber berkilau
      if (src === 'L4_Reflector' || tgt === 'L4_Reflector')
        return { stroke: 'rgba(245,158,11,0.95)', width: '2.4' };
      const srcLvl = (this.nodes.find(n => n.id === src) || {}).level;
      const tgtLvl = (this.nodes.find(n => n.id === tgt) || {}).level;
      // Storage flow (→ SQLite / Cache / FTP) — coklat amber
      if (['L5_SQL_Inc','L5_SQL_SO','L5_SQL_RAG','L5_SQL_Cog','L5_FTP','L5_OfflineCache'].includes(tgt))
        return { stroke: 'rgba(161,98,7,0.82)', width: '1.8' };
      // AI Engine internal (L4 → L4) — biru indigo
      if (srcLvl === 4 && tgtLvl === 4)
        return { stroke: 'rgba(99,102,241,0.82)', width: '1.8' };
      // External Enterprise Integration (→ L8) — merah gelap hitam
      if (tgtLvl === 8)
        return { stroke: 'rgba(127,29,29,0.85)', width: '1.8' };
      // Presentation Layer (L1 internal) — hitam biru gelap
      if (srcLvl === 1 && tgtLvl === 1)
        return { stroke: 'rgba(30,58,138,0.75)', width: '1.6' };
      // Client → Portal (L0→L1) — biru terang
      if (srcLvl === 0)
        return { stroke: 'rgba(59,130,246,0.80)', width: '1.8' };
      // Infrastructure/Docker (L6) — abu hitam
      if (srcLvl === 6)
        return { stroke: 'rgba(51,65,85,0.85)', width: '1.8' };
      // Default: biru cyan gelap
      return { stroke: 'rgba(14,116,144,0.72)', width: '1.8' };
    };

    // Color-coded moving particle balls per flow category (Insiden, Telemetri, Feedback, Core)
    const getFlowCategory = (src, tgt) => {
      // 1. Pengambilan Telemetri (Agent <-> NATS <-> Observability <-> FeatureStore) — Oranye Tembaga Berkilau
      if (src.includes('Telem') || tgt.includes('Telem') || src.includes('Agent') || tgt.includes('Agent') ||
          src === 'L4_Observability' || tgt === 'L4_Observability' || src === 'L4_FeatureStore' || tgt === 'L4_FeatureStore' ||
          src === 'L4_PresenceDaemon' || tgt === 'L4_PresenceDaemon' || tgt === 'L5_NATS' || src === 'L5_NATS') {
        return { color: '#f97316', glowColor: '#fb923c', radius: '4.5', duration: '2.4s' }; // Telemetri: Orange Tembaga
      }
      // 2. Alur Feedback & RLHF Loop (HITL / Telegram -> FeedbackCollector -> Reflector -> CogDB) — Emas Amber Berkilau
      if (src.includes('Feedback') || tgt.includes('Feedback') || src === 'L4_Reflector' || tgt === 'L4_Reflector' ||
          src === 'L1_HITL' || src === 'L0_Telegram') {
        return { color: '#f59e0b', glowColor: '#fbbf24', radius: '4.5', duration: '2.8s' }; // Feedback: Emas Amber
      }
      // 3. Alur Insiden & Execution Trigger (User/Triggers -> GoCore -> PAI -> Planner -> Executor -> Verifier -> Rollback) — Merah Zamrud Glowing
      if (src === 'L4_Planner' || tgt === 'L4_Planner' || src === 'L4_Executor' || tgt === 'L4_Executor' ||
          src === 'L4_Verifier' || tgt === 'L4_Verifier' || src === 'L4_RollbackManager' || tgt === 'L4_RollbackManager' ||
          src === 'L0_User' || src === 'L0_Ext' || src === 'L2_REST' || src === 'L3_GoCore' || src === 'L4_PAI' || src === 'L4_Router') {
        return { color: '#ef4444', glowColor: '#f87171', radius: '5.2', duration: '1.8s' }; // Insiden: Merah Zamrud Glowing
      }
      // 4. Default Core AI Internal Data Flow — Cyan Electric
      return { color: '#06b6d4', glowColor: '#22d3ee', radius: '4.0', duration: '3.0s' };
    };

    // Render n8n live glowing horizontal cubic bezier curves for edges (Left-to-Right)
    this.edges.forEach(e => {
      const s = this.nodes.find(n => n.id === e.source);
      const t = this.nodes.find(n => n.id === e.target);
      if (!s || !t) return;
      const dx = Math.max(40, Math.abs(t.x - s.x) * 0.45);
      const pathD = `M ${s.x + 85} ${s.y} C ${s.x + 85 + dx} ${s.y}, ${t.x - 85 - dx} ${t.y}, ${t.x - 85} ${t.y}`;
      const path = document.createElementNS(ns, 'path');
      path.setAttribute('id', 'edge-' + e.source + '-' + e.target);
      path.setAttribute('d', pathD);
      const style = getEdgeStyle(e.source, e.target);
      path.setAttribute('stroke', style.stroke);
      path.setAttribute('stroke-width', style.width);
      path.setAttribute('fill', 'none');
      if (this._activeMotion) path.setAttribute('class', 'n8n-live-path');
      elEdges.appendChild(path);

      // Render live animated moving particle balls along path
      if (this._activeMotion) {
        const cat = getFlowCategory(e.source, e.target);
        
        // Primary Particle Ball
        const circle1 = document.createElementNS(ns, 'circle');
        circle1.setAttribute('r', cat.radius);
        circle1.setAttribute('fill', cat.color);
        circle1.setAttribute('style', `filter: drop-shadow(0 0 6px ${cat.glowColor}); opacity: 0.95;`);

        const anim1 = document.createElementNS(ns, 'animateMotion');
        anim1.setAttribute('dur', cat.duration);
        anim1.setAttribute('repeatCount', 'indefinite');
        anim1.setAttribute('path', pathD);

        circle1.appendChild(anim1);
        elEdges.appendChild(circle1);

        // Staggered Secondary Particle Ball (offset by half duration)
        const durSec = parseFloat(cat.duration);
        const circle2 = document.createElementNS(ns, 'circle');
        circle2.setAttribute('r', (parseFloat(cat.radius) * 0.8).toString());
        circle2.setAttribute('fill', cat.color);
        circle2.setAttribute('style', `filter: drop-shadow(0 0 4px ${cat.glowColor}); opacity: 0.75;`);

        const anim2 = document.createElementNS(ns, 'animateMotion');
        anim2.setAttribute('dur', cat.duration);
        anim2.setAttribute('begin', (durSec / 2).toFixed(1) + 's');
        anim2.setAttribute('repeatCount', 'indefinite');
        anim2.setAttribute('path', pathD);

        circle2.appendChild(anim2);
        elEdges.appendChild(circle2);
      }
    });

    this._renderNodeCards(elNodes, ns);
    if (this._initializedTransform) { this._applyTransform(); } else { this._initializedTransform = true; this.resetZoom(); }
  },

  _renderNodeCards(elNodes, ns) {
    // Render n8n node cards with horizontal connector ports (Left In, Right Out)
    this.nodes.forEach((n) => {
      const g = document.createElementNS(ns, 'g');
      g.setAttribute('id', 'gtn-' + n.id);
      g.setAttribute('class', 'ai-flow-node');
      g.setAttribute('style', 'cursor:grab; transition: filter 0.3s ease');
      g.setAttribute('transform', `translate(${n.x},${n.y})`);
      g.onmousedown = (e) => AiLiveFlow.onNodeMouseDown(e, n.id);
      g.onclick = (e) => {
        if (!AiLiveFlow._dragMoved) AiLiveFlow.inspectNode(n.id);
      };

      // Card Outer Rect (Red Glow when crashed/timed out)
      const rect = document.createElementNS(ns, 'rect');
      rect.setAttribute('x', '-85');
      rect.setAttribute('y', '-20');
      rect.setAttribute('width', '170');
      rect.setAttribute('height', '40');
      rect.setAttribute('rx', '8');
      rect.setAttribute('fill', n.isCrashed ? 'rgba(239, 68, 68, 0.28)' : '#111827');
      rect.setAttribute('stroke', n.isCrashed ? '#ef4444' : n.color);
      rect.setAttribute('stroke-width', n.isCrashed ? '2.5' : '1.8');
      if (n.isCrashed) {
        g.setAttribute('style', 'cursor:grab; filter: drop-shadow(0 0 20px #ef4444)');
      }

      // Left Icon Badge
      const iconBg = document.createElementNS(ns, 'rect');
      iconBg.setAttribute('x', '-77');
      iconBg.setAttribute('y', '-14');
      iconBg.setAttribute('width', '28');
      iconBg.setAttribute('height', '28');
      iconBg.setAttribute('rx', '5');
      iconBg.setAttribute('fill', n.isCrashed ? '#ef4444' : n.color);

      const iconDot = document.createElementNS(ns, 'circle');
      iconDot.setAttribute('cx', '-63');
      iconDot.setAttribute('cy', '0');
      iconDot.setAttribute('r', '4');
      iconDot.setAttribute('fill', n.isCrashed ? '#fee2e2' : '#ffffff');

      // Text Title
      const text = document.createElementNS(ns, 'text');
      text.setAttribute('x', '-42');
      text.setAttribute('y', '4');
      text.setAttribute('text-anchor', 'start');
      text.setAttribute('fill', n.isCrashed ? '#fca5a5' : '#ffffff');
      text.setAttribute('font-size', '9.5');
      text.setAttribute('font-weight', '700');
      text.setAttribute('font-family', "'JetBrains Mono', sans-serif");
      text.textContent = n.title.length > 20 ? n.title.substring(0, 18) + '…' : n.title;

      // Input Port Dot (Left Side)
      const inPort = document.createElementNS(ns, 'circle');
      inPort.setAttribute('cx', '-85');
      inPort.setAttribute('cy', '0');
      inPort.setAttribute('r', '3.5');
      inPort.setAttribute('fill', n.isCrashed ? '#ef4444' : '#38bdf8');
      inPort.setAttribute('stroke', '#0f172a');
      inPort.setAttribute('stroke-width', '1.5');

      // Output Port Dot (Right Side)
      const outPort = document.createElementNS(ns, 'circle');
      outPort.setAttribute('cx', '85');
      outPort.setAttribute('cy', '0');
      outPort.setAttribute('r', '3.5');
      outPort.setAttribute('fill', n.isCrashed ? '#ef4444' : '#10b981');
      outPort.setAttribute('stroke', '#0f172a');
      outPort.setAttribute('stroke-width', '1.5');

      g.appendChild(rect);
      g.appendChild(iconBg);
      g.appendChild(iconDot);
      g.appendChild(text);
      g.appendChild(inPort);
      g.appendChild(outPort);

      // Red Crash Badge on Top Right if node timed out / crashed
      if (n.isCrashed) {
        const badgeBg = document.createElementNS(ns, 'rect');
        badgeBg.setAttribute('x', '20');
        badgeBg.setAttribute('y', '-27');
        badgeBg.setAttribute('width', '62');
        badgeBg.setAttribute('height', '14');
        badgeBg.setAttribute('rx', '3');
        badgeBg.setAttribute('fill', '#ef4444');

        const badgeText = document.createElementNS(ns, 'text');
        badgeText.setAttribute('x', '51');
        badgeText.setAttribute('y', '-17');
        badgeText.setAttribute('text-anchor', 'middle');
        badgeText.setAttribute('fill', '#ffffff');
        badgeText.setAttribute('font-size', '8');
        badgeText.setAttribute('font-weight', '900');
        badgeText.setAttribute('font-family', "sans-serif");
        badgeText.textContent = '⚠️ 504 SLA';

        g.appendChild(badgeBg);
        g.appendChild(badgeText);
      }

      elNodes.appendChild(g);
    });
  }
});
window.Panels = window.Panels || {};
window.Panels.ai_lifecycle_topology = { load() { window.AiLiveFlow.init(); } };
