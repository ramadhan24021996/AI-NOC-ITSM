/* modules/1_overview/exec-timeline-render.js — Execution Timeline Card Renderer */
Object.assign(window.Panels.exec_timeline, {
      render() {
        const container = document.getElementById('exec-timeline-container');
        if (!container) return;

        const pipelineStagesDef = [
          { id: 'normalizer', label: 'normalizer', icon: 'fa-microchip' },
          { id: 'correlate', label: 'correlate', icon: 'fa-diagram-project' },
          { id: 'rag_retrieval', label: 'rag_retrieval', icon: 'fa-brain' },
          { id: 'llm_routing', label: 'llm_routing', icon: 'fa-network-wired' },
          { id: 'confidence_calibration', label: 'confidence_calibration', icon: 'fa-bullseye' },
          { id: 'self_reflection', label: 'self_reflection', icon: 'fa-feather' },
          { id: 'policy_evaluation', label: 'policy_evaluation', icon: 'fa-shield-halved' },
          { id: 'AI Supervisor', label: 'AI Supervisor', icon: 'fa-crown' }
        ];

        const onlineEngines = pipelineStagesDef.filter(s => this._isEngineOnline(s.id)).length;
        const totalRuns = this._data ? this._data.length : 0;
        const pendingCount = this._data ? this._data.filter(r => r.status === 'PENDING' || r.approval_status === 'PENDING' || (r.action_executed || '').includes('PENDING')).length : 0;
        const resolvedCount = this._data ? this._data.filter(r => r.status === 'RESOLVED' || r.status === 'CLOSED').length : 0;
        const inProgressCount = this._data ? this._data.filter(r => r.status === 'IN_PROGRESS' || r.status === 'PENDING_VERIFICATION' || r.status === 'APPROVED').length : 0;
        const successRate = totalRuns > 0 ? (((resolvedCount + inProgressCount) / totalRuns) * 100).toFixed(1) + '%' : '—';

        let kpiHeader = `
          <!-- Summary KPI Header Cards -->
          <div style="display:grid;grid-template-columns:repeat(4,1fr);gap:12px;margin-bottom:16px">
            <div class="kpi-card kpi-cy">
              <div class="kpi-label"><i class="fa-solid fa-timeline" style="margin-right:4px"></i>Total Execution Events</div>
              <div class="kpi-val">${totalRuns}</div>
              <div class="kpi-sub">Telemetry Audit Events</div>
            </div>
            <div class="kpi-card kpi-or">
              <div class="kpi-label"><i class="fa-solid fa-clock-rotate-left" style="margin-right:4px"></i>Pending HITL Approvals</div>
              <div class="kpi-val" style="color:var(--orange)">${pendingCount}</div>
              <div class="kpi-sub">Human-In-The-Loop Gate</div>
            </div>
            <div class="kpi-card kpi-gr">
              <div class="kpi-label"><i class="fa-solid fa-circle-check" style="margin-right:4px"></i>Pipeline Execution Rate</div>
              <div class="kpi-val" style="color:var(--green)">${successRate}</div>
              <div class="kpi-sub">${resolvedCount} Verified · ${inProgressCount} Rule #6 Verifying</div>
            </div>
            <div class="kpi-card kpi-pu">
              <div class="kpi-label"><i class="fa-solid fa-microchip" style="margin-right:4px"></i>Active Pipeline Engines</div>
              <div class="kpi-val" style="color:${onlineEngines === 8 ? 'var(--purple)' : 'var(--orange)'}">${onlineEngines} / ${pipelineStagesDef.length}</div>
              <div class="kpi-sub">${onlineEngines === 8 ? 'All Stages Operational' : (8 - onlineEngines) + ' Stage(s) Degraded'}</div>
            </div>
          </div>

          <!-- Pipeline Global Stages Overview -->
          <div style="background:var(--bg3);border:1px solid var(--bd);border-radius:8px;padding:12px;margin-bottom:16px">
            <div style="font-size:11px;font-weight:700;color:var(--txt2);text-transform:uppercase;margin-bottom:10px;display:flex;justify-content:space-between">
              <span><i class="fa-solid fa-sitemap" style="color:var(--cyan);margin-right:6px"></i>AI Pipeline Execution Stages (8 Core Engines)</span>
              <span style="color:${onlineEngines === 8 ? 'var(--green)' : 'var(--orange)'}">● ${onlineEngines === 8 ? 'Real-Time Telemetry Stream Active' : 'Degraded Component Telemetry'}</span>
            </div>
            <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(110px,1fr));gap:8px">
              ${pipelineStagesDef.map(s => {
                const isUp = this._isEngineOnline(s.id);
                return `
                <div style="background:rgba(15,23,42,0.7);border:1px solid ${isUp ? 'var(--bd)' : 'rgba(239,68,68,0.4)'};border-radius:6px;padding:8px 10px;text-align:center">
                  <div style="font-size:12px;color:${isUp ? 'var(--cyan)' : 'var(--red)'};margin-bottom:4px"><i class="fa-solid ${s.icon}"></i></div>
                  <div style="font-size:10.5px;font-weight:700;color:var(--txt)">${this._esc(s.label)}</div>
                  <div style="font-size:9px;color:${isUp ? 'var(--green)' : 'var(--red)'};margin-top:2px">● ${isUp ? 'ONLINE' : 'DEGRADED'}</div>
                </div>
              `;}).join('')}
            </div>
          </div>
        `;

        if (!this._data || this._data.length === 0) {
          container.innerHTML = kpiHeader + `
            <div style="background:var(--bg3);border:1px solid var(--bd);border-radius:8px;padding:24px;text-align:center">
              <div style="font-size:28px;margin-bottom:8px">⚡</div>
              <div style="font-size:14px;font-weight:700;color:var(--txt)">Real-Time Pipeline Execution Audit Engine Ready</div>
              <div style="font-size:11px;color:var(--txt3);margin-top:6px;max-width:500px;margin-left:auto;margin-right:auto">
                Sistem terhubung secara live ke PostgreSQL & NATS JetStream. Menunggu telemetry event dari agen pemantau atau tidak ada insiden yang memenuhi filter kriteria saat ini.
              </div>
              <div style="margin-top:14px">
                <button class="btn btn-primary btn-xs" onclick="Panels.exec_timeline.load(true)"><i class="fa-solid fa-rotate" style="margin-right:4px"></i>Refresh Telemetry Stream</button>
              </div>
            </div>
          `;
          return;
        }

        const defaultStageIds = ['normalizer', 'correlate', 'rag_retrieval', 'llm_routing', 'confidence_calibration', 'self_reflection', 'policy_evaluation', 'AI Supervisor'];

        let eventsCards = this._data.map((row, idx) => {
          const rowKey = String(row.audit_id || (row.incident_id + '_' + idx));
          const timeStr = row.created_at ? new Date(row.created_at).toLocaleString() : '—';
          let dag = {};
          try {
            if (row.reasoning_dag) {
              dag = typeof row.reasoning_dag === 'string' ? JSON.parse(row.reasoning_dag) : row.reasoning_dag;
            } else if (row.dag_trace) {
              dag = typeof row.dag_trace === 'string' ? JSON.parse(row.dag_trace) : row.dag_trace;
            }
          } catch (e) { }
          if (!dag || typeof dag !== 'object') dag = {};

          let activeStages = defaultStageIds;
          if (Array.isArray(dag)) {
            activeStages = dag.map(d => (d && d.stage) ? d.stage : String(d));
          } else if (Array.isArray(dag.stages) && dag.stages.length > 0) {
            activeStages = dag.stages.map(d => (d && typeof d === 'object' && d.stage) ? d.stage : String(d));
          }

          const rootCause = row.root_cause || (dag && !Array.isArray(dag) ? dag.root_event : null) || 'Unknown / Multiple Anomaly Sources';
          const stUpper = String(row.status || '').toUpperCase();
          const appUpper = String(row.approval_status || '').toUpperCase();
          const isPending = stUpper === 'PENDING' || appUpper === 'PENDING' || (stUpper !== 'IN_PROGRESS' && stUpper !== 'RESOLVED' && stUpper !== 'REJECTED' && (row.action_executed || '').includes('PENDING_APPROVAL'));
          const isResolved = stUpper === 'RESOLVED' || stUpper === 'CLOSED';
          const isRejected = stUpper === 'REJECTED' || appUpper === 'REJECTED';
          const isInProgress = !isPending && !isResolved && !isRejected && (stUpper === 'IN_PROGRESS' || stUpper === 'PENDING_VERIFICATION' || stUpper === 'APPROVED' || appUpper === 'APPROVED');

          const rowConfStr = parseFloat(row.confidence_score || 0).toFixed(1) + '%';
          const timelineEvents = (!Array.isArray(dag) && Array.isArray(dag.timeline)) ? dag.timeline : [];
          let groupedTimeline = [];
          let groupCount = 0;
          let prevPattern = null;
          let count = 0;
          let firstTime = '', lastTime = '';

          timelineEvents.forEach((item, tIdx) => {
            const rawTs = item.timestamp || item.time || '';
            let itemTime = rawTs;
            if (rawTs && !/^\d{2}:\d{2}:\d{2}$/.test(rawTs)) {
              const dt = new Date(rawTs);
              if (!isNaN(dt.getTime())) itemTime = dt.toLocaleTimeString();
            }
            const baseEvt = (item.event || '').replace(/PENDING_APPROVAL_ID_\d+/, 'PENDING_APPROVAL_AGGREGATED');
            if (prevPattern === baseEvt && baseEvt.includes('PENDING_APPROVAL_AGGREGATED')) {
              count++;
              groupCount++;
              lastTime = itemTime;
            } else {
              if (count > 1) {
                groupedTimeline.push({ text: `[${firstTime} - ${lastTime}] 📦 ${prevPattern} (Grouped ${count} Events, Confidence: ${rowConfStr})`, source: 'AI_SUPERVISOR' });
              } else if (prevPattern) {
                groupedTimeline.push({ text: `[${firstTime}] ${prevPattern}`, source: 'AI_SUPERVISOR' });
              }
              prevPattern = baseEvt;
              count = 1;
              firstTime = itemTime;
              lastTime = itemTime;
            }
            if (tIdx === timelineEvents.length - 1) {
              if (count > 1) {
                groupedTimeline.push({ text: `[${firstTime} - ${lastTime}] 📦 ${prevPattern} (Grouped ${count} Events, Confidence: ${rowConfStr})`, source: 'AI_SUPERVISOR' });
              } else {
                groupedTimeline.push({ text: `[${itemTime}] ${item.event || ''}`, source: item.source || 'AI_SUPERVISOR' });
              }
            }
          });

          const sevClass = (row.severity === 'CRITICAL' || row.severity === 'HIGH') ? 'bd-rd' : (row.severity === 'MEDIUM' ? 'bd-or' : 'bd-gr');
          const statusBadge = isPending
            ? '<span class="badge badge-warning" style="font-size:9.5px;font-weight:700;padding:2px 6px;">⚡ WAITING HITL APPROVAL</span>'
            : isResolved
              ? '<span class="badge badge-success" style="font-size:9.5px;font-weight:700;padding:2px 6px;">✔ RESOLVED (DUAL-EVIDENCE VERIFIED)</span>'
              : isInProgress
                ? '<span class="badge badge-info" style="font-size:9.5px;font-weight:700;padding:2px 6px;background:rgba(6,182,212,0.18);color:var(--cyan);border:1px solid rgba(6,182,212,0.4)">🔄 IN PROGRESS · RULE #6 VERIFYING</span>'
                : isRejected
                  ? '<span class="badge badge-danger" style="font-size:9.5px;font-weight:700;padding:2px 6px;">❌ REJECTED & ROLLED BACK</span>'
                  : `<span class="badge badge-info" style="font-size:9.5px;font-weight:700;padding:2px 6px;">${this._esc(row.status || 'TRIGGERED')}</span>`;

          const incIdNum = Number(row.incident_id) || 0;
          const appIdNum = Number(row.approval_id) || 0;
          const isDetailsOpen = this._expandedDetails.has(rowKey);
          const isStreamClosed = this._expandedStreams.has('closed:' + rowKey);

          // Check if stages use high-level labels (from seeder/python pipeline)
          const hasHighLevelStages = activeStages.some(st =>
            /ingest|causal|rca|policy|remediation|dispatch/i.test(st)
          );

          return `
            <div style="margin-bottom:20px;position:relative;background:rgba(15,23,42,0.6);border:1px solid var(--bd);border-radius:10px;padding:14px;box-shadow:0 4px 16px rgba(0,0,0,0.3)">
              <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;border-bottom:1px solid rgba(255,255,255,0.06);padding-bottom:10px;margin-bottom:12px">
                <div>
                  <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
                    <span style="font-size:13.5px;font-weight:800;color:var(--txt1)">Incident #${this._esc(row.incident_id || 'System')}</span>
                    ${appIdNum > 0 ? `<span class="badge bd-or" style="font-size:9.5px;font-weight:700">HITL #${appIdNum}</span>` : ''}
                    <span class="badge ${sevClass}" style="font-size:9.5px;font-weight:700">${this._esc(row.severity || 'MEDIUM')}</span>
                    ${statusBadge}
                  </div>
                  <div style="font-size:10.5px;color:var(--txt3);margin-top:2px">
                    <i class="fa-solid fa-clock" style="margin-right:4px"></i>${this._esc(timeStr)} · Host: <b>${this._esc(row.device_name || 'System / AI Core')}</b> (${this._esc(row.ip_address || '—')})
                  </div>
                </div>

                <div style="display:flex;gap:6px;align-items:center">
                  ${isPending ? `
                    <button class="btn btn-success btn-xs" style="font-weight:700;padding:4px 12px" onclick="Panels.exec_timeline.approve(${incIdNum}, ${appIdNum})"><i class="fa-solid fa-check" style="margin-right:4px"></i>Direct Approve</button>
                    <button class="btn btn-danger btn-xs" style="font-weight:700;padding:4px 12px" onclick="Panels.exec_timeline.openRejectModal(${incIdNum}, ${appIdNum})"><i class="fa-solid fa-xmark" style="margin-right:4px"></i>Direct Reject</button>
                  ` : ''}
                  <button class="btn btn-purple btn-xs" style="font-weight:700;padding:4px 10px" onclick="Panels.exec_timeline.viewSOP(${incIdNum})"><i class="fa-solid fa-file-waveform" style="margin-right:4px"></i>View SOP</button>
                  <button class="btn btn-ghost btn-xs" onclick="Panels.exec_timeline.toggleDetails('${this._esc(rowKey)}')"><i class="fa-solid fa-code" style="margin-right:4px"></i>Details</button>
                </div>
              </div>

              <!-- 8-Stage Pipeline Visualization -->
              <div style="margin-bottom:12px;background:var(--bg3);border:1px solid rgba(255,255,255,0.05);border-radius:8px;padding:10px">
                <div style="font-size:10px;font-weight:700;color:var(--txt3);text-transform:uppercase;margin-bottom:8px;display:flex;justify-content:space-between">
                  <span><i class="fa-solid fa-diagram-next" style="color:var(--cyan);margin-right:4px"></i>Execution Pipeline Stages (8 Stages)</span>
                  <span>Execution Latency: <b style="color:var(--cyan)">${row.execution_time_ms > 0 ? row.execution_time_ms + ' ms' : '—'}</b></span>
                </div>
                <div style="display:flex;gap:6px;overflow-x:auto;padding-bottom:4px">
                  ${pipelineStagesDef.map(s => {
                    const active = hasHighLevelStages ||
                      activeStages.includes(s.id) ||
                      (s.id === 'normalizer' && (activeStages.includes('parallel_gather') || activeStages.includes('normalizer'))) ||
                      (s.id === 'correlate' && (activeStages.includes('merge_engine') || activeStages.includes('correlate')));
                    const isSupervisor = s.id === 'AI Supervisor';
                    const isWaitingHitl = isPending && isSupervisor;
                    const isVerifyingRule6 = isInProgress && isSupervisor;
                    const isStageRejected = isRejected && isSupervisor;
                    const isDone = active && !isWaitingHitl && !isVerifyingRule6 && !isStageRejected;

                    const color = isDone ? 'var(--green)' : isWaitingHitl ? 'var(--orange)' : isVerifyingRule6 ? 'var(--cyan)' : isStageRejected ? 'var(--red)' : 'var(--txt3)';
                    const bg = isDone ? 'rgba(34,197,94,0.1)' : isWaitingHitl ? 'rgba(249,115,22,0.1)' : isVerifyingRule6 ? 'rgba(6,182,212,0.12)' : isStageRejected ? 'rgba(239,68,68,0.1)' : 'rgba(255,255,255,0.03)';
                    const border = isDone ? 'rgba(34,197,94,0.3)' : isWaitingHitl ? 'rgba(249,115,22,0.3)' : isVerifyingRule6 ? 'rgba(6,182,212,0.35)' : isStageRejected ? 'rgba(239,68,68,0.3)' : 'rgba(255,255,255,0.06)';
                    const statusText = isDone ? 'Completed ✔' : isWaitingHitl ? 'Waiting HITL ⏳' : isVerifyingRule6 ? 'Verifying Rule #6 🔄' : isStageRejected ? 'Rejected ✕' : 'Skipped ⏩';
                    return `
                      <div style="flex:1;min-width:105px;background:${bg};border:1px solid ${border};border-radius:6px;padding:6px 8px;font-size:10px" title="Stage: ${this._esc(s.label)} (${this._esc(statusText)})">
                        <div style="display:flex;align-items:center;gap:4px;color:${color};font-weight:700">
                          <i class="fa-solid ${s.icon}"></i> ${this._esc(s.label)}
                        </div>
                        <div style="font-size:9px;color:var(--txt3);margin-top:2px">${this._esc(statusText)}</div>
                      </div>
                    `;
                  }).join('')}
                </div>
              </div>

              <!-- Diagnosis & AI Decision -->
              <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(280px,1fr));gap:10px;margin-bottom:10px">
                <div style="background:rgba(2,132,199,0.08);border:1px solid rgba(2,132,199,0.2);border-radius:8px;padding:10px;font-size:11px">
                  <div style="font-weight:700;color:var(--cyan);margin-bottom:4px"><i class="fa-solid fa-crosshairs" style="margin-right:4px"></i>Root Cause Diagnosis</div>
                  <div style="color:var(--txt1);font-weight:600">${this._esc(rootCause)}</div>
                  <div style="font-size:10px;color:var(--txt3);margin-top:4px">Confidence Score: <b style="color:var(--green)">${parseFloat(row.confidence_score || 0).toFixed(2)}%</b> · Policy: <code>${this._esc(row.policy_name || 'AIOPS-POL-DEFAULT-01')}</code></div>
                </div>

                <div style="background:rgba(168,85,247,0.08);border:1px solid rgba(168,85,247,0.2);border-radius:8px;padding:10px;font-size:11px">
                  <div style="font-weight:700;color:var(--purple);margin-bottom:4px"><i class="fa-solid fa-robot" style="margin-right:4px"></i>AI Decision & Risk Evaluation</div>
                  <div style="color:var(--txt1);font-weight:600">${this._esc(row.action_executed || 'PENDING_HITL_APPROVAL')}</div>
                  <div style="font-size:10px;color:var(--txt3);margin-top:4px">Risk Score: <b style="color:${row.risk_score > 70 ? 'var(--orange)' : 'var(--green)'}">${Number(row.risk_score) || 75}/100</b> · Status: <b>${this._esc(row.status || 'TRIGGERED')}</b>${row.approval_status ? ` · HITL: <b>${this._esc(row.approval_status)}</b>` : ''}</div>
                </div>
              </div>

              <!-- Correlated Events Stream -->
              ${groupedTimeline.length > 0 ? `
                <div style="margin-bottom:10px">
                  <div style="display:flex;align-items:center;justify-content:space-between;cursor:pointer" onclick="Panels.exec_timeline.toggleStream('${this._esc(rowKey)}')">
                    <span style="font-size:10.5px;font-weight:700;color:var(--txt2)"><i class="fa-solid fa-list-check" style="color:var(--purple);margin-right:6px"></i>Correlated Events Timeline (${groupedTimeline.length} Stream Items${groupCount > 0 ? `, 📦 ${groupCount} Aggregated` : ''})</span>
                    <span style="font-size:10px;color:var(--cyan)"><i class="fa-solid fa-chevron-down"></i> Toggle Stream</span>
                  </div>
                  <div id="exec-events-${this._esc(rowKey)}" style="display:${isStreamClosed ? 'none' : 'block'};background:var(--bg3);border:1px solid var(--border);border-radius:6px;padding:8px 12px;margin-top:6px;font-family:monospace;font-size:10.5px;color:var(--cyan2);line-height:1.6;max-height:180px;overflow-y:auto">
                    ${groupedTimeline.map(item => `<div>• ${this._esc(item.text)}</div>`).join('')}
                  </div>
                </div>
              ` : ''}

              <!-- Raw Inspector Collapsible -->
              <div id="exec-raw-${this._esc(rowKey)}" style="display:${isDetailsOpen ? 'block' : 'none'};margin-top:10px;background:rgba(0,0,0,0.6);border:1px solid var(--border);border-radius:6px;padding:10px;font-family:monospace;font-size:10px;color:var(--txt2);white-space:pre-wrap;max-height:300px;overflow:auto">
                <div><b>Reasoning DAG:</b> ${this._esc(row.reasoning_dag || '{}')}</div>
                <div style="margin-top:6px"><b>Reasoning Trace:</b> ${this._esc(row.reasoning_trace || '{}')}</div>
                <div style="margin-top:6px"><b>Policy Trace:</b> ${this._esc(row.policy_trace || '{}')}</div>
                ${row.llm_response ? `<div style="margin-top:6px"><b>LLM Summary:</b> ${this._esc(row.llm_response)}</div>` : ''}
              </div>
            </div>
          `;
        }).join('');

        container.innerHTML = kpiHeader + '<div style="position:relative;padding-left:20px;border-left:2px solid var(--cyan)">' + eventsCards + '</div>';
      },
});
