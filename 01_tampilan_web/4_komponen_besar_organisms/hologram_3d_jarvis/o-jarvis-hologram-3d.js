/* o-jarvis-hologram-3d.js — Organism Layer: 3D Holographic WebGL controller & weights. */
window.mouthOpening = window.mouthOpening || 0;
window.isListening = window.isListening || false;

(function (global) {
  const S = {
    scene: null, camera: null, renderer: null, faceGeometry: null, faceMesh: null, faceParticles: null,
    orbitRing1: null, orbitRing2: null, orbitRing3: null, scanRing: null, projectorCone: null, audioLines: null,
    dataDust: null, neuralCore: null, brainParticles: null,
    mouseX: 0, mouseY: 0, targetX: 0, targetY: 0,
    currentVisualState: 'LISTENING', smoothedMouth: 0, faceBounds: null,
    origX: null, origY: null, origZ: null, lowerJawWeight: null, upperLipWeight: null,
    smoothBands: new Float32Array(64),
    STATE_PALETTES: {
      IDLE:      { face: 0x00e5ff, core: 0x38bdf8, ring1: 0x00f0ff, ring2: 0x0ea5e9, wave: 0x38bdf8, speed: 0.7 },
      LISTENING: { face: 0x00f5ff, core: 0x38bdf8, ring1: 0x00f0ff, ring2: 0x34d399, wave: 0x00f0ff, speed: 1.0 },
      THINKING:  { face: 0x818cf8, core: 0xc084fc, ring1: 0xa78bfa, ring2: 0x38bdf8, wave: 0xa78bfa, speed: 2.2 },
      SPEAKING:  { face: 0x22f3ee, core: 0x34d399, ring1: 0x00f0ff, ring2: 0x34d399, wave: 0x34d399, speed: 1.45 },
      ALERT:     { face: 0xf59e0b, core: 0xef4444, ring1: 0xef4444, ring2: 0xf59e0b, wave: 0xef4444, speed: 2.5 }
    },
    targetFaceColor: null, targetCoreColor: null, targetRing1Color: null, targetRing2Color: null, targetWaveColor: null
  };

  const JarvisHologram3D = {
    _s: S,

    setMouthOpening(val) {
      global.mouthOpening = Number(val) || 0;
    },

    getMouthOpening() {
      return Number(global.mouthOpening) || 0;
    },

    setState(state) {
      const s = String(state || 'LISTENING').toUpperCase();
      if (S.STATE_PALETTES[s]) {
        S.currentVisualState = s;
      } else if (s === 'INTERRUPTED') {
        S.currentVisualState = 'LISTENING';
      } else if (s === 'ERROR' || s === 'CRITICAL') {
        S.currentVisualState = 'ALERT';
      }
      this._applyTargetColors();
    },

    _applyTargetColors() {
      if (typeof THREE === 'undefined') return;
      const p = S.STATE_PALETTES[S.currentVisualState] || S.STATE_PALETTES.LISTENING;
      if (S.targetFaceColor) S.targetFaceColor.setHex(p.face);
      if (S.targetCoreColor) S.targetCoreColor.setHex(p.core);
      if (S.targetRing1Color) S.targetRing1Color.setHex(p.ring1);
      if (S.targetRing2Color) S.targetRing2Color.setHex(p.ring2);
      if (S.targetWaveColor) S.targetWaveColor.setHex(p.wave);
    },

    init() {
      if (this._initialized) return;
      this._initialized = true;
      this.initThreeJS();

      document.addEventListener('mousemove', (event) => {
        const halfX = (window.innerWidth || 1280) / 2;
        const halfY = (window.innerHeight || 720) / 2;
        S.mouseX = Math.max(-110, Math.min(110, (event.clientX - halfX) * 0.14));
        S.mouseY = Math.max(-60, Math.min(60, (event.clientY - halfY) * 0.10));
      });

      const bus = (global.Services && global.Services.EventBus) || global.Bus;
      if (bus && typeof bus.on === 'function') {
        bus.on('jarvis:state', (st) => this.setState(st));
        bus.on('jarvis:alert', () => {
          this.setState('ALERT');
          setTimeout(() => this.setState('LISTENING'), 8000);
        });
      }
    },

    _precomputeLipSyncWeights(geom) {
      geom.computeBoundingBox();
      S.faceBounds = geom.boundingBox.clone();
      const minY = S.faceBounds.min.y;
      const maxY = S.faceBounds.max.y;
      const h = Math.max(1, maxY - minY);
      const maxX = Math.max(Math.abs(S.faceBounds.min.x), Math.abs(S.faceBounds.max.x), 1);
      const maxZ = Math.max(S.faceBounds.max.z, 1);

      // Calibrated facial landmarks on WaltHead.obj (front face is +Z)
      const mouthCenterY = minY + h * 0.255;
      const upperLipY = minY + h * 0.295;
      const jawBottomY = minY + h * 0.11;

      const posAttr = geom.attributes.position;
      const n = posAttr.count;
      S.origX = new Float32Array(n);
      S.origY = new Float32Array(n);
      S.origZ = new Float32Array(n);
      S.lowerJawWeight = new Float32Array(n);
      S.upperLipWeight = new Float32Array(n);

      for (let i = 0; i < n; i++) {
        const x = posAttr.getX(i);
        const y = posAttr.getY(i);
        const z = posAttr.getZ(i);
        S.origX[i] = x;
        S.origY[i] = y;
        S.origZ[i] = z;

        // Only articulate FRONT face vertices (z > 22% of maxZ) so back of head/neck never moves
        const frontMask = z > maxZ * 0.18 ? Math.min(1, (z - maxZ * 0.18) / (maxZ * 0.45)) : 0;
        if (frontMask <= 0) continue;

        const normX = x / (maxX * 0.44);
        const xFalloff = Math.exp(-(normX * normX) * 1.65);

        // Lower lip + chin hinge zone (below mouthCenterY down to jawBottomY)
        if (y <= mouthCenterY + h * 0.03 && y >= jawBottomY - h * 0.06) {
          const dy = (y - (mouthCenterY - h * 0.035)) / (h * 0.11);
          const yFalloff = Math.exp(-(dy * dy) * 1.15);
          S.lowerJawWeight[i] = frontMask * xFalloff * yFalloff;
        }

        // Subtle upper lip lift on loud vowels
        if (y > mouthCenterY && y <= upperLipY + h * 0.06) {
          const dyU = (y - upperLipY) / (h * 0.045);
          const yFalloffU = Math.exp(-(dyU * dyU) * 1.8);
          S.upperLipWeight[i] = frontMask * xFalloff * yFalloffU * 0.32;
        }
      }
    },

    resize() {
      const container = document.getElementById('jrv-webgl-container');
      if (!container || !S.camera || !S.renderer) return;
      const w = container.clientWidth;
      const h = container.clientHeight;
      if (w > 0 && h > 0) {
        S.camera.aspect = w / h;
        S.camera.updateProjectionMatrix();
        S.renderer.setSize(w, h);
      }
    }
  };

  global.JarvisWebGL = JarvisHologram3D;
  global.UI = global.UI || {};
  global.UI.Organisms = global.UI.Organisms || {};
  global.UI.Organisms.JarvisHologram3D = JarvisHologram3D;
})(window);
