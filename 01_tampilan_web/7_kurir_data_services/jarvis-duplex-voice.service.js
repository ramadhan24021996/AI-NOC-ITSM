/* jarvis-duplex-voice.service.js — Services Layer: WebSocket Duplex Voice session engine. */
class JarvisDuplexVoiceEngine {
  constructor(options = {}) {
        this.wsUrl = options.wsUrl || `${window.location.protocol === 'https:' ? 'wss:' : 'ws:'}//${window.location.host}/api/jarvis/voice/duplex`;
        this.socket = null;
        this.audioCtx = null;
        this.mediaStream = null;
        this.scriptProcessor = null;
        this.activeSourceNodes = [];
        this.isRecording = false;
        this.isPlaying = false;
        this.avatarState = 'IDLE';
        this._playbackEpoch = 0;
        this._minGenerationId = 0;
        this._lastGenerationId = 0;
        this._noiseFloor = 0.015;
        this._lastBargeInMs = 0;

        // Callbacks
        this.onAvatarStateChange = options.onAvatarStateChange || (() => {});
        this.onAnswerText = options.onAnswerText || (() => {});
        this.onError = options.onError || (() => {});
    }

  async init() {
        try {
            const AudioContext = window.AudioContext || window.webkitAudioContext;
            this.audioCtx = new AudioContext({ sampleRate: 16000 });
            this.outputAnalyser = this.audioCtx.createAnalyser();
            this.outputAnalyser.fftSize = 256;
            this.outputAnalyser.smoothingTimeConstant = 0.72;
            this.outputAnalyser.connect(this.audioCtx.destination);
            this._outputFreqData = new Uint8Array(this.outputAnalyser.frequencyBinCount);
            this._lipSyncRaf = null;
            this._bargeInFrames = 0;
            console.debug('[JARVIS-DUPLEX] AudioContext + AnalyserNode initialized (16kHz)');
            return true;
        } catch (err) {
            console.error('[JARVIS-DUPLEX] AudioContext init failed:', err);
            this.onError('Web Audio API not supported');
            return false;
        }
    }

  float32ToPCM16(float32Array) {
        const pcm16 = new Int16Array(float32Array.length);
        for (let i = 0; i < float32Array.length; i++) {
            const s = Math.max(-1, Math.min(1, float32Array[i]));
            pcm16[i] = s < 0 ? s * 0x8000 : s * 0x7FFF;
        }
        return pcm16;
    }

  connect() {
        if (this.socket && (this.socket.readyState === WebSocket.OPEN || this.socket.readyState === WebSocket.CONNECTING)) {
            return;
        }

        console.debug(`[JARVIS-DUPLEX] Connecting to Full-Duplex WebSocket: ${this.wsUrl}`);
        const wsToken = sessionStorage.getItem('noc_jwt_token');
        this.socket = wsToken ? new WebSocket(this.wsUrl, ['bearer', wsToken]) : new WebSocket(this.wsUrl);

        this.socket.onopen = () => {
            this._minGenerationId = 0;
            this._lastGenerationId = 0;
            this._bargeInFrames = 0;
            console.debug('[JARVIS-DUPLEX] ⚡ Full-Duplex Voice WebSocket Connected');
            this.updateState('LISTENING');
        };

        this.socket.onmessage = (event) => {
            try {
                const data = JSON.parse(event.data);
                this.handleServerEvent(data);
            } catch (e) {
                console.warn('[JARVIS-DUPLEX] Binary frame or unparseable text frame received');
            }
        };

        this.socket.onerror = (err) => {
            console.error('[JARVIS-DUPLEX] WebSocket Error:', err);
            this.onError('WebSocket connection error');
        };

        this.socket.onclose = () => {
            console.debug('[JARVIS-DUPLEX] WebSocket Disconnected');
            this.updateState('IDLE');
        };
    }

  handleServerEvent(data) {
        if (typeof data.generation_id === 'number') {
            if (data.event === 'barge_in_ack') {
                this._minGenerationId = Math.max(this._minGenerationId, data.generation_id);
                this.stopLocalPlayback();
                this.updateState('LISTENING');
                return;
            }
            if (data.generation_id < this._minGenerationId) {
                return; // Drop stale frames from cancelled generation
            }
            this._lastGenerationId = Math.max(this._lastGenerationId, data.generation_id);
        }

        if (data.avatar_state) {
            this.updateState(data.avatar_state);
        }

        if (data.answer_text) {
            this.onAnswerText(data.answer_text, data.intent);
        }

        if (data.audio_chunk_b64) {
            this.playAudioChunkBase64(data.audio_chunk_b64);
        }

        if (data.avatar_state === 'INTERRUPTED') {
            this.stopLocalPlayback();
        }
    }

  sendTextQuery(text) {
        if (!this.socket || this.socket.readyState !== WebSocket.OPEN) {
            this.connect();
        }
        const payload = JSON.stringify({ question: text });
        this.socket.send(payload);
        this.updateState('THINKING');
    }

  triggerBargeIn() {
        const now = Date.now();
        if (now - (this._lastBargeInMs || 0) < 400) return;
        this._lastBargeInMs = now;
        this._minGenerationId = Math.max(this._minGenerationId, (this._lastGenerationId || 0) + 1);
        console.debug('[JARVIS-DUPLEX] ⚡ BARGE-IN TRIGGERED BY USER SPEECH! Stopping playback...');
        this.stopLocalPlayback();
        if (this.socket && this.socket.readyState === WebSocket.OPEN) {
            this.socket.send(JSON.stringify({ action: 'barge_in' }));
        }
        this.updateState('LISTENING');
    }

  updateState(newState) {
        this.avatarState = newState;
        if (window.JarvisWebGL && typeof window.JarvisWebGL.setState === 'function') {
            window.JarvisWebGL.setState(newState);
        }
        this.onAvatarStateChange(newState);
    }

  disconnect() {
        this.stopMicrophone();
        this.stopLocalPlayback();
        if (this.socket) {
            this.socket.close();
            this.socket = null;
        }
    }
}
window.JarvisDuplexVoiceEngine = JarvisDuplexVoiceEngine;
window.Services = window.Services || {};
window.Services.JarvisDuplex = JarvisDuplexVoiceEngine;
