/* jarvis-auto-mic.service.js — Services Layer: JARVIS Auto-Mic controller & WAV encoder. */
(function (global) {
  function normalizePhonetics(text) {
    if (!text) return "";
    let norm = text;
    const replacements = [
      [/\b(jervis|jarfis|zarvis|charvis|jaspis|jarvisnya|servis|servisnya)\b/gi, "jarvis"],
      [/\b(yutub|yutup|utub|youtub)\b/gi, "youtube"],
      [/\b(chat\s*jipiti|chat\s*gipiti|gipiti|gpt\s*ei|gpt\s*ai|gpt\s*e\s*i|gpt\s*i|ji\s*pi\s*ti|ji\s*pe\s*te|chat\s*gpt|chat\s*gpt\s*ai|jet\.ai|gepeto|gpt\.ai|gpt)\b/gi, "chatgpt"],
      [/\b(live\s*cat|live\s*catting|lai\s*cat)\b/gi, "live chat"],
      [/\b(live\s*lock|live\s*lok|live\s*loc|live\s*look|lai\s*log|live\s*lognya)\b/gi, "live log"],
      [/\b(open\s*menu|open)\b/gi, "buka"],
      [/\b(buka\s*remote\s*akses|remote\s*akses|akses\s*remote)\b/gi, "remote"],
      [/\b(pcnux|pc\s*nux|pc\s*nuk|nux|nuk|noob|nobe)\b/gi, "PC-MKT-NUC"],
      [/\b(rus\s*desk|rasdesk|rosdesk|rusdek|rust\s*desk)\b/gi, "rustdesk"],
      [/\b(vi\s*en\s*si|vensi|pi\s*en\s*si)\b/gi, "vnc"],
      [/\b(ar\s*di\s*pi|er\s*de\s*pe|er\s*di\s*pi)\b/gi, "rdp"],
      [/\b(es\s*es\s*ha|es\s*es\s*h)\b/gi, "ssh"],
      [/\b(si\s*p\s*u|se\s*p\s*u|ce\s*p\s*u|sepuh|sepu|si\s*pi\s*u|se\s*pi\s*u)\b/gi, "cpu"],
      [/\b(rem|raem)\b/gi, "ram"],
      [/\b(disik|desks)\b/gi, "disk"],
      [/\b(hel|helth|heltek|helcek|helsek|halk\s*cek)\b/gi, "health"],
      [/\b(servr|serv|servernya)\b/gi, "server"],
      [/\b(priter|printe)\b/gi, "printer"],
      [/\b(devis|divais|devaice)\b/gi, "device"],
      [/\b(stat|satus|tatus)\b/gi, "status"],
      [/\b(spuler|sipuler|spoler|spul)\b/gi, "spooler"],
      [/\b(posgres|postgre|pos\s*gres)\b/gi, "postgresql"],
      [/\b(flas\s*dns|plas\s*dns|plas\s*d\s*en\s*es|flus\s*dns)\b/gi, "flush dns"],
      [/\b(be\s*ge\s*pe|pejei|bjei)\b/gi, "bgp"],
      [/\b(o\s*te\s*a|otey)\b/gi, "ota"],
      [/\b(fail\s*over|pelover)\b/gi, "failover"],
      [/\b(autit\s*log|otit\s*log)\b/gi, "audit log"],
      [/\b(kosal\s*graf|kausal\s*graf)\b/gi, "causal graph"],
      [/\b(blas\s*radius|blas\s*radios)\b/gi, "blast radius"],
      [/\b(kritikaliti|kritikalitas)\b/gi, "criticality"],
      [/\b(restar|restat|res\s*tat|ristart)\b/gi, "restart"],
      [/\b(apruf|aprof|apruve)\b/gi, "approve"],
      [/\b(rijek|rijec|rejek)\b/gi, "reject"],
      [/\b(netwok|netwoknya|jaringan)\b/gi, "jaringan"],
      [/\b(mikrotik|mikro\s*tik)\b/gi, "mikrotik"],
      [/\b(sisco|sisko)\b/gi, "cisco"],
      [/\b(kashir|kasier)\b/gi, "kasir"],
      [/\b(gudan)\b/gi, "gudang"],
      [/\b(on\s*lein|onlin|on\s*line)\b/gi, "online"],
      [/\b(of\s*lein|offlin|of\s*line)\b/gi, "offline"],
      [/\b(sistem|sistemnya)\b/gi, "sistem"]
    ];
    for (const [pat, rep] of replacements) {
      norm = norm.replace(pat, rep);
    }
    return norm;
  }

  function forceOpenTab(url) {
    if (!url) return false;
    try {
      if (global.JarvisMediaPlayer && url.includes("youtube.com")) {
        global.JarvisMediaPlayer.play(url);
      }
    } catch (e) {}

    try {
      const win = window.open(url, '_blank');
      if (win) {
        try { win.focus(); } catch (e) {}
        return true;
      }
    } catch (e) {}
    try {
      const a = document.createElement('a');
      a.href = url;
      a.target = '_blank';
      a.rel = 'noopener noreferrer';
      document.body.appendChild(a);
      a.click();
      setTimeout(() => { try { document.body.removeChild(a); } catch (e) {} }, 500);
      return true;
    } catch (e) {
      return false;
    }
  }

  function resolveTargetUrl(rawText) {
    const q = rawText.toLowerCase().trim();
    if (/\b(?:kesukaan|favorit|favo|fav)\b/i.test(q) || q === "musik" || q === "play musik" || q === "play music") {
      return "https://www.youtube.com/watch?v=smk6RW2TMIM&list=RDsmk6RW2TMIM&start_radio=1";
    }
    if (/\b(?:chatgpt|chat\s*gpt|gpt\.ai|gpt\s*ai|openai)\b/i.test(q)) {
      let prompt = "";
      const tMatch = q.match(/\b(?:tanyakan|tanya)\s+(?:ke\s+chatgpt|ke\s+gpt)?\s*(.*)/i);
      if (tMatch && tMatch[1]) {
        prompt = tMatch[1].trim();
      }
      if (prompt) {
        return "https://chatgpt.com/?q=" + encodeURIComponent(prompt);
      }
      return "https://chatgpt.com";
    }
    let search = "";
    const mYt = rawText.match(/\b(?:buka\s+youtube|cari\s+di\s+youtube|youtube|yutub)\s*(?:play\s+music|play\s+musik|tentang|cari|lagu|musik|video)?\s*(.*)/i);
    const mPlay = rawText.match(/\b(?:play|putar|setel|dengarkan)\s+(?:musik|lagu|music|video|song|track)?\s*(.*)/i);

    if (mYt && mYt[1] && mYt[1].trim()) {
      search = mYt[1].replace(/^(?:tentang|lagu|musik|video|cari|play|music)\s+/i, "").trim();
    } else if (mPlay && mPlay[1] && mPlay[1].trim()) {
      search = mPlay[1].replace(/^(?:tentang|lagu|musik|video|cari|music)\s+/i, "").trim();
    }

    if (search && search.length > 0 && !["musik", "music", "lagu"].includes(search.toLowerCase())) {
      return "https://www.youtube.com/results?search_query=" + encodeURIComponent(search);
    }
    return "https://www.youtube.com/watch?v=smk6RW2TMIM&list=RDsmk6RW2TMIM&start_radio=1";
  }

  const JarvisAutoMic = {
    _forceOpenTab: forceOpenTab,
    _resolveTargetUrl: resolveTargetUrl,

  recognition: null,

  isMuted: false,

  mouthInterval: null,

  isSpeaking: false,

  currentAudioEl: null,

  restartTimer: null,

  whisperFallbackActive: false,

  whisperStream: null,

  whisperAudioCtx: null,

  whisperProcessor: null,

  init() {
      if (this._initialized) return;
      this._initialized = true;
      global.JarvisAutoMic = this;
      this.setupSpeechRecognition();
      const unlockHandler = () => {
        this.unlockAudio();
        if (!global.isListening && !this.isMuted && !this.isSpeaking) {
          this.safeRestart();
        }
      };
      document.addEventListener('click', unlockHandler, { once: true });
      document.addEventListener('keydown', unlockHandler, { once: true });
      if (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisHologram3D) {
        global.UI.Organisms.JarvisHologram3D.init();
      } else if (global.JarvisWebGL) {
        global.JarvisWebGL.init();
      }
    },

  unlockAudio() {
      if ('speechSynthesis' in window) {
        try { window.speechSynthesis.resume(); } catch (e) {}
      }
      try {
        const AudioCtx = window.AudioContext || window.webkitAudioContext;
        if (AudioCtx) {
          if (!this._unlockCtx) this._unlockCtx = new AudioCtx();
          if (this._unlockCtx.state === 'suspended') this._unlockCtx.resume();
        }
      } catch (e) {}
    },

  stopCurrentAudio() {
      if (this.currentAudioEl) {
        try {
          this.currentAudioEl.pause();
          this.currentAudioEl.currentTime = 0;
        } catch (e) {}
        this.currentAudioEl = null;
      }
      if ('speechSynthesis' in window) {
        try { window.speechSynthesis.cancel(); } catch (e) {}
      }
      this.isSpeaking = false;
      this.animateMouth(false);
    },

  animateMouth(talking, audioEl) {
      if (this.mouthInterval) {
        clearInterval(this.mouthInterval);
        this.mouthInterval = null;
      }
      if (this._lipSyncRaf) {
        cancelAnimationFrame(this._lipSyncRaf);
        this._lipSyncRaf = null;
      }
      if (!talking) {
        global.mouthOpening = 0;
        global.jarvisAudioBands = null;
        if (global.JarvisWebGL && typeof global.JarvisWebGL.setState === 'function') {
          global.JarvisWebGL.setState('LISTENING');
        }
        setTimeout(() => { global.mouthOpening = 0; }, 50);
        return;
      }
      if (global.JarvisWebGL && typeof global.JarvisWebGL.setState === 'function') {
        global.JarvisWebGL.setState('SPEAKING');
      }

      const targetAudio = audioEl || this.currentAudioEl;
      let analyser = null;
      let freqData = null;

      if (targetAudio && (window.AudioContext || window.webkitAudioContext)) {
        try {
          const Ctx = window.AudioContext || window.webkitAudioContext;
          if (!this._lipSyncCtx) {
            this._lipSyncCtx = new Ctx();
          }
          if (this._lipSyncCtx.state === 'suspended') {
            this._lipSyncCtx.resume().catch(() => {});
          }
          if (!targetAudio._jrvMediaNode) {
            targetAudio._jrvMediaNode = this._lipSyncCtx.createMediaElementSource(targetAudio);
          }
          analyser = this._lipSyncCtx.createAnalyser();
          analyser.fftSize = 256;
          analyser.smoothingTimeConstant = 0.65;
          targetAudio._jrvMediaNode.disconnect();
          targetAudio._jrvMediaNode.connect(analyser);
          analyser.connect(this._lipSyncCtx.destination);
          freqData = new Uint8Array(analyser.frequencyBinCount);
        } catch (fftErr) {
          analyser = null;
        }
      }

      if (analyser && freqData) {
        const updateLipSync = () => {
          if (!this.isSpeaking) {
            global.mouthOpening = 0;
            return;
          }
          analyser.getByteFrequencyData(freqData);
          global.jarvisAudioBands = freqData;
          // Human vocal formant band (~150Hz - 3.8kHz -> bins 2..28 on 256-FFT)
          let sum = 0;
          const startBin = 2;
          const endBin = Math.min(28, freqData.length);
          for (let i = startBin; i < endBin; i++) {
            sum += freqData[i];
          }
          const avg = sum / Math.max(1, endBin - startBin);
          global.mouthOpening = avg > 3 ? Math.min(18, Math.max(1.2, (avg / 165) * 16)) : 0.4;
          this._lipSyncRaf = requestAnimationFrame(updateLipSync);
        };
        this._lipSyncRaf = requestAnimationFrame(updateLipSync);
      } else {
        // Smooth natural syllabic cadence fallback for Web Speech API synthesis
        const t0 = performance.now();
        this.mouthInterval = setInterval(() => {
          const dt = performance.now() - t0;
          const syllableWave = Math.sin(dt * 0.018) * 4.5 + Math.sin(dt * 0.041) * 3.5 + 6.5;
          global.mouthOpening = Math.max(0.5, Math.min(16, syllableWave));
        }, 50);
      }
    },

  toggleListeningManual() {
      this.unlockAudio();
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      if (this.whisperFallbackActive) {
        this.isMuted = !this.isMuted;
        if (ui) {
          ui.setStatus(
            this.isMuted ? "STATUS: MIC MUTED" : "STATUS: MENDENGARKAN (WHISPER)...",
            this.isMuted ? "#f87171" : "#00F0FF"
          );
        }
        return;
      }
      if (!this.recognition) {
        this.startWhisperMicFallback();
        return;
      }
      if (global.isListening) {
        try { this.recognition.stop(); } catch (e) {}
      } else {
        try { this.recognition.start(); } catch (e) { console.warn("Recognition start ignored:", e); }
      }
    },

  toggleMic() {
      this.unlockAudio();
      this.isMuted = !this.isMuted;
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      if (this.isMuted) {
        if (ui) ui.setMicButtonLabel('Mic Muted');
        if (this.recognition) { try { this.recognition.stop(); } catch (e) {} }
      } else {
        if (ui) ui.setMicButtonLabel('Mic Auto-On');
        this.safeRestart();
      }
    },

  submitManualCmd() {
      this.unlockAudio();
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      const val = ui ? ui.consumeManualInput() : '';
      if (!val) return;
      this.sendQuery(val);
    },

  safeRestart() {
      if (this.isMuted || this.isSpeaking) return;
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      if (this.whisperFallbackActive) {
        global.isListening = true;
        if (ui) {
          ui.setStatus("STATUS: MENDENGARKAN (NEURAL STT)...", "#00F0FF");
          ui.setSubStatus("RESPONS SUARA JARVIS: MENDENGARKAN SUARA OPERATOR...");
        }
        return;
      }
      if (this.restartTimer) clearTimeout(this.restartTimer);
      this.restartTimer = setTimeout(() => {
        if (!this.isMuted && !this.isSpeaking && this.recognition) {
          try { this.recognition.start(); } catch (e) {}
        }
      }, 400);
    }
  };

  global.normalizePhonetics = normalizePhonetics;
  global.JarvisAutoMic = JarvisAutoMic;
  global.Services = global.Services || {};
  global.Services.JarvisAutoMic = JarvisAutoMic;
})(window);
