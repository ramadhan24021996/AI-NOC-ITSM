/* modules/4_ai_lifecycle/training-queue.js — Training queue table & loss chart */
(function () {
  'use strict';
  if (window.Panels && window.Panels.training) {
    Object.assign(window.Panels.training, {
  async load() {
          this.init();
          try {
            const searchQ = (document.getElementById('tr-search-inp')?.value || '').trim();
            const statusFilter = (document.getElementById('tr-status-select')?.value || '').trim();
            const params = new URLSearchParams();
            if (statusFilter) params.set('status', statusFilter);
            if (searchQ) params.set('q', searchQ);
            const qs = params.toString() ? `?${params.toString()}` : '';

            const resp = await this._authFetch(`/api/feedback/stats${qs}`);
            if (!resp.ok) {
              console.warn('Failed to fetch feedback stats:', resp.status);
              return;
            }
            const stats = await resp.json();
            if (!stats) return;
            this._lastStats = stats;

            const correct = Number(stats.correct_count || 0);
            const incorrect = Number(stats.incorrect_count || 0);
            const pending = Number(stats.pending_count || 0);
            const accuracy = stats.accuracy_rate !== undefined && stats.accuracy_rate !== null
              ? Number(stats.accuracy_rate).toFixed(1) + '%'
              : '0.0%';
            const vecCount = Number(stats.rag_count || 0);
            const kbCount = Number(stats.kb_count || 0);
            const totalKnowledge = stats.total_knowledge !== undefined
              ? Number(stats.total_knowledge)
              : (vecCount + kbCount);

            setEl('tr-correct', correct);
            setEl('tr-incorrect', incorrect);
            setEl('tr-pending', pending);
            setEl('tr-accuracy', accuracy);
            setEl('tr-rag', totalKnowledge);

            const ragEl = document.getElementById('tr-rag');
            if (ragEl) {
              ragEl.title = `${vecCount} PGVector Embeddings + ${kbCount} Local/Taught KB Rules`;
            }
            const ragStatusEl = document.getElementById('tr-rag-status-text');
            if (ragStatusEl) {
              ragStatusEl.textContent = `Active (${vecCount} Vector + ${kbCount} KB Rules) · Mode: Continuous Learning & HITL Approval Gate`;
            }

            const queueLen = Array.isArray(stats.queue) ? stats.queue.length : 0;
            setEl('bdg-training', pending > 0 ? pending : queueLen);

            this.renderQueue(stats);
            this._updateChart(stats);
          } catch (err) {
            console.error('Error loading training panel:', err);
          }
        },

  renderQueue(stats) {
          const list = document.getElementById('tr-feedback-list');
          if (!list || !stats) return;

          const searchQ = (document.getElementById('tr-search-inp')?.value || '').trim().toLowerCase();
          const statusFilter = (document.getElementById('tr-status-select')?.value || '').trim();
          const rawQueue = Array.isArray(stats.queue) ? stats.queue : [];

          this._queueMap = {};
          rawQueue.forEach(inc => {
            if (inc && inc.incident_id !== undefined) {
              this._queueMap[String(inc.incident_id)] = inc;
            }
          });

          let queueItems = rawQueue.filter(inc => !this._skippedIds.has(String(inc.incident_id)));
          if (searchQ) {
            queueItems = queueItems.filter(inc =>
              String(inc.incident_id).includes(searchQ) ||
              String(inc.device_name || '').toLowerCase().includes(searchQ) ||
              String(inc.flag || '').toLowerCase().includes(searchQ) ||
              String(inc.evidence || '').toLowerCase().includes(searchQ) ||
              String(inc.action || '').toLowerCase().includes(searchQ)
            );
          }
          if (statusFilter) {
            queueItems = queueItems.filter(inc => inc.status === statusFilter);
          }

          setEl('tr-queue-count', queueItems.length);
          this._updateSkipButton();

          list.innerHTML = queueItems.map(inc => {
            const rawConf = Number(inc.confidence);
            const confVal = Number.isFinite(rawConf) && rawConf > 0
              ? Math.round(rawConf <= 1 ? rawConf * 100 : rawConf)
              : 0;
            const confText = confVal > 0 ? `${confVal}%` : '-';

            const deviceName = this._esc(inc.device_name || 'SYSTEM');
            const flag = this._esc(inc.flag || 'UNKNOWN');
            const incId = parseInt(inc.incident_id, 10) || 0;
            const traceRaw = String(inc.trace_id || '');
            const traceTitle = this._esc(traceRaw || '-');
            const traceShort = traceRaw ? `${this._esc(traceRaw.substring(0, 10))}...` : '-';

            const evidenceText = inc.evidence
              ? this._esc(inc.evidence)
              : '<span style="color:var(--txt3);font-style:italic;font-weight:400">Tidak ada rincian telemetri / payload.</span>';
            const actionText = inc.action
              ? this._esc(inc.action)
              : '<span style="color:var(--txt3);font-style:italic;font-weight:400">Belum ada hasil analisis AI.</span>';

            const status = inc.status || 'PENDING_REVIEW';
            const statusBadge = status === 'APPROVED'
              ? '<span class="tag tag-green">APPROVED</span>'
              : status === 'PENDING_APPROVAL'
                ? '<span class="tag tag-orange"><i class="fa-solid fa-hourglass-half"></i> PENDING APPROVAL</span>'
                : status === 'REJECTED'
                  ? '<span class="tag tag-red">REJECTED</span>'
                  : '<span class="tag tag-gray">PENDING REVIEW</span>';

            const supervisorActions = status === 'PENDING_APPROVAL' ? `
              <button class="btn btn-warning btn-sm" style="padding:4px 12px" data-fb-action="approve" data-incident-id="${incId}"><i class="fa-solid fa-user-check" style="margin-right:4px"></i>Persetujuan Reviewer (Approve RAG)</button>
              <button class="btn btn-outline btn-sm" style="padding:4px 10px;border-color:rgba(239,68,68,.5);color:var(--red2)" data-fb-action="reject" data-incident-id="${incId}"><i class="fa-solid fa-ban" style="margin-right:4px"></i>Tolak (Reject)</button>
            ` : '';

            return `<div class="li-row" style="flex-direction:column;align-items:flex-start;background:var(--glass);border:1px solid rgba(255,255,255,0.06);border-radius:8px;padding:12px 14px;gap:8px;margin-bottom:10px" id="fb-${incId}">
              <div style="font-size:11.5px;font-weight:500;display:flex;align-items:center;justify-content:space-between;width:100%;flex-wrap:wrap;gap:6px">
                <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap">
                  <span><i class="fa-solid fa-desktop" style="color:var(--cyan);margin-right:4px"></i><b>${deviceName}</b></span>
                  <span style="color:var(--txt3)">•</span>
                  <code style="color:var(--orange2);background:rgba(249,115,22,.1);padding:1px 6px;border-radius:4px"><i class="fa-solid fa-tag" style="margin-right:4px"></i>${flag}</code>
                  ${statusBadge}
                </div>
                <div style="font-size:10px;color:var(--txt2);display:flex;align-items:center;gap:8px">
                  <span><i class="fa-solid fa-hashtag" style="color:var(--blue);margin-right:2px"></i>ID: <b>${incId}</b></span>
                  <span style="color:var(--txt3)">|</span>
                  <span title="Trace ID: ${traceTitle}"><i class="fa-solid fa-network-wired" style="color:var(--purple2);margin-right:2px"></i>Trace: <b>${traceShort}</b></span>
                  <span style="color:var(--txt3)">|</span>
                  <span><i class="fa-solid fa-brain" style="color:var(--pink);margin-right:4px"></i>Conf: <b style="color:${confVal >= 80 ? 'var(--green2)' : (confVal > 0 ? 'var(--orange2)' : 'var(--txt3)')}">${confText}</b></span>
                </div>
              </div>
              <div style="font-size:11px;color:var(--txt1);background:rgba(0,0,0,0.2);padding:6px 10px;border-radius:6px;width:100%;border-left:3px solid var(--purple2)">
                <div style="font-size:10px;color:var(--txt3);margin-bottom:2px"><i class="fa-solid fa-triangle-exclamation" style="color:var(--orange2);margin-right:4px"></i>Gejala / Telemetri Ringkasan:</div>
                <div style="font-weight:500">${evidenceText}</div>
              </div>
              <div style="font-size:11px;color:var(--txt1);background:rgba(0,0,0,0.2);padding:6px 10px;border-radius:6px;width:100%;border-left:3px solid var(--green2)">
                <div style="font-size:10px;color:var(--txt3);margin-bottom:2px"><i class="fa-solid fa-wand-magic-sparkles" style="color:var(--green2);margin-right:4px"></i>Rekomendasi / Tindakan AI:</div>
                <div style="font-weight:600;color:var(--green2)">${actionText}</div>
              </div>
              <div style="display:flex;gap:8px;margin-top:4px;width:100%;justify-content:flex-end;align-items:center;flex-wrap:wrap">
                ${supervisorActions}
                <button class="btn btn-success btn-sm" style="padding:4px 12px" data-fb-action="correct" data-incident-id="${incId}"><i class="fa-solid fa-circle-check" style="margin-right:4px"></i>Benar</button>
                <button class="btn btn-danger btn-sm" style="padding:4px 12px" data-fb-action="incorrect" data-incident-id="${incId}"><i class="fa-solid fa-circle-xmark" style="margin-right:4px"></i>Salah</button>
                <button class="btn btn-ghost btn-sm" style="padding:4px 10px" data-fb-action="skip" data-incident-id="${incId}"><i class="fa-solid fa-rotate-right" style="margin-right:4px"></i>Skip</button>
              </div>
            </div>`;
          }).join('') || '<div class="empty-state"><div class="es-icon"><i class="fa-solid fa-circle-check" style="color:var(--green)"></i></div><div class="es-text">Tidak ada feedback matching kriteria.</div></div>';
        },

  _updateChart(stats) {
          const correct = Number(stats.correct_count || 0);
          const incorrect = Number(stats.incorrect_count || 0);
          const pending = Number(stats.pending_count || 0);
          const sig = `${correct}:${incorrect}:${pending}`;
          if (sig === this._lastChartSig && Charts._charts && Charts._charts['chart-training-acc']) {
            return;
          }
          this._lastChartSig = sig;

          const canvas = document.getElementById('chart-training-acc');
          if (!canvas) return;
          if (window.Chart && typeof Chart.getChart === 'function') {
            const existing = Chart.getChart(canvas);
            if (existing) existing.destroy();
          }

          const total = correct + incorrect;
          if (total === 0) {
            Charts.create('chart-training-acc', 'doughnut', ['Belum Ada Data Evaluasi'], [
              { data: [1], backgroundColor: ['rgba(139,148,158,.15)'], borderWidth: 0 }
            ], { legend: false, cutout: '75%' });
          } else {
            Charts.create('chart-training-acc', 'doughnut', ['Benar (Verified)', 'Salah (Evaluasi Audit)', 'Pending Approval'], [
              {
                data: [correct, incorrect, pending],
                backgroundColor: ['rgba(34,197,94,.85)', 'rgba(239,68,68,.85)', 'rgba(249,115,22,.8)'],
                borderWidth: 0,
                hoverOffset: 4
              }
            ], { legend: true, cutout: '70%' });
          }
        }
    });
  }
})();
