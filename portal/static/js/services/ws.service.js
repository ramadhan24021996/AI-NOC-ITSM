/* ws-service.js
 * WSService - WebSocket connection manager
 * Extracted from index.html panels/main.js - Phase 2 refactor
 */

    const WSService = {
      socket: null,
      _reconnectTimer: null,
      _bus() {
        return (window.Services && window.Services.EventBus) || (typeof Bus !== 'undefined' ? Bus : null);
      },
      _dataSvc() {
        return (window.Services && window.Services.Data) || (typeof DataService !== 'undefined' ? DataService : null);
      },
      _notify() {
        return (window.UI && window.UI.Atoms && window.UI.Atoms.Notify) || (typeof Notify !== 'undefined' ? Notify : null);
      },
      _logStreamer() {
        return (window.UI && window.UI.Organisms && window.UI.Organisms.LogStreamer) || (typeof LogStreamer !== 'undefined' ? LogStreamer : null);
      },
      _nav() {
        return (window.UI && window.UI.Templates && window.UI.Templates.AppShell) || (typeof Nav !== 'undefined' ? Nav : null);
      },
      connect() {
        if (window.__mfaEnrollmentLocked) {
          this._setStatus('offline');
          return;
        }
        if (this.socket && (this.socket.readyState === WebSocket.OPEN || this.socket.readyState === WebSocket.CONNECTING)) return;
        this._setStatus('connecting');
        try {
          const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
          const wsToken = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token');
          const wsUrl = `${protocol}//${window.location.host}/ws/logs`;
          const sock = wsToken ? new WebSocket(wsUrl, ['bearer', wsToken]) : new WebSocket(wsUrl);
          this.socket = sock;

          sock.onopen = () => {
            if (this.socket !== sock) return;
            this._setStatus('online');
            const logger = this._logStreamer();
            if (logger && logger.add) logger.add('OK', 'WS', 'WebSocket connected (Native)');
            const bus = this._bus();
            if (bus && bus.emit) bus.emit('ws:connected');
          };

          sock.onclose = () => {
            if (this.socket !== sock) return;
            this._setStatus('offline');
            const bus = this._bus();
            if (bus && bus.emit) bus.emit('ws:disconnected');
            // Auto-reconnect after 3 seconds (deduplicated timer), refreshing token if needed
            if (window.__mfaEnrollmentLocked) return;
            if (this._reconnectTimer) clearTimeout(this._reconnectTimer);
            this._reconnectTimer = setTimeout(async () => {
              this._reconnectTimer = null;
              if (window.Services && window.Services.ApiInterceptor && typeof window.Services.ApiInterceptor.refreshToken === 'function') {
                await window.Services.ApiInterceptor.refreshToken();
              }
              this.connect();
            }, 3000);
          };

          sock.onerror = () => {
            if (this.socket !== sock) return;
            this._setStatus('connecting');
          };

          sock.onmessage = (event) => {
            try {
              const msg = JSON.parse(event.data);
              const bus = this._bus();
              const dataSvc = this._dataSvc();
              const notify = this._notify();

              if (msg.event === 'system_log') {
                let severity = 'INFO';
                const data = msg.data || {};
                const rawType = String(data.type || '').toLowerCase();
                if (rawType === 'warning' || rawType === 'warn') severity = 'WARN';
                else if (rawType === 'critical' || rawType === 'err' || rawType === 'error') severity = 'ERR';
                else if (rawType === 'ok' || rawType === 'success') severity = 'OK';
                else if (rawType === 'debug') severity = 'DEBUG';

                const src = data.src || data.category || 'SYS';
                if (bus && bus.emit) bus.emit('log:entry', { type: severity, src: src, message: data.message });
              } else if (msg.event === 'feedback_updated') {
                const data = msg.data || {};
                if (bus && bus.emit) {
                  bus.emit('feedback:updated', data);
                }
              } else if (msg.event === 'playbook_updated') {
                const data = msg.data || {};
                if (bus && bus.emit) {
                  bus.emit('playbook:updated', data);
                }
              } else if (msg.event === 'approval_queue_updated' || msg.event === 'recovery_mode_updated' || msg.event === 'chaos_updated') {
                const data = msg.data || {};
                if (bus && bus.emit) {
                  bus.emit('governance:updated', { event: msg.event, ...data });
                }
              } else if (msg.event === 'incident_event') {
                const data = msg.data;
                let severity = 'INFO';
                if (data.type === 'critical') severity = 'ERR';
                else if (data.type === 'warning') severity = 'WARN';
                else if (data.type === 'RESOLVED') severity = 'OK';
                else if (data.type === 'ESCALATED') severity = 'WARN';

                if (bus && bus.emit) bus.emit('log:entry', { type: severity, src: 'NETDATA', message: data.message });

                let toastType = 'info';
                if (data.type === 'critical') toastType = 'crit';
                else if (data.type === 'warning' || data.type === 'ESCALATED') toastType = 'warn';
                else if (data.type === 'RESOLVED') toastType = 'ok';

                if (notify && notify.toast) {
                  notify.toast(
                    data.type === 'critical' ? '🚨 Critical' : (data.type === 'RESOLVED' ? '✅ Resolved' : '⚠️ Alert'),
                    data.message,
                    toastType
                  );
                }
                if (dataSvc && dataSvc.loadIncidents) dataSvc.loadIncidents();
              } else if (msg.event === 'verification_complete' || msg.event === 'rule6_evidence_bound') {
                const data = msg.data || {};
                const panels = (typeof Panels !== 'undefined' ? Panels : (window.Panels || {}));
                if (panels.exec_timeline && typeof panels.exec_timeline.handleRealtimeEvent === 'function') {
                  panels.exec_timeline.handleRealtimeEvent(data);
                }
                if (bus && bus.emit) {
                  bus.emit('incident:verified', data);
                  bus.emit('timeline:updated', data);
                }
                if (dataSvc && dataSvc.loadIncidents) dataSvc.loadIncidents();
              } else if (msg.event === 'incident.status_changed' || msg.event === 'incident.rejected' || msg.event === 'timeline_update') {
                const data = msg.data || {};
                const panels = (typeof Panels !== 'undefined' ? Panels : (window.Panels || {}));
                if (panels.overview && typeof panels.overview.handleIncidentStatusChanged === 'function') {
                  panels.overview.handleIncidentStatusChanged(data);
                }
                if (panels.exec_timeline && typeof panels.exec_timeline.handleRealtimeEvent === 'function') {
                  panels.exec_timeline.handleRealtimeEvent(data);
                }
                if (bus && bus.emit) {
                  bus.emit('incident:status_changed', data);
                  bus.emit('timeline:updated', data);
                }
                if (dataSvc && dataSvc.loadIncidents) dataSvc.loadIncidents();
              } else if (msg.event === 'devices_update') {
                const devices = msg.data;
                if (dataSvc) {
                  dataSvc._devices = devices;
                  if (dataSvc._updateDeviceBadges) dataSvc._updateDeviceBadges(devices);
                }
                if (bus && bus.emit) bus.emit('devices:loaded', devices);
              } else if (msg.event === 'metrics_update') {
                const data = msg.data;
                window.GlobalState.kpi = { ...window.GlobalState.kpi, ...data };
              } else if (msg.event === 'fleet_summary') {
                const data = msg.data;
                // Live update Fleet KPI cards
                if (data.total_devices !== undefined) {
                  setEl('fl-total', data.total_devices);
                  setEl('fl-offline', data.offline_devices || 0);
                }
                // Update incident badge if rag vectors info present
                if (data.rag_vectors !== undefined) {
                  setEl('st-rag', data.rag_vectors > 0 ? data.rag_vectors + ' KB' : '—');
                }
              } else if (msg.event === 'live_telemetry') {
                const panels = (typeof Panels !== 'undefined' ? Panels : (window.Panels || {}));
                if (panels.overview && typeof panels.overview.handleLiveTelemetry === 'function') {
                  panels.overview.handleLiveTelemetry(msg.data);
                }
                if (panels.activity && panels.activity.handleLiveTelemetry) {
                  panels.activity.handleLiveTelemetry(msg.data);
                }
                if (panels.pchealth && panels.pchealth.handleLiveTelemetry) {
                  panels.pchealth.handleLiveTelemetry(msg.data);
                }
                if (bus && bus.emit) {
                  bus.emit('telemetry:live', msg.data);
                }
              } else if (msg.event === 'jarvis_proactive_alert') {
                const data = msg.data;
                if (data && data.text) {
                  const isMuted = Boolean(window._jarvisMuted || (window.JarvisAutoMic && window.JarvisAutoMic.isMuted));

                  // 1. Play audio output automatically if available & coordinate with 3D Hologram mouth + mic pause
                  if (data.audio_b64 && !isMuted) {
                    try {
                      const mime = data.audio_format === 'mp3' ? 'audio/mpeg' : 'audio/wav';
                      const audioUrl = `data:${mime};base64,${data.audio_b64}`;
                      if (window.JarvisAutoMic) {
                        window.JarvisAutoMic.stopCurrentAudio();
                        if (window.JarvisAutoMic.recognition) {
                          try { window.JarvisAutoMic.recognition.stop(); } catch (e) {}
                        }
                      }
                      const audio = new Audio(audioUrl);
                      if (window.JarvisAutoMic) {
                        window.JarvisAutoMic.currentAudioEl = audio;
                        audio.onplay = () => {
                          window.JarvisAutoMic.isSpeaking = true;
                          window.JarvisAutoMic.animateMouth(true, audio);
                        };
                        audio.onended = () => {
                          if (window.JarvisAutoMic.currentAudioEl === audio) window.JarvisAutoMic.currentAudioEl = null;
                          window.JarvisAutoMic.isSpeaking = false;
                          window.JarvisAutoMic.animateMouth(false);
                          window.JarvisAutoMic.safeRestart();
                        };
                        audio.onerror = () => {
                          if (window.JarvisAutoMic.currentAudioEl === audio) window.JarvisAutoMic.currentAudioEl = null;
                          window.JarvisAutoMic.isSpeaking = false;
                          window.JarvisAutoMic.animateMouth(false);
                          window.JarvisAutoMic.safeRestart();
                        };
                      }
                      audio.play().catch(e => {
                        console.warn("[JARVIS Proactive Voice] Autoplay blocked:", e);
                        if (window.JarvisAutoMic) {
                          window.JarvisAutoMic.isSpeaking = false;
                          window.JarvisAutoMic.animateMouth(false);
                          window.JarvisAutoMic.safeRestart();
                        }
                      });
                    } catch (aErr) {
                      console.warn("[JARVIS Proactive Voice] Audio decode error:", aErr);
                    }
                  }

                  // 2. Append to JARVIS Voice Dashboard conversation log via Organism Layer
                  if (window.UI && window.UI.Organisms && window.UI.Organisms.JarvisWorkspaceUI) {
                    window.UI.Organisms.JarvisWorkspaceUI.appendProactiveTurn(data);
                  }

                  // 3. Display Toast notification with appropriate severity style
                  let toastType = 'info';
                  if (data.severity === 'CRITICAL') toastType = 'crit';
                  else if (data.severity === 'HIGH' || data.severity === 'WARNING') toastType = 'warn';

                  if (notify && notify.toast) {
                    notify.toast("🤖 JARVIS Voice", data.text, toastType);
                  }

                  // 4. Emit log entry for LogStreamer
                  if (bus && bus.emit) {
                    bus.emit('log:entry', {
                      type: data.severity === 'CRITICAL' ? 'ERR' : 'WARN',
                      src: 'JARVIS',
                      message: data.text
                    });
                  }
                }
              } else if (msg.event === 'jarvis_avatar_state') {
                if (bus && bus.emit) {
                  bus.emit('jarvis:avatar_state', msg.data);
                }
              } else if (msg.event === 'jarvis_navigate_panel') {
                const data = msg.data;
                const nav = this._nav();
                if (data && data.panel_id && nav && nav.go) {
                  console.debug("[JARVIS Auto-Nav] Navigating UI to panel:", data.panel_id);
                  nav.go(data.panel_id);
                }
              }
            } catch (jsonErr) {
              console.warn("WS JSON Parse Error:", jsonErr);
            }

          };
        } catch (e) {
          this._setStatus('offline');
        }
      },
      _setStatus(s) {
        const pill = document.getElementById('ws-pill');
        const dot = document.getElementById('ws-dot');
        const txt = document.getElementById('ws-txt');
        const clsMap = { online: 'ws-online', offline: 'ws-offline', connecting: 'ws-connecting' };
        const dotCls = { online: 'dot-green', offline: 'dot-red', connecting: 'dot-orange' };
        const label = { online: 'WS Live', offline: 'WS Offline', connecting: 'Connecting...' };
        if (pill) pill.className = 'ws-indicator ' + clsMap[s];
        if (dot) dot.className = 'dot ' + dotCls[s];
        if (txt) txt.textContent = label[s];
        const connDot = document.getElementById('conn-dot');
        if (connDot) connDot.className = 'dot ' + (s === 'online' ? 'dot-green' : s === 'offline' ? 'dot-red' : 'dot-orange');
        const bus = this._bus();
        if (bus && bus.emit) bus.emit('ws:status', s);
      },
      disconnect() {
        if (this.socket) this.socket.close();
      },
      reconnect() {
        if (this._reconnectTimer) {
          clearTimeout(this._reconnectTimer);
          this._reconnectTimer = null;
        }
        const oldSock = this.socket;
        this.socket = null;
        if (oldSock) {
          try { oldSock.onclose = null; oldSock.close(); } catch (e) { }
        }
        this._reconnectTimer = setTimeout(() => {
          this._reconnectTimer = null;
          this.connect();
        }, 500);
      }
    };

    /* ==================================================
       SERVICE REGISTRATION
    ================================================== */

window.Services = window.Services || {};
window.Services.WS = typeof WSService !== 'undefined' ? WSService : window.WSService;
