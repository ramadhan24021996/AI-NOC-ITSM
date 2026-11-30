/* jarvis-duplex-voice-audio.service.js — Services Layer: Microphone capture, PCM playback & lip-sync. */
(function () {
  'use strict';
  if (window.JarvisDuplexVoiceEngine) {
    Object.assign(window.JarvisDuplexVoiceEngine.prototype, {
    _processAudioSamples(inputData) {
        if (!this.isRecording || !inputData || inputData.length === 0) return;

        let sum = 0;
        for (let i = 0; i < inputData.length; i++) {
            sum += inputData[i] * inputData[i];
        }
        const rms = Math.sqrt(sum / inputData.length);

        // Adaptive noise-floor tracking while not speaking; sustained speech (>= 3 frames
        // above dynamic threshold) triggers true barge-in without echo false positives.
        if (this.isPlaying || this.avatarState === 'SPEAKING') {
            const bargeThreshold = Math.max(0.055, Math.min(0.18, (this._noiseFloor || 0.015) * 2.8));
            if (rms > bargeThreshold) {
                this._bargeInFrames = (this._bargeInFrames || 0) + 1;
                if (this._bargeInFrames >= 3) {
                    this._bargeInFrames = 0;
                    this.triggerBargeIn();
                }
            } else {
                this._bargeInFrames = 0;
            }
        } else {
            this._bargeInFrames = 0;
            if (rms < 0.08) {
                this._noiseFloor = (this._noiseFloor || 0.015) * 0.92 + rms * 0.08;
            }
        }

        // Send PCM 16-bit binary chunk over WebSocket
        if (this.socket && this.socket.readyState === WebSocket.OPEN) {
            const pcm16 = this.float32ToPCM16(inputData);
            this.socket.send(pcm16.buffer);
        }
    },

    async startMicrophone() {
        if (this.isRecording) return;
        if (!this.audioCtx) await this.init();

        try {
            this.mediaStream = await navigator.mediaDevices.getUserMedia({
                audio: {
                    echoCancellation: true,
                    noiseSuppression: true,
                    autoGainControl: true,
                    channelCount: 1,
                    sampleRate: 16000
                },
                video: false
            });
            const source = this.audioCtx.createMediaStreamSource(this.mediaStream);

            // [PILAR 5] Off-main-thread AudioWorkletNode with graceful ScriptProcessorNode fallback
            let workletConnected = false;
            if (this.audioCtx.audioWorklet && typeof window.AudioWorkletNode !== 'undefined') {
                try {
                    if (!this._workletModuleLoaded) {
                        const workletCode = `
                            class JarvisPcmCaptureProcessor extends AudioWorkletProcessor {
                                constructor() {
                                    super();
                                    this._buf = new Float32Array(4096);
                                    this._offset = 0;
                                }
                                process(inputs) {
                                    const input = inputs[0];
                                    if (input && input[0]) {
                                        const ch = input[0];
                                        for (let i = 0; i < ch.length; i++) {
                                            this._buf[this._offset++] = ch[i];
                                            if (this._offset >= 4096) {
                                                this.port.postMessage(this._buf.slice(0));
                                                this._offset = 0;
                                            }
                                        }
                                    }
                                    return true;
                                }
                            }
                            registerProcessor('jarvis-pcm-capture-processor', JarvisPcmCaptureProcessor);
                        `;
                        const blob = new Blob([workletCode], { type: 'application/javascript' });
                        const url = URL.createObjectURL(blob);
                        await this.audioCtx.audioWorklet.addModule(url);
                        URL.revokeObjectURL(url);
                        this._workletModuleLoaded = true;
                    }
                    this.workletNode = new AudioWorkletNode(this.audioCtx, 'jarvis-pcm-capture-processor');
                    this.workletNode.port.onmessage = (evt) => {
                        this._processAudioSamples(evt.data);
                    };
                    source.connect(this.workletNode);
                    this.workletNode.connect(this.audioCtx.destination);
                    workletConnected = true;
                } catch (wkErr) {
                    console.debug('[JARVIS-DUPLEX] AudioWorklet fallback to ScriptProcessorNode:', wkErr);
                }
            }

            if (!workletConnected) {
                // Buffer size 4096 = ~170ms audio chunks
                this.scriptProcessor = this.audioCtx.createScriptProcessor(4096, 1, 1);
                source.connect(this.scriptProcessor);
                this.scriptProcessor.connect(this.audioCtx.destination);
                this.scriptProcessor.onaudioprocess = (e) => {
                    this._processAudioSamples(e.inputBuffer.getChannelData(0));
                };
            }

            this.isRecording = true;
            console.debug('[JARVIS-DUPLEX] Microphone recording active. Streaming PCM audio...');
        } catch (err) {
            console.error('[JARVIS-DUPLEX] Mic access error:', err);
            this.onError('Gagal mengakses mikrofon.');
        }
    },

    stopMicrophone() {
        this.isRecording = false;
        if (this.workletNode) {
            try { this.workletNode.disconnect(); } catch (e) {}
            this.workletNode = null;
        }
        if (this.scriptProcessor) {
            this.scriptProcessor.disconnect();
            this.scriptProcessor = null;
        }
        if (this.mediaStream) {
            this.mediaStream.getTracks().forEach(track => track.stop());
            this.mediaStream = null;
        }
        console.debug('[JARVIS-DUPLEX] Microphone stopped.');
    },

    playAudioChunkBase64(b64Audio) {
        if (!this.audioCtx || !b64Audio) return;
        this._audioQueue = this._audioQueue || [];
        this._audioQueue.push(b64Audio);
        if (!this._isProcessingQueue) {
            this._playNextInQueue();
        }
    },

    _playNextInQueue() {
        if (!this.audioCtx || !this._audioQueue || this._audioQueue.length === 0) {
            this._isProcessingQueue = false;
            if (this.activeSourceNodes.length === 0) {
                this.isPlaying = false;
            }
            return;
        }
        this._isProcessingQueue = true;
        const b64Audio = this._audioQueue.shift();
        const binaryStr = window.atob(b64Audio);
        const len = binaryStr.length;
        const bytes = new Uint8Array(len);
        for (let i = 0; i < len; i++) {
            bytes[i] = binaryStr.charCodeAt(i);
        }

        const epoch = this._playbackEpoch;
        this.audioCtx.decodeAudioData(bytes.buffer, (audioBuffer) => {
            // Check if barge-in cleared playback while decoding
            if (epoch !== this._playbackEpoch || (!this._isProcessingQueue && (!this._audioQueue || this._audioQueue.length === 0))) {
                return;
            }
            const source = this.audioCtx.createBufferSource();
            source.buffer = audioBuffer;
            if (this.outputAnalyser) {
                source.connect(this.outputAnalyser);
            } else {
                source.connect(this.audioCtx.destination);
            }
            source.onended = () => {
                const idx = this.activeSourceNodes.indexOf(source);
                if (idx !== -1) this.activeSourceNodes.splice(idx, 1);
                if (this.activeSourceNodes.length === 0 && (!this._audioQueue || this._audioQueue.length === 0)) {
                    this._stopLipSyncLoop();
                }
                if (epoch === this._playbackEpoch) {
                    this._playNextInQueue();
                }
            };
            this.activeSourceNodes.push(source);
            this.isPlaying = true;
            this._startLipSyncLoop();
            source.start(0);
        }, (err) => {
            console.warn('[JARVIS-DUPLEX] Audio decode warning:', err);
            if (epoch === this._playbackEpoch) {
                this._playNextInQueue();
            }
        });
    },

    _startLipSyncLoop() {
        if (this._lipSyncRaf || !this.outputAnalyser || !this._outputFreqData) return;
        const tick = () => {
            if (!this.isPlaying) {
                this._stopLipSyncLoop();
                return;
            }
            this.outputAnalyser.getByteFrequencyData(this._outputFreqData);
            window.jarvisAudioBands = this._outputFreqData;
            let sum = 0;
            const startBin = 2;
            const endBin = Math.min(30, this._outputFreqData.length);
            for (let i = startBin; i < endBin; i++) {
                sum += this._outputFreqData[i];
            }
            const avg = sum / Math.max(1, endBin - startBin);
            window.mouthOpening = avg > 3 ? Math.min(18, Math.max(1.2, (avg / 145) * 16)) : 0.35;
            this._lipSyncRaf = requestAnimationFrame(tick);
        };
        this._lipSyncRaf = requestAnimationFrame(tick);
    },

    _stopLipSyncLoop() {
        if (this._lipSyncRaf) {
            cancelAnimationFrame(this._lipSyncRaf);
            this._lipSyncRaf = null;
        }
        window.mouthOpening = 0;
        window.jarvisAudioBands = null;
    },

    stopLocalPlayback() {
        this._playbackEpoch = (this._playbackEpoch || 0) + 1;
        this._audioQueue = [];
        this._isProcessingQueue = false;
        this.activeSourceNodes.forEach(node => {
            try { node.stop(); } catch (e) {}
        });
        this.activeSourceNodes = [];
        this.isPlaying = false;
        this._stopLipSyncLoop();
    }
    });
  }
})();
