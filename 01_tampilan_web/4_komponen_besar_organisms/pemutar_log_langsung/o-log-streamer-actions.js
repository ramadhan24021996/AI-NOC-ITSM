/* o-log-streamer-actions.js — Organism: LogStreamer filter, export & bulk load. */
(function () {
  'use strict';
  if (window.LogStreamer) {
    Object.assign(window.LogStreamer, {
  togglePause: function () {
      this._paused = !this._paused;
      if (!this._paused) {
        this._pausedNewCount = 0;
      }
      this._updatePauseButton();
      let box = document.getElementById('log-box');
      if (box) box.classList.toggle('paused', this._paused);
      if (!this._paused) {
        this._rerender(true);
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('▶ Resumed', 'Log streaming dilanjutkan', 'ok', 1500);
        }
      } else {
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('⏸ Paused', 'Log streaming dijeda — log baru tetap disimpan di buffer', 'warn', 1500);
        }
      }
    },

  _rerender: function (forceScrollBottom) {
      let box = document.getElementById('log-box');
      if (!box) return;
      let prevScrollTop = box.scrollTop;
      let wasNearBottom = forceScrollBottom || (box.scrollHeight - box.scrollTop - box.clientHeight) <= 75;

      box.innerHTML = '';
      let filtered = this._logs.filter(function (e) { return LogStreamer._matchFilters(e); });
      if (filtered.length === 0) {
        box.innerHTML = '<div class="log-empty-notice" style="padding:24px;text-align:center;color:var(--txt3);font-size:12px;font-family:monospace"><i class="fa-solid fa-filter" style="margin-right:6px"></i> Tidak ada log streaming yang cocok dengan filter saat ini.</div>';
      } else {
        let slice = filtered.slice(-this._maxLogs);
        for (let i = 0; i < slice.length; i++) {
          this._renderLine(slice[i], false);
        }
        if (wasNearBottom && !this._paused) {
          box.scrollTop = box.scrollHeight;
        } else {
          box.scrollTop = prevScrollTop;
        }
      }
      this._updateCounters();
    },

  setFilter: function (f) { this._filter = f; this._rerender(false); },

  setSourceFilter: function (f) { this._srcFilter = f; this._rerender(false); },

  search: function (q) { this._searchQ = String(q || '').toLowerCase().trim(); this._rerender(false); },

  clear: function () {
      this._logs = [];
      this._seenKeys.clear();
      this._pausedNewCount = 0;
      this._updatePauseButton();
      let box = document.getElementById('log-box');
      if (box) {
        box.innerHTML = '<div class="log-empty-notice" style="padding:24px;text-align:center;color:var(--txt3);font-size:12px;font-family:monospace"><i class="fa-solid fa-terminal" style="margin-right:6px"></i> Buffer log dibersihkan. Menunggu stream real-time baru...</div>';
      }
      this._updateCounters();
      if (typeof Notify !== 'undefined' && Notify.toast) {
        Notify.toast('🗑️ Cleared', 'Log buffer dibersihkan', 'info', 1500);
      }
    },

  download: function (format) {
      if (!format) format = 'txt';
      let content = '';
      let mimeType = 'text/plain;charset=utf-8';
      let dateStr = new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-');
      let filename = 'noc-live-logs-' + dateStr + '.' + format;
      let exportLogs = this._logs.filter(function (e) { return LogStreamer._matchFilters(e); });

      if (exportLogs.length === 0) {
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('⚠️ Kosong', 'Tidak ada baris log untuk di-download pada filter ini', 'warn', 2000);
        }
        return;
      }

      if (format === 'json') {
        content = JSON.stringify(exportLogs.map(function (e) {
          return {
            timestamp: e.fullTs || e.time,
            source: e.src,
            level: e.type,
            message: e.msg
          };
        }), null, 2);
        mimeType = 'application/json;charset=utf-8';
      } else if (format === 'csv') {
        content = 'Timestamp,Source,Level,Message\n' + exportLogs.map(function (e) {
          return '"' + (e.fullTs || e.time || '').replace(/"/g, '""') + '","' +
                 (e.src || '').replace(/"/g, '""') + '","' +
                 (e.type || '').replace(/"/g, '""') + '","' +
                 (e.msg || '').replace(/"/g, '""') + '"';
        }).join('\n');
        mimeType = 'text/csv;charset=utf-8';
      } else {
        content = exportLogs.map(function (e) {
          return '[' + (e.fullTs || e.time) + '] [' + e.src + '] [' + e.type + '] ' + e.msg;
        }).join('\n');
      }

      let a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([content], { type: mimeType }));
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(a.href);
      if (typeof Notify !== 'undefined' && Notify.toast) {
        Notify.toast('📥 Download', exportLogs.length + ' baris log (' + format.toUpperCase() + ') berhasil diunduh', 'ok', 2500);
      }
    },

  copy: function () {
      let exportLogs = this._logs.filter(function (e) { return LogStreamer._matchFilters(e); });
      if (exportLogs.length === 0) {
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('⚠️ Kosong', 'Tidak ada log untuk disalin', 'warn', 1500);
        }
        return;
      }
      let content = exportLogs.map(function (e) {
        return '[' + (e.fullTs || e.time) + '] [' + e.src + '] [' + e.type + '] ' + e.msg;
      }).join('\n');

      let onCopied = function () {
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('📋 Copied', exportLogs.length + ' baris log berhasil disalin ke clipboard', 'ok', 2000);
        }
      };

      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        navigator.clipboard.writeText(content).then(onCopied).catch(function () {
          LogStreamer._fallbackCopyText(content, onCopied);
        });
      } else {
        this._fallbackCopyText(content, onCopied);
      }
    },

  _fallbackCopyText: function (text, onSuccess) {
      try {
        let ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.top = '-9999px';
        ta.style.left = '-9999px';
        document.body.appendChild(ta);
        ta.focus();
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
        if (typeof onSuccess === 'function') onSuccess();
      } catch (e) {
        if (typeof Notify !== 'undefined' && Notify.toast) {
          Notify.toast('❌ Copy Gagal', 'Gagal menyalin ke clipboard', 'err', 2000);
        }
      }
    },

  loadBulk: function (entries, replace) {
      if (!Array.isArray(entries)) return;

      if (replace) {
        this._logs = [];
        this._seenKeys.clear();
      }

      let addedCount = 0;
      let reversed = entries.slice().reverse();
      for (let i = 0; i < reversed.length; i++) {
        let e = reversed[i];
        if (!e) continue;
        let type = this._normalizeType(e.type || 'INFO');
        let src = String(e.category || e.src || 'SYS').toUpperCase().trim();
        let msg = String(e.message != null ? e.message : (e.msg || ''));
        let rawTs = String(e.timestamp || e.fullTs || '');
        let time = '--:--:--';
        let fullTs = rawTs;
        let ts = Date.now();

        if (rawTs.length >= 19) {
          time = rawTs.slice(11, 19);
          let parsed = new Date(rawTs.replace(' ', 'T')).getTime();
          if (!isNaN(parsed)) ts = parsed;
        } else if (rawTs.length === 8 && /^\d{2}:\d{2}:\d{2}$/.test(rawTs)) {
          time = rawTs;
        } else {
          let now = new Date();
          time = now.toTimeString().slice(0, 8);
          fullTs = now.toISOString().slice(0, 10) + ' ' + time;
        }

        let entry = { time: time, fullTs: fullTs, type: type, src: src, msg: msg, ts: ts };
        let key = this._makeKey(entry);
        if (!this._seenKeys.has(key)) {
          this._seenKeys.add(key);
          this._logs.push(entry);
          addedCount++;
        }
      }

      if (addedCount > 0 || replace) {
        this._logs.sort(function (a, b) { return (a.ts || 0) - (b.ts || 0); });
        if (this._logs.length > this._maxLogs) {
          this._logs = this._logs.slice(-this._maxLogs);
          this._rebuildSeenKeys();
        }
        if (!this._paused) {
          this._rerender(false);
        } else {
          this._pausedNewCount += addedCount;
          this._updatePauseButton();
          this._updateCounters();
        }
      } else {
        this._updateCounters();
      }
    }
    });
  }
})();
