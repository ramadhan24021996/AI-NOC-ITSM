/* modules/4_ai_lifecycle/models-actions.js — LLM key test, CRUD & toggle controls */
(function () {
  'use strict';
  if (window.Panels && window.Panels.models) {
    Object.assign(window.Panels.models, {
  toggleModel(key, enabled) {
          const m = CFG.AI_MODELS.find(x => x.key === key);
          if (m) m.enabled = enabled;
          const chk = document.getElementById(`chk-${key}`);
          if (chk) {
            const span = chk.nextElementSibling;
            if (span) span.textContent = enabled ? 'Aktif' : 'Disabled';
          }
          Notify.toast('⚡ Model', `${_esc(key)} ${enabled ? 'diaktifkan' : 'dinonaktifkan'} (klik Save Config untuk simpan)`, 'info', 2200);
          LogStreamer.add('INFO', 'MODEL', key + ' ' + (enabled ? 'ENABLED' : 'DISABLED') + ' by operator');
        },

  toggleKeyVisibility(key) {
          const inp = document.getElementById(`key-${key}`);
          if (!inp) return;
          if (inp.value === '********') {
            Notify.toast('🔒 Protected', 'Key tersimpan terenkripsi di backend dan tidak dapat ditampilkan dalam plaintext.', 'info', 2500);
            return;
          }
          inp.type = inp.type === 'password' ? 'text' : 'password';
        },

  async testKey(key) {
          const inp = document.getElementById(`key-${key}`);
          const urlInp = document.getElementById(`url-${key}`);
          const m = CFG.AI_MODELS.find(x => x.key === key);
          const rawVal = inp ? inp.value.trim() : '';
          const curUrl = urlInp ? urlInp.value.trim() : '';
          if ((rawVal !== '' && rawVal !== '********') || (m && curUrl && curUrl !== (m.url || ''))) {
            Notify.toast('⚠️ Simpan Dahulu', 'Klik "Save Key" atau "Save Config" terlebih dahulu sebelum melakukan test connection.', 'warn', 3500);
            return;
          }
          Notify.toast('🔍 Testing', 'Menguji koneksi API ' + _esc(key) + '...', 'info', 1500);
          try {
            const statuses = await (window.Services.Data || DataService).testAIKeyStatus(key);
            if (statuses && statuses[key]) {
              const s = statuses[key];
              this._lastStatuses[key] = s;
              const tagEl = document.getElementById(`lkey-tag-${key}`);
              if (tagEl) {
                tagEl.textContent = s.status;
                tagEl.className = 'tag ' + this._statusTagClass(s.status);
              }
              this._renderRightPanelStatus(this._lastStatuses);

              if (s.status === 'ONLINE') {
                Notify.toast('✅ Key Valid', `${_esc(key)} API key valid & berfungsi (${s.code || 200} OK)`, 'ok', 3000);
                LogStreamer.add('OK', 'API', 'API key test: ' + key + ' — ONLINE');
              } else if (s.status === 'DEPLETED') {
                Notify.toast('⚠️ Saldo Habis', `${_esc(key)} API key valid tapi kuota/saldo habis (${s.code})`, 'warn', 4000);
                LogStreamer.add('WARN', 'API', 'API key test: ' + key + ' — DEPLETED');
              } else if (s.status === 'NO KEY') {
                Notify.toast('❌ Key Kosong', `${_esc(key)} API key belum diatur atau kosong`, 'err', 3000);
                LogStreamer.add('ERROR', 'API', 'API key test: ' + key + ' — NO KEY');
              } else if (s.status === 'CONFIG URL') {
                Notify.toast('⚠️ URL Belum Diset', `Isi API Endpoint URL yang valid untuk ${_esc(key)} lalu simpan`, 'warn', 3500);
              } else {
                Notify.toast('❌ Koneksi Error', `${_esc(key)} API error: ${_esc(s.status)} (code: ${s.code || 0})`, 'err', 3000);
                LogStreamer.add('ERROR', 'API', 'API key test: ' + key + ' — ' + s.status);
              }
            } else {
              Notify.toast('❌ Gagal Uji', 'Tidak mendapat respon status untuk ' + _esc(key), 'err', 3000);
            }
          } catch (err) {
            Notify.toast('❌ API Error', _esc(err.message || 'Network error'), 'err', 3000);
          }
        },

  viewKey(key) {
          const m = CFG.AI_MODELS.find(x => x.key === key);
          const hasKey = m && m.masked_key === '********';
          const displayKey = hasKey
            ? '******** (AES Encrypted)<br><br>Token disembunyikan dan dienkripsi di backend untuk alasan keamanan.'
            : 'Tidak ada API Key yang tersimpan pada ai_config.json.';
          Modal.show('🔑 API Key Status — ' + _esc(key), `<div style="font-family:JetBrains Mono,monospace;font-size:11px;color:var(--txt2);background:rgba(0,0,0,.3);padding:10px;border-radius:6px;border:1px solid var(--bd);word-break:break-all">${displayKey}</div>`, [{ label: 'Close', cls: 'btn-ghost', fn: 'Modal.close()' }]);
        },

  async saveSingleKey(key) {
          const chk = document.getElementById(`chk-${key}`);
          const inp = document.getElementById(`key-${key}`);
          const urlInp = document.getElementById(`url-${key}`);
          const api_key = inp ? inp.value.trim() : '';
          const api_url = urlInp ? urlInp.value.trim() : '';
          if (!api_key || api_key === '********') {
            Notify.toast('⚠️ Input Kosong', 'Harap isi API Key baru terlebih dahulu.', 'warn', 2500);
            return;
          }
          if (chk && !chk.checked) chk.checked = true;
          Notify.toast('💾 Saving', 'Menyimpan API Key untuk ' + _esc(key) + '...', 'info', 1500);
          const payload = {};
          payload[key] = {
            enabled: true,
            api_key: api_key
          };
          if (api_url) payload[key].api_url = api_url;

          try {
            const resp = await this._authFetch('/api/ai_config', { method: 'POST', body: JSON.stringify(payload) });
            if (resp && resp.success) {
              Notify.toast('💾 Saved', `API Key ${_esc(key)} berhasil disimpan`, 'ok', 2500);
              LogStreamer.add('OK', 'CONF', 'API key for ' + key + ' updated');
              const m = CFG.AI_MODELS.find(x => x.key === key);
              if (m) {
                m.masked_key = '********';
                m.enabled = true;
                if (api_url) m.url = api_url;
              }
              if (inp) inp.value = '********';
              await this.testKey(key);
            } else {
              Notify.toast('❌ Gagal Simpan', _esc((resp && (resp.error || resp.message)) || 'Gagal menyimpan'), 'err', 3000);
            }
          } catch (err) {
            Notify.toast('❌ Error API', _esc(err.message || 'API error'), 'err', 3000);
          }
        },

  deleteKey(key) {
          const escKey = _esc(key);
          Modal.confirm(
            '🗑️ Hapus API Key',
            `<div style="font-size:12px;color:var(--txt2)">Yakin ingin menghapus API Key untuk <b style="color:var(--red2)">${escKey}</b>?</div>`,
            async () => {
              Modal.close();
              Notify.toast('🗑 Deleting', 'Menghapus API Key untuk ' + escKey + '...', 'info', 1500);
              const chk = document.getElementById(`chk-${key}`);
              const payload = {};
              payload[key] = {
                enabled: chk ? chk.checked : false,
                api_key: '__DELETE__'
              };
              try {
                const resp = await this._authFetch('/api/ai_config', { method: 'POST', body: JSON.stringify(payload) });
                if (resp && resp.success) {
                  Notify.toast('🗑 Deleted', `API Key ${escKey} berhasil dihapus`, 'ok', 2500);
                  LogStreamer.add('OK', 'CONF', 'API key for ' + key + ' deleted');
                  const m = CFG.AI_MODELS.find(x => x.key === key);
                  if (m) m.masked_key = '';
                  const inp = document.getElementById(`key-${key}`);
                  if (inp) inp.value = '';
                  this._lastStatuses[key] = { status: 'NO KEY', code: 0 };
                  const tagEl = document.getElementById(`lkey-tag-${key}`);
                  if (tagEl) { tagEl.textContent = 'NO KEY'; tagEl.className = 'tag tag-gray'; }
                  this._renderRightPanelStatus(this._lastStatuses);
                } else {
                  Notify.toast('❌ Gagal Hapus', _esc((resp && (resp.error || resp.message)) || 'Gagal menghapus'), 'err', 3000);
                }
              } catch (err) {
                Notify.toast('❌ Error API', _esc(err.message || 'API error'), 'err', 3000);
              }
            }
          );
        },

  async save() {
          Notify.toast('💾 Saving', 'Menyimpan konfigurasi model...', 'info', 1500);
          const payload = {};
          for (const m of CFG.AI_MODELS) {
            const chk = document.getElementById(`chk-${m.key}`);
            const inp = document.getElementById(`key-${m.key}`);
            const urlInp = document.getElementById(`url-${m.key}`);
            if (chk) {
              const entry = {
                enabled: chk.checked,
                api_key: inp ? inp.value.trim() : ''
              };
              if (urlInp && urlInp.value.trim()) {
                entry.api_url = urlInp.value.trim();
              }
              payload[m.key] = entry;
            }
          }

          try {
            const resp = await this._authFetch('/api/ai_config', { method: 'POST', body: JSON.stringify(payload) });
            if (resp && resp.success) {
              Notify.toast('💾 Saved', 'Konfigurasi model AI berhasil disimpan', 'ok', 2500);
              LogStreamer.add('OK', 'CONF', 'AI model config updated by operator');
              await this.load();
            } else {
              Notify.toast('❌ Gagal Simpan', _esc((resp && (resp.error || resp.message)) || 'Gagal menyimpan'), 'err', 3000);
            }
          } catch (err) {
            Notify.toast('❌ Error API', _esc(err.message || 'API error'), 'err', 3000);
          }
        }
    });
  }
})();
