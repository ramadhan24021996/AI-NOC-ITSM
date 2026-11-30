# Independent Security Review — P0-1 (Ingestion Server) & P0-2 (Linux Agent)

**Review Date:** 2026-11-23  
**Mode:** Read-Only Independent Security Audit (Zero Code/Config/Runtime Changes)  
**Branch Reviewed:** `master`  
**Overall Verdict:** **BLOCKED — FIX REQUIRED**  
- **P0-1 (Go Ingestion Server) Verdict:** **PASS WITH MINOR FINDINGS** (core pre-auth RCE/bypass/oracle eliminated; minor CPU DoS & scope isolation items remain)  
- **P0-2 (Linux Agent) Verdict:** **BLOCKED — FIX REQUIRED** (HMAC envelope binding incomplete; replay store failure/eviction gaps; 1-second sender `execution_id` collision risk; missing persistence/corruption tests)

---

## 1. Step 1 — Scope & Working Tree Verification

- **Branch:** `master`
- **Working Tree Status:** `git status --short` reports **170 modified/untracked entries** spanning P0-1, P0-2, P0-3, P0-4, P0-5, P0-6, P1, and earlier feature work.
- **P0-1 / P0-2 Files Present in Tree:**
  - `SERVER/go_core/ingestion/ingestion_server.go`
  - `SERVER/go_core/ingestion/incident_service.go`
  - `SERVER/go_core/ingestion/telegram_service.go`
  - `SERVER/go_core/ingestion/p0_security_test.go`
  - `CLIENT_DISTRIBUSI_GO/linux_agent/main.go`
  - `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go`
  - `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation_test.go`
- **Scope Verdict:** **FAIL (Scope Hygiene)** — P0-1/P0-2 changes are not isolated on a dedicated branch/commit; 163 unrelated modified/untracked files exist in the same working tree.

---

## 2. Step 2 — P0-1 Ingestion Server Verification Matrix

| # | Control | File & Function | Evidence | Verdict | Remaining Risk |
|---|---|---|---|---|---|
| 1 | No unauthenticated command dispatch path | `ingestion_server.go:processVerifyTask` (`L686-695`) | `switch reqType { case "EXECUTE_COMMAND", "EXECUTE_PROBE", "BYPASS_COMMAND", "RUN_COMMAND", "EXEC_SHELL": ... FORBIDDEN }` | **PASS** | None on TCP `:18800`. |
| 2 | `EXECUTE_COMMAND`/`EXECUTE_PROBE` blocked before auth/version | `ingestion_server.go:processVerifyTask` (`L686-696`) | Switch executes prior to `isVersionAllowed(item)` at `L698`. | **PASS** | None. |
| 3 | `handleBypassCommand` completely removed | `SERVER/go_core/ingestion/*.go` | `grep` confirmed zero definitions or call sites remain. | **PASS** | None. |
| 4 | No `auditor_probe` identity exemption remains | `ingestion_server.go` | `grep` confirmed zero references to `auditor_probe` remain in `ingestion_server.go`, `telegram_service.go`, `incident_service.go`. | **PASS** | None. |
| 5 | `SYNC_KB` requires valid authentication | `ingestion_server.go:processVerifyTask` (`L708-722`) | `if reqType == "SYNC_KB" { if !verifyToken(...) { routeToDLQ(...); UNAUTHORIZED; return } }` | **PASS** | None. |
| 6 | Empty security key fails closed | `ingestion_server.go:verifyToken` (`L1638-1641`) | `if len(securityKey) == 0 { return false }` | **PASS** | `incident_service.go:284` does not check `len(securityKey)==0` before signing outgoing notifications. |
| 7 | Timestamp validation (`NaN`, `±Inf`, `<=0`, malformed RFC3339, `>300s`) | `ingestion_server.go:verifyToken` (`L1645-1666`) | Fixed `err` shadowing; rejects `err != nil \|\| math.IsNaN(msgTime) \|\| math.IsInf(msgTime, 0) \|\| msgTime <= 0` and `math.Abs(now-msgTime) > 300`. | **PASS** | None. |
| 8 | TCP payload cap enforced during reading | `ingestion_server.go:handleConnection` (`L591-612`) | Checks `buf.Len() > 1<<20` inside read loop (caps memory at ~1 MiB + 8 KiB). | **PARTIAL** | Repeated `json.Unmarshal(buf.Bytes(), &js)` on every 8 KiB chunk creates `O(N^2)` CPU work per connection. |
| 9 | Telemetry schema validation | `ingestion_server.go:validateTelemetrySchema` (`L1839-1855`) | Rejects blank fields, non-`validChatClientIDRe` agent names, `*` wildcards, and privileged command types. | **PASS** | Does not cap `Description`/`Metadata` field depth independently beyond 1 MiB TCP cap. |
| 10 | No error-shadowing / error-ignored bypass | `ingestion_server.go:verifyToken` (`L1649`) | `var t time.Time; t, err = time.Parse(...)` cleanly propagates error. | **PASS** | None. |
| 11 | Relay HMAC fallback secrets & legacy signatures eliminated | `ingestion_server.go`, `telegram_service.go`, `incident_service.go:279-314` | Zero hardcoded relay secret matches; `TriggerIncidentWorkflow` signs `cmd:ts:paramsHash:execution_id`. | **PASS** | None. |
| 12 | DLQ does not execute rejected commands | `ingestion_server.go:routeToDLQ` (`L2865-2880`) | Marshals rejected item to string and records/publishes DLQ metadata only; no execution path. | **PASS** | None. |

