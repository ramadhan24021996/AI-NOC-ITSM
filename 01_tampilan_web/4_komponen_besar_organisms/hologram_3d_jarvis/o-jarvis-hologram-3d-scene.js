/* o-jarvis-hologram-3d-scene.js — Organism Layer: Three.js WebGL scene, mesh & rings setup. */
(function (global) {
  'use strict';
  if (global.JarvisWebGL) {
    const S = global.JarvisWebGL._s;
    Object.assign(global.JarvisWebGL, {
      initThreeJS() {
      const container = document.getElementById('jrv-webgl-container');
      if (!container || typeof THREE === 'undefined') {
        setTimeout(() => this.initThreeJS(), 100);
        return;
      }

      S.targetFaceColor = new THREE.Color(S.STATE_PALETTES.LISTENING.face);
      S.targetCoreColor = new THREE.Color(S.STATE_PALETTES.LISTENING.core);
      S.targetRing1Color = new THREE.Color(S.STATE_PALETTES.LISTENING.ring1);
      S.targetRing2Color = new THREE.Color(S.STATE_PALETTES.LISTENING.ring2);
      S.targetWaveColor = new THREE.Color(S.STATE_PALETTES.LISTENING.wave);

      const width = container.clientWidth || 800;
      const height = container.clientHeight || 500;

      S.scene = new THREE.Scene();
      S.scene.fog = new THREE.FogExp2(0x020611, 0.0005);

      S.camera = new THREE.PerspectiveCamera(42, width / height, 0.1, 2200);
      S.camera.position.set(0, 0, 760);

      S.renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' });
      S.renderer.setSize(width, height);
      S.renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
      container.innerHTML = '';
      container.appendChild(S.renderer.domElement);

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
      S.neuralCore = new THREE.Group();
      S.neuralCore.position.set(0, 88, -36);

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
        color: S.STATE_PALETTES.LISTENING.core,
        size: 3.3,
        map: texture,
        transparent: true,
        blending: THREE.AdditiveBlending,
        depthWrite: false,
        opacity: 0.72
      });
      S.brainParticles = new THREE.Points(brainGeo, bDustMat);
      S.neuralCore.add(S.brainParticles);

      // EFFECT 2: High-Definition 3D Holographic Face Mesh + Particles (OBJLoader)
      if (typeof THREE.OBJLoader === 'function') {
        const objLoader = new THREE.OBJLoader();
        objLoader.load('/static/models/WaltHead.obj', (object) => {
          let loadedMesh;
          object.traverse((child) => {
            if (child.isMesh && !loadedMesh) loadedMesh = child;
          });

          if (loadedMesh) {
            S.faceGeometry = loadedMesh.geometry;
            S.faceGeometry.center();
            S.faceGeometry.scale(5.2, 5.2, 5.2);
            this._precomputeLipSyncWeights(S.faceGeometry);

            const material = new THREE.PointsMaterial({
              size: 2.7,
              color: S.STATE_PALETTES.LISTENING.face,
              map: texture,
              blending: THREE.AdditiveBlending,
              depthWrite: false,
              transparent: true,
              opacity: 0.94
            });
            S.faceParticles = new THREE.Points(S.faceGeometry, material);
            S.faceParticles.position.set(0, -14, 0);
            S.scene.add(S.faceParticles);

            const wireMat = new THREE.MeshBasicMaterial({
              color: S.STATE_PALETTES.LISTENING.face,
              wireframe: true,
              transparent: true,
              opacity: 0.036,
              blending: THREE.AdditiveBlending,
              depthWrite: false
            });
            S.faceMesh = new THREE.Mesh(S.faceGeometry, wireMat);
            S.faceMesh.position.set(0, -14, 0);
            S.scene.add(S.faceMesh);
            S.faceMesh.add(S.neuralCore);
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
      S.dataDust = new THREE.Points(dustGeo, dustMat);
      S.scene.add(S.dataDust);

      // EFFECT 4: Subtle Perspective Grid Floor
      const gridHelper = new THREE.GridHelper(2200, 52, 0x00e5ff, 0x002b55);
      gridHelper.position.y = -320;
      gridHelper.material.transparent = true;
      gridHelper.material.opacity = 0.18;
      S.scene.add(gridHelper);

      // EFFECT 5: Clean Non-Obstructing Holographic HUD Rings
      // 5a. Outer Halo Ring (behind head, z = -115)
      const ringMat1 = new THREE.MeshBasicMaterial({
        color: S.STATE_PALETTES.LISTENING.ring1,
        transparent: true,
        opacity: 0.38,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      S.orbitRing1 = new THREE.Mesh(new THREE.TorusGeometry(246, 1.4, 8, 128), ringMat1);
      S.orbitRing1.position.set(0, -10, -115);
      S.scene.add(S.orbitRing1);

      // 5b. Counter-rotating Segmented Inner Reticle Halo (behind head, z = -125)
      const reticleGeo = new THREE.RingGeometry(218, 223, 64, 1, 0, Math.PI * 1.55);
      const ringMat3 = new THREE.MeshBasicMaterial({
        color: S.STATE_PALETTES.LISTENING.ring2,
        side: THREE.DoubleSide,
        transparent: true,
        opacity: 0.3,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      S.orbitRing3 = new THREE.Mesh(reticleGeo, ringMat3);
      S.orbitRing3.position.set(0, -10, -125);
      S.scene.add(S.orbitRing3);

      // 5c. Lower Holographic Emitter Collar Ring (below chin/neck)
      const ringMat2 = new THREE.MeshBasicMaterial({
        color: S.STATE_PALETTES.LISTENING.ring2,
        wireframe: true,
        transparent: true,
        opacity: 0.28,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      });
      S.orbitRing2 = new THREE.Mesh(new THREE.TorusGeometry(188, 1.1, 6, 96), ringMat2);
      S.orbitRing2.position.set(0, -182, -12);
      S.orbitRing2.rotation.x = Math.PI / 2.25;
      S.scene.add(S.orbitRing2);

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
      S.projectorCone = new THREE.Mesh(coneGeo, coneMat);
      S.projectorCone.position.set(0, -105, -20);
      S.scene.add(S.projectorCone);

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
      S.scanRing = new THREE.Mesh(scanGeo, scanMat);
      S.scanRing.rotation.x = Math.PI / 2;
      S.scanRing.position.set(0, -14, -15);
      S.scene.add(S.scanRing);

      // EFFECT 6: Real-Time 3D FFT Audio Spectrum Bar (below jawline)
      const audioGeo = new THREE.BufferGeometry();
      const numLines = 64;
      const linePositions = new Float32Array(numLines * 2 * 3);
      audioGeo.setAttribute('position', new THREE.BufferAttribute(linePositions, 3));

      const lineMat = new THREE.LineBasicMaterial({
        color: S.STATE_PALETTES.LISTENING.wave,
        transparent: true,
        opacity: 0.88,
        blending: THREE.AdditiveBlending
      });
      S.audioLines = new THREE.LineSegments(audioGeo, lineMat);
      S.audioLines.position.set(0, -162, 128);
      S.scene.add(S.audioLines);

      window.addEventListener('resize', () => {
        this.resize();
      });

      this.animate();
    }
    });
  }
})(window);
