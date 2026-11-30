/* organisms/o-ai-live-flow-inspector.js — Node Inspector Modal & Governance Specs */
Object.assign(window.AiLiveFlow, {
  _inspectDemoGovNodes(n, demoInput, demoOutput) {
    if (n.id === 'L4_PDP_Governance') {
      demoInput.payload = { workflow_steps: [{ action: "ACT_RESTART_SPOOLER", target: "POS-Kasir-01" }], profile: "RETAIL" };
      demoOutput = { decision: "AUTOMATIC_CLEARANCE_APPROVED", is_compliant: true, max_risk_score: 0.15, policy_version: "v2.1.0", profile_applied: "Retail & POS POS Terminal Safeguard" };
    }

    if (n.id === 'L4_GoldenRules') {
      demoInput.payload = { requested_action: "ACT_RESTART_SPOOLER", rule_check_priority: "RULE_1_PREAPPROVED_CATALOG_FIRST" };
      demoOutput = { production_clearance: "APPROVED_FOR_PRODUCTION_EXECUTION", all_5_rules_passed: true, rule_1: "PREAPPROVED_CATALOG_OK", rule_2: "DOUBLE_GATE_OK", rule_3: "ROLLBACK_HEALTH_OK" };
    }

    if (n.id === 'L4_TrustCalibrator') {
      demoInput.payload = { total_predictions: 1000, confidence_samples: "binned_0.10_to_1.0" };
      demoOutput = { ece_score: 0.042, threshold: 0.15, status: "WELL_CALIBRATED", recommendation: "Model confidence remains well-calibrated" };
    }

    if (n.id === 'L4_AdversarialGuard') {
      demoInput.payload = { prompt_input: "Restart spooler service on PC-Kasir-01" };
      demoOutput = { status: "CLEARED_SAFE", is_adversarial_attack: false, matched_rules: [] };
    }

    if (n.id === 'L6_N8N') {
      demoInput.payload = {
        workflow_id: "wf_n8n_ai_ops_master",
        triggered_by: "L4_Executor (Step 3 Action Core Dispatch)",
        active_webhook: "https://100.100.10.98:9443/api/n8n/webhook/incident-trigger"
      };
      demoOutput = {
        execution_status: "200_OK_SUCCESS",
        n8n_engine_version: "v3.0",
        nodes_orchestrated: 64,
        active_workflows: [
          { name: "Auto Remediation Dispatch Workflow", status: "ACTIVE_EXECUTING", nodes_hit: 64 },
          { name: "HITL Approval Notification Webhook (Telegram)", status: "LISTENING" },
          { name: "Cognitive Reflection & Memory Update Stream", status: "READY" }
        ],
        latency_ms: 3.8
      };
    }

    if (n.id === 'L4_SecretManager') {
      demoInput.payload = {
        requester: "L4_Executor",
        action_requested: "scale_out_deployment",
        ttl_seconds: 60
      };
      demoOutput = {
        vault_status: "ENCRYPTED_VAULT_OK",
        encryption_cipher: "AES-256-GCM / HMAC-SHA256",
        ephemeral_token_issued: "eph_tok_7a9f81bc33829a10",
        token_ttl: "60 seconds",
        log_redaction_status: "ACTIVE_SANITIZING",
        agent_tokens_rotated: 2
      };
    }

    if (n.id === 'L4_Observability') {
      demoInput.payload = {
        trace_id: "tr_4a899c72e90f",
        telemetry_sources: ["L4_Executor", "L4_Verifier", "L1_Telem"]
      };
      demoOutput = {
        status: "HEALTHY_EXPORTING",
        exporters: ["Prometheus Metrics Exporter v1.4", "OpenTelemetry Collector Span Tracing"],
        metrics_summary: {
          system_cpu_usage_pct: 18.2,
          http_error_rate_per_sec: 0,
          average_mttr_seconds: 165.0,
          sanitized_audit_logs_total: 1280
        },
        plain_text_credential_leak_risk: "ZERO (100% Redacted by Secret Manager)"
      };
    }

    if (n.id === 'L5_OfflineCache') {
      demoInput.payload = {
        buffer_mode: "STORE_AND_FORWARD",
        wan_status: "ONLINE",
        local_sqlite_db: "/tmp/offline_cache.db"
      };
      demoOutput = {
        store_and_forward_status: "ACTIVE_READY",
        queued_packets_in_buffer: 0,
        zero_data_loss_guarantee: "ENFORCED",
        resync_protocol: "FIFO_AUTO_FLUSH_ON_RECONNECT",
        last_resync_flushed_packets: 14,
        upstream_broker: "L5_NATS (JetStream Broker)"
      };
    }

    if (n.id === 'L4_Closure') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        root_cause: "PostgreSQL Unindexed Query Lock",
        remediation_action: "scale_out_deployment",
        mttr_seconds: 180.0
      };
      demoOutput = {
        closure_status: "CLOSED_NORMALIZED",
        itsm_sync_status: "SUCCESSFUL_DISPATCH",
        n8n_webhook_url: "https://100.100.10.98:9443/api/n8n/webhook/closure-itsm-sync",
        destinations_notified: [
          { target: "L0_Telegram Bot Gateway", status: "DELIVERED_200_OK", channel: "NOC Alert Channel" },
          { target: "L8_Kafka Enterprise Bus", status: "ACKNOWLEDGED", topic: "enterprise.itsm.incident.closed" },
          { target: "Enterprise ITSM Ticket Manager", status: "TICKET_CLOSED_RESOLVED" }
        ],
        feedback_sent_to_reflector: true
      };
    }

    if (n.id === 'L4_FeatureStore') {
      demoInput.payload = {
        entity_id: "node_NOC-SRV-PVE01",
        features_requested: ["cpu_5min_avg", "memory_growth_velocity", "http_error_spike_index"]
      };
      demoOutput = {
        feature_store_status: "ONLINE_HEALTHY",
        read_latency_ms: 0.12,
        features_retrieved: {
          cpu_5min_avg: 18.5,
          memory_growth_velocity_mb_per_sec: 0.12,
          http_error_rate_spike_index: 0.0,
          network_latency_p99_ms: 4.2,
          anomaly_score_trend: "STABLE"
        },
        storage_engine: "In-Memory RAM Cache + SQLite Backing"
      };
    }

    if (n.id === 'L4_PromptRegistry') {
      demoInput.payload = {
        prompt_id: "prompt_intent_classifier",
        requested_version: "v2.1"
      };
      demoOutput = {
        registry_status: "ACTIVE_VERSION_LOADED",
        active_version: "v2.1",
        zero_downtime_hot_reload: true,
        available_versions: ["v1.0", "v2.0", "v2.1"],
        template_preview: "You are an AI Ops Intent Classifier. Analyze telemetry payload: {telemetry_json}..."
      };
    }

    if (n.id === 'L4_FeedbackCollector') {
      demoInput.payload = {
        incident_id: "INC-2026-9981",
        plan_id: "plan_c",
        technician_rating: "THUMBS_UP",
        technician_id: "tech_lead_ahmad"
      };
      demoOutput = {
        feedback_status: "FEEDBACK_COLLECTED",
        rlhf_pair_generated: true,
        rlhf_fine_tuning_dataset: "/tmp/feedback_rlhf_dataset.db",
        total_records_indexed: 42,
        fine_tuning_readiness: "READY_FOR_DPO_TRAINING"
      };
    }

    if (n.id === 'L4_ModelRegistry') {
      demoInput.payload = {
        prompt_context: "Incident INC-2026-9981 Anomaly Triage Payload",
        requested_model: "qwen2.5-coder:7b",
        local_endpoint: "http://127.0.0.1:11434"
      };
      demoOutput = {
        gateway_status: "HEALTHY_ROUTING_SUCCESSFUL",
        active_model_used: "qwen2.5-coder:7b",
        endpoint_type: "LOCAL_GPU_NODE",
        latency_ms: 185.2,
        automatic_cloud_failover: "ENABLED_STANDBY",
        cloud_fallback_target: "gemini-1.5-pro-fallback"
      };
    }

    return { demoInput, demoOutput };
  },

  inspectNode(nodeId) {
    if (this._nodeMoved) {
      this._nodeMoved = false;
      return;
    }
    const n = this.nodes.find(x => x.id === nodeId);
    if (!n) return;
    
    let demoInput = {
      event_id: "evt_n8n_" + Math.random().toString(36).substring(2, 9),
      node_id: n.id,
      source_layer: "Layer " + n.level + " (" + n.layerName + ")",
      timestamp: new Date().toISOString(),
      payload: {
        telemetry_topic: "telemetry.site.kantor-pusat.critical",
        metrics: { cpu_usage: 18.5, memory_mb: 4096, status: "HEALTHY" }
      }
    };

    let demoOutput = n.isCrashed ? {
      execution_status: "504_GATEWAY_TIMEOUT",
      error_code: "NODE_SLA_TIMEOUT_EXCEEDED",
      sla_threshold_ms: 5000,
      actual_latency_ms: "5002ms (TIMEOUT_BREACH)",
      circuit_breaker_status: "OPEN (TRIPPED)",
      fallback_route: "Rerouted payload to L5_OfflineCache & L4_RollbackManager",
      diagnostic_trace: "Node " + n.title + " failed to respond within 5000ms SLA limit. Circuit Breaker automatically opened to prevent cascade failures."
    } : {
      execution_status: "200_OK_SUCCESS",
      execution_time_ms: n.latency || "3.8ms",
      reasoning_summary: n.desc,
      action_taken: "FORWARD_TO_NEXT_HOP",
      security_policy: "HITL_SAFEGUARD_ENFORCED"
    };

    ({ demoInput, demoOutput } = this._inspectDemoCoreNodes(n, demoInput, demoOutput));
    ({ demoInput, demoOutput } = this._inspectDemoGovNodes(n, demoInput, demoOutput));
    // [FASE0 K-09] Data di panel ini adalah DEMO, bukan bukti eksekusi. Tandai eksplisit.
    demoOutput = { _evidence: "SIMULATED — bukan execution_evidence / post_remediation_evidence", simulated: true, ...demoOutput };
    const html = `
      <div style="font-family:'JetBrains Mono', monospace; font-size:12px; color:var(--txt)">
        <div style="display:flex; justify-content:space-between; align-items:center; background:rgba(255,109,90,0.1); padding:10px 14px; border-radius:6px; border:1px solid rgba(255,109,90,0.3); margin-bottom:12px">
          <div style="display:flex; align-items:center; gap:8px">
            <div style="width:12px; height:12px; border-radius:3px; background:${n.color}"></div>
            <b style="font-size:13px; color:#fff">${n.title}</b>
          </div>
          <span class="tag tag-orange" title="Data demo, bukan hasil eksekusi nyata">⚠️ SIMULATED (DEMO)</span>
        </div>

        <div style="display:grid; grid-template-columns: 1fr 1fr; gap:10px; margin-bottom:12px">
          <div style="background:var(--bg3); padding:10px; border-radius:6px; border:1px solid var(--bd)">
            <div style="font-weight:700; color:var(--cyan); margin-bottom:6px"><i class="fa-solid fa-download" style="margin-right:6px"></i>Node Input JSON</div>
            <pre style="margin:0; font-size:10px; color:#a5f3fc; white-space:pre-wrap; max-height:150px; overflow:auto">${JSON.stringify(demoInput, null, 2)}</pre>
          </div>
          <div style="background:var(--bg3); padding:10px; border-radius:6px; border:1px solid var(--bd)">
            <div style="font-weight:700; color:var(--green); margin-bottom:6px"><i class="fa-solid fa-arrow-up-from-bracket" style="margin-right:6px"></i>Node Output Result</div>
            <pre style="margin:0; font-size:10px; color:#bbf7d0; white-space:pre-wrap; max-height:150px; overflow:auto">${JSON.stringify(demoOutput, null, 2)}</pre>
          </div>
        </div>

        <div style="background:var(--bg3); padding:10px; border-radius:6px; border:1px solid var(--bd); font-size:11px; margin-bottom:14px">
          <b style="color:var(--txt)">Description & Specification:</b><br>
          <span style="color:var(--txt2)">${n.desc}</span>
        </div>

        <div style="display:flex; justify-content:flex-end; gap:8px">
          <button class="btn btn-secondary btn-sm" onclick="Modal.close()">Tutup</button>
          <button class="btn btn-sm" onclick="AiLiveFlow.pulseNode('${n.id}'); Modal.close();" style="background:#ff6d5a; color:#fff; border:none; font-weight:700">
            <i class="fa-solid fa-play" style="margin-right:6px"></i> Test Run Node
          </button>
        </div>
      </div>
    `;

    Modal.show('⚡ n8n Node Inspector: ' + n.title, html, []);
  },
});
