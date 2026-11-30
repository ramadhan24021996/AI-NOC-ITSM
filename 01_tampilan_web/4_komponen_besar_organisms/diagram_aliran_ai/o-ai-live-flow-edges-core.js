/* organisms/o-ai-live-flow-edges-core.js — Core Layer Edges */
Object.assign(window.AiLiveFlow, {
  _buildCoreFlowEdges() {
    return [
      // Obsidian Vault & n8n Modular Workflows (v4.1 & v4.2) Connections
      { source: 'L6_N8N_v4_1', target: 'L4_ObsidianSyncDaemon' },
      { source: 'L4_ObsidianSyncDaemon', target: 'L4_ObsidianVault' },
      { source: 'L4_ObsidianVault', target: 'L4_SOPRegistry' },
      { source: 'L4_Reflector', target: 'L4_PostMortemExporter' },
      { source: 'L4_PostMortemExporter', target: 'L6_N8N_v4_2' },
      { source: 'L6_N8N_v4_2', target: 'L0_Telegram' },
      { source: 'L6_N8N_v4_2', target: 'L8_Kafka' },
      // Layer 0 to Layer 1 & 2
      { source: 'L0_User', target: 'L1_UI' },
      { source: 'L0_Ext', target: 'L2_REST' },
      { source: 'L0_Telegram', target: 'L2_REST' },

      // Layer 1 to Layer 2 (via Nginx Ingress)
      { source: 'L0_User', target: 'L4_JarvisVoice' },
      { source: 'L4_JarvisVoice', target: 'L2_WS' },
      { source: 'L1_UI', target: 'L2_Nginx' },
      { source: 'L1_Dash', target: 'L2_Nginx' },
      { source: 'L2_Nginx', target: 'L2_REST' },
      { source: 'L2_Nginx', target: 'L2_WS' },
      { source: 'L1_HITL', target: 'L2_REST' },
      { source: 'L1_Telem', target: 'L2_WS' },
      { source: 'L1_AICog', target: 'L2_REST' },
      { source: 'L1_KBRag', target: 'L2_REST' },
      { source: 'L1_GovUI', target: 'L2_REST' },

      // Layer 2 to Layer 3 & Scheduler/Ingestion
      { source: 'L2_REST', target: 'L3_GoCore' },
      { source: 'L2_WS', target: 'L3_GoCore' },
      { source: 'L7_WinAgent', target: 'L3_Ingestion' },
      { source: 'L7_LinuxAgent', target: 'L3_Ingestion' },
      { source: 'L3_Ingestion', target: 'L5_NATS' },
      { source: 'L3_Ingestion', target: 'L5_SQL_Inc' },
      { source: 'L3_Scheduler', target: 'L4_PAI' },

      // Layer 3 to Layer 4 & Layer 5
      { source: 'L3_GoCore', target: 'L3_Launch' },
      { source: 'L3_GoCore', target: 'L3_Relay' },
      { source: 'L3_GoCore', target: 'L4_PAI' },
      { source: 'L3_GoCore', target: 'L5_NATS' },
      { source: 'L3_GoCore', target: 'L5_Redis' },
      { source: 'L3_GoCore', target: 'L5_SQL_Inc' },
      { source: 'L3_GoCore', target: 'L5_SQL_SO' },
      { source: 'L4_DistributedLock', target: 'L5_Redis' },

      // Layer 4 Internal & Persistence Connections
      { source: 'L4_PAI', target: 'L4_Router' },
      { source: 'L4_PAI', target: 'L4_RAG' },
      { source: 'L4_PAI', target: 'L4_DAG' },
      { source: 'L4_PAI', target: 'L4_GOV' },
      { source: 'L4_PAI', target: 'L4_Observer' },
      { source: 'L4_PAI', target: 'L4_Chaos' },
      { source: 'L4_RAG', target: 'L5_SQL_RAG' },
      { source: 'L4_PAI', target: 'L5_SQL_Cog' },

      // Layer 5 Broker to Agents (bidirectional: NATS pushes cmd, agents push telemetry back)
      { source: 'L5_NATS', target: 'L7_WinAgent' },
      { source: 'L5_NATS', target: 'L7_LinuxAgent' },
      { source: 'L7_WinAgent', target: 'L5_NATS' },
      { source: 'L7_LinuxAgent', target: 'L5_NATS' },

      // Layer 3 GoCore to FTP Artifact Storage
      { source: 'L3_GoCore', target: 'L5_FTP' },

      // Layer 1 UI distributes to all sub-panels (per blueprint: WP --> sub-menus)
      { source: 'L1_UI', target: 'L1_Dash' },
      { source: 'L1_UI', target: 'L1_HITL' },
      { source: 'L1_UI', target: 'L1_Telem' },
      { source: 'L1_UI', target: 'L1_AICog' },
      { source: 'L1_UI', target: 'L1_KBRag' },
      { source: 'L1_UI', target: 'L1_GovUI' },

      // Layer 6 Docker to Broker & Infra (Netdata & pgAdmin/DBeaver DB Mgmt)
      { source: 'L6_Docker', target: 'L5_NATS' },
      { source: 'L6_Docker', target: 'L6_N8N' },
      { source: 'L6_Docker', target: 'L6_CasaOS' },
      { source: 'L6_Docker', target: 'L6_Netdata' },
      { source: 'L6_Netdata', target: 'L5_NATS' },
      { source: 'L6_Netdata', target: 'L1_Telem' },
      { source: 'L7_WinAgent', target: 'L6_Netdata' },
      { source: 'L7_LinuxAgent', target: 'L6_Netdata' },
      { source: 'L3_GoCore', target: 'L6_CasaOS' },
      { source: 'L6_CasaOS', target: 'L5_SQL_Inc' },
      { source: 'L6_CasaOS', target: 'L5_SQL_RAG' },
      { source: 'L3_GoCore', target: 'L5_SQL_Inc' },
      { source: 'L4_RAG', target: 'L5_SQL_RAG' },
      { source: 'L4_PAI', target: 'L5_SQL_Inc' },

      // Layer 3 to Layer 8 External Enterprise Integration
      { source: 'L3_GoCore', target: 'L8_LDAP' },
      { source: 'L3_GoCore', target: 'L8_Kafka' },
      { source: 'L3_GoCore', target: 'L8_DNS' },
      { source: 'L3_GoCore', target: 'L8_K8S' },

      // Layer 3 GoCore to new Go API sub-modules
      { source: 'L3_GoCore', target: 'L3_ChatEngine' },
      { source: 'L3_GoCore', target: 'L3_PredictiveAPI' },
      { source: 'L3_GoCore', target: 'L3_CogMemAPI' },
      { source: 'L3_GoCore', target: 'L3_SprintOAPI' },

      // Layer 4 PAI & Diagnostics to AI Planning Engine
      { source: 'L4_PAI', target: 'L4_Planner' },
      { source: 'L4_DAG', target: 'L4_Planner' },
      { source: 'L4_Counterfactual', target: 'L4_Planner' },
      { source: 'L4_BlastRadius', target: 'L4_Planner' },
      { source: 'L4_Trust', target: 'L4_Planner' },

      // AI Planning Engine to Governance & Consensus
      { source: 'L4_Planner', target: 'L4_GOV' },
      { source: 'L4_Planner', target: 'L4_Consensus' },
      { source: 'L4_Planner', target: 'L4_StateMachine' },
      { source: 'L4_Planner', target: 'L4_MultiAgentOrch' },

      // Double-Gate AI Verifier (Pre-Execution Checks)
      { source: 'L4_Planner', target: 'L4_Verifier' },
      { source: 'L4_GOV', target: 'L4_Verifier' },
      { source: 'L4_BlastRadius', target: 'L4_Verifier' },
      { source: 'L4_Trust', target: 'L4_Verifier' },
      { source: 'L4_Counterfactual', target: 'L4_Verifier' },
      { source: 'L1_Telem', target: 'L4_Verifier' },

      // Verifier Pre-Check Clearance -> Executor or HITL
      { source: 'L4_Verifier', target: 'L4_Executor' },
      { source: 'L4_Verifier', target: 'L1_HITL' },

      // AI Execution Engine Outlets (Relay, Agents, n8n)
      { source: 'L4_Executor', target: 'L3_Relay' },
      { source: 'L4_Executor', target: 'L7_WinAgent' },
      { source: 'L4_Executor', target: 'L7_LinuxAgent' },
      { source: 'L4_Executor', target: 'L6_N8N' },

      // Double-Gate AI Verifier (Post-Execution Checks)
      { source: 'L4_Executor', target: 'L4_Verifier' },

      // Dedicated Rollback Manager Connections (Executor & Verifier Failure Outlets)
      { source: 'L4_Executor', target: 'L4_RollbackManager' },
      { source: 'L4_Verifier', target: 'L4_RollbackManager' },
      { source: 'L4_RollbackManager', target: 'L3_Relay' },
      { source: 'L4_RollbackManager', target: 'L7_WinAgent' },
      { source: 'L4_RollbackManager', target: 'L7_LinuxAgent' },
      { source: 'L4_RollbackManager', target: 'L4_StateMachine' },

      // Verifier Post-Check Handoff -> Closure, Escalation, StateMachine
      { source: 'L4_Verifier', target: 'L4_Closure' },
      { source: 'L4_Verifier', target: 'L4_Escalation' },
      { source: 'L4_Verifier', target: 'L4_StateMachine' },

      // AI Reflector Engine Connections (Closure/Verifier/Critic/Replay/Planner -> Reflector -> Cognitive Memory & Planner)
      { source: 'L4_Closure', target: 'L4_Reflector' },
      { source: 'L4_Verifier', target: 'L4_Reflector' },
      { source: 'L4_Critic', target: 'L4_Reflector' },
      { source: 'L4_Replay', target: 'L4_Reflector' },
      { source: 'L4_Executor', target: 'L4_Reflector' },
      { source: 'L4_Planner', target: 'L4_Reflector' },
      { source: 'L4_Reflector', target: 'L5_SQL_Cog' },
      { source: 'L4_Reflector', target: 'L3_CogMemAPI' },
      { source: 'L4_Reflector', target: 'L4_Planner' },

      // Zero-Trust Secret Manager Vault Connections (Vault -> Executor/Verifier/NATS/Agents)
      { source: 'L4_SecretManager', target: 'L4_Executor' },
      { source: 'L4_SecretManager', target: 'L4_Verifier' },
      { source: 'L4_SecretManager', target: 'L5_NATS' },
      { source: 'L4_SecretManager', target: 'L7_WinAgent' },
      { source: 'L4_SecretManager', target: 'L7_LinuxAgent' },

      // Observability & Telemetry Stack Connections (Executor/Verifier/Telem -> Observability -> DB)
      { source: 'L4_Executor', target: 'L4_Observability' },
      { source: 'L4_Verifier', target: 'L4_Observability' },
      { source: 'L1_Telem', target: 'L4_Observability' },
      { source: 'L4_Observability', target: 'L5_SQL_Inc' },

      // Store-and-Forward Offline Buffer Connections (Agents -> Offline Cache -> NATS)
      { source: 'L7_WinAgent', target: 'L5_OfflineCache' },
      { source: 'L7_LinuxAgent', target: 'L5_OfflineCache' },
      { source: 'L5_OfflineCache', target: 'L5_NATS' },

    ];
  }
});
