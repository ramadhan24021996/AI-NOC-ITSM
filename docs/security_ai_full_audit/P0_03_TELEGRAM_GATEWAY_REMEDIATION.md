# P0-3 Remediation Report — Telegram Bot Gateway & DB Hygiene

**Date:** 2026-11-23  
**Scope:** P0-3 Controlled Code Remediation (`SERVER/go_core/telegram_bot/`, `SERVER/integration/telegram/`, `SERVER/database/migration_telegram_live_reply.sql`)  
**Branch:** `master`  
**Status:** FIXED IN CODE | TESTED (Go + Python) | NOT RUNTIME VERIFIED | NOT DEPLOYMENT VERIFIED

---

## 1. Verified Root Causes

1. **Pre-Verified Dummy Telegram IDs in Migration SQL**:
   - `SERVER/database/migration_telegram_live_reply.sql` previously inserted pre-verified placeholder Telegram user IDs (`123456789`, `987654321`) into `telegram_chat_mappings`.
2. **Unauthorized Callback & Attachment Handling in Go Telegram Bot (`telegram_bot_listener.go`)**:
   - Callback actions (`reject_`, `chat_user_`, etc.) lacked uniform top-level authorization, `reject_` lacked Level-3 admin enforcement (`isAdminAuthorized`), unescaped HTML was interpolated into `parse_mode: "HTML"` replies, attachment downloads happened before operator validation without size limits/timeouts or path-traversal checks, and `/resolve --force` bypassed Rule #6 dual-evidence verification.
3. **Fail-Open ACL, Mutable Username Binding, Missing Webhook Secret & Replay/Rate-Limit Gaps in Python Telegram Adapter (`telegram_bot_adapter.py`)**:
   - Empty `TELEGRAM_ALLOWED_IDS` previously failed open, identities bound to mutable `@username`, webhook requests lacked `X-Telegram-Bot-Api-Secret-Token` validation and payload size limits, shared group chats did not require numeric `user_id` allowlisting on HITL callbacks, `update_id` replays were not blocked, and per-user rate limiting was absent.

---

## 2. Exact Files Changed

- `SERVER/go_core/telegram_bot/telegram_bot_listener.go`
- `SERVER/go_core/telegram_bot/telegram_bot_security_test.go`
- `SERVER/integration/telegram/telegram_bot_adapter.py`
- `SERVER/database/migration_telegram_live_reply.sql`
- `tests/test_p0_security_gates.py`

---

## 3. Summary of Code Changes & Security Controls Added

- **Go Telegram Bot (`telegram_bot_listener.go`)**:
  - Enforced `isTelegramCallbackAuthorized(senderID)` at the top of `handleCallbackQuery` for ALL callbacks, plus `isAdminAuthorized(senderID)` for both `approve_` and `reject_`.
  - Moved `downloadAndUploadTelegramFile` strictly after `validateTelegramOperator`, added `Authorization: Bearer` header via `security.GetSecurityManager()`, enforced `20s` HTTP timeouts, `10 MiB` upload size cap (`io.LimitReader`), `url.QueryEscape(fileID)`, and path-traversal rejection (`..` / leading `/`).
  - Disabled `/resolve --force` bypass (enforces Rule #6 `PENDING_VERIFICATION`), updated `/help` text, guarded `DB == nil` in `chat_user_`, and escaped dynamic HTML via `html.EscapeString`.
- **Python Telegram Gateway (`telegram_bot_adapter.py`)**:
  - Enforced fail-closed `allowed_ids` (`TELEGRAM_ALLOWED_IDS`) and required explicit numeric `user_id` membership for group chats (`chat_id < 0`) and ALL HITL callbacks (`_is_authorized_sender`).
  - Bound operator identity strictly to numeric `TG-UID-{user_id}`.
  - Enforced constant-time `TELEGRAM_WEBHOOK_SECRET` verification + `256 KiB` body cap in `handle_webhook_request` and `secret_token` registration in `set_webhook`.
  - Added bounded `update_id` replay protection (`_seen_update_ids`, max `4096`), per-user sliding-window rate limiting (`max_requests_per_min`, default `30`), and strict `incident_id` regex validation (`^[A-Za-z0-9_-]{1,64}$`).
- **Migration SQL (`migration_telegram_live_reply.sql`)**:
  - Replaced placeholder auto-verified inserts with `DELETE FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);`.

---

## 4. Verification Results

- **PASS**: `go test -v -race -count=1 ./SERVER/go_core/telegram_bot` (`3/3` tests PASS, 0 data races)
- **PASS**: `go vet ./SERVER/go_core/telegram_bot` (0 warnings/errors)
- **PASS**: `pytest tests/test_p0_security_gates.py -v` (`4/4` tests PASS, including fail-closed ACL, webhook secret, numeric UID binding, group callback spoofing denial, invalid `incident_id` rejection, `update_id` replay blocking, rate limiting, and oversized webhook body rejection)
- **NOT RUN**: Live PostgreSQL row cleanup & live Telegram bot runtime probe (no live DB mutation or container restart executed without explicit operator authorization).

---

## 5. Deployment Prerequisites, DB Hygiene & Rollback

- **Live DB Hygiene (Requires Explicit DB Admin Authorization)**:
  ```sql
  -- Inspect first:
  SELECT * FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);
  -- Remove placeholder rows after backup:
  DELETE FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);
  ```
- **Runtime Env Prerequisites**:
  - Configure `TELEGRAM_ALLOWED_IDS` (numeric Telegram user IDs), `AUTHORIZED_ADMINS`, `TELEGRAM_WEBHOOK_SECRET`, and `OSI_SECURITY_KEY`.
- **Rollback**:
  - Revert the P0-3 commit and restore backed-up `telegram_chat_mappings` rows if needed.
