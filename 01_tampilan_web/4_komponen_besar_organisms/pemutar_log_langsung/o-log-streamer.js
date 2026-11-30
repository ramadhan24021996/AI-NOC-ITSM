/* o-log-streamer.js — Organism: LogStreamer core stream & ring buffer. */
(function () {
  'use strict';

var LogStreamer = {
  _logs: [],

  _seenKeys: new Set(),

  _paused: false,

  _pausedNewCount: 0,

  _filter: '',

  _srcFilter: '',

  _searchQ: '',

  _maxLogs: 500,

  _esc: function (str) {
      if (typeof _esc === 'function') return _esc(str);
      return String(str == null ? '' : str)
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;')
        .replace(/'/g, '&#39;');
    },

  _escapeRegex: function (str) {
      return String(str == null ? '' : str).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    },

  _highlightSafe: function (text, query) {
      let raw = String(text == null ? '' : text);
      if (!query) return this._esc(raw);
      let safeRxStr = this._escapeRegex(query);
      if (!safeRxStr) return this._esc(raw);
      try {
        let rx = new RegExp('(' + safeRxStr + ')', 'gi');
        let parts = raw.split(rx);
        let qLower = query.toLowerCase();
        let out = '';
        for (let i = 0; i < parts.length; i++) {
          let part = parts[i];
          if (!part) continue;
          if (part.toLowerCase() === qLower) {
            out += '<span class="search-highlight">' + this._esc(part) + '</span>';
          } else {
            out += this._esc(part);
          }
        }
        return out;
      } catch (e) {
        return this._esc(raw);
      }
    },

  _normalizeType: function (type) {
      let t = String(type || 'INFO').toUpperCase().trim();
      if (t === 'ERROR' || t === 'CRITICAL' || t === 'FATAL' || t === 'ERR') return 'ERR';
      if (t === 'WARNING' || t === 'WARN') return 'WARN';
      if (t === 'SUCCESS' || t === 'OK' || t === 'HEALTHY') return 'OK';
      if (t === 'DEBUG' || t === 'TRACE') return 'DEBUG';
      return 'INFO';
    },

  _makeKey: function (entry) {
      return (entry.fullTs || entry.time || '') + '|' + (entry.src || '') + '|' + (entry.msg || '');
    },

  setMaxLogs: function (limit) {
      let prevMax = this._maxLogs;
      this._maxLogs = parseInt(limit, 10) || 500;
      if (this._logs.length > this._maxLogs) {
        this._logs = this._logs.slice(-this._maxLogs);
        this._rebuildSeenKeys();
      }
      this._rerender();
      if (typeof Notify !== 'undefined' && Notify.toast) {
        Notify.toast('⚙️ Buffer Limit', 'Max log limit set to ' + this._maxLogs + ' lines', 'info', 1500);
      }
      if (this._maxLogs > prevMax && window.Panels && window.Panels.logs && typeof window.Panels.logs.load === 'function') {
        window.Panels.logs.load(true);
      }
    },

  _rebuildSeenKeys: function () {
      this._seenKeys.clear();
      for (let i = 0; i < this._logs.length; i++) {
        this._seenKeys.add(this._makeKey(this._logs[i]));
      }
    },

  add: function (type, src, msg, customTimestamp) {
      let now = customTimestamp ? new Date(String(customTimestamp).replace(' ', 'T')) : new Date();
      if (isNaN(now.getTime())) now = new Date();
      let pad = function (n) { return n < 10 ? '0' + n : '' + n; };
      let time = pad(now.getHours()) + ':' + pad(now.getMinutes()) + ':' + pad(now.getSeconds());
      let fullTs = now.getFullYear() + '-' + pad(now.getMonth() + 1) + '-' + pad(now.getDate()) + ' ' + time;
      let normType = this._normalizeType(type);
      let cleanSrc = String(src || 'SYS').toUpperCase().trim();
      let cleanMsg = String(msg == null ? '' : msg);

      let entry = {
        time: time,
        fullTs: fullTs,
        type: normType,
        src: cleanSrc,
        msg: cleanMsg,
        ts: now.getTime()
      };

      let key = this._makeKey(entry);
      if (this._seenKeys.has(key)) return;
      this._seenKeys.add(key);

      this._logs.push(entry);
      if (this._logs.length > this._maxLogs) {
        let removed = this._logs.shift();
        if (removed) this._seenKeys.delete(this._makeKey(removed));
      }

      if (!this._paused) {
        this._renderLine(entry, true);
      } else {
        this._pausedNewCount++;
        this._updatePauseButton();
      }
      this._updateCounters();
      if (typeof Bus !== 'undefined' && Bus.emit) {
        Bus.emit('log:new', entry);
      }
    },

  _updatePauseButton: function () {
      let btn = document.getElementById('log-pause-btn');
      if (!btn) return;
      if (this._paused) {
        btn.textContent = this._pausedNewCount > 0
          ? '▶ Resume (+' + this._pausedNewCount + ')'
          : '▶ Resume';
      } else {
        btn.textContent = '⏸ Pause';
      }
      btn.classList.toggle('btn-warning', !this._paused);
      btn.classList.toggle('btn-success', this._paused);
    },

  _updateCounters: function () {
      let hasActiveFilter = Boolean(this._filter || this._srcFilter || this._searchQ);
      let targetLogs = hasActiveFilter
        ? this._logs.filter(function (e) { return LogStreamer._matchFilters(e); })
        : this._logs;

      let totalTag = document.getElementById('log-count-tag');
      if (totalTag) {
        totalTag.textContent = hasActiveFilter
          ? (targetLogs.length + ' / ' + this._logs.length + ' baris')
          : (this._logs.length + ' baris');
      }

      let okCnt = 0, infoCnt = 0, warnCnt = 0, errCnt = 0;
      for (let i = 0; i < targetLogs.length; i++) {
        let t = (targetLogs[i].type || '').toUpperCase();
        if (t === 'ERR' || t === 'ERROR' || t === 'CRITICAL') errCnt++;
        else if (t === 'WARN' || t === 'WARNING') warnCnt++;
        else if (t === 'OK' || t === 'SUCCESS') okCnt++;
        else infoCnt++;
      }
      let el;
      el = document.getElementById('log-cnt-ok'); if (el) el.textContent = okCnt;
      el = document.getElementById('log-cnt-info'); if (el) el.textContent = infoCnt;
      el = document.getElementById('log-cnt-warn'); if (el) el.textContent = warnCnt;
      el = document.getElementById('log-cnt-err'); if (el) el.textContent = errCnt;
    },

  _renderLine: function (entry, autoScroll) {
      if (!this._matchFilters(entry)) return;
      let box = document.getElementById('log-box');
      if (!box) return;

      // Remove empty filter placeholder if present
      let emptyNotice = box.querySelector('.log-empty-notice');
      if (emptyNotice) emptyNotice.remove();

      let wasNearBottom = (box.scrollHeight - box.scrollTop - box.clientHeight) <= 75;

      let t = (entry.type || '').toUpperCase();
      let cls = (t === 'ERR' || t === 'ERROR' || t === 'CRITICAL')
        ? 'err'
        : (t === 'WARN' || t === 'WARNING')
          ? 'warn'
          : (t === 'INFO')
            ? 'info'
            : (t === 'DEBUG')
              ? 'debug'
              : 'ok';

      let div = document.createElement('div');
      div.className = 'log-line';

      let q = this._searchQ;
      let timeHtml = this._esc(entry.time || '--:--:--');
      let srcHtml = this._highlightSafe(entry.src || 'SYS', q);
      let msgHtml = this._highlightSafe(entry.msg || '', q);

      div.innerHTML =
        '<span class="log-time" title="' + this._esc(entry.fullTs || entry.time) + '">' + timeHtml + '</span>' +
        '<span class="log-src">[' + srcHtml + ']</span>' +
        '<span class="log-msg ' + cls + '">[' + this._esc(t) + '] ' + msgHtml + '</span>';

      box.appendChild(div);
      while (box.children.length > this._maxLogs) {
        box.removeChild(box.firstChild);
      }

      if (autoScroll && wasNearBottom) {
        box.scrollTop = box.scrollHeight;
      }
    },

  _matchFilters: function (e) {
      if (this._filter) {
        let f = this._filter.toUpperCase();
        let t = (e.type || '').toUpperCase();
        if (f === 'ERR' || f === 'ERROR') {
          if (t !== 'ERR' && t !== 'ERROR' && t !== 'CRITICAL') return false;
        } else if (f === 'WARN' || f === 'WARNING') {
          if (t !== 'WARN' && t !== 'WARNING') return false;
        } else if (f === 'OK' || f === 'SUCCESS') {
          if (t !== 'OK' && t !== 'SUCCESS') return false;
        } else if (t !== f) {
          return false;
        }
      }
      if (this._srcFilter) {
        let sf = this._srcFilter.toUpperCase();
        let es = (e.src || '').toUpperCase();
        let msg = (e.msg || '').toUpperCase();
        if (sf === 'ORCH') {
          if (!es.includes('ORCH') && !es.includes('INCIDENT') && !es.includes('SOP') && !es.includes('PLAYBOOK') && !es.includes('REMEDI') && !msg.includes('PLAYBOOK') && !msg.includes('REMEDI') && !msg.includes('SOP_') && !msg.includes('DIRECT_APPROVE') && !msg.includes('DIRECT_REJECT')) return false;
        } else if (sf === 'AUDIT') {
          if (!es.includes('AUDIT') && !es.includes('RBAC') && !es.includes('GOVERNANCE') && !es.includes('SECURITY') && !es.includes('CHAOS') && !msg.includes('AUDIT')) return false;
        } else if (sf === 'INGEST') {
          if (!es.includes('INGEST') && !es.includes('TELEMETRY') && !es.includes('AGENT') && !es.includes('FLEET') && !es.includes('OTA') && !es.includes('PRINTER') && !msg.includes('HEARTBEAT') && !msg.includes('TELEMETRY')) return false;
        } else if (sf === 'AI') {
          if (!es.includes('AI') && !es.includes('RAG') && !es.includes('MODEL') && !es.includes('RCA') && !es.includes('DAG') && !es.includes('TRAINING') && !es.includes('JARVIS') && !msg.includes('INFERENCE')) return false;
        } else if (sf === 'DB') {
          if (!es.includes('DB') && !es.includes('POSTGRES') && !es.includes('REDIS') && !es.includes('SQL') && !es.includes('STORAGE') && !msg.includes('POSTGRES') && !msg.includes('REDIS') && !msg.includes('DB_')) return false;
        } else if (sf === 'WS') {
          if (!es.includes('WS') && !es.includes('NATS') && !es.includes('SOCKET') && !msg.includes('WEBSOCKET') && !msg.includes('NATS')) return false;
        } else if (sf === 'NETDATA') {
          if (!es.includes('NET') && !es.includes('MONITOR') && !es.includes('PING') && !es.includes('SNMP') && !msg.includes('NETDATA') && !msg.includes('PING')) return false;
        } else if (sf === 'SYS') {
          if (!es.includes('SYS') && !es.includes('BOOT') && !es.includes('CONF') && !es.includes('CONFIG') && !es.includes('REMOTE') && !es.includes('API')) return false;
        } else if (!es.includes(sf) && !msg.includes(sf)) {
          return false;
        }
      }
      if (this._searchQ) {
        let msgL = (e.msg || '').toLowerCase();
        let srcL = (e.src || '').toLowerCase();
        let typeL = (e.type || '').toLowerCase();
        let timeL = (e.fullTs || e.time || '').toLowerCase();
        if (!msgL.includes(this._searchQ) && !srcL.includes(this._searchQ) && !typeL.includes(this._searchQ) && !timeL.includes(this._searchQ)) {
          return false;
        }
      }
      return true;
    }
};

  window.LogStreamer = LogStreamer;
  window.UI = window.UI || {};
  window.UI.Organisms = window.UI.Organisms || {};
  window.UI.Organisms.LogStreamer = LogStreamer;
})();
