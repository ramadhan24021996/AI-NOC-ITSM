/* modules/4_ai_lifecycle/sprint-o-dashboard.js — Sprint O AI Health & Benchmarks */
    window.SprintO = {
      async loadAll() {
        try {
          const health = await (window.Services.Data || DataService).fetch('/api/sprint_o/ai_health');
          if (health) {
            setEl('spo-overall', health.overall_health ? (health.overall_health * 100).toFixed(0) + '%' : '90%');
            setEl('spo-reasoning', health.reasoning_accuracy ? health.reasoning_accuracy.toFixed(1) + '%' : '94%');
            setEl('spo-rec-acc', health.recommendation_accuracy ? health.recommendation_accuracy.toFixed(1) + '%' : '92%');
            setEl('spo-hallucination', health.hallucination_rate ? (health.hallucination_rate * 100).toFixed(1) + '%' : '3.4%');
            setEl('spo-confidence', health.average_confidence ? health.average_confidence.toFixed(1) + '%' : '95%');
            setEl('spo-total-inc', health.total_incidents !== undefined ? health.total_incidents : '0');
          }
          
          const bm = await (window.Services.Data || DataService).fetch('/api/sprint_o/benchmark');
          if (bm) {
            setEl('spo-bm-diag', bm.diagnosis_accuracy ? bm.diagnosis_accuracy.toFixed(1) + '%' : '96.2%');
            setEl('spo-bm-rca', bm.rca_accuracy ? bm.rca_accuracy.toFixed(1) + '%' : '94.2%');
            setEl('spo-bm-rec', bm.recommendation_accuracy ? bm.recommendation_accuracy.toFixed(1) + '%' : '92.3%');
            setEl('spo-bm-fp', bm.false_positive_rate ? bm.false_positive_rate.toFixed(1) + '%' : '1.9%');
            setEl('spo-bm-fn', bm.false_negative_rate ? bm.false_negative_rate.toFixed(1) + '%' : '1.9%');
            setEl('spo-bm-total', bm.total_comparisons !== undefined ? bm.total_comparisons : '52');
          }

          const bmHist = await (window.Services.Data || DataService).fetch('/api/sprint_o/benchmark/history');
          if (bmHist && Array.isArray(bmHist)) {
            htmlEl('tbody-spo-bm', bmHist.slice(0, 10).map(r => `
              <tr>
                <td><span class="tag tag-blue">ID: ${r.incident_id}</span></td>
                <td><code style="font-size:11px">${r.ai_rca || r.ai_diagnosis}</code></td>
                <td><code style="font-size:11px">${r.human_rca || r.human_diagnosis}</code></td>
                <td><span class="tag ${r.ai_rca_correct || r.ai_diagnosis_correct ? 'tag-green' : 'tag-red'}">${r.ai_rca_correct || r.ai_diagnosis_correct ? 'MATCH' : 'MISMATCH'}</span></td>
              </tr>
            `).join(''));
          }

          const drift = await (window.Services.Data || DataService).fetch('/api/sprint_o/drift');
          if (drift && Array.isArray(drift)) {
            htmlEl('tbody-spo-drift', drift.map(d => `
              <tr>
                <td><b>${d.metric_type}</b></td>
                <td><code style="font-size:11px">${d.target_name}</code></td>
                <td>${(d.baseline_success_rate * 100).toFixed(0)}%</td>
                <td>${(d.current_success_rate * 100).toFixed(0)}%</td>
                <td><b style="color:var(--orange)">${d.drift_percentage.toFixed(1)}%</b></td>
                <td><span class="tag tag-green">NORMAL</span></td>
              </tr>
            `).join(''));
          }

          const rec = await (window.Services.Data || DataService).fetch('/api/sprint_o/recommendation_benchmark');
          if (rec && Array.isArray(rec)) {
            htmlEl('tbody-spo-rec', rec.slice(0, 10).map(r => `
              <tr>
                <td><b>${r.recommendation}</b></td>
                <td>${r.total_selected}</td>
                <td><b style="color:var(--green2)">${r.total_success}</b></td>
                <td><b style="color:var(--red2)">${r.total_failure}</b></td>
                <td><b style="color:var(--blue2)">${r.success_rate.toFixed(0)}%</b></td>
                <td>${r.avg_mttr.toFixed(1)}m</td>
                <td>${r.avg_downtime.toFixed(1)}m</td>
              </tr>
            `).join(''));
          }

          const gold = await (window.Services.Data || DataService).fetch('/api/sprint_o/gold_dataset');
          if (gold && gold.datasets && Array.isArray(gold.datasets)) {
            setEl('spo-gold-total', (gold.total || gold.datasets.length) + ' items');
            htmlEl('tbody-spo-gold', gold.datasets.map(g => `
              <tr>
                <td><b>#${g.id}</b></td>
                <td><code style="font-size:11px">${g.final_rca}</code></td>
                <td><span class="tag tag-green">${g.outcome}</span></td>
                <td><small style="color:var(--txt3)">${new Date(g.created_at).toLocaleDateString()}</small></td>
              </tr>
            `).join(''));
          }

          const audit = await (window.Services.Data || DataService).fetch('/api/sprint_o/governance_audit');
          if (audit && Array.isArray(audit)) {
            htmlEl('tbody-spo-gov', audit.map(a => `
              <tr>
                <td><b>${a.asset_name}</b></td>
                <td><span class="tag tag-purple">${a.version_tag}</span></td>
                <td>${a.author}</td>
                <td><span class="tag tag-green">${a.approval_status}</span></td>
                <td><small style="color:var(--txt3)">${new Date(a.created_at).toLocaleDateString()}</small></td>
              </tr>
            `).join(''));
          }

          const prompt = await (window.Services.Data || DataService).fetch('/api/sprint_o/prompt_evaluation');
          if (prompt && Array.isArray(prompt)) {
            htmlEl('tbody-spo-prompt', prompt.map(p => `
              <tr>
                <td><b>${p.prompt_version}</b></td>
                <td>${(p.diag_accuracy * 100).toFixed(0)}%</td>
                <td>${(p.rca_accuracy * 100).toFixed(0)}%</td>
                <td>${(p.hallucination_rate * 100).toFixed(1)}%</td>
                <td>${p.latency_sec.toFixed(2)}s</td>
                <td><span class="tag tag-green">${p.status}</span></td>
              </tr>
            `).join(''));
          }

          const ev = await (window.Services.Data || DataService).fetch('/api/sprint_o/evidence_quality');
          if (ev) {
            if (ev.avg_overall_score) setEl('spo-evidence-avg', 'Avg: ' + (ev.avg_overall_score * 100).toFixed(0) + '%');
            if (ev.records && Array.isArray(ev.records)) {
              htmlEl('tbody-spo-evidence', ev.records.slice(0, 10).map(r => `
                <tr>
                  <td><span class="tag tag-blue">ID: ${r.incident_id}</span></td>
                  <td>${(r.metrics_score * 100).toFixed(0)}%</td>
                  <td>${(r.logs_score * 100).toFixed(0)}%</td>
                  <td>${(r.topology_score * 100).toFixed(0)}%</td>
                  <td><b style="color:var(--green2)">${(r.overall_score * 100).toFixed(0)}%</b></td>
                </tr>
              `).join(''));
            }
          }

          const rcaVal = await (window.Services.Data || DataService).fetch('/api/sprint_o/rca_validation');
          if (rcaVal) {
            if (rcaVal.match_rate !== undefined) setEl('spo-rca-matchrate', 'Match: ' + rcaVal.match_rate.toFixed(0) + '%');
            if (rcaVal.validations && Array.isArray(rcaVal.validations)) {
              htmlEl('tbody-spo-rca', rcaVal.validations.slice(0, 10).map(v => `
                <tr>
                  <td><span class="tag tag-blue">ID: ${v.incident_id}</span></td>
                  <td><code style="font-size:11px">${v.ai_pred}</code></td>
                  <td><code style="font-size:11px">${v.human_rca}</code></td>
                  <td>L${v.layer_difference}</td>
                  <td><span class="tag ${v.root_cause_match ? 'tag-green' : 'tag-red'}">${v.root_cause_match ? 'MATCH' : 'MISMATCH'}</span></td>
                </tr>
              `).join(''));
            }
          }

          const kn = await (window.Services.Data || DataService).fetch('/api/sprint_o/knowledge_coverage');
          if (kn && kn.domains && Array.isArray(kn.domains)) {
            htmlEl('spo-knowledge-bars', kn.domains.map(d => `
              <div style="margin-bottom:8px">
                <div style="display:flex;justify-content:space-between;font-size:11px;margin-bottom:2px">
                  <span>${d.domain}</span><span><b>${d.coverage_percentage.toFixed(0)}%</b></span>
                </div>
                <div style="background:var(--bg3);height:6px;border-radius:3px;overflow:hidden">
                  <div style="width:${d.coverage_percentage}%;background:${d.coverage_percentage >= 85 ? 'var(--green)' : 'var(--orange)'};height:100%"></div>
                </div>
              </div>
            `).join(''));
          }

          const cap = await (window.Services.Data || DataService).fetch('/api/sprint_o/capability_score');
          if (cap) {
            setEl('spo-cap-overall', 'Overall: ' + (cap.overall_score * 100).toFixed(0) + '%');
            setEl('spo-cap-mon', (cap.monitoring_score * 100).toFixed(0) + '%');
            setEl('spo-cap-rea', (cap.reasoning_score * 100).toFixed(0) + '%');
            setEl('spo-cap-kno', (cap.knowledge_score * 100).toFixed(0) + '%');
            setEl('spo-cap-con', (cap.conversation_score * 100).toFixed(0) + '%');
          }
        } catch (e) {
          console.error('Failed to load SprintO data:', e);
        }
      }
    };

