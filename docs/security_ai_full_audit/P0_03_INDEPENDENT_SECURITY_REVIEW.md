# Independent Security Review — P0-3 Telegram Bot Gateway & DB Hygiene

**Review Date:** 2026-11-23  
**Mode:** Strict Read-Only Independent Security Audit (Zero Code/Config/DB/Runtime Changes)  
**Branch:** `master`  
**Overall Verdict:** **BLOCKED — FIX REQUIRED**

---

## 1. Scope Verification

- **Branch:** `master`
- **Expected P0-3 Files Present:**
  - `SERVER/go_core/telegram_bot/telegram_bot_listener.go`
  - `SERVER/go_core/telegram_bot/telegram_bot_security_test.go`
  - `SERVER/integration/telegram/telegram_bot_adapter.py`
  - `SERVER/database/migration_telegram_live_reply.sql`
  - `tests/test_p0_security_gates.py`
  - `docs/security_ai_full_audit/P0_03_TELEGRAM_GATEWAY_REMEDIATION.md`
  - `docs/security_ai_full_audit/P0_PROGRESS_TRACKER.md`
- **Scope Hygiene Verdict:** **FAIL** — `git status --short` on `master` contains 170+ modified/untracked files across multiple remediation batches; P0-3 is not isolated on a dedicated branch/commit.

---

## 2. Verification Matrix

| Control | Verdict | Evidence | Residual Risk |
|---|---|---|---|
| **Go Callback Authorization (`handleCallbackQuery`)** | **PARTIAL** | `telegram_bot_listener.go:525` enforces `isTelegramCallbackAuthorized(senderID)`; `L531` and `L572` enforce `isAdminAuthorized(senderID)` on `approve_` and `reject_`. `executeAction` (`L404`) uses atomic `WHERE status='PENDING'` optimistic lock. | `executeAction` lacks `DB == nil` guard; `reject_`/`recheck_`/`solved_`/`chat_user_` lack callback replay protection and input regex validation; `originalText` is not HTML-escaped when re-sent with `parse_mode: "HTML"`. |
| **Go `/resolve` & Rule #6 `--force` Removal** | **PASS** | `telegram_bot_listener.go:1050-1070` strips `--force`, notifies Rule #6 guard, and emits `requested_state: "PENDING_VERIFICATION"`. | No automated unit test exercises `/resolve --force`. |
| **Go File Download Security (`downloadAndUploadTelegramFile`)** | **FAIL** | Auth (`validateTelegramOperator`) runs at `L729` before download (`L738`/`L752`); `20s` timeout, `10 MiB` cap, `url.QueryEscape(fileID)`, `..`/leading `/` check, and Bearer auth present. | **HIGH**: Default `http.Client` follows arbitrary redirects (SSRF risk); Go `*url.Error` leaks `TelegramBotToken` in error logs (`L742`/`L1200`); `fileResp.StatusCode != 200` not checked; `originalFileName` unsanitized. |
| **Python Telegram ACL (`telegram_bot_adapter.py`)** | **PARTIAL** | Empty `allowed_ids` fails closed (`L126`); group chats (`chat_id < 0`) and callbacks require `msg.user_id in self.allowed_ids` (`L128-129`); identity bound to `TG-UID-{user_id}` (`L220`). | **MEDIUM**: No admin vs operator role separation for HITL callbacks; private chats (`chat_id >= 0`) still allow `msg.chat_id in self.allowed_ids`; `user_id`/`chat_id` not strictly checked as non-bool `int`. |
| **Python Webhook Authentication (`handle_webhook_request`)** | **PASS (with note)** | `telegram_bot_adapter.py:545-553` fails closed if `webhook_secret` empty, uses `hmac.compare_digest`, caps `len(body) > 256 KiB` before `json.loads`. | Framework caller must also enforce streaming body read limit before passing `body: bytes` into `handle_webhook_request`. |
| **Python Replay Protection (`_check_replay_and_rate_limit`)** | **FAIL** | Uses `threading.Lock` + bounded `OrderedDict` (`4096`) on `update_id` (`L135-140`). | **MEDIUM**: `if msg.update_id and msg.update_id > 0:` allows `update_id: 0` or omitted `update_id` to **bypass replay protection completely**; memory-only store resets on restart (limitation not documented in code). |
| **Python Rate Limiting (`30 req/min/user`)** | **PARTIAL** | Sliding 60s window under `_state_lock` (`L142-149`), applied to both messages and callbacks after ACL. | `_user_rate_windows` never prunes inactive UID keys; `uid = msg.user_id or msg.chat_id` can fall back if `user_id == 0`. |
| **Incident ID Validation** | **PASS (in Python callback)** | `_VALID_INCIDENT_ID_RE = ^[A-Za-z0-9_-]{1,64}$` enforced at `L309` before `hitl_feedback.process_decision`. Go `/resolve` parses integer via `strconv.Atoi` and uses parameterized GORM queries. | Go `handleCallbackQuery` does not validate `actionID`/`clientID` format before DB queries. |
| **SQL Migration (`migration_telegram_live_reply.sql`)** | **PASS (Code Only)** | `DELETE FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);` is strictly scoped, idempotent, and verified not referenced as live accounts elsewhere in repo. | **DB CLEANUP NOT EXECUTED** against live PostgreSQL. |

---

## 3. Independent Test Execution & Audit

### Commands Executed (Non-Destructive)
- `go test -race -count=1 ./SERVER/go_core/telegram_bot` → **PASS** (`GO_TEST_EXIT=0`, `1.062s`, 0 data races)
- `go vet ./SERVER/go_core/telegram_bot` → **PASS** (`GO_VET_EXIT=0`)
- `pytest tests/test_p0_security_gates.py -v` → **PASS** (`PYTEST_EXIT=0`, `4 passed in 4.35s`)

### Coverage Reconciliation (Actual Assertions)
- **Verified Covered:** Unauthenticated callback denial (Go), unlisted user denied on `approve_`/`reject_`/`chat_user_` (Go), empty `file_id` & `../` path traversal (Go), fail-closed empty ACL (Python), webhook secret missing/invalid (Python), numeric `TG-UID` binding (Python), group callback spoofing denial (Python), invalid `incident_id` regex rejection (Python), sequential `update_id` replay (Python), per-user rate limiting (Python), oversized webhook `body` (Python).
- **Verified NOT Covered by Tests:**
  1. Non-admin verified operator denied on `approve_`/`reject_` (Go).
  2. HTML escaping verification in `handleCallbackQuery` (Go).
  3. `/resolve --force` Rule #6 enforcement (Go).
  4. File download redirect/SSRF blocking & `> 10 MiB` oversized stream rejection (Go).
  5. Concurrent `update_id` replay race (Python).
  6. `update_id == 0` / missing `update_id` rejection (Python).

---

## 4. Lifecycle Status Separation

| Dimension | Status |
|---|---|
| Fixed in code | **PARTIAL** (P03-F01, P03-F02, P03-F03 remain) |
| Test exists | **PARTIAL** (6 required test areas missing) |
| Test executed | **YES** (`go test -race` exit 0, `go vet` exit 0, `pytest` exit 0) |
| Test assertions verified | **PARTIAL** |
| Runtime verified | **NO** |
| Deployment verified | **NO** |
| DB cleanup executed | **NO (NOT EXECUTED)** |
