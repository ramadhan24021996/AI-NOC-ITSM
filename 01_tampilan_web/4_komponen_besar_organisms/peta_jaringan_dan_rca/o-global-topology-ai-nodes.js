/* o-global-topology-ai-nodes.js — Organism: GlobalTopology Enterprise AI layer nodes. */
(function () {
  'use strict';
  if (window.GlobalTopology) {
    Object.assign(window.GlobalTopology, {
  _buildAiTopologyNodes(st, rawDevices) {
    const { pgSt, ragSt, aiSt, ingSt, dashSt } = st;
    // ── Layer 0: Client & Gateway ─────────────────────────────────────────
    this.nodes.push({ id: 'L0_User',     label: 'System Admin / NOC\n(User Layer)',         type: 'gateway', status: 'ONLINE', level: 0, navTarget: 'rbac' });
    this.nodes.push({ id: 'L0_Ext',      label: 'Chrome Extension\nOSI Assistant',          type: 'gateway', status: 'ONLINE', level: 0, navTarget: 'activity' });
    this.nodes.push({ id: 'L0_Telegram', label: 'Telegram Bot Gateway\n(P1 Alert Channel)', type: 'gateway', status: 'ONLINE', level: 0, navTarget: 'chat' });

    // ── Layer 1: Web Presentation ─────────────────────────────────────────
    this.nodes.push({ id: 'L1_UI',     label: 'Portal Web UI\n(Dark Glassmorphism)',    type: 'pc', status: dashSt, level: 1, navTarget: 'overview' });
    this.nodes.push({ id: 'L1_Dash',   label: 'Dashboard Utama\n(60 FPS Canvas)',       type: 'pc', status: dashSt, level: 1, navTarget: 'overview' });
    this.nodes.push({ id: 'L1_HITL',   label: 'HITL Approval Queue\n& Incident Triage', type: 'pc', status: dashSt, level: 1, navTarget: 'approval_queue' });
    this.nodes.push({ id: 'L1_Telem',  label: 'Telemetry Feed\n(Live Metrics)',          type: 'pc', status: dashSt, level: 1, navTarget: 'monitoring' });
    this.nodes.push({ id: 'L1_AICog',  label: 'AI Ops Cognition UI\n(RAG & Chat)',      type: 'pc', status: dashSt, level: 1, navTarget: 'ai' });
    this.nodes.push({ id: 'L1_RAG_UI', label: 'Knowledge Base\nRAG Search UI',           type: 'pc', status: dashSt, level: 1, navTarget: 'knowledge_center' });
    this.nodes.push({ id: 'L1_GovUI',  label: 'Model Config &\nGovernance UI',           type: 'pc', status: dashSt, level: 1, navTarget: 'gov' });

    // ── Layer 2: API Gateway ──────────────────────────────────────────────
    this.nodes.push({ id: 'L2_REST', label: 'HTTP REST API\nGateway (:8080)',       type: 'gateway', status: dashSt, level: 2, navTarget: 'server' });
    this.nodes.push({ id: 'L2_WS',   label: 'WebSocket Stream\n(60 FPS Downsample)', type: 'gateway', status: dashSt, level: 2, navTarget: 'logs' });

    // ── Layer 3: Go Core Backend ──────────────────────────────────────────
    this.nodes.push({ id: 'L3_GoCore', label: 'Go Server Core\n(Gin Framework)',        type: 'gateway', status: dashSt, level: 3, navTarget: 'runtime_monitor' });
    this.nodes.push({ id: 'L3_Relay',  label: 'Secure Encrypted Relay\n(Remote Control)', type: 'gateway', status: 'ONLINE', level: 3, navTarget: 'fleet' });
    this.nodes.push({ id: 'L3_Launch', label: 'Launcher Service\nManager',               type: 'gateway', status: 'ONLINE', level: 3, navTarget: 'models' });

    // ── Layer 4: Python AI Core Engines (Neural AI Microchip Icons) ──────
    this.nodes.push({ id: 'L4_PAI',              label: 'Python AI Supervisor\nCognition Engine',      type: 'ai_engine', status: aiSt,  level: 4, navTarget: 'ai' });
    this.nodes.push({ id: 'L4_Router',            label: 'Multi-LLM Router\n(Intent & Failover)',       type: 'ai_engine', status: aiSt,  level: 4, navTarget: 'models' });
    this.nodes.push({ id: 'L4_GOV',              label: 'Policy Engine\nHITL Safeguard',               type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'gov' });
    this.nodes.push({ id: 'L4_Observer',          label: 'Active Observer 24/7\n(Curiosity Engine)',    type: 'ai_engine', status: ingSt, level: 4, navTarget: 'agent_health' });
    this.nodes.push({ id: 'L4_RAG',              label: 'RAG 2.0 Vector Search\n& Reranker (<120ms)', type: 'ai_engine', status: ragSt, level: 4, navTarget: 'knowledge_center' });
    this.nodes.push({ id: 'L4_DAG',              label: 'Causal DAG Engine\n(Root Cause RCA)',         type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'unified_dag' });
    this.nodes.push({ id: 'L4_DBNEngine',         label: 'Dynamic Bayesian\nNetwork (DBN)',             type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'rca' });
    this.nodes.push({ id: 'L4_DecisionNetwork',   label: 'Decision Network\n(MEU / Utility)',           type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'ai_decision_logs' });
    this.nodes.push({ id: 'L4_ClosedLoop',        label: 'Closed-Loop\nDecision Orchestrator',          type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'pending_verification' });
    this.nodes.push({ id: 'L4_Planner',           label: 'AI Planning Engine\n(Plan A/B/C)',            type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'playbooks' });
    this.nodes.push({ id: 'L4_CriticAuditor',     label: 'Multi-Agent Consensus\n& Critic Auditor',    type: 'ai_engine', status: aiSt,  level: 4, navTarget: 'evidence' });
    this.nodes.push({ id: 'L4_Executor',          label: 'AI Execution Engine\n(Remediation)',          type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'exec_timeline' });
    this.nodes.push({ id: 'L4_Verifier',          label: 'Execution Verifier\n(Pre & Post Gate)',       type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'pending_verification' });
    this.nodes.push({ id: 'L4_FeedbackCollector', label: 'Feedback Collector\n(RLHF Loop)',             type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'training' });
    this.nodes.push({ id: 'L4_SOPRegistry',       label: 'SOP Registry\n(Zero-Hallucination)',          type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'sop' });
    this.nodes.push({ id: 'L4_GroundingVerifier', label: 'Dual-Stage Grounding\nVerifier (RAG 2.0)',   type: 'ai_engine', status: ragSt, level: 4, navTarget: 'evidence' });
    this.nodes.push({ id: 'L4_ExecSummary',       label: 'Executive Summary\nGenerator (ID Awam)',     type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'smart_stream' });
    this.nodes.push({ id: 'L4_CausalCards',       label: 'Causal Cards\nPlan A/B/C Visual',            type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'rca' });
    this.nodes.push({ id: 'L4_LLMs',              label: 'Cloud LLMs\nDeepSeek/Gemini/Groq',           type: 'ai_engine', status: aiSt,  level: 4, navTarget: 'models' });
    this.nodes.push({ id: 'L4_MemoryGraph',       label: 'AI Memory Graph\n(Causal Sequence)',         type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'kgraph' });
    this.nodes.push({ id: 'L4_KnowledgeAutoBuilder', label: 'Knowledge Auto-Builder\n(Closed-Loop RAG)', type: 'ai_engine', status: ragSt, level: 4, navTarget: 'learning_gate_logs' });
    this.nodes.push({ id: 'L4_ModelEvaluator',    label: 'Model Evaluation\nScorecard (5 Matrix)',     type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'gov' });
    this.nodes.push({ id: 'L4_DPOSynthesizer',    label: 'DPO Dataset Synthesizer\n(Auto-LoRA Pipeline)', type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'training' });
    this.nodes.push({ id: 'L4_EscalationChain',   label: '3-Level Human\nEscalation Chain',            type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'approval_queue' });
    this.nodes.push({ id: 'L4_Backpressure',      label: 'Anti-Surge\nBackpressure Control',           type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'runtime_monitor' });
    this.nodes.push({ id: 'L4_LocalRules',        label: 'Offline Random Forest\nFallback Engine',     type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'ai' });
    this.nodes.push({ id: 'L4_ArchiveFTS',        label: 'Cold Data FTS\nArchive Engine',              type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'storage' });
    this.nodes.push({ id: 'L4_Chaos',             label: 'Autonomous Chaos\nInjection Worker',         type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'gov' });
    this.nodes.push({ id: 'L4_SandboxPromoter',   label: 'AI Learning Sandbox\nPromotion Engine',       type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'learning_gate_policy' });
    this.nodes.push({ id: 'L4_SOPClarity',        label: 'SOP Clarity Synthesizer\n(Enterprise 5-Section)', type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'sop' });
    this.nodes.push({ id: 'L4_PrecisionAnalyzer', label: 'Precision Remediation &\n4-Factor RCA Analyzer', type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'rca' });

    // ── 12 Additional Backend Nodes (Verified Active Engines) ──────────────────
    this.nodes.push({ id: 'L4_DAG_Refresher',     label: 'Dynamic Causal Graph\nRefresher Service',       type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'kgraph' });
    this.nodes.push({ id: 'L4_DLQ_Processor',     label: 'Dead Letter Queue\nHybrid Processor',           type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'failed_actions' });
    this.nodes.push({ id: 'L4_DigitalTwin',       label: 'Digital Twin\nInfrastructure Simulator',        type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'learning_gate_policy' });
    this.nodes.push({ id: 'L4_ForecastEngine',    label: 'Telemetry Metric\nForecasting Engine',           type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'overview' });
    this.nodes.push({ id: 'L4_CircuitBreaker',    label: 'AI Resilience\nCircuit Breaker',                type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'security_policies' });
    this.nodes.push({ id: 'L4_ProactiveRemediator',label:'Proactive Self-Healing\nRemediator',             type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'recovery_mode_config' });
    this.nodes.push({ id: 'L4_KafkaConsumer',     label: 'Kafka Enterprise\nStream Consumer',             type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'nats_subjects' });
    this.nodes.push({ id: 'L4_KnowledgeGraph',    label: 'Knowledge Graph &\nEntity Linker',              type: 'ai_engine', status: ragSt,  level: 4, navTarget: 'kgraph' });
    this.nodes.push({ id: 'L3_SNMPCollector',     label: 'SNMP Network\nDiscovery Collector',             type: 'gateway',   status: ingSt,  level: 3, navTarget: 'evidence' });
    this.nodes.push({ id: 'L3_SyslogReceiver',    label: 'Enterprise Syslog\nAggregator (:514)',          type: 'gateway',   status: ingSt,  level: 3, navTarget: 'logs' });
    this.nodes.push({ id: 'L4_AIHealth',          label: 'AI Subsystem Health\n& Watchdog Daemon',         type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'agent_health' });
    this.nodes.push({ id: 'L4_N8NWebhook',        label: 'n8n Automation\nWebhook Listener',              type: 'ai_engine', status: 'ONLINE', level: 4, navTarget: 'playbooks' });

    // ── Layer 5: Broker, Persistence & Monitoring ─────────────────────────
    this.nodes.push({ id: 'L5_NATS',        label: 'NATS JetStream HA\n(2-Node Active-Active)',  type: 'gateway',  status: 'ONLINE', level: 5, navTarget: 'nats_subjects' });
    this.nodes.push({ id: 'L5_Netdata',     label: 'Netdata Master Collector\n(:19999 High-Freq)', type: 'gateway',  status: ingSt,  level: 5, navTarget: 'monitoring' });
    this.nodes.push({ id: 'L5_SQL_Inc',     label: 'PostgreSQL\nincident_analysis DB',            type: 'database', status: pgSt,   level: 5, navTarget: 'storage' });
    this.nodes.push({ id: 'L5_SQL_SO',      label: 'sprint_o.db\n(State Machine DB)',              type: 'database', status: pgSt,   level: 5, navTarget: 'storage' });
    this.nodes.push({ id: 'L5_SQL_RAG',     label: 'pgvector RAG Store\n(PostgreSQL :5432)',       type: 'database', status: pgSt,   level: 5, navTarget: 'storage' });
    this.nodes.push({ id: 'L5_SQL_Cog',     label: 'cognitive_memory.db\n(SQLite WAL)',            type: 'database', status: 'ONLINE', level: 5, navTarget: 'storage' });
    this.nodes.push({ id: 'L5_VectorDB',    label: 'Vector Store DB\n(pgvector RAG Store)',        type: 'database', status: ragSt,  level: 5, navTarget: 'knowledge_center' });
    this.nodes.push({ id: 'L5_DPOStore',    label: 'DPO Dataset Store\n(dpo_datasets/ JSONL)',     type: 'database', status: 'ONLINE', level: 5, navTarget: 'training' });
    this.nodes.push({ id: 'L5_FTP',         label: 'FTP / Local Artifact\nShare Server',           type: 'database', status: 'ONLINE', level: 5, navTarget: 'storage' });
    this.nodes.push({ id: 'L5_OfflineCache',label: 'Agent Offline Cache\n(Local Policy Store)',    type: 'database', status: 'ONLINE', level: 5, navTarget: 'fleet_config' });

    // ── Layer 6: Infrastructure & Orchestration ───────────────────────────
    this.nodes.push({ id: 'L6_Docker',    label: 'Docker Microservices\nEngine (Runtime)',       type: 'gateway', status: 'ONLINE', level: 6, navTarget: 'runtime_monitor' });
    this.nodes.push({ id: 'L6_N8N',       label: 'n8n Workflow\nAutomation Engine',              type: 'gateway', status: 'ONLINE', level: 6, navTarget: 'playbooks' });
    this.nodes.push({ id: 'L6_CasaOS',    label: 'pgAdmin / CasaOS\nDB Management (:5050)',      type: 'gateway', status: pgSt,   level: 6, navTarget: 'storage' });
    this.nodes.push({ id: 'L6_EMTrainer', label: 'MLOps Replay\nGatekeeper (EM Trainer)',        type: 'ai_engine', status: 'ONLINE', level: 6, navTarget: 'training' });
    this.nodes.push({ id: 'L6_SCA',       label: 'SCA Security &\nSBOM Scanner',                 type: 'ai_engine', status: 'ONLINE', level: 6, navTarget: 'security_policies' });

    // ── Layer 7: Endpoint Agents (Distributed Real Devices) ──────────────
    const firstAgentEdges = [];
    if (rawDevices && rawDevices.length > 0) {
      rawDevices.forEach((d, idx) => {
        const devName = d.name || d.pc_name || `Agent-Device-${idx+1}`;
        const labelName = devName.length > 22 ? devName.substring(0, 20) + '..' : devName;

        let devIp = d.ip || '';
        if (!devIp && d.hardware_info) {
          try {
            const hw = typeof d.hardware_info === 'string' ? JSON.parse(d.hardware_info) : d.hardware_info;
            devIp = hw.ip || hw.networkAdvanced?.ip || '';
          } catch(e) {}
        }
        if (!devIp) devIp = d.site_gateway || '—';

        const status = (d.status === 'ONLINE' || d.online) ? 'ONLINE' : (d.status || 'OFFLINE');
        const isPrn = devName.toLowerCase().includes('print') || devName.toLowerCase().includes('prn') || (d.metadata && d.metadata.type === 'printer');
        const agentNodeId = devName;

        this.nodes.push({
          id: agentNodeId,
          label: `${labelName}\n(${devIp})`,
          type: isPrn ? 'printer' : 'pc',
          status: status,
          level: 7,
          isDevice: true
        });

        this.edges.push({ source: agentNodeId, target: 'L2_REST' });
        this.edges.push({ source: agentNodeId, target: 'L7_Idempotency' });
        this.edges.push({ source: 'L3_Relay', target: agentNodeId });
        this.edges.push({ source: 'L5_NATS', target: agentNodeId });
        firstAgentEdges.push(agentNodeId);
      });
    } else {
      this.nodes.push({ id: 'L7_WinAgent',   label: 'Windows Agent Service\n(Go - v2.1.1)',    type: 'pc', status: 'ONLINE', level: 7 });
      this.nodes.push({ id: 'L7_LinuxAgent', label: 'Linux Agent Service\n(Go DEB Package)',  type: 'pc', status: 'ONLINE', level: 7 });
      this.edges.push({ source: 'L7_WinAgent', target: 'L2_REST' });
      this.edges.push({ source: 'L7_LinuxAgent', target: 'L2_REST' });
      this.edges.push({ source: 'L5_NATS', target: 'L7_WinAgent' });
      this.edges.push({ source: 'L5_NATS', target: 'L7_LinuxAgent' });
      firstAgentEdges.push('L7_WinAgent', 'L7_LinuxAgent');
    }
    this.nodes.push({ id: 'L7_Idempotency', label: 'Agent Idempotency\nKey Guard',            type: 'pc', status: 'ONLINE', level: 7 });

    // ── Layer 8: Enterprise Integrations ─────────────────────────────────
    this.nodes.push({ id: 'L8_LDAP',   label: 'LDAP / Active Directory\n(Auth Provider)',     type: 'gateway', status: 'ONLINE',  level: 8 });
    this.nodes.push({ id: 'L8_Kafka',  label: 'Apache Kafka\nEnterprise Event Bus',           type: 'gateway', status: 'ONLINE',  level: 8 });
    this.nodes.push({ id: 'L8_DNS',    label: 'Enterprise DNS\nDHCP Server',                  type: 'gateway', status: 'ONLINE',  level: 8 });
    this.nodes.push({ id: 'L8_K8S',    label: 'Kubernetes\nMulti-Site Cluster',               type: 'gateway', status: 'ONLINE',  level: 8 });
    this.nodes.push({ id: 'L8_SMTP',   label: 'Email Gateway\n(P0 Alert Mailer)',              type: 'gateway', status: 'ONLINE',  level: 8 });
    this.nodes.push({ id: 'L8_Syslog', label: 'Syslog RFC-5424\nLog Receiver',                type: 'gateway', status: 'ONLINE',  level: 8 });

    // Connect DNS to first agent node
    if (firstAgentEdges.length > 0) {
      this.edges.push({ source: 'L8_DNS', target: firstAgentEdges[0] });
    }

    // ── Layer 9: Executive Analytics & Operational Portals ─────────────────
    this.nodes.push({ id: 'L9_Overview',     label: 'Executive Overview\n& KPI Analytics',       type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_FleetMon',     label: 'Fleet & Real-Time\nDiagnostics Hub',        type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_IncidentRCA',  label: 'Incident Triage &\nCausal RCA Portal',       type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_GovSafeguard', label: 'HITL Approval &\nGovernance Safeguards',    type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_AICognition',  label: 'AI Cognition &\nRAG Knowledge Hub',        type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_LogStream',    label: 'Smart Stream &\nLog Inspection Center',     type: 'pc', status: 'ONLINE', level: 9 });
    this.nodes.push({ id: 'L9_NocRelay',     label: 'NOC Operator Chat\n& Telegram Relay',       type: 'pc', status: 'ONLINE', level: 9 });

  }
    });
  }
})();
