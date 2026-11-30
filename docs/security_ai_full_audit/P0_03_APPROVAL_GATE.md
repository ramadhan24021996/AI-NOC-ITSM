# P0-3 Independent Security Approval Gate — Telegram Bot Gateway

**Date:** 2026-11-23  
**Reviewer Mode:** Strict Read-Only Independent Verification Gate  
**Branch:** `master`

---

## FINAL GATE DECISION

# **BLOCKED — FIX REQUIRED**

---

## Decision Rationale

While P0-3 closed the initial fail-open ACL, dummy SQL seed, missing webhook secret, and unauthenticated callback/attachment flaws — and existing local tests pass (`go test -race` exit `0`, `go vet` exit `0`, `pytest` exit `0`) — the gate is **BLOCKED** due to verified defects that must be fixed before staged testing:

1. **P03-F01 (HIGH):** `downloadAndUploadTelegramFile` follows arbitrary HTTP redirects (SSRF risk), does not verify HTTP 200 status, and can leak `TelegramBotToken` via Go `*url.Error` into error logs.
2. **P03-F02 (MEDIUM):** `JarvisTelegramGateway._check_replay_and_rate_limit` skips replay checks when `update_id <= 0` or omitted, lacks admin vs operator role separation for HITL approve/reject, and uses memory-only replay state.
3. **P03-F03 (MEDIUM):** Go bot `executeAction` and `handleMessageUpdate` lack `DB == nil` guards; non-approve callbacks lack `callback_query_id` replay protection; `originalText` is re-emitted unescaped in HTML parse mode.
4. **P03-F04 (MEDIUM):** Missing unit tests for SSRF/redirect blocking, oversized file download (`> 10 MiB`), HTML escaping, `/resolve --force`, non-admin operator denial, concurrent replay, and `update_id <= 0`.
5. **P03-F05 (MEDIUM):** Dirty working tree (170+ files across unrelated batches) and live DB dummy-row cleanup **NOT EXECUTED**.

---

## Mandatory Remediation Before Re-Review

1. Fix **P03-F01** (disable redirects in `httpClient`, scrub bot token from errors, enforce `StatusCode == 200`, sanitize filename).
2. Fix **P03-F02** (reject `update_id <= 0` / non-int IDs, enforce strict `user_id` ACL + separate `admin_ids` for HITL callbacks, document/persist replay state).
3. Fix **P03-F03** (`DB == nil` guards, callback replay deduplication, `html.EscapeString(originalText)`, `actionID`/`clientID` validation).
4. Fix **P03-F04** (add all missing unit test assertions).
5. Fix **P03-F05** (isolate P0-3 commit/branch; schedule authorized live DB backup + `DELETE` execution separately).

**Production deployment is NOT approved. Do NOT proceed to P0-4 until re-review passes.**
