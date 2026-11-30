/* modules/1_overview/overview-kpi.js — Overview KPI & forecast cards */
(function () {
  'use strict';
  if (window.Panels && window.Panels.overview) {
    Object.assign(window.Panels.overview, {
  _renderKPI(devices, incidents, health, kpis, aiStats, hostMetrics, q, s, govMetrics) {
          const active = incidents.filter(i => i.status !== 'RESOLVED' && i.status !== 'CLOSED' && i.status !== 'SOLVED VERIFIED');
          const critical = active.filter(i => i.severity === 'CRITICAL' || i.severity === 'HIGH');
          const gKpi = kpis || {};
          const gov = govMetrics || {};
          window.GlobalState.kpi = { ...window.GlobalState.kpi, ...gKpi };
          window.GlobalState.incidents = incidents;

          const fmtSize = (bytes) => {
            if (!bytes || bytes <= 0) return '0 B';
            const units = ['B', 'KB', 'MB', 'GB', 'TB'];
            let i = 0; let size = bytes;
            while (size >= 1024 && i < units.length - 1) { size /= 1024; i++; }
            return size.toFixed(1) + ' ' + units[i];
          };

          // Health Score
          const healthScore = Number(health?.health_score || 0);
          setEl('kpi-health', healthScore + ' / 100');
          setEl('kpi-health-s', (health?.status || 'UNKNOWN') + (health?.auditor_version ? ' · Auditor ' + health.auditor_version : ''));

          // Device Badges
          (window.Services.Data || DataService)._updateDeviceBadges(devices);

          // 1. Dead Widget Fix: MTTR / MTTD / MTBF (#widget-mttr)
          const decMs = Math.round(parseFloat(aiStats?.avg_decision_time_ms || 0));
          const mttrMin = parseFloat(gKpi.avg_resolution_time_min || 0);
          const mttdMin = parseFloat(gKpi.mttd_min || 0);
          const mtbfHrs = parseFloat(gKpi.mtbf_hours || 0);
          setEl('kpi-mttr', mttrMin > 0 ? `MTTR: ${mttrMin.toFixed(1)}m` : 'MTTR: 0.0m');
          const mttdText = mttdMin > 0 ? `${mttdMin.toFixed(1)}m` : (decMs > 0 ? `${(decMs / 1000).toFixed(1)}s` : '0.0m');
          const mtbfText = mtbfHrs > 0 ? `${Math.round(mtbfHrs)}h` : '720h+';
          setEl('kpi-mttd-sub', `MTTD: ${mttdText} · MTBF: ${mtbfText}`);

          // 2. Dead Widget Fix: Availability & SLA (#widget-avail)
          const onlineDevs = devices.filter(d => d.online || d.status === 'ONLINE').length;
          const availNum = devices.length > 0 ? (onlineDevs / devices.length) * 100 : 0;
          setEl('kpi-avail', devices.length > 0 ? availNum.toFixed(1) + '%' : '—');
          const slaRate = parseFloat(gKpi.sla_compliance_rate || 0);
          const totalResolved = Number(gKpi.total_resolved || 0);
          if (totalResolved > 0) {
            setEl('kpi-sla-sub', `SLA ${slaRate.toFixed(1)}% · ${slaRate >= 99.0 ? 'TARGET 99% PASSED' : 'BELOW TARGET (99%)'}`);
          } else if (devices.length > 0) {
            setEl('kpi-sla-sub', `Uptime ${availNum.toFixed(1)}% · ${availNum >= 99.0 ? 'SLA TARGET PASSED' : 'FLEET DEGRADED'}`);
          } else {
            setEl('kpi-sla-sub', 'Belum ada perangkat terdaftar');
          }

          // 3. Dead Widget Fix: AI Confidence & Autonomous Success Rate (#widget-aiconf)
          let safeConf = parseFloat(aiStats?.avg_confidence || gov.average_confidence || 0);
          if (safeConf > 100) safeConf = (safeConf >= 1000) ? Math.min(100, safeConf / 100) : 100;
          setEl('kpi-aiconf', Math.round(safeConf) + '%');
          setEl('kpi-ailatency', decMs > 0 ? `(~${decMs}ms)` : '');
          const autoDec = Number(gov.autonomous_decisions || 0);
          const autoSucc = parseFloat(gov.autonomous_success_rate || 0);
          if (autoDec > 0) {
            setEl('kpi-aisuc-sub', `Autonomous Success ${autoSucc.toFixed(1)}% (${autoDec} decisions)`);
          } else {
            const classifAcc = parseFloat(aiStats?.classif_accuracy || 0);
            setEl('kpi-aisuc-sub', classifAcc > 0 ? `Accuracy ${classifAcc.toFixed(1)}% · 0 Auto-Exec` : 'Autonomous Engine Ready (0 exec)');
          }

          const todayString = new Date(Date.now() - serverTimeOffset).toISOString().slice(0, 10);
          const ticketsToday = incidents.filter(i => {
            const ts = i.timestamp || i.created_at || '';
            return ts.startsWith(todayString);
          }).length;
          setEl('kpi-ticket', ticketsToday);

          // Active Incidents & HITL Summary
          const activeCountFromList = incidents.filter(i => {
            const st = String(i.status || '').toUpperCase();
            return st !== 'RESOLVED' && st !== 'CLOSED' && st !== 'SOLVED VERIFIED';
          }).length;
          const incidentCount = Math.max(window.GlobalState.kpi?.active_events || 0, activeCountFromList, active.length);
          setEl('kpi-incidents', incidentCount);
          setEl('kpi-incidents-s', incidentCount > 0 ? '↓ ' + incidentCount + ' active incidents' : '✓ No active incidents');
          const hitlPendingCount = Math.max(
            Number(gov.pending_approvals || 0),
            incidents.filter(i => {
              const st = String(i.status || '').toUpperCase();
              return st === 'HITL_QUEUED' || st === 'PENDING_APPROVAL' || st === 'APPROVAL_REQUIRED';
            }).length
          );
          const rollbackCount = Number(gov.rollback_count || 0);
          setEl('kpi-hitl-pending', hitlPendingCount);
          setEl('kpi-hitl-sub', hitlPendingCount > 0 ? `${hitlPendingCount} Perlu Persetujuan · ${rollbackCount} Rollbacks` : `${rollbackCount} Rollbacks · ZERO RISK SAFEGUARD`);

          // 4. Dead Widget Fix: RAG 2.0 & Vector Coverage (#widget-rag-summary)
          const ragCount = Number(aiStats?.rag_count || 0);
          const ragBytes = Number(s?.rag_vectors_size || 0);
          setEl('kpi-ragcov', `${ragCount.toLocaleString('id-ID')} Vectors`);
          setEl('kpi-rag-sub', `pgvector: ${fmtSize(ragBytes)} · ${ragCount > 0 ? 'INDEXED READY' : 'EMPTY INDEX'}`);

          // 5. Dead Widget Fix: AI Cost & Usage (#widget-ai-cost)
          const models = Array.isArray(aiStats?.models) ? aiStats.models : [];
          const enabledModels = models.filter(m => m && m.enabled);
          const cloudModels = enabledModels.filter(m => {
            const u = String(m.url || '').toLowerCase();
            return u && !u.includes('localhost') && !u.includes('127.0.0.1') && !u.includes('ollama') && !u.includes('local');
          });
          if (enabledModels.length === 0) {
            setEl('kpi-aicost-val', '$0.00');
            setEl('kpi-aicost-sub', 'Heuristic Fallback (0 External LLM)');
          } else if (cloudModels.length === 0) {
            setEl('kpi-aicost-val', '$0.00 (Local)');
            setEl('kpi-aicost-sub', `${enabledModels.length} Local Model: ${aiStats?.active_names || 'Active'}`);
          } else {
            setEl('kpi-aicost-val', `${enabledModels.length} Model Aktif`);
            setEl('kpi-aicost-sub', `${aiStats?.active_names || `${cloudModels.length} Cloud / ${enabledModels.length - cloudModels.length} Local`}`);
          }

          // 6. Dead Widget Fix: Production Readiness (#widget-prod-readiness) & Active Observer (#widget-active-observer)
          const prodEl = document.getElementById('kpi-prod-val');
          if (healthScore >= 85) {
            setEl('kpi-prod-val', 'PASSED');
            if (prodEl) prodEl.style.color = 'var(--green2)';
            setEl('kpi-prod-sub', `Score: ${healthScore} / 100 READY`);
          } else if (healthScore >= 50) {
            setEl('kpi-prod-val', 'DEGRADED');
            if (prodEl) prodEl.style.color = 'var(--orange2)';
            setEl('kpi-prod-sub', `Score: ${healthScore} / 100 · Cek Komponen`);
          } else {
            setEl('kpi-prod-val', 'NOT READY');
            if (prodEl) prodEl.style.color = 'var(--red2)';
            setEl('kpi-prod-sub', `Score: ${healthScore} / 100 CRITICAL`);
          }

          const comps = health?.components || health?.checks || {};
          const ingestOk = ((comps['Ingestion'] || {}).status || 'OK') === 'OK';
          const obsEl = document.getElementById('kpi-observer-val');
          if (ingestOk && devices.length > 0) {
            setEl('kpi-observer-val', 'ACTIVE');
            if (obsEl) obsEl.style.color = 'var(--purple2)';
            setEl('kpi-observer-sub', `${onlineDevs}/${devices.length} Agents Monitored 24/7`);
          } else if (devices.length > 0) {
            setEl('kpi-observer-val', 'DEGRADED');
            if (obsEl) obsEl.style.color = 'var(--orange2)';
            setEl('kpi-observer-sub', `Ingestor Warning · ${onlineDevs}/${devices.length} Online`);
          } else {
            setEl('kpi-observer-val', ingestOk ? 'STANDBY' : 'OFFLINE');
            if (obsEl) obsEl.style.color = ingestOk ? 'var(--cyan)' : 'var(--red2)';
            setEl('kpi-observer-sub', 'Menunggu koneksi agen pertama');
          }

          // Executive Analytics Card
          setEl('ov-exec-sla', totalResolved > 0 ? slaRate.toFixed(2) + '%' : availNum.toFixed(1) + '%');
          setEl('ov-exec-mttr', mttrMin > 0 ? Math.round(mttrMin) + 'm' : '0m');
          const hitlAutoRate = autoDec > 0 ? Math.max(0, 100 - parseFloat(gov.escalation_rate || 0)) : safeConf;
          setEl('ov-exec-hitl', Math.round(hitlAutoRate) + '%');

          // Update Runtime Engine Monitor
          setEl('kpi-crit-alert', critical.length);
          setEl('kpi-crit-sub', critical.length > 0 ? 'Perlu tindakan segera' : 'Sistem aman');
          setEl('kpi-storage-val', Math.round(hostMetrics?.disk || 0) + '%');
          setEl('kpi-storage-sub', 'Telemetri Disk');
          setEl('kpi-cpu-val', Math.round(hostMetrics?.cpu || 0) + '%');
          setEl('kpi-cpu-sub', 'Rata-rata cluster');
          setEl('kpi-ram-val', Math.round(hostMetrics?.ram || 0) + '%');
          setEl('kpi-ram-sub', 'Telemetri RAM');
          const pgComp = comps['PostgreSQL'] || {};
          const pgOk = pgComp.status ? pgComp.status === 'OK' : (health?.status === 'HEALTHY');
          const dbSizeStr = s && s.db_size > 0 ? ' · ' + fmtSize(s.db_size) : '';
          setEl('kpi-db-val', pgOk ? 'ONLINE' : 'ERROR');
          setEl('kpi-db-sub', 'PostgreSQL ' + (pgOk ? 'OK' + dbSizeStr : 'Koneksi Gagal'));

          if (q) {
            const totalPending = (q.metrics_queue_size || 0) + (q.logs_queue_size || 0) + (q.events_queue_size || 0);
            setEl('ov-queue-val', totalPending + ' pending');
            if (q.dlq_rate_5s > 0) htmlEl('ov-queue-sub', '<span style="color:var(--red2)">' + _esc(q.dlq_rate_5s) + ' in DLQ</span>');
            else htmlEl('ov-queue-sub', 'Redis Streams OK');
          }
          if (s) {
            setEl('ov-redis-val', fmtSize(s.redis_memory));
            setEl('ov-redis-sub', 'Memory Used');
          } else {
            setEl('ov-redis-val', 'Error');
            setEl('ov-redis-sub', 'Gagal memuat');
          }

          const onlineDevices = devices.filter(d => d.online || d.status === 'ONLINE').length;
          setEl('kpi-active-sessions', onlineDevices);
          setEl('kpi-active-sub', 'Node Online');

          // Charts
          this._renderIncidentChart();
          this._renderLayerChart(devices);
          
          // Render Additional Widgets
          this._renderAdditionalWidgets(incidents, aiStats, devices, q);
        },

  _renderForecastAndSecurity(incidents, aiStats, devices = [], q = null) {
          // Prediction Widget (AI Incident Risk Forecast based on incident velocity, active criticals & offline fleet ratio)
          const nowMs = Date.now();
          const oneHourAgo = nowMs - 3600 * 1000;
          const activeIncs = (incidents || []).filter(i => {
            const st = String(i.status || '').toUpperCase();
            return st !== 'RESOLVED' && st !== 'CLOSED' && st !== 'SOLVED VERIFIED';
          });
          const critActive = activeIncs.filter(i => {
            const sv = String(i.severity || i.flag || '').toUpperCase();
            return sv === 'CRITICAL' || sv === 'HIGH' || sv.includes('CRITICAL');
          }).length;
          const recent1h = (incidents || []).filter(i => {
            const t = Date.parse(i.timestamp || i.created_at || '');
            return !isNaN(t) && t >= oneHourAgo;
          }).length;
          const totalDevs = Array.isArray(devices) ? devices.length : 0;
          const offlineDevs = totalDevs > 0 ? devices.filter(d => !(d.online || d.status === 'ONLINE')).length : 0;
          const offlinePct = totalDevs > 0 ? (offlineDevs / totalDevs) * 100 : 0;
          const dlqCount = Number(q?.dlq_rate_5s || 0);

          // Weighted Incident Risk Probability (0% - 98%), distinct from AI model confidence!
          let riskProb = Math.min(98,
            (critActive * 18) +
            (Math.max(0, activeIncs.length - critActive) * 8) +
            (recent1h * 10) +
            (offlinePct * 0.35) +
            (dlqCount > 0 ? 12 : 0)
          );
          if (activeIncs.length === 0 && offlineDevs === 0 && recent1h === 0) {
            riskProb = 5.0;
          }
          const riskLevel = riskProb >= 65 ? 'HIGH' : riskProb >= 30 ? 'MODERATE' : 'LOW';
          const probEl = document.getElementById('ov-ai-prob');
          setEl('ov-ai-prob', `${riskProb.toFixed(1)}% (${riskLevel})`);
          if (probEl) {
            probEl.style.color = riskLevel === 'HIGH' ? 'var(--red2)' : riskLevel === 'MODERATE' ? 'var(--orange2)' : 'var(--green2)';
          }
          const modelConf = parseFloat(aiStats?.avg_confidence || 0).toFixed(1);
          if (riskLevel === 'HIGH') {
            setEl('ov-ai-forecast', `Risiko eskalasi tinggi: ${critActive} insiden kritis aktif, ${recent1h} event dalam 1 jam terakhir, dan ${offlineDevs}/${totalDevs} agen offline (AI Confidence: ${modelConf}%). Disarankan mitigasi proaktif.`);
          } else if (riskLevel === 'MODERATE') {
            setEl('ov-ai-forecast', `Terdeteksi ${activeIncs.length} insiden aktif (${recent1h} dalam 1 jam terakhir) dan ${offlineDevs} perangkat offline. Pantau antrean verifikasi Rule #6 (AI Confidence: ${modelConf}%).`);
          } else {
            setEl('ov-ai-forecast', `Laju anomali rendah (${activeIncs.length} insiden aktif, ${totalDevs - offlineDevs}/${totalDevs} agen online). Infrastruktur stabil dengan kesiapan diagnosis AI ${modelConf}%.`);
          }

          // Security Event Widget
          const secIncidents = (incidents || []).filter(i => (i.flag || '').includes('SECURITY') || (i.flag || '').includes('HIGH') || (i.severity || '').toUpperCase() === 'CRITICAL');
          if (secIncidents.length > 0) {
            const latest = secIncidents[0];
            const msg = latest.evidence ? String(latest.evidence).substring(0, 50) : (latest.flag || 'Unknown Threat');
            htmlEl('ov-sec-event', `<i class="fa-solid fa-triangle-exclamation" style="font-size:32px; color:var(--red); margin-bottom:10px; display:block;"></i>
              <strong style="color:var(--red)">Deteksi Aktif: ${_esc(msg)}</strong><br/>
              <span style="color:var(--txt3);font-size:10px">${_esc(timeSince(latest.timestamp || latest.created_at))} pada ${_esc(latest.device_name || 'Network')}</span>`);
          } else {
            htmlEl('ov-sec-event', `<i class="fa-solid fa-shield-halved" style="font-size:32px; color:var(--green); margin-bottom:10px; display:block;"></i>
              Pemindaian IDS/IPS aktif. Tidak ada anomali terdeteksi.`);
          }
        },

  async _renderAdditionalWidgets(incidents, aiStats, devices = [], q = null) {
          this._renderForecastAndSecurity(incidents, aiStats, devices, q);

          // Login & Audit Activity (Async fetch to avoid blocking KPI)
          try {
            let logs = await (window.Services.Data || DataService).fetch('/api/rbac/audit_logs');
            if (!logs || !Array.isArray(logs)) logs = await (window.Services.Data || DataService).fetch('/api/system/audits');
            if (logs && Array.isArray(logs)) {
              
              // Login Activity
              const logins = logs.filter(l => l.action === 'LOGIN').slice(0, 5);
              const loginHtml = logins.length > 0 ? logins.map(l => 
                `<li><div style="display:flex; justify-content:space-between"><span><strong style="color:var(--cyan)">${_esc(l.username || 'System')}</strong> login via ${_esc(l.ip_address || '127.0.0.1')}</span> <span style="color:var(--txt3)">${_esc(timeSince(l.created_at || l.timestamp))}</span></div></li>`
              ).join('') : '<li style="color:var(--txt3);text-align:center;padding:10px;">Belum ada aktivitas login</li>';
              htmlEl('ov-login-list', loginHtml);

              // System Audit (other actions)
              const audits = logs.filter(l => l.action !== 'LOGIN').slice(0, 5);
              const auditHtml = audits.length > 0 ? audits.map(l => 
                `<li><div style="display:flex; justify-content:space-between"><span><strong style="color:var(--blue)">[${_esc(l.action || 'AUDIT')}]</strong> ${_esc(String(l.details || 'System audit event').substring(0, 30))}...</span> <span style="color:var(--txt3)">${_esc(timeSince(l.created_at || l.timestamp))}</span></div></li>`
              ).join('') : '<li style="color:var(--txt3);text-align:center;padding:10px;">Belum ada jejak audit</li>';
              htmlEl('ov-audit-list', auditHtml);
            }
          } catch (e) {
            console.error('Failed to load audits', e);
          }
        }
    });
  }
})();
