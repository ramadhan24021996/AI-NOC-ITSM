/* modules/6_telemetry_stream/nats-subjects.js
 * Atomic Design — 3. Modules Layer (6_telemetry_stream / nats-subjects)
 * Contract: Real-time Stream Broker · NATS JetStream Subjects & Throughput
 */
window.UI = window.UI || { Atoms: {}, Molecules: {}, Organisms: {}, Templates: {} };
window.Services = window.Services || {};
window.Modules = window.Modules || {};
window.Modules["6_telemetry_stream"] = window.Modules["6_telemetry_stream"] || {};

if (!window.Panels) window.Panels = {};
Object.assign(window.Panels, {

      nats_subjects: {
        _data: null,

        _escHtml(v) {
          if (typeof _esc === 'function') return _esc(v);
          return String(v == null ? '' : v)
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
        },

        _formatBytes(bytes) {
          const b = Number(bytes || 0);
          if (b <= 0) return '0 B';
          if (b >= 1024 * 1024) return (b / (1024 * 1024)).toFixed(2) + ' MB';
          if (b >= 1024) return (b / 1024).toFixed(1) + ' KB';
          return b + ' B';
        },

        async load(silent = false) {
          const tbody = document.getElementById('nats-subjects-tbody');
          if (!tbody) return;
          if (!silent && !this._data) {
            tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:20px;color:var(--txt2)"><div style="display:flex;align-items:center;justify-content:center;gap:8px"><div style="width:14px;height:14px;border:2px solid var(--cyan);border-top-color:transparent;border-radius:50%;animation:spin .6s linear infinite"></div> Memuat NATS Subjects...</div></td></tr>';
          }

          try {
            const svc = window.Services.Data || DataService;
            const res = await svc.loadNatsSubjects();
            if (!res) {
              if (!this._data) {
                const stEl = document.getElementById('nats-subj-status');
                if (stEl) {
                  stEl.innerText = 'RECHECKING';
                  stEl.style.color = 'var(--orange)';
                }
                tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:20px;color:var(--orange)"><i class="fa-solid fa-triangle-exclamation" style="margin-right:6px"></i>Gagal memuat telemetri NATS. Sesi token Anda mungkin telah diperbarui. Silakan muat ulang halaman (F5).</td></tr>';
              }
              return;
            }
            this._data = res;

            const subjects = Array.isArray(res.subjects) ? res.subjects : [];
            const streams = Array.isArray(res.streams) ? res.streams : [];
            const broker = res.broker || {};
            const status = res.nats_status || 'OFFLINE';
            // Extra client-side guard against credential exposure in server_url
            const rawServer = String(res.server_url || 'nats://nats:4222');
            const server = rawServer.replace(/^(nats:\/\/)[^@]+@/i, '$1');
            const rtt = res.rtt_ms !== undefined
              ? (res.rtt_ms < 1 ? '< 1.0 ms (' + (res.rtt_ms * 1000).toFixed(0) + ' µs)' : Number(res.rtt_ms).toFixed(2) + ' ms')
              : '< 1.0 ms';

            const setText = (id, val) => {
              const el = document.getElementById(id);
              if (el) el.innerText = val;
            };

            setText('nats-subj-total', subjects.length);
            if (broker.total_subscriptions) {
              setText('nats-subj-total-sub', `${broker.total_subscriptions} live subscriptions · Cache Hit ${broker.cache_hit_rate_pct || '—'}`);
            }

            const statusEl = document.getElementById('nats-subj-status');
            if (statusEl) {
              statusEl.innerText = status;
              statusEl.style.color = status === 'CONNECTED' ? 'var(--green)' : 'var(--red)';
            }
            setText('nats-subj-server', `${server}${broker.version ? ' · NATS v' + broker.version : ''}`);
            setText('nats-subj-rtt', rtt);

            const uniqueRoles = new Set(subjects.map(s => s.role)).size;
            setText('nats-subj-roles', uniqueRoles + ' Roles');
            if (broker.jetstream_consumers !== undefined) {
              setText('nats-subj-roles-sub', `${broker.jetstream_consumers} JetStream Consumers · ${streams.length} Streams`);
            }

            this.renderJetStream(streams, broker);
            this.render();
          } catch (err) {
            console.error("Failed to load NATS subjects:", err);
            if (!this._data) {
              tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;padding:20px;color:var(--red)"><i class="fa-solid fa-circle-xmark" style="margin-right:6px"></i>Gagal memuat NATS subjects: ${this._escHtml(err.message)}</td></tr>`;
            }
          }

          window.ActiveIntervals = window.ActiveIntervals || {};
          if (!window.ActiveIntervals.nats_subjects) {
            window.ActiveIntervals.nats_subjects = setInterval(() => {
              const panel = document.getElementById('p-nats_subjects');
              if (document.hidden || !panel || !panel.classList.contains('active')) return;
              this.load(true);
            }, 10000);
          }
        },

        renderJetStream(streams, broker) {
          const grid = document.getElementById('nats-jetstream-grid');
          const badge = document.getElementById('nats-js-summary-badge');
          if (!grid) return;

          const totalMsgs = Number(broker?.jetstream_messages || streams.reduce((a, b) => a + Number(b.messages || 0), 0));
          const totalBytes = Number(broker?.jetstream_bytes || streams.reduce((a, b) => a + Number(b.bytes || 0), 0));
          const totalCons = Number(broker?.jetstream_consumers || streams.reduce((a, b) => a + Number(b.consumers || 0), 0));

          if (badge) {
            badge.innerText = `${streams.length} Streams · ${totalMsgs.toLocaleString()} Msgs (${this._formatBytes(totalBytes)}) · ${totalCons} Consumers`;
          }

          if (!streams || streams.length === 0) {
            grid.innerHTML = '<div style="grid-column:1/-1;text-align:center;padding:14px;color:var(--txt3);font-size:11.5px;">Tidak ada JetStream stream terdeteksi.</div>';
            return;
          }

          grid.innerHTML = streams.map(st => {
            const esc = (v) => this._escHtml(v);
            const subjList = Array.isArray(st.subjects) ? st.subjects.join(', ') : '';
            const msgs = Number(st.messages || 0).toLocaleString();
            const sizeStr = this._formatBytes(st.bytes || 0);
            const cons = Number(st.consumers || 0);

            return `
              <div style="background:rgba(15,23,42,0.55);border:1px solid var(--bd2);border-left:3px solid var(--orange2);border-radius:8px;padding:10px 12px;">
                <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:4px;">
                  <b style="font-size:12px;color:var(--txt1);font-family:monospace;"><i class="fa-solid fa-layer-group" style="color:var(--orange2);margin-right:5px"></i>${esc(st.name)}</b>
                  <span class="badge bd-gr" style="font-size:9.5px">${cons} Consumers</span>
                </div>
                <div style="font-size:10.5px;color:var(--cyan);font-family:monospace;margin-bottom:6px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(subjList)}">${esc(subjList)}</div>
                <div style="display:flex;justify-content:space-between;font-size:11px;color:var(--txt2);">
                  <span>Msgs: <b style="color:var(--txt1)">${esc(msgs)}</b></span>
                  <span>Storage: <b style="color:var(--orange2)">${esc(sizeStr)}</b></span>
                </div>
              </div>
            `;
          }).join('');
        },

        render() {
          const tbody = document.getElementById('nats-subjects-tbody');
          if (!tbody || !this._data) return;

          const searchVal = (document.getElementById('nats-subj-search') ? document.getElementById('nats-subj-search').value : '').toLowerCase().trim();
          const filterVal = document.getElementById('nats-subj-filter') ? document.getElementById('nats-subj-filter').value : '';

          const subjects = (this._data.subjects || []).filter(s => {
            if (filterVal && s.nats_status !== filterVal) return false;
            if (searchVal) {
              const subj = (s.subject || '').toLowerCase();
              const role = (s.role || '').toLowerCase();
              const mode = (s.mode || '').toLowerCase();
              const qg = (s.queue_group || '').toLowerCase();
              if (!subj.includes(searchVal) && !role.includes(searchVal) && !mode.includes(searchVal) && !qg.includes(searchVal)) return false;
            }
            return true;
          });

          if (subjects.length === 0) {
            tbody.innerHTML = '<tr><td colspan="7" style="text-align:center;padding:25px;color:var(--txt2)"><i class="fa-solid fa-folder-open" style="font-size:24px;margin-bottom:8px;display:block;color:var(--txt3)"></i>Tidak Ada NATS Subject Ditemukan</td></tr>';
            return;
          }

          tbody.innerHTML = subjects.map(s => {
            const esc = (v) => this._escHtml(v);
            const st = s.nats_status || 'CONNECTED';
            const badgeCls = st === 'CONNECTED' ? 'bd-gr' : 'bd-rd';
            const rttText = s.rtt_ms !== undefined ? (s.rtt_ms < 1 ? '< 1.0 ms' : Number(s.rtt_ms).toFixed(2) + ' ms') : '< 1.0 ms';
            const modeStr = s.mode || 'Pub/Sub';
            let modeBadge = 'bd-bl';
            if (modeStr.includes('JetStream') || modeStr.includes('Stream')) modeBadge = 'bd-or';
            else if (modeStr.includes('Queue')) modeBadge = 'bd-pu';

            const qgText = s.queue_group || `Direct (${s.subscribers || 1} sub)`;
            const msgCount = Number(s.messages || 0).toLocaleString();
            const byteHint = s.bytes ? ` (${this._formatBytes(s.bytes)})` : '';

            return `<tr>
              <td><code style="color:var(--cyan);font-weight:600;font-size:11.5px"><i class="fa-solid fa-network-wired" style="margin-right:6px;font-size:10px"></i>${esc(s.subject)}</code></td>
              <td><b>${esc(s.role)}</b></td>
              <td><span class="badge ${modeBadge}" style="font-size:10px">${esc(modeStr)}</span></td>
              <td><span style="font-family:monospace;font-size:10.5px;color:var(--txt2)">${esc(qgText)}</span></td>
              <td><span style="font-family:monospace;font-size:11px;font-weight:600;color:var(--txt1)">${esc(msgCount)}<span style="color:var(--txt3);font-weight:400">${esc(byteHint)}</span></span></td>
              <td><span style="font-family:monospace;font-size:11px;color:var(--cyan)">${esc(rttText)}</span></td>
              <td><span class="badge ${badgeCls}" style="font-size:10px">${esc(st)}</span></td>
            </tr>`;
          }).join('');
        }
      },

      /* ---- GOVERNANCE ---- */

});
window.Modules["6_telemetry_stream"]["nats-subjects"] = window.Panels;
