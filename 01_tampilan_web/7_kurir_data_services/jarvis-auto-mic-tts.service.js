/* jarvis-auto-mic-tts.service.js — Services Layer: Backend audio playback, action dispatch & SpeechSynthesis. */
(function (global) {
  'use strict';
  if (!global.JarvisAutoMic) return;
  const JarvisAutoMic = global.JarvisAutoMic;

  Object.assign(JarvisAutoMic, {
    async _playBackendVoiceAudio(data, ui) {
          if (data.audio_b64 && data.audio_b64.length > 100) {
            try {
              const audioFormat = (data.audio_format || 'mp3').toLowerCase();
              const mimeType = (audioFormat === 'mp3') ? 'audio/mpeg' : `audio/${audioFormat}`;
              const byteChars = atob(data.audio_b64);
              const byteArr = new Uint8Array(byteChars.length);
              for (let i = 0; i < byteChars.length; i++) byteArr[i] = byteChars.charCodeAt(i);
              const audioBlob = new Blob([byteArr], { type: mimeType });
              const audioUrl = URL.createObjectURL(audioBlob);
              this.stopCurrentAudio();
              if (this.recognition) {
                try { this.recognition.stop(); } catch (e) {}
              }
              const audioEl = new Audio(audioUrl);
              this.currentAudioEl = audioEl;
              this.isSpeaking = true;

              audioEl.onplay = () => {
                JarvisAutoMic.isSpeaking = true;
                JarvisAutoMic.animateMouth(true, audioEl);
                if (ui) {
                  ui.setStatus("STATUS: JARVIS BERBICARA...", "#c084fc");
                  ui.setSubStatus("RESPONS SUARA JARVIS: SEDANG BERBICARA...");
                }
              };
              audioEl.onended = () => {
                if (JarvisAutoMic.currentAudioEl === audioEl) JarvisAutoMic.currentAudioEl = null;
                JarvisAutoMic.isSpeaking = false;
                JarvisAutoMic.animateMouth(false);
                if (ui) {
                  ui.setStatus("STATUS: SIAP", "#34d399");
                  ui.setSubStatus("RESPONS SUARA JARVIS: PULSA NEURAL AKTIF...");
                }
                URL.revokeObjectURL(audioUrl);
                JarvisAutoMic.safeRestart();
              };
              audioEl.onerror = () => {
                if (JarvisAutoMic.currentAudioEl === audioEl) JarvisAutoMic.currentAudioEl = null;
                JarvisAutoMic.isSpeaking = false;
                JarvisAutoMic.animateMouth(false);
                URL.revokeObjectURL(audioUrl);
                JarvisAutoMic.safeRestart();
              };

              await audioEl.play();
              window._jrvUsingBackendTTS = true;
            } catch (audioErr) {
              console.warn('[JARVIS] Backend TTS audio play failed, using browser TTS:', audioErr);
              this.isSpeaking = false;
              window._jrvUsingBackendTTS = false;
            }
          } else {
            window._jrvUsingBackendTTS = false;
          }
    },

    _handleVoiceActionContext(data, lowerQ, rawQuery, actionUrl) {
      const forceOpenTab = this._forceOpenTab;
      const resolveTargetUrl = this._resolveTargetUrl;
          const actionCtx = data.action_context || {};

          if (actionCtx.requires_hitl_approval || actionCtx.hitl_queue_id) {
            if (ui) ui.appendHitlBanner(actionCtx.hitl_queue_id);
          }

          if (data.intent === 'REMOTE' && actionCtx.execution_status === 'SUCCESS') {
            if (lowerQ.includes('remot') || lowerQ.includes('rustdesk') || lowerQ.includes('vnc')) {
              if (typeof RemoteSettings !== 'undefined') {
                RemoteSettings.open();
                RemoteSettings.switchTab(actionCtx.remote_tool || 'rustdesk');
              }
            }
          }

          if (data.action) {
            if (data.action.type === 'OPEN_REMOTE') {
              if (typeof Modal !== 'undefined') Modal.close();
              if (typeof RemoteSettings !== 'undefined') {
                RemoteSettings.open();
                RemoteSettings.switchTab('rustdesk');
              }
            } else if (data.action.type === 'OPEN_BROWSER' || data.action.url) {
              actionUrl = data.action.url || actionUrl || resolveTargetUrl(rawQuery);
              forceOpenTab(actionUrl);
            }
          }
      return actionUrl;
    },

    _speakBrowserFallback(spokenReplyText, replyText, ui) {
      if (!window._jrvUsingBackendTTS && 'speechSynthesis' in window && replyText) {
        const synth = window.speechSynthesis;
        try { synth.cancel(); } catch (e) {}
        this.isSpeaking = true;
        if (this.recognition) {
          try { this.recognition.stop(); } catch (e) {}
        }

        const utter = new SpeechSynthesisUtterance(spokenReplyText || replyText);
        utter.lang = 'id-ID';
        utter.rate = 0.95;
        utter.pitch = 0.9;

        const ttsSafetyWatchdog = setTimeout(() => {
          if (this.isSpeaking) {
            this.isSpeaking = false;
            this.animateMouth(false);
            this.safeRestart();
          }
        }, 12000);

        utter.onstart = () => {
          this.isSpeaking = true;
          if (ui) {
            ui.setStatus("STATUS: JARVIS BERBICARA...", "#c084fc");
            ui.setSubStatus("RESPONS SUARA JARVIS: SEDANG BERBICARA...");
          }
          this.animateMouth(true);
        };

        utter.onend = () => {
          clearTimeout(ttsSafetyWatchdog);
          this.isSpeaking = false;
          if (ui) {
            ui.setStatus("STATUS: SIAP", "#34d399");
            ui.setSubStatus("RESPONS SUARA JARVIS: PULSA NEURAL AKTIF...");
          }
          this.animateMouth(false);
          this.safeRestart();
        };

        utter.onerror = () => {
          clearTimeout(ttsSafetyWatchdog);
          this.isSpeaking = false;
          this.animateMouth(false);
          this.safeRestart();
        };

        const voices = synth.getVoices();
        const idVoice = voices.find(v => v.lang.includes('id') || v.lang.includes('ID'));
        if (idVoice) utter.voice = idVoice;
        synth.speak(utter);
      } else if (!window._jrvUsingBackendTTS) {
        this.safeRestart();
      }
      window._jrvUsingBackendTTS = false;
    },

    async _dispatchVoiceResponse(state) {
      const { data, ui, lowerQ, rawQuery, urgencyLevel, actionCardHtml, confScore, evidenceStr } = state;
      let { replyText, spokenReplyText, actionUrl } = state;
      if (data) {
        await this._playBackendVoiceAudio(data, ui);
        actionUrl = this._handleVoiceActionContext(data, lowerQ, rawQuery, actionUrl);
      }
      if (!replyText || replyText.trim() === "") {
        replyText = "Saya JARVIS, asisten AI NOC. Sistem analisis aktif — koneksi ke Orchestrator sedang dipulihkan. Silakan ulangi perintah Anda.";
      }
      if (ui) ui.appendJarvisTurn({ replyText, urgencyLevel, actionCardHtml, actionUrl, confScore, evidenceStr });
      this._speakBrowserFallback(spokenReplyText, replyText, ui);
    }
  });
})(window);
