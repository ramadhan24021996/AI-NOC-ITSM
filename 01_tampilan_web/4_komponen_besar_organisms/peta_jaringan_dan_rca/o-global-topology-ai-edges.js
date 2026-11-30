/* o-global-topology-ai-edges.js — Organism: GlobalTopology Enterprise AI edges & layout. */
(function () {
  'use strict';
  if (window.GlobalTopology) {
    Object.assign(window.GlobalTopology, {
  _buildAiTopologyEdges() {
    // ── EDGES: Complete Data Flow (167 connections) ───────────────────────

    // L0 → L1: Users access portal
    this.edges.push({ source: 'L0_User',     target: 'L1_UI' });
    this.edges.push({ source: 'L0_User',     target: 'L1_HITL' });
    this.edges.push({ source: 'L0_User',     target: 'L1_Dash' });
    this.edges.push({ source: 'L0_Ext',      target: 'L2_REST' });

    // L1 → L2: All UI panels route through API Gateway
    this.edges.push({ source: 'L1_UI',     target: 'L2_REST' });
    this.edges.push({ source: 'L1_UI',     target: 'L2_WS' });
    this.edges.push({ source: 'L1_Dash',   target: 'L2_WS' });
    this.edges.push({ source: 'L1_HITL',   target: 'L2_REST' });
    this.edges.push({ source: 'L1_Telem',  target: 'L2_WS' });
    this.edges.push({ source: 'L1_AICog',  target: 'L2_REST' });
    this.edges.push({ source: 'L1_RAG_UI', target: 'L2_REST' });
    this.edges.push({ source: 'L1_GovUI',  target: 'L2_REST' });

    // L2 → L3: Gateway to Go Core
    this.edges.push({ source: 'L2_REST', target: 'L3_GoCore' });
    this.edges.push({ source: 'L2_WS',   target: 'L3_GoCore' });

    // L3: Go Core internal routing
    this.edges.push({ source: 'L3_GoCore', target: 'L3_Relay' });
    this.edges.push({ source: 'L3_GoCore', target: 'L3_Launch' });

    // L3 → L4: Go Core triggers AI engines
    this.edges.push({ source: 'L3_GoCore', target: 'L4_PAI' });
    this.edges.push({ source: 'L3_GoCore', target: 'L4_Observer' });
    this.edges.push({ source: 'L3_GoCore', target: 'L4_Backpressure' });

    // L3 → L5: Go Core direct storage
    this.edges.push({ source: 'L3_GoCore', target: 'L5_NATS' });
    this.edges.push({ source: 'L3_GoCore', target: 'L5_Netdata' });
    this.edges.push({ source: 'L3_GoCore', target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L3_GoCore', target: 'L5_SQL_Cog' });

    // L3 → L0: Alerts
    this.edges.push({ source: 'L3_GoCore', target: 'L0_Telegram' });

    // L4 AI Supervisor routing
    this.edges.push({ source: 'L4_PAI', target: 'L4_Router' });
    this.edges.push({ source: 'L4_PAI', target: 'L4_GOV' });
    this.edges.push({ source: 'L4_PAI', target: 'L4_Observer' });
    this.edges.push({ source: 'L4_PAI', target: 'L4_Backpressure' });
    this.edges.push({ source: 'L4_PAI', target: 'L5_SQL_Inc' });

    // L4 LLM Router
    this.edges.push({ source: 'L4_Router', target: 'L4_LLMs' });
    this.edges.push({ source: 'L4_Router', target: 'L4_ModelEvaluator' });
    this.edges.push({ source: 'L4_Router', target: 'L4_DPOSynthesizer' });
    this.edges.push({ source: 'L4_ModelEvaluator', target: 'L4_LLMs' });

    // L4 Probabilistic AI: Observer → DBN → ClosedLoop → DAG
    this.edges.push({ source: 'L4_Observer',       target: 'L4_DBNEngine' });
    this.edges.push({ source: 'L4_Observer',       target: 'L4_DAG' });
    this.edges.push({ source: 'L4_DBNEngine',      target: 'L4_ClosedLoop' });
    this.edges.push({ source: 'L4_ClosedLoop',     target: 'L4_DecisionNetwork' });
    this.edges.push({ source: 'L4_ClosedLoop',     target: 'L4_DAG' });
    this.edges.push({ source: 'L4_DecisionNetwork',target: 'L4_Planner' });
    this.edges.push({ source: 'L4_DBNEngine',      target: 'L5_SQL_Inc' });

    // L4 RAG & Grounding chain
    this.edges.push({ source: 'L4_DAG',              target: 'L4_RAG' });
    this.edges.push({ source: 'L4_RAG',              target: 'L4_SOPRegistry' });
    this.edges.push({ source: 'L4_SOPRegistry',      target: 'L4_GroundingVerifier' });
    this.edges.push({ source: 'L4_GroundingVerifier',target: 'L4_Planner' });
    this.edges.push({ source: 'L4_RAG',              target: 'L4_Router' });
    this.edges.push({ source: 'L4_RAG',              target: 'L5_VectorDB' });
    this.edges.push({ source: 'L4_RAG',              target: 'L5_SQL_RAG' });

    // L4 Sandbox & Precision Learning Pipeline Flow
    this.edges.push({ source: 'L4_DPOSynthesizer',   target: 'L4_SOPClarity' });
    this.edges.push({ source: 'L4_SOPClarity',        target: 'L4_SandboxPromoter' });
    this.edges.push({ source: 'L4_SandboxPromoter',   target: 'L5_SQL_RAG' });
    this.edges.push({ source: 'L4_SandboxPromoter',   target: 'L4_GOV' });
    this.edges.push({ source: 'L4_PrecisionAnalyzer', target: 'L4_DAG' });
    this.edges.push({ source: 'L4_PrecisionAnalyzer', target: 'L4_Planner' });
    this.edges.push({ source: 'L4_PrecisionAnalyzer', target: 'L1_AICog' });

    // Data Flow Connections for 12 Additional Backend Nodes:
    this.edges.push({ source: 'L4_DAG',              target: 'L4_DAG_Refresher' });
    this.edges.push({ source: 'L4_DAG_Refresher',    target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_Executor',          target: 'L4_DLQ_Processor' });
    this.edges.push({ source: 'L4_DLQ_Processor',    target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_Planner',          target: 'L4_DigitalTwin' });
    this.edges.push({ source: 'L4_DigitalTwin',      target: 'L4_Verifier' });
    this.edges.push({ source: 'L4_Observer',          target: 'L4_ForecastEngine' });
    this.edges.push({ source: 'L4_ForecastEngine',   target: 'L4_ProactiveRemediator' });
    this.edges.push({ source: 'L4_ProactiveRemediator',target: 'L4_GOV' });
    this.edges.push({ source: 'L4_PAI',              target: 'L4_CircuitBreaker' });
    this.edges.push({ source: 'L4_CircuitBreaker',   target: 'L5_NATS' });
    this.edges.push({ source: 'L4_KafkaConsumer',    target: 'L3_GoCore' });
    this.edges.push({ source: 'L4_KafkaConsumer',    target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_RAG',              target: 'L4_KnowledgeGraph' });
    this.edges.push({ source: 'L4_KnowledgeGraph',   target: 'L5_SQL_RAG' });
    this.edges.push({ source: 'L3_SNMPCollector',    target: 'L3_GoCore' });
    this.edges.push({ source: 'L3_SNMPCollector',    target: 'L5_Netdata' });
    this.edges.push({ source: 'L3_SyslogReceiver',   target: 'L3_GoCore' });
    this.edges.push({ source: 'L3_SyslogReceiver',   target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_AIHealth',         target: 'L4_PAI' });
    this.edges.push({ source: 'L4_AIHealth',         target: 'L1_Dash' });
    this.edges.push({ source: 'L6_N8N',              target: 'L4_N8NWebhook' });
    this.edges.push({ source: 'L4_N8NWebhook',       target: 'L3_GoCore' });

    // L4 Planning & Consensus
    this.edges.push({ source: 'L4_GOV',          target: 'L4_Planner' });
    this.edges.push({ source: 'L4_GOV',          target: 'L4_EscalationChain' });
    this.edges.push({ source: 'L4_Planner',      target: 'L4_CriticAuditor' });
    this.edges.push({ source: 'L4_Planner',      target: 'L4_ExecSummary' });
    this.edges.push({ source: 'L4_Planner',      target: 'L4_CausalCards' });
    this.edges.push({ source: 'L4_Planner',      target: 'L5_SQL_SO' });
    this.edges.push({ source: 'L4_CriticAuditor',target: 'L4_Executor' });
    this.edges.push({ source: 'L4_CriticAuditor',target: 'L1_HITL' });

    // L4 Execution → Verification → RLHF feedback
    this.edges.push({ source: 'L4_Executor',          target: 'L4_Verifier' });
    this.edges.push({ source: 'L4_Executor',          target: 'L5_NATS' });
    this.edges.push({ source: 'L4_Executor',          target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_Verifier',          target: 'L4_FeedbackCollector' });
    this.edges.push({ source: 'L4_Verifier',          target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L4_FeedbackCollector', target: 'L4_DBNEngine' });
    this.edges.push({ source: 'L4_FeedbackCollector', target: 'L4_DPOSynthesizer' });
    this.edges.push({ source: 'L4_FeedbackCollector', target: 'L0_Telegram' });

    // L4 Memory & Knowledge auto-build
    this.edges.push({ source: 'L4_DAG',              target: 'L4_MemoryGraph' });
    this.edges.push({ source: 'L4_MemoryGraph',      target: 'L5_SQL_Cog' });
    this.edges.push({ source: 'L4_MemoryGraph',      target: 'L4_RAG' });
    this.edges.push({ source: 'L4_LLMs',             target: 'L4_KnowledgeAutoBuilder' });
    this.edges.push({ source: 'L4_KnowledgeAutoBuilder', target: 'L5_VectorDB' });

    // L4 DPO & Fine-tuning loop
    this.edges.push({ source: 'L4_DPOSynthesizer', target: 'L5_DPOStore' });
    this.edges.push({ source: 'L4_DPOSynthesizer', target: 'L4_LLMs' });

    // L4 Offline fallback & archiving
    this.edges.push({ source: 'L4_LocalRules', target: 'L4_Planner' });
    this.edges.push({ source: 'L4_ArchiveFTS', target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L5_SQL_Inc',    target: 'L4_ArchiveFTS' });

    // L4 Escalation → external channels
    this.edges.push({ source: 'L4_EscalationChain', target: 'L8_SMTP' });
    this.edges.push({ source: 'L4_EscalationChain', target: 'L0_Telegram' });

    // L4 Chaos Injection
    this.edges.push({ source: 'L4_Chaos', target: 'L5_NATS' });
    this.edges.push({ source: 'L4_Chaos', target: 'L4_Verifier' });

    // ExecSummary & CausalCards → back to UI
    this.edges.push({ source: 'L4_ExecSummary',  target: 'L1_AICog' });
    this.edges.push({ source: 'L4_CausalCards',  target: 'L1_AICog' });

    // L5 Storage cross-links
    this.edges.push({ source: 'L5_VectorDB',  target: 'L5_SQL_RAG' });
    this.edges.push({ source: 'L5_Netdata',   target: 'L3_GoCore' });

    // L6 Infrastructure orchestration
    this.edges.push({ source: 'L6_Docker',    target: 'L5_NATS' });
    this.edges.push({ source: 'L6_Docker',    target: 'L3_GoCore' });
    this.edges.push({ source: 'L6_N8N',       target: 'L3_GoCore' });
    this.edges.push({ source: 'L6_N8N',       target: 'L5_NATS' });
    this.edges.push({ source: 'L6_EMTrainer', target: 'L4_DBNEngine' });
    this.edges.push({ source: 'L6_EMTrainer', target: 'L4_ModelEvaluator' });
    this.edges.push({ source: 'L6_SCA',       target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L6_CasaOS',    target: 'L5_SQL_Inc' });
    this.edges.push({ source: 'L6_CasaOS',    target: 'L5_SQL_RAG' });

    // L8 Enterprise Integrations
    this.edges.push({ source: 'L8_LDAP',   target: 'L2_REST' });
    this.edges.push({ source: 'L8_Kafka',  target: 'L5_NATS' });
    this.edges.push({ source: 'L8_Syslog', target: 'L3_GoCore' });

    // L9 Executive Analytics Connections
    this.edges.push({ source: 'L1_UI',        target: 'L9_Overview' });
    this.edges.push({ source: 'L2_WS',        target: 'L9_FleetMon' });
    this.edges.push({ source: 'L4_DAG',       target: 'L9_IncidentRCA' });
    this.edges.push({ source: 'L4_GOV',       target: 'L9_GovSafeguard' });
    this.edges.push({ source: 'L4_RAG',       target: 'L9_AICognition' });
    this.edges.push({ source: 'L3_GoCore',    target: 'L9_LogStream' });
    this.edges.push({ source: 'L0_Telegram',  target: 'L9_NocRelay' });

  },

  buildEnterpriseAiTopology(devicesOverride, preserveCamera = false) {
    this.nodes = [];
    this.edges = [];

    const svc = (window.Services && window.Services.Data) || window.DataService;
    const rawDevices = (devicesOverride && devicesOverride.length > 0)
      ? devicesOverride
      : (svc && svc._devices ? svc._devices : []);

    const comps = (svc && svc._health && (svc._health.components || svc._health.checks)) || {};
    const compStatus = (key) => {
      const c = comps[key] || {};
      if (!c.status) return 'ONLINE';
      return c.status === 'OK' ? 'ONLINE' : 'OFFLINE';
    };
    const pgSt = compStatus('PostgreSQL');
    const ragSt = compStatus('RAG Engine');
    const aiSt = compStatus('AI API');
    const ingSt = compStatus('Ingestion');
    const dashSt = compStatus('Dashboard');

    this._buildAiTopologyNodes({ pgSt, ragSt, aiSt, ingSt, dashSt }, rawDevices);
    this._buildAiTopologyEdges();
    // ── Layout: Multi-Row Compact Wrapping per Layer ──────────────────────
    let levelGroups = {};
    this.nodes.forEach(n => {
      levelGroups[n.level] = levelGroups[n.level] || [];
      levelGroups[n.level].push(n);
    });

    const maxPerRow = 11;
    const subRowGap = 105;
    const levelGap = 125;
    let currentY = 0;

    Object.keys(levelGroups).sort((a, b) => Number(a) - Number(b)).forEach(lvl => {
      const l = parseInt(lvl, 10);
      const nodesInLevel = levelGroups[l];
      const count = nodesInLevel.length;
      if (count === 0) return;

      const numRows = Math.ceil(count / maxPerRow);
      for (let r = 0; r < numRows; r++) {
        const slice = nodesInLevel.slice(r * maxPerRow, (r + 1) * maxPerRow);
        const rowCount = slice.length;
        const xSpacing = rowCount > 6 ? 165 : 210;
        const totalWidth = (rowCount - 1) * xSpacing;
        const startX = -(totalWidth / 2);
        const rowY = currentY + (r * subRowGap);

        slice.forEach((n, idx) => {
          n.x = startX + (idx * xSpacing);
          n.y = rowY;
        });
      }
      currentY += ((numRows - 1) * subRowGap) + levelGap;
    });

    this._render();
    this._updateDOM();
    if (!preserveCamera) {
      this._fitToViewport();
    }
  }
    });
  }
})();
