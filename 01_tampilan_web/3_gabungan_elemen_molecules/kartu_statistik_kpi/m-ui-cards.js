/* components/molecules/m-ui-cards.js - Reusable Molecule UI Builders (KPICard, ChatBubble) */
(function (global) {
  function esc(v) {
    if (global._esc) return global._esc(v);
    return String(v === null || v === undefined ? '' : v).replace(/[&<>"']/g, function (c) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c];
    });
  }

  global.UI = global.UI || {};
  global.UI.Molecules = Object.assign(global.UI.Molecules || {}, {
    KPICard({ id, label, value = "—", icon = "fa-chart-line", colorClass = "kpi-bl" }) {
      return `<div class="kpi-card ${esc(colorClass)}"><i class="kpi-icon"><i class="fa-solid ${esc(icon)}"></i></i><div class="kpi-label">${esc(label)}</div><div class="kpi-val" id="${esc(id)}">${esc(value)}</div></div>`;
    },
    ChatBubble({ sender = "Jarvis", text = "", confidence = "100%", evidence = "OSI AI Engine" }) {
      return `<div class="bubble-jrv">🤖 <strong>${esc(sender)}:</strong> "${esc(text)}"<div class="jrv-meta"><span class="meta-conf">Confidence: ${esc(confidence)}</span><span class="meta-ev">Evidence: ${esc(evidence)}</span></div></div>`;
    }
  });
  global.UI.Molecules.UICards = {
    KPICard: global.UI.Molecules.KPICard,
    ChatBubble: global.UI.Molecules.ChatBubble
  };
})(window);
