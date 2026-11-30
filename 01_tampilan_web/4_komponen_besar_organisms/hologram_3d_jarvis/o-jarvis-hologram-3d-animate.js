/* o-jarvis-hologram-3d-animate.js — Organism Layer: 60FPS WebGL lip-sync & shader pulse loop. */
(function (global) {
  'use strict';
  if (global.JarvisWebGL) {
    const S = global.JarvisWebGL._s;
    Object.assign(global.JarvisWebGL, {
      animate() {
      requestAnimationFrame(() => this.animate());

      const panel = document.getElementById('p-jarvis_voice_overview');
      const isActive = panel && panel.classList.contains('active');
      if (document.hidden || (!isActive && !(Number(global.mouthOpening) > 0))) {
        return;
      }
      if (isActive && S.renderer) {
        const container = document.getElementById('jrv-webgl-container');
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        if (container && container.clientWidth > 0 && Math.abs(S.renderer.domElement.width / dpr - container.clientWidth) > 8) {
          this.resize();
        }
      }

      // Smooth spring-damped mouth envelope (fast attack 0.35, smooth release 0.18)
      const rawMouth = Math.max(0, Math.min(20, Number(global.mouthOpening) || 0));
      const lerpAlpha = rawMouth > S.smoothedMouth ? 0.36 : 0.18;
      S.smoothedMouth += (rawMouth - S.smoothedMouth) * lerpAlpha;
      if (S.smoothedMouth < 0.02 && rawMouth === 0) S.smoothedMouth = 0;

      const isSpeakingNow = S.smoothedMouth > 0.15;
      const effectiveState = isSpeakingNow ? 'SPEAKING' : S.currentVisualState;
      const pal = S.STATE_PALETTES[effectiveState] || S.STATE_PALETTES.LISTENING;
      const time = Date.now() * 0.0006;
      const spd = pal.speed;

      // Smooth color transitions
      if (S.targetFaceColor) S.targetFaceColor.setHex(pal.face);
      if (S.targetCoreColor) S.targetCoreColor.setHex(pal.core);
      if (S.targetRing1Color) S.targetRing1Color.setHex(pal.ring1);
      if (S.targetRing2Color) S.targetRing2Color.setHex(pal.ring2);
      if (S.targetWaveColor) S.targetWaveColor.setHex(pal.wave);

      if (S.faceParticles && S.faceParticles.material) {
        S.faceParticles.material.color.lerp(S.targetFaceColor, 0.07);
        S.faceParticles.material.size = 2.65 + Math.sin(time * 3.5) * 0.14 + Math.min(0.75, S.smoothedMouth * 0.055);
      }
      if (S.faceMesh && S.faceMesh.material) {
        S.faceMesh.material.color.lerp(S.targetFaceColor, 0.07);
        S.faceMesh.material.opacity = 0.032 + Math.min(0.03, S.smoothedMouth * 0.0022);
      }
      if (S.brainParticles && S.brainParticles.material) {
        S.brainParticles.material.color.lerp(S.targetCoreColor, 0.07);
      }
      if (S.orbitRing1 && S.orbitRing1.material) {
        S.orbitRing1.material.color.lerp(S.targetRing1Color, 0.07);
        S.orbitRing1.material.opacity = 0.32 + Math.sin(time * 2.5 * spd) * 0.08 + Math.min(0.32, S.smoothedMouth * 0.022);
      }
      if (S.orbitRing2 && S.orbitRing2.material) {
        S.orbitRing2.material.color.lerp(S.targetRing2Color, 0.07);
      }
      if (S.orbitRing3 && S.orbitRing3.material) {
        S.orbitRing3.material.color.lerp(S.targetRing2Color, 0.07);
      }
      if (S.projectorCone && S.projectorCone.material) {
        S.projectorCone.material.color.lerp(S.targetRing1Color, 0.06);
        S.projectorCone.material.opacity = 0.028 + Math.min(0.035, S.smoothedMouth * 0.0025);
      }
      if (S.scanRing && S.scanRing.material) {
        S.scanRing.material.color.lerp(S.targetRing1Color, 0.06);
        const sweep = Math.sin(time * 1.45);
        S.scanRing.position.y = -14 + sweep * 145;
        S.scanRing.material.opacity = (1 - Math.abs(sweep)) * (0.14 + Math.min(0.14, S.smoothedMouth * 0.01));
      }
      if (S.audioLines && S.audioLines.material) {
        S.audioLines.material.color.lerp(S.targetWaveColor, 0.09);
      }

      // Gentle camera parallax
      S.targetX = S.mouseX;
      S.targetY = S.mouseY;
      S.camera.position.x += (S.targetX - S.camera.position.x) * 0.025;
      S.camera.position.y += (-S.targetY - S.camera.position.y) * 0.025;
      S.camera.lookAt(0, -14, 0);

      // Expressive head micro-motion (subtle nod & emphasis while speaking)
      if (S.faceParticles && S.faceMesh) {
        const speakNod = isSpeakingNow ? Math.sin(time * 5.2) * Math.min(0.055, S.smoothedMouth * 0.004) : 0;
        const rotY = Math.sin(time * 0.52) * (isSpeakingNow ? 0.16 : 0.22);
        const rotX = Math.sin(time * 0.34) * 0.06 + speakNod;
        S.faceParticles.rotation.y = rotY;
        S.faceParticles.rotation.x = rotX;
        S.faceMesh.rotation.y = rotY;
        S.faceMesh.rotation.x = rotX;
      }

      if (S.dataDust) S.dataDust.rotation.y = time * 0.07;

      // Halo & emitter collar rotations
      if (S.orbitRing1) {
        S.orbitRing1.rotation.z = time * 0.25 * spd;
        const ringPulse = 1.0 + Math.sin(time * 2.0 * spd) * 0.015 + Math.min(0.06, S.smoothedMouth * 0.0045);
        S.orbitRing1.scale.set(ringPulse, ringPulse, 1);
      }
      if (S.orbitRing3) {
        S.orbitRing3.rotation.z = -time * 0.55 * spd;
      }
      if (S.orbitRing2) {
        S.orbitRing2.rotation.z = time * 0.7 * spd;
      }

      // Neural core breathing inside cranium
      if (S.neuralCore && S.brainParticles) {
        const pulse = Math.sin(time * 4.5 * spd) * 0.045 + Math.min(0.16, S.smoothedMouth * 0.014);
        S.neuralCore.scale.set(1.0 + pulse, 1.0 + pulse, 1.0 + pulse);
        S.brainParticles.material.opacity = 0.62 + Math.min(0.36, S.smoothedMouth * 0.03);
        S.brainParticles.rotation.y = time * 0.3 * spd;

        const posAttr = S.brainParticles.geometry.attributes.position;
        const origAttr = S.brainParticles.geometry.attributes.originalPosition;
        const phaseAttr = S.brainParticles.geometry.attributes.phase;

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
      if (S.audioLines && S.audioLines.geometry) {
        const positions = S.audioLines.geometry.attributes.position.array;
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
            targetH = idleWave + harmonic * S.smoothedMouth * 3.2 * env;
          }

          S.smoothBands[i] = S.smoothBands[i] * 0.68 + targetH * 0.32;
          const h = S.smoothBands[i];

          positions[i * 6] = x;     positions[i * 6 + 1] = -h; positions[i * 6 + 2] = 0;
          positions[i * 6 + 3] = x; positions[i * 6 + 4] = h;  positions[i * 6 + 5] = 0;
        }
        S.audioLines.geometry.attributes.position.needsUpdate = true;
      }

      // Calibrated 3D Front-Only Jaw & Lip-Sync Articulation (smooth, zero neck distortion)
      if (S.faceGeometry && S.faceGeometry.attributes && S.origY && (S.smoothedMouth > 0.01 || this._hadMouthOpen)) {
        this._hadMouthOpen = S.smoothedMouth > 0.01;
        const facePos = S.faceGeometry.attributes.position.array;
        const openAmt = S.smoothedMouth * 1.35; // natural downward jaw drop in scene units
        const n = S.origY.length;
        for (let i = 0; i < n; i++) {
          const wJaw = S.lowerJawWeight[i];
          const wUp = S.upperLipWeight[i];
          if (wJaw > 0.001 || wUp > 0.001) {
            // Jaw drops down (-Y) and hinges slightly inward (-Z); upper lip lifts subtly (+Y)
            facePos[i * 3 + 1] = S.origY[i] - openAmt * wJaw + openAmt * 0.35 * wUp;
            facePos[i * 3 + 2] = S.origZ[i] - openAmt * 0.24 * wJaw;
          }
        }
        S.faceGeometry.attributes.position.needsUpdate = true;
      }

      S.renderer.render(S.scene, S.camera);
    }
    });
  }
})(window);
