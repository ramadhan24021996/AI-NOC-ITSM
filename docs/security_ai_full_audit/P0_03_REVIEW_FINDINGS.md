# Independent Review Findings — P0-3 Telegram Bot Gateway

**Review Date:** 2026-11-23  
**Mode:** Strict Read-Only Independent Audit

---

## P03-F01 [HIGH] — Telegram Bot Token Leak in Error Logs & Unrestricted HTTP Redirects (SSRF) in `downloadAndUploadTelegramFile`

- **File / Function:** `SERVER/go_core/telegram_bot/telegram_bot_listener.go:downloadAndUploadTelegramFile` (`L1178-1220`), `handleMessageUpdate` (`L742`, `L756`)
- **Evidence:**
  ```go
  httpClient := &http.Client{Timeout: 20 * time.Second}
  ...
  downloadURL := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", TelegramBotToken, filePath)
  fileResp, err := httpClient.Get(downloadURL)
  ```
  1. `httpClient` has no `CheckRedirect` policy, allowing up to 10 redirects to arbitrary internal/loopback/metadata hosts.
  2. When `httpClient.Get(downloadURL)` or `getFileURL` returns an error, Go's `*url.Error` embeds the full URL containing `TelegramBotToken`, which is logged verbatim by callers (`fmt.Printf("[BOT ERROR] Failed to download/upload photo from Telegram: %v\n", err)`).
  3. `fileResp.StatusCode != http.StatusOK` is not checked before forwarding the response body to `/api/chat/upload`, and `originalFileName` is not sanitized.
- **Exploitability:** Medium–High (any network error leaks the bot token to container logs/log aggregators; a redirect or compromised upstream/MITM can pivot to internal hosts).
- **Impact:** Bot credential compromise and potential SSRF into internal services.
- **Recommendation:** Disable redirects (`CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }`), enforce `resp.StatusCode == http.StatusOK`, sanitize `originalFileName` (`filepath.Base` + allowlist), and scrub/avoid returning raw URLs containing `TelegramBotToken` in error strings.

---

## P03-F02 [MEDIUM] — Replay Protection Bypass via `update_id <= 0` & Missing Admin/Operator Separation in Python Gateway

- **File / Function:** `SERVER/integration/telegram/telegram_bot_adapter.py:_check_replay_and_rate_limit` (`L132-150`), `_is_authorized_sender` (`L124-130`), `_handle_callback` (`L288-325`)
- **Evidence:**
  ```python
  if msg.update_id and msg.update_id > 0:
      if msg.update_id in self._seen_update_ids:
          return "DUPLICATE_UPDATE"
  ```
  1. An update with `update_id: 0` or missing `update_id` bypasses replay detection entirely.
  2. `_seen_update_ids` is memory-only and resets on process restart.
  3. All users in `self.allowed_ids` have identical HITL approve/reject privileges (no separate admin allowlist).
  4. `parse_update` does not enforce strict non-boolean `int` types for `user_id`/`chat_id`, and `_is_authorized_sender` still allows `msg.chat_id in self.allowed_ids` for non-group chats.
- **Exploitability:** Medium (crafted webhook/replayed update with `update_id: 0`, or ordinary allowlisted operator approving L3 actions).
- **Impact:** Replay of HITL decisions/commands and horizontal privilege escalation between operator and admin roles.
- **Recommendation:** Reject `not isinstance(msg.update_id, int) or isinstance(msg.update_id, bool) or msg.update_id <= 0`; enforce strict `isinstance(..., int) and not isinstance(..., bool)` on `user_id`/`chat_id`; require `msg.user_id in self.allowed_ids` strictly; add separate `admin_ids` for HITL `APPROVE`/`REJECT`; document/add Redis-backed replay persistence.

---

## P03-F03 [MEDIUM] — Go Bot Nil-DB Panic Paths, Missing Callback Replay/Input Guards, and Unescaped `originalText`

- **File / Function:** `SERVER/go_core/telegram_bot/telegram_bot_listener.go` (`executeAction` `L404`, `handleCallbackQuery` `L538-595`, `handleMessageUpdate` `L691`)
- **Evidence:**
  - `executeAction` (`L404`) and `handleMessageUpdate` (`L691`) dereference `DB` without `if DB == nil` checks.
  - `reject_`, `recheck_`, `solved_`, and `chat_user_` callbacks have no `callback_query_id` deduplication/replay guard and do not validate `clientID`/`actionID` format.
  - `originalText` is concatenated unescaped into `parse_mode: "HTML"` edit messages.
- **Exploitability:** Low–Medium (nil DB panic on outage; duplicate callback replay; HTML tag injection/breakage).
- **Impact:** Service crash on DB disconnect and duplicate state/notification side effects.
- **Recommendation:** Add `DB == nil` fail-closed guards, bounded `callback_query_id` replay deduplication, `actionID`/`clientID` regex validation, and `html.EscapeString(originalText)`.

---

## P03-F04 [MEDIUM] — Incomplete P0-3 Security Test Coverage

- **Files:** `SERVER/go_core/telegram_bot/telegram_bot_security_test.go`, `tests/test_p0_security_gates.py`
- **Evidence:** No test assertions currently cover:
  1. Redirect/SSRF blocking and `> 10 MiB` oversized download rejection in `downloadAndUploadTelegramFile`.
  2. HTML escaping in `handleCallbackQuery`.
  3. `/resolve --force` Rule #6 enforcement.
  4. Non-admin verified operator denied on `approve_`/`reject_`.
  5. Concurrent `update_id` replay race and `update_id <= 0` rejection in `JarvisTelegramGateway`.
- **Recommendation:** Add focused non-destructive unit tests covering all 5 gaps before re-review.

---

## P03-F05 [MEDIUM] — Unisolated Git Working Tree & Pending Live DB Cleanup

- **Evidence:** `master` working tree contains 170+ modified/untracked files across unrelated batches; `DELETE FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);` has **not** been executed on live PostgreSQL.
- **Recommendation:** Isolate P0-3 into a clean branch/commit and execute the SQL cleanup only after explicit DB admin backup and approval.
