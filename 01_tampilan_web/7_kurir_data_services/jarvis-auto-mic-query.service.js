/* jarvis-auto-mic-query.service.js — Services Layer: Voice intent resolution & query orchestration. */
(function (global) {
  'use strict';
  const normalizePhonetics = global.normalizePhonetics;
  if (!global.JarvisAutoMic) return;

  Object.assign(global.JarvisAutoMic, {
    _resolveLocalVoiceIntent(rawQuery, cleanQuery, lowerQ) {
      const dashMod = (global.Modules && global.Modules.JarvisVoiceDashboard) || null;
      const navRes = dashMod && dashMod.resolveNavigation ? dashMod.resolveNavigation(lowerQ) : { navTarget: null, navName: "", navExecuted: false };
      const navTarget = navRes.navTarget;
      const navName = navRes.navName;
      const navExecuted = navRes.navExecuted;
      const forceOpenTab = this._forceOpenTab;
      const resolveTargetUrl = this._resolveTargetUrl;
      let replyText = "";
      let confScore = "98%";
      let evidenceStr = "OSI Ensemble Consensus & Knowledge Base";
      let urgencyLevel = "NORMAL";

      const emergencyWords = ["darurat", "segera", "mati total", "critical", "kritis", "emergency", "down parah", "bahaya"];
      const highWords = ["gangguan", "error", "problem", "masalah", "isu", "kendala", "macet", "timeout", "lag"];
      if (emergencyWords.some(w => lowerQ.includes(w))) {
        urgencyLevel = "EMERGENCY";
      } else if (highWords.some(w => lowerQ.includes(w))) {
        urgencyLevel = "HIGH";
      }

      if (!window._jrvSessionId) {
        window._jrvSessionId = "voice_" + Date.now() + "_" + Math.random().toString(36).substr(2, 6);
      }

      let actionUrl = "";
      let actionCardHtml = "";

      const taskRegex = /^(?:jarvis\s+)?(?:catat|tulis|tambah|buat)\s+(?:task|tugas|catatan|memo|nota)?\s*(.*)/i;
      const taskMatch = cleanQuery.match(taskRegex);
      const isTaskCommand = (lowerQ.includes("catat") || lowerQ.includes("tulis task") || lowerQ.includes("buat task") || lowerQ.includes("tambah task") || lowerQ.includes("catat tugas") || lowerQ.includes("tulis tugas")) && taskMatch && taskMatch[1] && taskMatch[1].trim().length > 0;

      if (isTaskCommand && global.JarvisTaskManager) {
        const taskContent = taskMatch[1].trim();
        const newTask = global.JarvisTaskManager.add(taskContent);

        replyText = `✅ Task berhasil dicatat: '${taskContent}'. Ditambahkan ke daftar Task Operasional NOC.`;
        confScore = "100%";
        evidenceStr = "JARVIS Voice Task & Operational Note Engine";

        const badges = (global.UI && global.UI.Atoms && global.UI.Atoms.JarvisBadges) || null;
        actionCardHtml = badges ? badges.renderTaskAddedBadge(taskContent, newTask ? newTask.id : '') : '';
      } else if ((lowerQ.includes("tampilkan task") || lowerQ.includes("lihat task") || lowerQ.includes("daftar task") || lowerQ.includes("lihat tugas") || lowerQ.includes("tampilkan tugas")) && global.JarvisTaskManager) {
        global.JarvisTaskManager.render();
        replyText = "Berikut adalah daftar task operasional NOC yang tersimpan di sistem.";
        confScore = "100%";
        evidenceStr = "JARVIS Task Manager";
      } else if ((lowerQ.includes("bersihkan task") || lowerQ.includes("hapus semua task")) && global.JarvisTaskManager) {
        global.JarvisTaskManager.clear();
        replyText = `Seluruh task operasional NOC telah dibersihkan.`;
        confScore = "100%";
        evidenceStr = "JARVIS Voice Task & Operational Note Engine";
      } else if (lowerQ === "jarvis" || lowerQ === "halo jarvis" || lowerQ === "hi jarvis" || lowerQ === "hai jarvis") {
        replyText = "Siap Bosku! JARVIS Senior Engineer di sini, standby 24/7. Kopi udah siap? Ada yang perlu kita eksekusi atau amankan hari ini?";
        confScore = "100%";
        evidenceStr = "JARVIS Active Presence & Greeting Engine";
      } else if (lowerQ === "ada" || lowerQ === "ada?" || lowerQ === "ada apa" || lowerQ === "ada apanya" || lowerQ === "ada isu" || lowerQ === "ada issue") {
        replyText = "Ada yang perlu kita inspeksi atau eksekusi, Senior? Silakan sebutkan nama perangkat atau perintahkan JARVIS.";
        confScore = "100%";
        evidenceStr = "JARVIS Contextual Standby Engine";
      } else if (lowerQ === "ya" || lowerQ === "iya" || lowerQ === "oke" || lowerQ === "ok") {
        replyText = "Ya, JARVIS di sini siap mendengarkan. Ada yang bisa saya bantu untuk operasional saat ini?";
        confScore = "100%";
        evidenceStr = "JARVIS Active Presence & Greeting Engine";
      } else if (window._jrvAwaitingMusicQuery) {
        window._jrvAwaitingMusicQuery = false;
        const songTitle = rawQuery.trim();
        actionUrl = (songTitle === "musik" || songTitle === "music")
          ? "https://www.youtube.com/watch?v=smk6RW2TMIM&list=RDsmk6RW2TMIM&start_radio=1"
          : "https://www.youtube.com/results?search_query=" + encodeURIComponent(songTitle);
        forceOpenTab(actionUrl);
        replyText = `Membuka musik '${songTitle}' di YouTube pada player tersemat dan tab baru. Dashboard JARVIS tetap aktif mendengarkan.`;
        confScore = "99%";
        evidenceStr = "Interactive Voice Music Clarification Engine";
      }

      let isBrowserAction = false;
      let isRemoteAction = false;

      if (!replyText) {
        const isStopMusic = /\b(?:stop\s+musik|stop\s+music|jeda\s+musik|matikan\s+musik|pause\s+musik|hentikan\s+musik|stop\s+lagu|matikan\s+lagu)\b/i.test(lowerQ) || lowerQ.trim() === "stop" || lowerQ.trim() === "pause" || lowerQ.trim() === "jeda";
        isBrowserAction = !isStopMusic && (
          /\b(?:youtube|yutub)\b/i.test(lowerQ) ||
          /\b(?:buka\s+youtube|cari\s+di\s+youtube)\b/i.test(lowerQ) ||
          /\b(?:putar\s+musik|play\s+musik|play\s+lagu|putar\s+lagu|play\s+music|putar\s+music|setel\s+musik|setel\s+lagu|dengarkan\s+musik|dengarkan\s+lagu)\b/i.test(lowerQ) ||
          /^(?:jarvis[,\s]+)?(?:play|putar|setel)\s+(?!book|box|play|ground|list|flow|service|agent|daemon)([a-zA-Z0-9_\s]{2,})$/i.test(cleanQuery.trim()) ||
          /\b(?:chatgpt|chat\s*gpt|gpt\.ai|gpt\s*ai|openai)\b/i.test(lowerQ) ||
          /\b(?:buka\s+(?:website|site|url|web|tab))\b/i.test(lowerQ)
        );
        isRemoteAction = /\b(?:buka\s+remote|akses\s+remote|remote\s+ke|sambungkan\s+ke|connect\s+to|remote\s+desktop|desktop\s+jauh)\b/i.test(lowerQ) ||
          /\b(?:buka|akses|launch)\s+(?:rustdesk|rust\s*desk|vnc|rdp|anydesk|teamviewer|ssh)\b/i.test(lowerQ) ||
          /^(?:jarvis[,\s]+)?(?:rustdesk|rust\s*desk|vnc|rdp|anydesk|teamviewer)$/i.test(cleanQuery.trim());

        if (isStopMusic) {
          try {
            document.querySelectorAll('audio, video').forEach(el => { try { el.pause(); } catch (e) {} });
          } catch (e) {}
          replyText = "Sip bos, pemutaran musik dihentikan dan player dimatikan. Dashboard JARVIS tetap aktif mendengarkan.";
          confScore = "100%";
          evidenceStr = "JARVIS Media Control Engine";
        } else if (isRemoteAction) {
          const svc = (global.Services && global.Services.Data) || global.DataService || null;
          const fleetList = (svc && Array.isArray(svc._devices)) ? svc._devices : [];
          let pcTarget = fleetList.length > 0 ? (fleetList[0].name || fleetList[0].pc_name || '') : '';
          let remoteTool = 'rustdesk';
          if (lowerQ.includes('ssh')) remoteTool = 'ssh';
          else if (lowerQ.includes('rdp')) remoteTool = 'rdp';
          else if (lowerQ.includes('vnc')) remoteTool = 'vnc';
          else if (lowerQ.includes('anydesk')) remoteTool = 'anydesk';
          else if (lowerQ.includes('rustdesk') || lowerQ.includes('rust desk')) remoteTool = 'rustdesk';

          const isPureToolCmd = /^(?:jarvis[,\s]+)?(?:buka|akses|launch)\s+(?:ssh|rdp|vnc|anydesk|rustdesk|rust\s*desk)\s*$/i.test(cleanQuery.trim());

          if (!isPureToolCmd) {
            // 1. Try matching against actual registered fleet devices first
            const matchedDev = fleetList.find(d => {
              const nm = String(d.name || d.pc_name || '').toLowerCase();
              const ip = String(d.ip || '').toLowerCase();
              return (nm && lowerQ.includes(nm)) || (ip && lowerQ.includes(ip));
            });
            if (matchedDev) {
              pcTarget = matchedDev.name || matchedDev.pc_name || matchedDev.ip;
            } else {
              let customTarget = cleanQuery
                .replace(/^(?:jarvis[,\s]+)?/i, '')
                .replace(/^(?:buka|akses|launch|remote ke|sambungkan ke)\s+/i, '')
                .replace(/^(?:ssh|rdp|vnc|anydesk|rustdesk|rust\s*desk)\s+/i, '')
                .replace(/^(?:ke\s+)?(?:pc|server|device|komputer)\s+/i, '')
                .trim();
              if (customTarget && !['remote', 'akses', 'service', 'buka', 'pc', 'ssh', 'rdp', 'vnc', 'anydesk', 'rustdesk'].includes(customTarget.toLowerCase())) {
                const token = customTarget.replace(/[^\w\.\:\-]/g, '');
                const partialDev = fleetList.find(d => String(d.name || d.pc_name || '').toLowerCase().includes(token.toLowerCase()));
                pcTarget = partialDev ? (partialDev.name || partialDev.pc_name) : token;
              }
            }
          }
          if (!pcTarget) {
            const selEl = document.getElementById('remote-target-select');
            pcTarget = (selEl && selEl.value) ? selEl.value : '127.0.0.1';
          }

          if (typeof Modal !== 'undefined') Modal.close();
          if (typeof Remote !== 'undefined' && typeof Remote.launch === 'function') {
            Remote.launch(remoteTool, pcTarget);
          } else if (typeof RemoteSettings !== 'undefined') {
            RemoteSettings.open();
            RemoteSettings.switchTab(remoteTool);
          }

          replyText = `Baik, membuka sesi ${remoteTool.toUpperCase()} ke perangkat '${pcTarget}'.`;
          confScore = "100%";
          evidenceStr = "JARVIS Direct Remote Launch Gateway Engine";
        } else if (isBrowserAction) {
          actionUrl = resolveTargetUrl(rawQuery);
          forceOpenTab(actionUrl);

          if (lowerQ.includes("favorit") || lowerQ.includes("kesukaan") || lowerQ.includes("favo") || lowerQ.includes("fav") || lowerQ.trim() === "musik" || lowerQ.trim() === "play musik" || lowerQ.trim() === "play music") {
            replyText = "Memutar playlist musik favorit Anda di YouTube pada player tersemat dan tab baru. Dashboard JARVIS tetap aktif mendengarkan.";
          } else if (lowerQ.includes("chatgpt") || lowerQ.includes("chat gpt") || lowerQ.includes("gpt.ai") || lowerQ.includes("gpt ai") || lowerQ.includes("gpt") || lowerQ.includes("openai")) {
            replyText = "Membuka tab ChatGPT.AI pada tab baru. Dashboard JARVIS tetap aktif mendengarkan.";
          } else {
            replyText = `Membuka YouTube dan memproses pencarian media pada player tersemat dan tab baru. Dashboard JARVIS tetap aktif mendengarkan.`;
          }
          confScore = "100%";
          evidenceStr = "JARVIS Browser Control Bridge Engine";
        }
      }

      if (navExecuted) {
        replyText = `Navigasi berhasil: Membuka menu '${navName}' pada dashboard AI NOC.`;
      }

      return { navTarget, replyText, confScore, evidenceStr, urgencyLevel, actionUrl, actionCardHtml, isBrowserAction, isRemoteAction };
    },

    async sendQuery(rawQuery, preFetchedData = null) {
      this.stopCurrentAudio();
      if (this.recognition) { try { this.recognition.stop(); } catch (e) {} }
      const cleanQuery = typeof normalizePhonetics === 'function' ? normalizePhonetics(rawQuery) : rawQuery;
      const ui = (global.UI && global.UI.Organisms && global.UI.Organisms.JarvisWorkspaceUI) || null;
      if (ui) ui.appendUserTurn(cleanQuery);
      const lowerQ = cleanQuery.toLowerCase();
      const forceOpenTab = this._forceOpenTab;
      const resolveTargetUrl = this._resolveTargetUrl;
      const ctx = this._resolveLocalVoiceIntent(rawQuery, cleanQuery, lowerQ);
      let { navTarget, replyText, confScore, evidenceStr, urgencyLevel, actionUrl, actionCardHtml, isBrowserAction, isRemoteAction } = ctx;
      const localOverrideReply = replyText;
      let spokenReplyText = replyText;
      let data = preFetchedData;
      try {
        if (!data || localOverrideReply) {
          const token = sessionStorage.getItem('noc_jwt_token') || localStorage.getItem('noc_jwt_token') || '';
          const headers = { 'Content-Type': 'application/json' };
          if (token) {
            headers['Authorization'] = 'Bearer ' + token;
            headers['X-CSRF-Token'] = token;
          }
          const reqPayload = {
            question: cleanQuery,
            query: rawQuery,
            session_id: window._jrvSessionId,
            urgency: urgencyLevel,
            intent_hint: navTarget || 'AUTO',
            locale: 'id-ID'
          };
          if (localOverrideReply) {
            reqPayload.tts_only_text = localOverrideReply.replace(/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]/gu, '').trim();
          }
          const res = await fetch('/api/jarvis/voice/query', {
            method: 'POST',
            headers: headers,
            body: JSON.stringify(reqPayload)
          });
          if (res.ok) {
            data = await res.json();
          } else {
            console.warn('[JARVIS] API returned', res.status);
            if (!replyText) {
              replyText = 'Sistem JARVIS sedang memproses. Silakan ulangi perintah Anda.';
            }
          }
        }

        if (data) {
          const answerText = data.answer_text || data.answer || '';
          if (data.spoken_text) {
            spokenReplyText = data.spoken_text;
          }
          if (answerText && !localOverrideReply && !isBrowserAction && !isRemoteAction) {
            replyText = answerText;
          }

          if (data.intent_confidence != null) {
            confScore = Math.round(data.intent_confidence * 100) + '%';
          } else if (data.confidence) {
            confScore = Math.round(data.confidence * 100) + '%';
          }

          if (data.source && !localOverrideReply) evidenceStr = data.source.replace(/_/g, ' ');
          if (data.urgency) urgencyLevel = data.urgency;

          if (lowerQ.includes("mengenai issue") || lowerQ.includes("mengenai isu") || lowerQ.includes("issue")) {
            evidenceStr = "OSI Active AI Engine (Ensemble Consensus)";
            confScore = "100%";
          }

          if (ui) ui.updateIntentBadge(data.intent, confScore);

          await this._dispatchVoiceResponse({ data, ui, lowerQ, rawQuery, replyText, spokenReplyText, urgencyLevel, actionCardHtml, actionUrl, confScore, evidenceStr });
          return;
        }
      } catch (err) {
        console.warn('[JARVIS] Voice API call notice:', err);
      }
      await this._dispatchVoiceResponse({ data: null, ui, lowerQ, rawQuery, replyText, spokenReplyText, urgencyLevel, actionCardHtml, actionUrl, confScore, evidenceStr });
    }
  });
})(window);