---

## 3. Step 3 — P0-2 Linux Agent Verification Matrix

| Area | Control | File & Function | Evidence | Verdict | Remaining Risk |
|---|---|---|---|---|---|
| **Auth** | No loopback bypass (`127.0.0.1` / `::1`) | `linux_agent/main.go:handleCommandConnection` (`L1603`) | Unconditional `verifyCommandHMAC` before execution; no remote IP check. | **PASS** | None. |
| **Auth** | No legacy `cmd:ts` fallback | `linux_agent/security_validation.go:verifyCommandHMAC` (`L205-235`) | Only `cmd:ts:paramsHashHex:executionID` verified. | **PASS** | None. |
| **Auth** | Constant-time HMAC comparison | `linux_agent/security_validation.go:verifyCommandHMAC` (`L230`) | Uses `hmac.Equal(...)`. | **PASS** | None. |
| **Auth** | Signing binds full command envelope (`agent_id`, `target`, version) | `linux_agent/security_validation.go:verifyCommandHMAC` (`L227`) | Signs only `cmd:ts:paramsHashHex:executionID`; outer `payload.AgentID`, `payload.Target`, and protocol version are **not** signed. | **FAIL** | **HIGH**: Cross-agent replay when shared keys exist; outer `AgentID`/`Target` can be stripped/modified without breaking HMAC. |
| **Auth** | Timestamp `±300s` & mandatory `execution_id` | `linux_agent/security_validation.go:verifyCommandHMAC` (`L213-220`) | Rejects `ts <= 0`, `diff < -300 \|\| diff > 300`, empty/invalid `execution_id`. | **PASS** | None. |
| **Replay** | Auth verified before replay state consulted | `linux_agent/main.go:handleCommandConnection` (`L1603-1632`) | `verifyCommandHMAC` -> `validateCommandEnvelope` -> `tryAcquireExecutionSlot`. | **PASS** | None. |
| **Replay** | Atomic concurrent reservation | `linux_agent/security_validation.go:tryAcquireExecutionSlot` (`L162-181`) | Single `replayStoreMu.Lock()` checks `inFlightExecutions` + `executedReplayMap` and reserves slot before unlock. | **PASS** | None. |
| **Replay** | Persistence failure handling & corruption handling | `linux_agent/security_validation.go:loadDurableReplayStore` (`L86-93`), `persistDurableReplayStoreLocked` (`L106-132`) | Both functions silently `return` on I/O or JSON unmarshal errors without logging or failing closed. | **FAIL** | **MEDIUM**: Corrupted file or unwritable disk silently disables cross-restart replay protection. |
| **Replay** | Eviction safety when store full | `linux_agent/security_validation.go:pruneReplayStoreLocked` (`L134-158`) | Evicts oldest entry when `len > 4096` even if entry age `< 300s` (still inside valid HMAC window). | **PARTIAL** | **MEDIUM**: Burst of 4,097 authenticated requests within 300s can evict and permit replay of an earlier unexpired `execution_id`. |
| **Replay** | Symlink / permission / path safety | `linux_agent/main.go:1742-1743`, `security_validation.go:110-131` | `main()` creates `companyDir` and `cacheDir` with `0755`; `replay_store.json` uses `CreateTemp`+`Chmod(0600)`+`Rename`, but no `Lstat`/symlink check on read or parent dir. | **PARTIAL** | **LOW**: `0755` allows local non-root users to list directory contents. |
| **Exec** | Allowlisted targets, no shell exec, payload cap | `linux_agent/main.go:executeAgentCommand` (`L1300-1380`), `handleCommandConnection` (`L1580-1595`) | `256 KiB` cap; `CMD`/`BASH`/`POWERSHELL` blocked; fixed binary + arg array; `isValidNetworkTarget` / `isAllowedLinuxServiceName`. | **PASS** | OS-level root privilege separation not yet applied (documented per Phase 3G). |
| **FS** | Snapshot path & permissions | `linux_agent/main.go:1232-1246` | Moved from `/tmp/state.bak` (`0644`) to `filepath.Join(cacheDir, "state.bak")` (`0600`). | **PASS** | Parent `cacheDir` still initialized with `0755` in `main()`. |

