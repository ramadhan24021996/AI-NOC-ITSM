/**
 * Atomic Design — Organism Layer: 3D Holographic Head Face WebGL Engine (Perfected v5.0)
 * Path: /static/js/components/organisms/o-jarvis-hologram-3d.js
 * Provides: window.JarvisWebGL & window.UI.Organisms.JarvisHologram3D
 *
 * v5.0 Refinements:
 *  - Bounding-box calibrated 3D front-only jaw & lip-sync hinge (lower jaw + lip move downward & slightly back in Z, never distorting the back of the head/neck)
 *  - Smooth spring-damped mouth envelope (zero jitter, organic syllabic cadence)
 *  - Real-time Web Audio FFT spectrum bar (reads window.jarvisAudioBands with smooth decay)
 *  - Subtle holographic vertical scan-beam & lower volumetric projector cone
 *  - Crisp non-obstructing rear HUD halo rings + state-reactive palette (LISTENING / THINKING / SPEAKING / ALERT)
 */
window.mouthOpening = window.mouthOpening || 0;
window.isListening = window.isListening || false;

(function (global) {
  let scene, camera, renderer, faceGeometry, faceMesh, faceParticles;
  let orbitRing1, orbitRing2, orbitRing3, scanRing, projectorCone, audioLines;
  let dataDust, neuralCore, brainParticles;
  let mouseX = 0, mouseY = 0, targetX = 0, targetY = 0;
  let currentVisualState = 'LISTENING';
  let smoothedMouth = 0;
  let faceBounds = null;

  // Store original X, Y, Z & precomputed lip-sync weights per vertex for silky 60 FPS jaw articulation
  let origX, origY, origZ, lowerJawWeight, upperLipWeight;
  const smoothBands = new Float32Array(64);

  const STATE_PALETTES = {
    IDLE:      { face: 0x00e5ff, core: 0x38bdf8, ring1: 0x00f0ff, ring2: 0x0ea5e9, wave: 0x38bdf8, speed: 0.7 },
    LISTENING: { face: 0x00f5ff, core: 0x38bdf8, ring1: 0x00f0ff, ring2: 0x34d399, wave: 0x00f0ff, speed: 1.0 },
    THINKING:  { face: 0x818cf8, core: 0xc084fc, ring1: 0xa78bfa, ring2: 0x38bdf8, wave: 0xa78bfa, speed: 2.2 },
    SPEAKING:  { face: 0x22f3ee, core: 0x34d399, ring1: 0x00f0ff, ring2: 0x34d399, wave: 0x34d399, speed: 1.45 },
    ALERT:     { face: 0xf59e0b, core: 0xef4444, ring1: 0xef4444, ring2: 0xf59e0b, wave: 0xef4444, speed: 2.5 },
  };

  let targetFaceColor, targetCoreColor, targetRing1Color, targetRing2Color, targetWaveColor;

  const JarvisHologram3D = {
    setMouthOpening(val) {
      global.mouthOpening = Number(val) || 0;
    },

    getMouthOpening() {
      return Number(global.mouthOpening) || 0;
    },

    setState(state) {
      const s = String(state || 'LISTENING').toUpperCase();
      if (STATE_PALETTES[s]) {
        currentVisualState = s;
      } else if (s === 'INTERRUPTED') {
        currentVisualState = 'LISTENING';
      } else if (s === 'ERROR' || s === 'CRITICAL') {
        currentVisualState = 'ALERT';
      }
      this._applyTargetColors();
    },

    _applyTargetColors() {
      if (typeof THREE === 'undefined') return;
      const p = STATE_PALETTES[currentVisualState] || STATE_PALETTES.LISTENING;
      if (targetFaceColor) targetFaceColor.setHex(p.face);
      if (targetCoreColor) targetCoreColor.setHex(p.core);
      if (targetRing1Color) targetRing1Color.setHex(p.ring1);
      if (targetRing2Color) targetRing2Color.setHex(p.ring2);
      if (targetWaveColor) targetWaveColor.setHex(p.wave);
    },

    init() {
      if (this._initialized) return;
      this._initialized = true;
      this.initThreeJS();

      document.addEventListener('mousemove', (event) => {
        const halfX = (window.innerWidth || 1280) / 2;
        const halfY = (window.innerHeight || 720) / 2;
        mouseX = Math.max(-110, Math.min(110, (event.clientX - halfX) * 0.14));
        mouseY = Math.max(-60, Math.min(60, (event.clientY - halfY) * 0.10));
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
      faceBounds = geom.boundingBox.clone();
      const minY = faceBounds.min.y;
      const maxY = faceBounds.max.y;
      const h = Math.max(1, maxY - minY);
      const maxX = Math.max(Math.abs(faceBounds.min.x), Math.abs(faceBounds.max.x), 1);
      const maxZ = Math.max(faceBounds.max.z, 1);

      // Calibrated facial landmarks on WaltHead.obj (front face is +Z)
      const mouthCenterY = minY + h * 0.255;
      const upperLipY = minY + h * 0.295;
      const jawBottomY = minY + h * 0.11;

      const posAttr = geom.attributes.position;
      const n = posAttr.count;
      origX = new Float32Array(n);
      origY = new Float32Array(n);
      origZ = new Float32Array(n);
      lowerJawWeight = new Float32Array(n);
      upperLipWeight = new Float32Array(n);

      for (let i = 0; i < n; i++) {
        const x = posAttr.getX(i);
        const y = posAttr.getY(i);
        const z = posAttr.getZ(i);
        origX[i] = x;
        origY[i] = y;
        origZ[i] = z;

        // Only articulate FRONT face vertices (z > 22% of maxZ) so back of head/neck never moves
        const frontMask = z > maxZ * 0.18 ? Math.min(1, (z - maxZ * 0.18) / (maxZ * 0.45)) : 0;
        if (frontMask <= 0) continue;

        const normX = x / (maxX * 0.44);
        const xFalloff = Math.exp(-(normX * normX) * 1.65);

        // Lower lip + chin hinge zone (below mouthCenterY down to jawBottomY)
        if (y <= mouthCenterY + h * 0.03 && y >= jawBottomY - h * 0.06) {
          const dy = (y - (mouthCenterY - h * 0.035)) / (h * 0.11);
          const yFalloff = Math.exp(-(dy * dy) * 1.15);
          lowerJawWeight[i] = frontMask * xFalloff * yFalloff;
        }

        // Subtle upper lip lift on loud vowels
        if (y > mouthCenterY && y <= upperLipY + h * 0.06) {
          const dyU = (y - upperLipY) / (h * 0.045);
          const yFalloffU = Math.exp(-(dyU * dyU) * 1.8);
          upperLipWeight[i] = frontMask * xFalloff * yFalloffU * 0.32;
        }
      }
    },

    initThreeJS() {
      const container = document.getElementById('jrv-webgl-container');
      if (!container || typeof THREE === 'undefined') {
        setTimeout(() => this.initThreeJS(), 100);
        return;
      }

      targetFaceColor = new THREE.Color(STATE_PALETTES.LISTENING.face);
      targetCoreColor = new THREE.Color(STATE_PALETTES.LISTENING.core);
      targetRing1Color = new THREE.Color(STATE_PALETTES.LISTENING.ring1);
      targetRing2Color = new THREE.Color(STATE_PALETTES.LISTENING.ring2);
      targetWaveColor = new THREE.Color(STATE_PALETTES.LISTENING.wave);

      const width = container.clientWidth || 800;
      const height = container.clientHeight || 500;

      scene = new THREE.Scene();
      scene.fog = new THREE.FogExp2(0x020611, 0.0005);

      camera = new THREE.PerspectiveCamera(42, width / height, 0.1, 2200);
      camera.position.set(0, 0, 760);

      renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' });
      renderer.setSize(width, height);
      renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
      container.innerHTML = '';
      container.appendChild(renderer.domElement);

      // Crisp 64x64 luminous holographic particle sprite
      const pCanvas = document.createElement('canvas');
      pCanvas.width = 64;
      pCanvas.height = 64;
      const pCtx = pCanvas.getContext('2d');
      const grad = pCtx.createRadialGradient(32, 32, 0, 32, 32, 32);
      grad.addColorStop(0.0, 'rgba(255,255,255,1)');
      grad.addColorStop(0.24, 'rgba(215,252,255,0.96)');
      grad.addColorStop(0.58, 'rgba(0,240,255,0.34)');
      grad.addColorStop(1.0, 'rgba(0,0,0,0)');
      pCtx.fillStyle = grad;
      pCtx.fillRect(0, 0, 64, 64);
      const texture = new THREE.CanvasTexture(pCanvas);

      // EFFECT 1: Pulsing Neural Core (Inside Cranium)
      neuralCore = new THREE.Group();
      neuralCore.position.set(0, 88, -36);

      const brainGeo = new THREE.BufferGeometry();
      const brainCount = 1600;
      const brainPos = new Float32Array(brainCount * 3);
      const brainOrigPos = new Float32Array(brainCount * 3);
      const brainPhases = new Float32Array(brainCount);

      for (let i = 0; i < brainCount; i++) {
        const r = Math.pow(Math.random(), 0.55) * 64;
        const theta = Math.random() * 2 * Math.PI;
        const phi = Math.acos(2 * Math.random() - 1);

        let x = r * Math.sin(phi) * Math.cos(theta) * 0.85;
        const y = r * Math.sin(phi) * Math.sin(theta) * 0.72;
        const z = r * Math.cos(phi) * 1.08;
        if (x > 0) x += 2; else x -= 2;

        brainPos[i * 3] = x;
        brainPos[i * 3 + 1] = y;
        brainPos[i * 3 + 2] = z;

        brainOrigPos[i * 3] = x;
        brainOrigPos[i * 3 + 1] = y;
        brainOrigPos[i * 3 + 2] = z;
        brainPhases[i] = Math.random() * Math.PI * 2;
      }
      brainGeo.setAttribute('position', new THREE.BufferAttribute(brainPos, 3));
      brainGeo.setAttribute('originalPosition', new THREE.BufferAttribute(brainOrigPos, 3));
      brainGeo.setAttribute('phase', new THREE.BufferAttribute(brainPhases, 1));

      const bDustMat = new THREE.PointsMaterial({
        color: STATE_PALETTES.LISTENING.core,
        size: 3.3,
        map: texture,
        transparent: true,
        blending: THREE.AdditiveBlending,
        depthWrite: false,
        opacity: 0.72
      });
      brainParticles = new THREE.Points(brainGeo, bDustMat);
      neuralCore.add(brainParticles);

      // EFFECT 2: High-Definition 3D Holographic Face Mesh + Particles (OBJLoader)
      if (typeof THREE.OBJLoader === 'function') {
        const objLoader = new THREE.OBJLoader();
        objLoader.load('/static/models/WaltHead.obj', (object) => {
          let loadedMesh;
          object.traverse((child) => {
            if (child.isMesh && !loadedMesh) loadedMesh = child;
          });

          if (loadedMesh) {
            faceGeometry = loadedMesh.geometry;
            faceGeometry.center();
            faceGeometry.scale(5.2, 5.2, 5.2);
            this._precomputeLipSyncWeights(faceGeometry);

            const material = new THREE.PointsMaterial({
              size: 2.7,
              color: STATE_PALETTES.LISTENING.face,
              map: texture,
              blending: THREE.AdditiveBlending,
              depthWrite: false,
              transparent: true,
              opacity: 0.94
            });
            faceParticles = new THREE.Points(faceGeometry, material);
            faceParticles.position.set(0, -14, 0);
            scene.add(faceParticles);

            const wireMat = new THREE.MeshBasicMaterial({
              color: STATE_PALETTES.LISTENING.face,
              wireframe: true,
              transparent: true,
              opacity: 0.036,
              blending: THREE.AdditiveBlending,
              depthWrite: false
            });
            faceMesh = new THREE.Mesh(faceGeometry, wireMat);
            faceMesh.position.set(0, -14, 0);
            scene.add(faceMesh);
            faceMesh.add(neuralCore);
          }
        });
      }

      // EFFECT 3: Ambient Volumetric Data Dust
      const dustGeo = new THREE.BufferGeometry();
      const dustPointsCount = 2200;
      const dustPos = new Float32Array(dustPointsCount * 3);
      for (let i = 0; i < dustPointsCount; i++) {
        dustPos[i * 3] = (Math.random() - 0.5) * 1900;
        dustPos[i * 3 + 1] = (Math.random() - 0.5) * 1400;
        dustPos[i * 3 + 2] = (Math.random() - 0.5) * 1400 - 220;
      }
      dustGeo.setAttribute('position', new THREE.BufferAttribute(dustPos, 3));
      const dustMat = new THREE.PointsMaterial({
        color: 0x38bdf8,
        size: 2.1,
        map: texture,
        transparent: true,
        opacity: 0.38,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      dataDust = new THREE.Points(dustGeo, dustMat);
      scene.add(dataDust);

      // EFFECT 4: Subtle Perspective Grid Floor
      const gridHelper = new THREE.GridHelper(2200, 52, 0x00e5ff, 0x002b55);
      gridHelper.position.y = -320;
      gridHelper.material.transparent = true;
      gridHelper.material.opacity = 0.18;
      scene.add(gridHelper);

      // EFFECT 5: Clean Non-Obstructing Holographic HUD Rings
      // 5a. Outer Halo Ring (behind head, z = -115)
      const ringMat1 = new THREE.MeshBasicMaterial({
        color: STATE_PALETTES.LISTENING.ring1,
        transparent: true,
        opacity: 0.38,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      orbitRing1 = new THREE.Mesh(new THREE.TorusGeometry(246, 1.4, 8, 128), ringMat1);
      orbitRing1.position.set(0, -10, -115);
      scene.add(orbitRing1);

      // 5b. Counter-rotating Segmented Inner Reticle Halo (behind head, z = -125)
      const reticleGeo = new THREE.RingGeometry(218, 223, 64, 1, 0, Math.PI * 1.55);
      const ringMat3 = new THREE.MeshBasicMaterial({
        color: STATE_PALETTES.LISTENING.ring2,
        side: THREE.DoubleSide,
        transparent: true,
        opacity: 0.3,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      orbitRing3 = new THREE.Mesh(reticleGeo, ringMat3);
      orbitRing3.position.set(0, -10, -125);
      scene.add(orbitRing3);

      // 5c. Lower Holographic Emitter Collar Ring (below chin/neck)
      const ringMat2 = new THREE.MeshBasicMaterial({
        color: STATE_PALETTES.LISTENING.ring2,
        wireframe: true,
        transparent: true,
        opacity: 0.28,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      orbitRing2 = new THREE.Mesh(new THREE.TorusGeometry(188, 1.1, 6, 96), ringMat2);
      orbitRing2.position.set(0, -182, -12);
      orbitRing2.rotation.x = Math.PI / 2.25;
      scene.add(orbitRing2);

      // 5d. Subtle Volumetric Hologram Projector Cone rising from emitter collar
      const coneGeo = new THREE.CylinderGeometry(148, 188, 165, 48, 1, true);
      const coneMat = new THREE.MeshBasicMaterial({
        color: 0x00f0ff,
        side: THREE.DoubleSide,
        transparent: true,
        opacity: 0.035,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      projectorCone = new THREE.Mesh(coneGeo, coneMat);
      projectorCone.position.set(0, -105, -20);
      scene.add(projectorCone);

      // 5e. Subtle Vertical Holographic Scan-Ring sweeping across silhouette
      const scanGeo = new THREE.RingGeometry(156, 159, 64);
      const scanMat = new THREE.MeshBasicMaterial({
        color: 0x00f0ff,
        side: THREE.DoubleSide,
        transparent: true,
        opacity: 0.14,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      scanRing = new THREE.Mesh(scanGeo, scanMat);
      scanRing.rotation.x = Math.PI / 2;
      scanRing.position.set(0, -14, -15);
      scene.add(scanRing);

      // EFFECT 6: Real-Time 3D FFT Audio Spectrum Bar (below jawline)
      const audioGeo = new THREE.BufferGeometry();
      const numLines = 64;
      const linePositions = new Float32Array(numLines * 2 * 3);
      audioGeo.setAttribute('position', new THREE.BufferAttribute(linePositions, 3));

      const lineMat = new THREE.LineBasicMaterial({
        color: STATE_PALETTES.LISTENING.wave,
        transparent: true,
        opacity: 0.88,
        blending: THREE.AdditiveBlending
      });
      audioLines = new THREE.LineSegments(audioGeo, lineMat);
      audioLines.position.set(0, -162, 128);
      scene.add(audioLines);

      window.addEventListener('resize', () => {
        this.resize();
      });

      this.animate();
    },

    resize() {
      const container = document.getElementById('jrv-webgl-container');
      if (!container || !camera || !renderer) return;
      const w = container.clientWidth;
      const h = container.clientHeight;
      if (w > 0 && h > 0) {
        camera.aspect = w / h;
        camera.updateProjectionMatrix();
        renderer.setSize(w, h);
      }
    },

    animate() {
      requestAnimationFrame(() => this.animate());

      const panel = document.getElementById('p-jarvis_voice_overview');
      const isActive = panel && panel.classList.contains('active');
      if (document.hidden || (!isActive && !(Number(global.mouthOpening) > 0))) {
        return;
      }
      if (isActive && renderer) {
        const container = document.getElementById('jrv-webgl-container');
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        if (container && container.clientWidth > 0 && Math.abs(renderer.domElement.width / dpr - container.clientWidth) > 8) {
          this.resize();
        }
      }

      // Smooth spring-damped mouth envelope (fast attack 0.35, smooth release 0.18)
      const rawMouth = Math.max(0, Math.min(20, Number(global.mouthOpening) || 0));
      const lerpAlpha = rawMouth > smoothedMouth ? 0.36 : 0.18;
      smoothedMouth += (rawMouth - smoothedMouth) * lerpAlpha;
      if (smoothedMouth < 0.02 && rawMouth === 0) smoothedMouth = 0;

      const isSpeakingNow = smoothedMouth > 0.15;
      const effectiveState = isSpeakingNow ? 'SPEAKING' : currentVisualState;
      const pal = STATE_PALETTES[effectiveState] || STATE_PALETTES.LISTENING;
      const time = Date.now() * 0.0006;
      const spd = pal.speed;

      // Smooth color transitions
      if (targetFaceColor) targetFaceColor.setHex(pal.face);
      if (targetCoreColor) targetCoreColor.setHex(pal.core);
      if (targetRing1Color) targetRing1Color.setHex(pal.ring1);
      if (targetRing2Color) targetRing2Color.setHex(pal.ring2);
      if (targetWaveColor) targetWaveColor.setHex(pal.wave);

      if (faceParticles && faceParticles.material) {
        faceParticles.material.color.lerp(targetFaceColor, 0.07);
        faceParticles.material.size = 2.65 + Math.sin(time * 3.5) * 0.14 + Math.min(0.75, smoothedMouth * 0.055);
      }
      if (faceMesh && faceMesh.material) {
        faceMesh.material.color.lerp(targetFaceColor, 0.07);
        faceMesh.material.opacity = 0.032 + Math.min(0.03, smoothedMouth * 0.0022);
      }
      if (brainParticles && brainParticles.material) {
        brainParticles.material.color.lerp(targetCoreColor, 0.07);
      }
      if (orbitRing1 && orbitRing1.material) {
        orbitRing1.material.color.lerp(targetRing1Color, 0.07);
        orbitRing1.material.opacity = 0.32 + Math.sin(time * 2.5 * spd) * 0.08 + Math.min(0.32, smoothedMouth * 0.022);
      }
      if (orbitRing2 && orbitRing2.material) {
        orbitRing2.material.color.lerp(targetRing2Color, 0.07);
      }
      if (orbitRing3 && orbitRing3.material) {
        orbitRing3.material.color.lerp(targetRing2Color, 0.07);
      }
      if (projectorCone && projectorCone.material) {
        projectorCone.material.color.lerp(targetRing1Color, 0.06);
        projectorCone.material.opacity = 0.028 + Math.min(0.035, smoothedMouth * 0.0025);
      }
      if (scanRing && scanRing.material) {
        scanRing.material.color.lerp(targetRing1Color, 0.06);
        const sweep = Math.sin(time * 1.45);
        scanRing.position.y = -14 + sweep * 145;
        scanRing.material.opacity = (1 - Math.abs(sweep)) * (0.14 + Math.min(0.14, smoothedMouth * 0.01));
      }
      if (audioLines && audioLines.material) {
        audioLines.material.color.lerp(targetWaveColor, 0.09);
      }

      // Gentle camera parallax
      targetX = mouseX;
      targetY = mouseY;
      camera.position.x += (targetX - camera.position.x) * 0.025;
      camera.position.y += (-targetY - camera.position.y) * 0.025;
      camera.lookAt(0, -14, 0);

      // Expressive head micro-motion (subtle nod & emphasis while speaking)
      if (faceParticles && faceMesh) {
        const speakNod = isSpeakingNow ? Math.sin(time * 5.2) * Math.min(0.055, smoothedMouth * 0.004) : 0;
        const rotY = Math.sin(time * 0.52) * (isSpeakingNow ? 0.16 : 0.22);
        const rotX = Math.sin(time * 0.34) * 0.06 + speakNod;
        faceParticles.rotation.y = rotY;
        faceParticles.rotation.x = rotX;
        faceMesh.rotation.y = rotY;
        faceMesh.rotation.x = rotX;
      }

      if (dataDust) dataDust.rotation.y = time * 0.07;

      // Halo & emitter collar rotations
      if (orbitRing1) {
        orbitRing1.rotation.z = time * 0.25 * spd;
        const ringPulse = 1.0 + Math.sin(time * 2.0 * spd) * 0.015 + Math.min(0.06, smoothedMouth * 0.0045);
        orbitRing1.scale.set(ringPulse, ringPulse, 1);
      }
      if (orbitRing3) {
        orbitRing3.rotation.z = -time * 0.55 * spd;
      }
      if (orbitRing2) {
        orbitRing2.rotation.z = time * 0.7 * spd;
      }

      // Neural core breathing inside cranium
      if (neuralCore && brainParticles) {
        const pulse = Math.sin(time * 4.5 * spd) * 0.045 + Math.min(0.16, smoothedMouth * 0.014);
        neuralCore.scale.set(1.0 + pulse, 1.0 + pulse, 1.0 + pulse);
        brainParticles.material.opacity = 0.62 + Math.min(0.36, smoothedMouth * 0.03);
        brainParticles.rotation.y = time * 0.3 * spd;

        const posAttr = brainParticles.geometry.attributes.position;
        const origAttr = brainParticles.geometry.attributes.originalPosition;
        const phaseAttr = brainParticles.geometry.attributes.phase;

        for (let i = 0; i < posAttr.count; i++) {
          const ox = origAttr.getX(i);
          const oy = origAttr.getY(i);
          const oz = origAttr.getZ(i);
          const phase = phaseAttr.getX(i);
          const flow = Math.sin(time * 3.5 * spd + phase) * 0.035;
          posAttr.setXYZ(i, ox + ox * flow, oy + oy * flow, oz + oz * flow);
        }
        posAttr.needsUpdate = true;
      }

      // Real-time 3D Audio Spectrum (driven by live Web Audio FFT window.jarvisAudioBands when available)
      if (audioLines && audioLines.geometry) {
        const positions = audioLines.geometry.attributes.position.array;
        const liveBands = global.jarvisAudioBands;
        const hasLiveFFT = Boolean(isSpeakingNow && liveBands && liveBands.length >= 16);
        const numLines = 64;
        const half = numLines / 2;
        const span = 440;
        const startX = -span / 2;
        const stepX = span / numLines;

        for (let i = 0; i < numLines; i++) {
          const x = startX + i * stepX;
          const distFromCenter = Math.abs(i - half + 0.5) / half; // 0 at center, 1 at edges
          const env = Math.pow(Math.max(0, 1 - distFromCenter), 0.75);
          const idleWave = (Math.sin(time * 5.5 + i * 0.32) * 0.5 + 0.5) * 4.0 * env;

          let targetH = idleWave;
          if (hasLiveFFT) {
            const binIdx = Math.min(liveBands.length - 1, Math.floor(distFromCenter * 28) + 2);
            const energy = (liveBands[binIdx] || 0) / 255.0;
            targetH = idleWave + energy * 52.0 * env;
          } else if (isSpeakingNow) {
            const harmonic = (Math.sin(time * 18 + i * 0.55) * 0.5 + 0.5) * (Math.cos(time * 11 - i * 0.25) * 0.5 + 0.5);
            targetH = idleWave + harmonic * smoothedMouth * 3.2 * env;
          }

          smoothBands[i] = smoothBands[i] * 0.68 + targetH * 0.32;
          const h = smoothBands[i];

          positions[i * 6] = x;     positions[i * 6 + 1] = -h; positions[i * 6 + 2] = 0;
          positions[i * 6 + 3] = x; positions[i * 6 + 4] = h;  positions[i * 6 + 5] = 0;
        }
        audioLines.geometry.attributes.position.needsUpdate = true;
      }

      // Calibrated 3D Front-Only Jaw & Lip-Sync Articulation (smooth, zero neck distortion)
      if (faceGeometry && faceGeometry.attributes && origY && (smoothedMouth > 0.01 || this._hadMouthOpen)) {
        this._hadMouthOpen = smoothedMouth > 0.01;
        const facePos = faceGeometry.attributes.position.array;
        const openAmt = smoothedMouth * 1.35; // natural downward jaw drop in scene units
        const n = origY.length;
        for (let i = 0; i < n; i++) {
          const wJaw = lowerJawWeight[i];
          const wUp = upperLipWeight[i];
          if (wJaw > 0.001 || wUp > 0.001) {
            // Jaw drops down (-Y) and hinges slightly inward (-Z); upper lip lifts subtly (+Y)
            facePos[i * 3 + 1] = origY[i] - openAmt * wJaw + openAmt * 0.35 * wUp;
            facePos[i * 3 + 2] = origZ[i] - openAmt * 0.24 * wJaw;
          }
        }
        faceGeometry.attributes.position.needsUpdate = true;
      }

      renderer.render(scene, camera);
    }
  };

  global.JarvisWebGL = JarvisHologram3D;
  global.UI = global.UI || {};
  global.UI.Organisms = global.UI.Organisms || {};
  global.UI.Organisms.JarvisHologram3D = JarvisHologram3D;
})(window);
