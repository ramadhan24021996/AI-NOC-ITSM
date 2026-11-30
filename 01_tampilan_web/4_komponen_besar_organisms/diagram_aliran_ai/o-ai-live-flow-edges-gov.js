/* organisms/o-ai-live-flow-edges-gov.js — Governance & Agentic Flow Edges */
Object.assign(window.AiLiveFlow, {
  _buildGovFlowEdges() {
    return [
      // ITSM Closure Webhook Sync Connections (L4_Closure -> L6_N8N -> L0_Telegram & L8_Kafka)
      { source: 'L4_Closure', target: 'L6_N8N' },
      { source: 'L6_N8N', target: 'L0_Telegram' },
      { source: 'L6_N8N', target: 'L8_Kafka' },

      // Feature Store Connections (Telemetry -> FeatureStore -> DAG & Router)
      { source: 'L1_Telem', target: 'L4_FeatureStore' },
      { source: 'L4_FeatureStore', target: 'L4_DAG' },
      { source: 'L4_FeatureStore', target: 'L4_Router' },

      // Prompt Registry & Versioning Connections (PromptRegistry -> Router & Planner & Reflector)
      { source: 'L4_PromptRegistry', target: 'L4_Router' },
      { source: 'L4_PromptRegistry', target: 'L4_Planner' },
      { source: 'L4_PromptRegistry', target: 'L4_Reflector' },

      // Feedback Collector & RLHF Loop Connections (Telegram/HITL -> FeedbackCollector -> Reflector & Cognitive DB)
      { source: 'L0_Telegram', target: 'L4_FeedbackCollector' },
      { source: 'L4_FeedbackCollector', target: 'L4_Reflector' },
      { source: 'L4_FeedbackCollector', target: 'L5_SQL_Cog' },

      // Model Serving Gateway & Registry Connections (Router -> ModelRegistry -> ChatEngine & Kafka)
      { source: 'L4_Router', target: 'L4_ModelRegistry' },
      { source: 'L4_ModelRegistry', target: 'L3_ChatEngine' },
      { source: 'L4_ModelRegistry', target: 'L8_Kafka' },

      // Layer 4 PAI to other auxiliary AI engines
      { source: 'L4_PAI', target: 'L4_BlastRadius' },
      { source: 'L4_PAI', target: 'L4_Consensus' },
      { source: 'L4_PAI', target: 'L4_Critic' },
      { source: 'L4_PAI', target: 'L4_Counterfactual' },
      { source: 'L4_PAI', target: 'L4_Escalation' },
      { source: 'L4_Router', target: 'L4_IntentClassifier' },
      { source: 'L4_PAI', target: 'L4_Trust' },
      { source: 'L4_PAI', target: 'L4_Closure' },
      { source: 'L4_PAI', target: 'L4_Replay' },
      { source: 'L4_PAI', target: 'L4_StateMachine' },
      { source: 'L4_GOV', target: 'L4_SafetyLayer' },
      { source: 'L5_NATS', target: 'L4_PresenceDaemon' },
      { source: 'L4_PAI', target: 'L4_CircuitBreaker' },

      // Multi-Agent sub-system
      { source: 'L4_MultiAgentOrch', target: 'L4_AgentRegistry' },

      // Layer 5 Offline Cache from GoCore
      { source: 'L3_GoCore', target: 'L5_OfflineCache' },

      // Data Flow Connections for 6 New Strategic Enterprise Nodes (FTS, Escalation, Backpressure, SCA, LocalRules, Idempotency)
      { source: 'L1_KBRag', target: 'L4_ArchiveFTS' },
      { source: 'L4_ArchiveFTS', target: 'L5_SQL_Inc' },
      { source: 'L1_HITL', target: 'L4_EscalationChain' },
      { source: 'L4_EscalationChain', target: 'L0_Telegram' },
      { source: 'L4_EscalationChain', target: 'L4_Executor' },
      { source: 'L5_NATS', target: 'L4_Backpressure' },
      { source: 'L4_Backpressure', target: 'L4_PAI' },
      { source: 'L4_Router', target: 'L4_LocalRules' },
      { source: 'L4_LocalRules', target: 'L4_Planner' },
      { source: 'L6_Docker', target: 'L6_SCA' },
      { source: 'L6_SCA', target: 'L4_SecretManager' },
      { source: 'L5_NATS', target: 'L7_Idempotency' },
      { source: 'L7_Idempotency', target: 'L7_WinAgent' },
      { source: 'L7_Idempotency', target: 'L7_LinuxAgent' },

      // Data Flow Connections for 3 Advanced Cognitive Enhancements (Memory Graph, Knowledge Auto-Builder, Model Evaluator)
      { source: 'L4_DAG', target: 'L4_MemoryGraph' },
      { source: 'L4_MemoryGraph', target: 'L5_SQL_Cog' },
      { source: 'L4_Closure', target: 'L4_KnowledgeAutoBuilder' },
      { source: 'L4_KnowledgeAutoBuilder', target: 'L5_SQL_RAG' },
      { source: 'L4_Router', target: 'L4_ModelEvaluator' },
      { source: 'L4_ModelEvaluator', target: 'L4_ModelRegistry' },

      // Flow Continuity & End-to-End Execution Pipeline (Zero Dead Ends, Zero Blind Sources)
      { source: 'L4_Observer', target: 'L4_PAI' },
      { source: 'L4_Observer', target: 'L4_IntentClassifier' },
      { source: 'L4_Chaos', target: 'L4_PAI' },
      { source: 'L4_Chaos', target: 'L4_Observability' },
      { source: 'L4_IntentClassifier', target: 'L4_Router' },
      { source: 'L4_PAI', target: 'L4_PromptRegistry' },
      { source: 'L4_PAI', target: 'L4_SecretManager' },
      { source: 'L4_SecretManager', target: 'L4_Executor' },
      { source: 'L4_SafetyLayer', target: 'L4_Executor' },
      { source: 'L4_CircuitBreaker', target: 'L5_NATS' },
      { source: 'L4_MultiAgentOrch', target: 'L4_Consensus' },
      { source: 'L4_Consensus', target: 'L4_Escalation' },
      { source: 'L4_Escalation', target: 'L1_HITL' },
      { source: 'L4_AgentRegistry', target: 'L7_LinuxAgent' },
      { source: 'L3_Launch', target: 'L6_Docker' },
      { source: 'L3_Relay', target: 'L5_NATS' },
      { source: 'L3_PredictiveAPI', target: 'L4_FeatureStore' },
      { source: 'L3_CogMemAPI', target: 'L5_SQL_Cog' },
      { source: 'L3_SprintOAPI', target: 'L5_SQL_SO' },
      { source: 'L3_ChatEngine', target: 'L1_AICog' },
      { source: 'L4_StateMachine', target: 'L5_SQL_SO' },
      { source: 'L4_PresenceDaemon', target: 'L5_NATS' },

      // Layer 4 Zero-Hallucination SOP Registry Engine Edges
      { source: 'L4_Router', target: 'L4_SOPRegistry' },
      { source: 'L4_SOPRegistry', target: 'L4_Planner' },
      { source: 'L4_SOPRegistry', target: 'L4_Executor' },

      // Layer 4 Dual-Stage Grounding & Hallucination Verifier Engine Edges
      { source: 'L4_SOPRegistry', target: 'L4_GroundingVerifier' },
      { source: 'L4_GroundingVerifier', target: 'L4_Verifier' },
      { source: 'L4_GroundingVerifier', target: 'L1_HITL' },

      // Layer 4 Multi-Agent Critic Auditor Engine Edges
      { source: 'L4_Planner', target: 'L4_CriticAuditor' },
      { source: 'L4_CriticAuditor', target: 'L4_Consensus' },
      { source: 'L4_CriticAuditor', target: 'L1_HITL' },

      // Layer 4 Executive Client Summary Generator Edges
      { source: 'L4_Reflector', target: 'L4_ExecSummary' },
      { source: 'L4_ExecSummary', target: 'L1_UI' },
      { source: 'L4_ExecSummary', target: 'L0_Telegram' },

      // Layer 4 Visual Causal DAG Cards (Plan A/B/C) Edges
      { source: 'L4_ExecSummary', target: 'L4_CausalCards' },
      { source: 'L4_CausalCards', target: 'L1_UI' },
      { source: 'L4_CausalCards', target: 'L1_HITL' },

      // Layer 9: Dashboard Analysis & Operations Control Flow Edges
      { source: 'L1_UI', target: 'L9_Overview' },
      { source: 'L1_Dash', target: 'L9_Overview' },
      { source: 'L1_Telem', target: 'L9_FleetMon' },
      { source: 'L6_Netdata', target: 'L9_FleetMon' },
      { source: 'L7_WinAgent', target: 'L9_FleetMon' },
      { source: 'L7_LinuxAgent', target: 'L9_FleetMon' },
      { source: 'L4_CausalCards', target: 'L9_IncidentRCA' },
      { source: 'L4_DAG', target: 'L9_IncidentRCA' },
      { source: 'L1_HITL', target: 'L9_GovSafeguard' },
      { source: 'L4_GOV', target: 'L9_GovSafeguard' },
      { source: 'L4_ModelRegistry', target: 'L9_AICognition' },
      { source: 'L4_SOPRegistry', target: 'L9_AICognition' },
      { source: 'L4_Observability', target: 'L9_LogStream' },
      { source: 'L5_NATS', target: 'L9_LogStream' },
      { source: 'L3_ChatEngine', target: 'L9_NocRelay' },
      { source: 'L0_Telegram', target: 'L9_NocRelay' },

      // Layer 4 Enterprise Governance, Compliance & Security Data Flow Edges
      { source: 'L1_Telem', target: 'L4_SymptomCluster' },
      { source: 'L4_SymptomCluster', target: 'L4_Router' },
      { source: 'L4_Router', target: 'L4_RemediationMatrix' },
      { source: 'L4_RemediationMatrix', target: 'L4_Planner' },
      { source: 'L4_Reflector', target: 'L4_ContinuousReinforcement' },
      { source: 'L4_ContinuousReinforcement', target: 'L4_Planner' },
      { source: 'L4_Planner', target: 'L4_RegulatoryGuard' },
      { source: 'L4_RegulatoryGuard', target: 'L4_Verifier' },

      // Layer 4 PDP, 5 Golden Rules, Trust Calibrator, & Adversarial Guard Edges
      { source: 'L1_UI', target: 'L4_AdversarialGuard' },
      { source: 'L0_Telegram', target: 'L4_AdversarialGuard' },
      { source: 'L4_AdversarialGuard', target: 'L4_PromptRegistry' },
      { source: 'L4_Router', target: 'L4_GoldenRules' },
      { source: 'L4_GoldenRules', target: 'L4_Planner' },
      { source: 'L4_GoldenRules', target: 'L4_Executor' },
      { source: 'L4_Planner', target: 'L4_PDP_Governance' },
      { source: 'L4_PDP_Governance', target: 'L4_Verifier' },
      { source: 'L4_PDP_Governance', target: 'L5_SQL_Inc' },
      { source: 'L4_Reflector', target: 'L4_TrustCalibrator' },
      { source: 'L4_TrustCalibrator', target: 'L4_Planner' },

      // Sandbox Knowledge Pipeline Sequential Flow & System Connections (Stage 0 -> Stage 5)
      { source: 'L4_KnowledgeAutoBuilder', target: 'SB_Stage0' },
      { source: 'L4_ObsidianVault', target: 'SB_Stage0' },
      { source: 'SB_Stage0', target: 'SB_Stage1' },
      { source: 'SB_Stage1', target: 'SB_Stage2' },
      { source: 'SB_Stage2', target: 'L4_AdversarialGuard' },
      { source: 'SB_Stage2', target: 'L4_SafetyLayer' },
      { source: 'SB_Stage2', target: 'SB_HITL' },
      { source: 'SB_HITL', target: 'L1_HITL' },
      { source: 'SB_HITL', target: 'L4_GOV' },
      { source: 'SB_HITL', target: 'SB_Stage4' },
      { source: 'SB_Stage4', target: 'L4_SandboxPromoter' },
      { source: 'SB_Stage4', target: 'L5_SQL_RAG' },
      { source: 'SB_Stage4', target: 'L4_RAG' },
      { source: 'SB_Stage4', target: 'SB_Stage5' },
      { source: 'SB_Stage5', target: 'L4_Reflector' },
      { source: 'SB_Stage5', target: 'L4_DPOSynthesizer' },

      // 4 New Enterprise Agentic AI Architecture Edges
      { source: 'L4_MemoryGraph', target: 'L4_DistributedLock' },
      { source: 'L4_DistributedLock', target: 'L5_SQL_Cog' },
      { source: 'L4_Router', target: 'L4_SemanticCache' },
      { source: 'L4_SemanticCache', target: 'L4_LLMs' },
      { source: 'L4_SandboxPromoter', target: 'L4_SOPCanary' },
      { source: 'L4_SOPCanary', target: 'L4_SOPRegistry' },
      { source: 'L4_Reflector', target: 'L4_LLMJudge' },
      { source: 'L4_LLMJudge', target: 'L4_ModelEvaluator' }
    ];
  }
});
