/* organisms/o-ai-live-flow-inspector-meta.js — Node Spec Demo Payloads (Part 1) */
Object.assign(window.AiLiveFlow, {
  _inspectDemoCoreNodes(n, demoInput, demoOutput) {
    if (n.id === 'L4_Planner') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        symptom: "High CPU 98% & DB Connection Lock",
        diagnostics: {
          causal_dag_root_cause: "PostgreSQL Unindexed Query Lock",
          counterfactual_confidence: 0.94,
          blast_radius_level: "HIGH",
          trust_score: 0.98
        }
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        goal: "Pulihkan layanan dari masalah: PostgreSQL Unindexed Query Lock",
        candidate_plans: [
          { id: "plan_a", action: "restart_affected_service", risk: 0.10, success_probability: 0.75, duration_sec: 20 },
          { id: "plan_b", action: "failover_cluster_node", risk: 0.18, success_probability: 0.92, duration_sec: 40 },
          { id: "plan_c", action: "scale_out_deployment", risk: 0.05, success_probability: 0.96, duration_sec: 120 }
        ],
        recommended_plan_id: "plan_c",
        recommendation_reasoning: "Selected 'plan_c' (Auto Scale-out Deployment) due to optimal success probability (96%) and lowest risk factor (5%)."
      };
    }

    if (n.id === 'L4_Executor') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        authorized_plan: {
          plan_id: "plan_c",
          action: "scale_out_deployment",
          target_cluster: "NOC-SRV-PVE01",
          replicas_delta: "+2"
        },
        governance_clearance: {
          policy_check: "PASSED_NO_VIOLATIONS",
          consensus_voting: "UNANIMOUS_APPROVED_3_OF_3",
          hitl_status: "APPROVED_OR_EXEMPT"
        }
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        execution_id: "exec_plan_c_1784809200",
        status: "EXECUTION_SUCCESSFUL",
        auto_rollback_triggered: false,
        health_verification: "STABLE_200_OK",
        steps_completed: [
          { step: 1, name: "Pre-flight Health & Dependency Check", status: "COMPLETED", duration_ms: 12 },
          { step: 2, name: "Dispatch Action Core (scale_out_deployment)", status: "COMPLETED", duration_ms: 145 },
          { step: 3, name: "Verify Post-Execution Metric Stabilization", status: "COMPLETED", duration_ms: 38 },
          { step: 4, name: "Safety Guardrail Check & Rollback Validation", status: "VERIFIED_SAFE", duration_ms: 8 }
        ],
        handoff_target: "L4_Closure"
      };
    }

    if (n.id === 'L4_Verifier') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        verification_targets: {
          pre_execution_plan: "plan_c (scale_out_deployment)",
          post_execution_id: "exec_plan_c_1784809200",
          metrics_stream: "telemetry.site.kantor-pusat.critical"
        }
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        double_gate_results: {
          pre_execution_gate: {
            status: "PASSED",
            policy_compliance: "NO_VIOLATION",
            target_host_heartbeat: "ONLINE_ACTIVE",
            risk_threshold: "ACCEPTABLE_LOW",
            clearance: "GRANTED_PROCEED_TO_EXECUTOR"
          },
          post_execution_gate: {
            status: "PASSED",
            service_health_probe: "HEALTHY_200_OK",
            cpu_delta: "98.5% -> 18.2% (NORMALIZED)",
            error_rate_delta: "14 errors/s -> 0 errors/s",
            side_effect_anomalies: 0,
            clearance: "REMEDIATION_PROVEN_SUCCESSFUL"
          }
        },
        next_action: "HANDOFF_TO_CLOSURE_ENGINE"
      };
    }

    if (n.id === 'L4_RollbackManager') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        trigger_source: "L4_Verifier (Post-Execution Anomaly Detection)",
        checkpoint_id: "chk_pre_remediation_v1"
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        rollback_id: "rb_exec_plan_c_1784809200",
        status: "ROLLBACK_SUCCESSFUL",
        steps: [
          { step: 1, action: "Fetch Execution Checkpoint", status: "COMPLETED", duration_ms: 15 },
          { step: 2, action: "Isolate Disturbed Node", status: "COMPLETED", duration_ms: 42 },
          { step: 3, action: "Restore Previous Baseline State", status: "COMPLETED", duration_ms: 180 },
          { step: 4, action: "Re-verify Telemetry Baseline Post-Rollback", status: "VERIFIED_STABLE", duration_ms: 25 }
        ],
        state_machine_notified: true
      };
    }

    if (n.id === 'L4_Reflector') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        remediation_action: "scale_out_deployment",
        mttr_seconds: 180,
        evaluation_pipeline: "OutcomeAnalyzer -> PatternLearner -> KnowledgeSynthesizer"
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        reflection_id: "refl_INC-2026-9981_1784809200",
        reflection_mode: "EVIDENCE_DRIVEN_RECOMMENDATION_ONLY",
        three_stage_breakdown: {
          outcome_analyzer: {
            target: "CPU < 60% & Zero Timeout",
            reality_cpu: "18.2%",
            goal_achieved: true,
            conclusion: "Goal fully achieved"
          },
          pattern_learner: {
            incidents_analyzed: 42,
            failed_action_pattern: "Restart Service (29/32 failed)",
            successful_action_pattern: "Scale Out / Rolling Deployment (12/12 succeeded)"
          },
          knowledge_synthesizer: {
            confidence_score: "96.0% (HIGH_CONFIDENCE_RECOMMENDED)",
            synthesized_rule: "IF root_cause == 'PostgreSQL Unindexed Query Lock' THEN prioritize 'scale_out_deployment' over 'restart_service'"
          }
        },
        reflection_report: {
          confidence: "96%",
          finding: "Restart Service frequently fails for 'PostgreSQL Unindexed Slow Query Lock' under high query load.",
          recommendation: "Prioritize Rolling Deployment / Scale Out Deployment for similar anomaly patterns.",
          evidence_base: "42 historical incidents analyzed"
        },
        saved_to_cognitive_memory: true,
        direct_mutation_prevented: true,
        feedback_target: "L4_Planner"
      };
    }

    if (n.id === 'L4_SymptomCluster') {
      demoInput.payload = { symptom: "Printer Spooler Deadlock & Memory Leak", telemetry_vector: [0.90, 0.20, 0.10, 0.05] };
      demoOutput = { execution_status: "200_OK_SUCCESS", matched_cluster: "SPOOLER_DEADLOCK_CLUSTER", novelty_score: 0.08, is_novel_anomaly: false, strategy: "STANDARD_TAXONOMY_MATCH" };
    }

    if (n.id === 'L4_RemediationMatrix') {
      demoInput.payload = { incident_category: "PRINT_SPOOLER", symptom: "Printer Spooler Deadlock" };
      demoOutput = { execution_status: "200_OK_SUCCESS", taxonomy: { primary: "RESTART_WINDOWS_SPOOLER_SERVICE", secondary: "PURGE_SPOOL_PRINTER_QUEUE_FILES", isolation: "DISABLE_PRINTER_RPC_PORT" } };
    }

    if (n.id === 'L4_ContinuousReinforcement') {
      demoInput.payload = { action_name: "RESTART_WINDOWS_SPOOLER_SERVICE", sliding_window: 10 };
      demoOutput = { execution_status: "200_OK_SUCCESS", fail_rate: 0.10, performance_decay: false, penalty_multiplier: 1.0, status: "HEALTHY_STABLE" };
    }

    if (n.id === 'L4_RegulatoryGuard') {
      demoInput.payload = { action_name: "RESTART_WINDOWS_SPOOLER_SERVICE", target_device: "POS-Kasir-01" };
      demoOutput = { execution_status: "200_OK_SUCCESS", is_compliant: true, clearance_status: "COMPLIANT_APPROVED", standards: ["ISO_27001", "PCI_DSS_POS_v4", "UU_PDP_DATA_PROTECTION"] };
    }

    return { demoInput, demoOutput };
  }
});
