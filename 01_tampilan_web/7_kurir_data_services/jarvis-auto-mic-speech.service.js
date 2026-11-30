/* jarvis-auto-mic-speech.service.js — Services Layer: Whisper fallback & Web Speech API. */
(function (global) {
  'use strict';
  const normalizePhonetics = global.normalizePhonetics;
  if (global.JarvisAutoMic) {
    Object.assign(global.JarvisAutoMic, {
  _encodeWavBase64(pcm16Samples, sampleRate) {
      const numBytes = pcm16Samples.length * 2;
      const buffer = new ArrayBuffer(44 + numBytes);
      const view = new DataView(buffer);
      const writeStr = (offset, str) => { for (let i = 0; i < str.length; i++) view.setUint8(offset + i, str.charCodeAt(i)); };
      writeStr(0, 'RIFF');
      view.setUint32(4, 36 + numBytes, true);
      writeStr(8, 'WAVE');
      writeStr(12, 'fmt ');
      view.setUint32(16, 16, true);
      view.setUint16(20, 1, true);
      view.setUint16(22, 1, true);
      view.setUint32(24, sampleRate, true);
      view.setUint32(28, sampleRate * 2, true);
      view.setUint16(32, 2, true);
      view.setUint16(34, 16, true);
      writeStr(36, 'data');
      view.setUint32(40, numBytes, true);
      let offset = 44;
      for (let i = 0; i < pcm16Samples.length; i++, offset += 2) {
        view.setInt16(offset, pcm16Samples[i], true);
      }
      const bytes = new Uint8Array(buffer);
      let binary = '';
      const chunkSize = 8192;
      for (let i = 0; i < bytes.length; i += chunkSize) {
        binary += String.fromCharCode.apply(null, bytes.subarray(i, i + chunkSize));
      }
      return btoa(binary);
    },

  async startWhisperMicFallback() {
      if (this.whisperFallbackActive) return;
      if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        console.warn("[JARVIS] getUserMedia not available for Whisper fallback.");
        return;
      }
      try {
        this.whisperStream = await navigator.mediaDevices.getUserMedia({
          audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 }
        });
        const AudioCtx = window.AudioContext || window.webkitAudioContext;
        this.whisperAudioCtx = new AudioCtx({ sampleRate: 16000 });
        const actualRate = this.whisperAudioCtx.sampleRate || 16000;
        const source = this.whisperAudioCtx.createMediaStreamSource(this.whisperStream);
        this.whisperProcessor = this.whisperAudioCtx.createScriptProcessor(4096, 1, 1);
        source.connect(this.whisperProcessor);
        this.whisperProcessor.connect(this.whisperAudioCtx.destination);

        let speechChunks = [];
        let isSpeechActive = false;
        let silenceFrames = 0;
        let speechFrames = 0;

        this.whisperProcessor.onaudioprocess = (e) => {
          if (this.isMuted || this.isSpeaking || this._sendingWhisperAudio) return;
          const input = e.inputBuffer.getChannelData(0);
          let sum = 0;
          for (let i = 0; i < input.length; i++) sum += input[i] * input[i];
          const rms = Math.sqrt(sum / input.length);

          if (rms > 0.022) {
            isSpeechActive = true;
            silenceFrames = 0;
            speechFrames++;
            const pcm = new Int16Array(input.length);
            for (let i = 0; i < input.length; i++) {
              const s = Math.max(-1, Math.min(1, input[i]));
              pcm[i] = s < 0 ? s * 0x8000 : s * 0x7FFF;
            }
            speechChunks.push(pcm);
            const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
            if (ui) ui.setStatus("STATUS: MENDENGARKAN SUARA...", "#00F0FF");
          } else if (isSpeechActive) {
            silenceFrames++;
            const pcm = new Int16Array(input.length);
            for (let i = 0; i < input.length; i++) {
              const s = Math.max(-1, Math.min(1, input[i]));
              pcm[i] = s < 0 ? s * 0x8000 : s * 0x7FFF;
            }
            speechChunks.push(pcm);
            if (silenceFrames >= 3 || speechFrames >= 32) {
              isSpeechActive = false;
              const capturedFrames = speechFrames;
              speechFrames = 0;
              silenceFrames = 0;
              const chunksToSend = speechChunks;
              speechChunks = [];
              if (capturedFrames >= 2) {
                let totalLen = 0;
                chunksToSend.forEach(c => totalLen += c.length);
                const merged = new Int16Array(totalLen);
                let pos = 0;
                chunksToSend.forEach(c => { merged.set(c, pos); pos += c.length; });
                const wavB64 = this._encodeWavBase64(merged, actualRate);
                this.sendAudioQuery(wavB64);
              }
            }
          }
        };

        this.whisperFallbackActive = true;
        global.isListening = true;
        const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
        if (ui) {
          ui.setStatus("STATUS: MENDENGARKAN (NEURAL STT)...", "#00F0FF");
          ui.setSubStatus("RESPONS SUARA JARVIS: MENDENGARKAN SUARA OPERATOR...");
        }
        console.debug("[JARVIS] Local Whisper STT microphone fallback active.");
      } catch (err) {
        console.warn("[JARVIS] Failed to start Whisper mic fallback:", err);
      }
    },

  async sendAudioQuery(wavB64) {
      if (!wavB64 || this._sendingWhisperAudio || this.isSpeaking) return;
      this._sendingWhisperAudio = true;
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      if (ui) ui.setStatus("STATUS: MEMPROSES SUARA...", "#f59e0b");
      try {
        if (!window._jrvSessionId) {
          window._jrvSessionId = "voice_" + Date.now() + "_" + Math.random().toString(36).substr(2, 6);
        }
        const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || '';
        const headers = { 'Content-Type': 'application/json' };
        if (token) {
          headers['Authorization'] = 'Bearer ' + token;
          headers['X-CSRF-Token'] = token;
        }
        const res = await fetch('/api/jarvis/voice/query', {
          method: 'POST',
          headers: headers,
          body: JSON.stringify({
            audio_b64: wavB64,
            session_id: window._jrvSessionId,
            locale: 'id-ID'
          })
        });
        if (res.ok) {
          const data = await res.json();
          const transcribed = (data && data.query_text) ? data.query_text.trim() : '';
          if (transcribed && transcribed !== 'status sistem') {
            if (ui) ui.setTranscript(transcribed);
            await this.sendQuery(transcribed, data);
          } else {
            this.safeRestart();
          }
        } else {
          this.safeRestart();
        }
      } catch (e) {
        console.warn("[JARVIS] sendAudioQuery error:", e);
        this.safeRestart();
      } finally {
        this._sendingWhisperAudio = false;
      }
    },

  setupSpeechRecognition() {
      const SpeechRecognition = window.SpeechRecognition || window.webkitSpeechRecognition;
      if (!SpeechRecognition) {
        console.warn("Web Speech API not supported on this browser context. Switching to Whisper STT fallback.");
        this.startWhisperMicFallback();
        return;
      }

      this.recognition = new SpeechRecognition();
      this.recognition.continuous = true;
      this.recognition.interimResults = true;
      this.recognition.lang = 'id-ID';

      this.recognition.onerror = (e) => {
        console.warn("Speech recognition error notice:", e.error);
        global.isListening = false;
        if (e.error === 'network' || e.error === 'service-not-allowed' || e.error === 'language-not-supported') {
          this.startWhisperMicFallback();
        } else if (e.error !== 'not-allowed') {
          this.safeRestart();
        }
      };

      this.recognition.onstart = () => {
        global.isListening = true;
        const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
        if (ui) {
          ui.setStatus("STATUS: MENDENGARKAN...", "#00F0FF");
          ui.setSubStatus("RESPONS SUARA JARVIS: MENDENGARKAN SUARA OPERATOR...");
        }
      };

      this.recognition.onresult = (event) => {
        if (this.isMuted) return;
        const lastIndex = event.results.length - 1;
        const transcript = event.results[lastIndex][0].transcript.trim();
        const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
        if (ui) ui.setTranscript(transcript);

        if (event.results[lastIndex].isFinal) {
          this.stopCurrentAudio();
          this.sendQuery(transcript);
        }
      };

      this.recognition.onend = () => {
        global.isListening = false;
        const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
        if (ui && !this.isSpeaking) {
          ui.setStatus("STATUS: SIAP", "#34d399");
          ui.setSubStatus("RESPONS SUARA JARVIS: PULSA NEURAL AKTIF...");
        }

        this.safeRestart();
      };

      try { this.recognition.start(); } catch (e) {}
    }
    });
  }
})(window);
