/* organisms/o-ai-live-flow-layout.js — Swimlane Grouping & Positioning */
Object.assign(window.AiLiveFlow, {
  _computeFlowLayout() {
    // Group nodes by level
    let levelGroups = {};
    this.nodes.forEach(n => {
      levelGroups[n.level] = levelGroups[n.level] || [];
      levelGroups[n.level].push(n);
    });

    // Horizontal swimlane layout math (Non-Overlapping Left-to-Right Architecture)
    const layerXOffsets = {
      0: -900,  // L0: Client Layer (X = -900)
      1: -620,  // L1: Presentation UI (X = -620)
      2: -340,  // L2: API Gateway (X = -340)
      3: -60,   // L3: Go Core Server (X = -60)
      4: 925,   // L4: Python AI Engine Sub-cols Center (X = 925)
      5: 1900,  // L5: Broker & Storage (X = 1900)
      6: 2200,  // L6: Infrastructure (X = 2200)
      7: 2500,  // L7: Endpoint Agents (X = 2500)
      8: 2800,  // L8: Enterprise Ext (X = 2800)
      9: 3100,  // L9: Dashboard Analysis Flow (X = 3100)
      10: 625   // SB: Sandbox Knowledge Pipeline Flow (X = 625)
    };

    const layerNames = {
      0: 'L0: Client & User',
      1: 'L1: Presentation UI',
      2: 'L2: API Gateway',
      3: 'L3: Go Core Server',
      4: 'L4: Python AI Core Engine',
      5: 'L5: Broker & Storage',
      6: 'L6: Infrastructure',
      7: 'L7: Endpoint Agents',
      8: 'L8: Enterprise Ext',
      9: 'L9: Dashboard Analysis Flow',
      10: 'SANDBOX KNOWLEDGE PIPELINE (Stage 0 - Stage 5)'
    };

    const layerColors = {
      0: '#3b82f6', 1: '#0284c7', 2: '#0d9488', 3: '#0d9488',
      4: '#7c3aed', 5: '#ea580c', 6: '#475569', 7: '#22c55e', 8: '#dc2626', 9: '#06b6d4', 10: '#a855f7'
    };

    // Layout nodes vertically within each horizontal level column with zero overlap
    const Y_SPACING = 70;

    Object.keys(levelGroups).forEach(lvlStr => {
      const l = parseInt(lvlStr);
      const nodes = levelGroups[l];

      if (l === 4) {
        // Split 50+ Python AI Core nodes into 6 spacious sub-columns (A=220, B=500, C=780, D=1060, E=1340, F=1620)
        const numCols = 6;
        const cols = Array.from({ length: numCols }, () => []);
        nodes.forEach((n, idx) => {
          cols[idx % numCols].push(n);
        });

        const colXPositions = [220, 500, 780, 1060, 1340, 1620];
        cols.forEach((col, cIdx) => {
          const totalH = (col.length - 1) * Y_SPACING;
          const startY = -(totalH / 2);
          col.forEach((n, idx) => {
            n.x = colXPositions[cIdx];
            n.y = startY + idx * Y_SPACING;
          });
        });
      } else if (l === 10) {
        // Level 10: Sandbox Knowledge Pipeline — Horizontally spaced at Y = 520 (Safely below Level 4 with 280px+ clearance)
        const sandboxXCoords = [-620, -200, 220, 780, 1340, 1900];
        nodes.forEach((n, idx) => {
          n.x = sandboxXCoords[idx] !== undefined ? sandboxXCoords[idx] : (idx * 400 - 620);
          n.y = 520;
        });
      } else {
        const baseX = layerXOffsets[l] !== undefined ? layerXOffsets[l] : (l * 320 - 900);
        const totalHeight = (nodes.length - 1) * Y_SPACING;
        const startY = -(totalHeight / 2);

        nodes.forEach((n, idx) => {
          n.x = baseX;
          n.y = startY + idx * Y_SPACING;
        });
      }
    });

    // Restore saved custom node positions if present
    const savedLayout = localStorage.getItem('osi_ai_flow_custom_positions');
    if (savedLayout) {
      try {
        const posMap = JSON.parse(savedLayout);
        if (posMap._swimlanes) this.swimlanePos = posMap._swimlanes;
        this.nodes.forEach(n => {
          if (posMap[n.id] && typeof posMap[n.id].x === 'number') {
            n.x = posMap[n.id].x;
            n.y = posMap[n.id].y;
          }
        });
      } catch(e) {}
    }
    return layerXOffsets;
  }
});