---

## 4. Step 4 & Step 5 — HMAC Protocol Integrity & Sender Compatibility Audit

### Reconstructed Wire Protocol
- **Current Signed Preimage:** `fmt.Sprintf("%s:%d:%s:%s", command, timestamp, sha256Hex(json.Marshal(params)), execution_id)`
- **Verified Gaps:**
  1. Missing `agent_id`, outer `target`, and explicit protocol version prefix (`v2:...`) in signed preimage.
  2. Delimiter `:` is not escaped or length-prefixed for `command` (no allowlist regex preventing `:` in `command` prior to signing, though `execution_id` regex forbids `:`? Wait: `validExecutionIDRegex` is `^[A-Za-z0-9._:@-]{1,128}$` which **allows `:`** inside `execution_id`!).
- **Sender Compatibility Results:**
  - `portal/dashboard/api/fleet_orchestrator.go:335-358`: Matches `cmd:ts:paramsHash:execution_id`, **BUT** uses `execID := fmt.Sprintf("cmd-%d", ts)` (1-second resolution — **COLLISION RISK**).
  - `portal/dashboard/api/fleet_diagnostics.go:292-311`: Matches format, **BUT** uses `execID := fmt.Sprintf("diag-%d", ts)` (1-second resolution — **COLLISION RISK**).
  - `portal/chat_engine.go:1115-1132`: Matches format, **BUT** uses `execID := fmt.Sprintf("cmd-%d", ts)` (1-second resolution — **COLLISION RISK** with `fleet_orchestrator.go`!).
  - `portal/server_auditor.go:841-858`: Matches format (`rb-%d-%d`, 1-second per incident), **AND** sends `"command": "ROLLBACK"` while `linux_agent/main.go:1239` handles `"ROLLBACK_STATE"`.
  - `portal/dashboard/api/printer_handlers.go:561-584`: Matches format cleanly (`spooler_%d` with `UnixNano()`).
  - `SERVER/go_core/ingestion/incident_service.go:281-313`: Matches format cleanly (`uuid.NewString()`), though lacks empty `securityKey` guard.

---

## 5. Step 6 & Step 7 — Test Audit & Independent Execution

### Independent Command Execution Results
- `go test -race -count=1 ./SERVER/go_core/ingestion ./CLIENT_DISTRIBUSI_GO/linux_agent`:
  - `ok go_incident_analysis/SERVER/go_core/ingestion 2.259s`
  - `ok go_incident_analysis/CLIENT_DISTRIBUSI_GO/linux_agent 4.416s`
  - **Exit Code:** `0` (**PASS**)
- `go vet ./SERVER/go_core/ingestion ./CLIENT_DISTRIBUSI_GO/linux_agent`:
  - **Exit Code:** `0` (**PASS**)

### Test Coverage Reconciliation (Actual vs Claimed)
- **Verified Covered & Asserted (19/21 review items):** Unauthenticated command/probe/SYNC_KB, invalid token/HMAC, tampered payload/target, wrong agent identity, missing/duplicate/concurrent/post-restart `execution_id`, expired/future/NaN/Inf timestamps, legacy `cmd:ts`, `127.0.0.1`/`::1` loopback, unknown/shell commands, wildcard/invalid targets, invalid schema, oversized payloads, zero command execution on failure (`execCalls.Load() == 0`), valid authorized execution, and secret non-leakage.
- **Verified Missing in Tests:**
  1. **Replay store persistence failure** (unwritable/read-only `cacheDir`) — **NOT TESTED**.
  2. **Replay store corruption** (malformed/truncated `replay_store.json`) — **NOT TESTED**.
  3. **Runtime / Deployment verification** — **NOT RUN**.
