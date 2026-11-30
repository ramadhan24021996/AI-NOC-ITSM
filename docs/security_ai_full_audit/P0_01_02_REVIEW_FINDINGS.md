# Independent Review Findings — P0-1 & P0-2

**Review Date:** 2026-11-23  
**Mode:** Read-Only Independent Audit

---

## F-01 [HIGH] — HMAC Does Not Cryptographically Bind `agent_id`, Outer `target`, or Protocol Version

- **File / Function:** `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go:verifyCommandHMAC` (`L205-235`), `CLIENT_DISTRIBUSI_GO/linux_agent/main.go:CommandPayload` (`L40-49`)
- **Evidence:**
  ```go
  msgModern := fmt.Sprintf("%s:%d:%s:%s", cmd, ts, paramsHashHex, executionID)
  ```
  `payload.AgentID`, `payload.Target`, and a protocol version identifier are omitted from `msgModern`. Additionally, `validExecutionIDRegex` (`^[A-Za-z0-9._:@-]{1,128}$`) permits `:` inside `execution_id`.
- **Exploitability:** Medium–High on networks where multiple agents share a key (or before per-device key rollout is 100% complete): a valid signed command captured for Host A (whose `params` lacks `agent_id`) can be replayed to Host B within 300s, and outer `AgentID`/`Target` JSON fields can be stripped or mutated without invalidating the HMAC.
- **Impact:** Cross-agent command replay / reflection and envelope attribute spoofing.
- **Recommended Action:** Define a versioned canonical envelope signing format (e.g., `v2` JSON/length-prefixed preimage binding `version`, `agent_id`, `command`, `target`, `timestamp`, `execution_id`, `params_hash`), forbid `:` in `execution_id` or use canonical JSON signing, and coordinate sender migration across all 6 Go senders with a clean migration test.

---

## F-02 [MEDIUM] — Replay Store Fails Open on Persistence/Corruption Errors & Evicts Within Active 300s Window

- **File / Function:** `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go` (`loadDurableReplayStore` `L80-104`, `persistDurableReplayStoreLocked` `L106-132`, `pruneReplayStoreLocked` `L134-158`)
- **Evidence:**
  - `loadDurableReplayStore()` silently returns on `json.Unmarshal` failure, starting with an empty map.
  - `persistDurableReplayStoreLocked()` silently ignores `os.MkdirAll`, `CreateTemp`, `Write`, `Close`, and `Rename` errors.
  - `pruneReplayStoreLocked()` evicts the oldest entry when `len(executedReplayMap) > 4096` even if its timestamp is `< 300s` old (still inside the valid HMAC clock-skew window).
  - Neither persistence failure nor corrupted replay file behavior is covered by unit tests.
- **Exploitability:** Medium (local disk/permission fault, crash during write, or high-rate burst of 4,097 authenticated commands within 300s).
- **Impact:** Replay protection can silently degrade across restarts or allow replay of recently evicted `execution_id`s within the 300s validity window.
- **Recommended Action:**
  1. Never evict entries younger than `300s` (fail closed with `"Replay store saturated"` if all 4,096 slots hold unexpired `< 300s` entries).
  2. Log critical alerts and fail closed (or quarantine corrupt file + enforce startup grace window) when `replay_store.json` fails to parse or persist.
  3. Add unit tests for read-only persistence failure and corrupted `replay_store.json`.

---

## F-03 [MEDIUM] — Legitimate Senders Generate 1-Second `execution_id` Values That Collide Under Strict Replay Rejection

- **Files / Functions:**
  - `portal/dashboard/api/fleet_orchestrator.go:335` (`execID := fmt.Sprintf("cmd-%d", ts)`)
  - `portal/dashboard/api/fleet_diagnostics.go:292` (`execID := fmt.Sprintf("diag-%d", ts)`)
  - `portal/chat_engine.go:1115` (`execID := fmt.Sprintf("cmd-%d", ts)`)
  - `portal/server_auditor.go:841` (`rbExecID := fmt.Sprintf("rb-%d-%d", incID, rbTS)`)
- **Evidence:** Multiple senders derive `execution_id` from Unix seconds (`time.Now().Unix()`) with identical prefixes (`cmd-%d`).
- **Exploitability / Trigger:** Operational regression — any two commands (e.g., an operator chat notification + a remote action, or two rapid diagnostic requests) targeting the same Linux agent within the same second will share an `execution_id`, causing the second legitimate command to be rejected as `"Replay rejected: duplicate execution_id"`.
- **Impact:** Legitimate NOC notifications, diagnostics, and remediation dispatches will intermittently fail in production once P0-2 is deployed.
- **Recommended Action:** Migrate all TCP `:10000` senders to `uuid.NewString()` (matching `incident_service.go:281`) before deploying P0-2.

---

## F-04 [MEDIUM] — Dirty Working Tree Violates Controlled Remediation Scope Isolation

- **Evidence:** `git status --short` on `master` contains **170 modified/untracked files** (including P0-3, P0-4, P0-5, P0-6, P1, and prior work) mixed with P0-1/P0-2.
- **Impact:** High risk of unintended files or unreviewed changes being bundled into a P0-1/P0-2 release/build.
- **Recommended Action:** Isolate P0-1/P0-2 changes into a dedicated branch/commit containing only the audited P0-1/P0-2 files before staged deployment.

---

## F-05 [LOW] — Quadratic JSON Parsing on TCP `:18800` Partial Reads

- **File / Function:** `SERVER/go_core/ingestion/ingestion_server.go:handleConnection` (`L599-612`)
- **Evidence:** `handleConnection` calls `json.Unmarshal(buf.Bytes(), &js)` after every `8192`-byte read until complete JSON or `1 MiB` limit.
- **Impact:** A client dripping a `1 MiB` malformed payload triggers ~128 full-buffer `json.Unmarshal` passes (~64 MiB of parsing work) per connection, creating a CPU amplification vector.
- **Recommended Action:** Frame TCP ingestion messages by newline (`bufio.Reader` + `io.LimitReader(conn, maxIngestionTCPPayloadBytes+1)`) or check closing delimiter before invoking `json.Unmarshal`.

---

## F-06 [LOW] — Agent Directory Permissions (`0755`), Missing Key Guard in `incident_service.go`, and `ROLLBACK` Command Name Mismatch

- **Files / Functions:**
  - `CLIENT_DISTRIBUSI_GO/linux_agent/main.go:1742-1743` (`os.MkdirAll(companyDir, 0755)`, `os.MkdirAll(cacheDir, 0755)`)
  - `SERVER/go_core/ingestion/incident_service.go:284` (signs with `securityKey` without checking `len(securityKey) == 0`)
  - `portal/server_auditor.go:853` sends `"ROLLBACK"` while `linux_agent/main.go:1239` handles `"ROLLBACK_STATE"`
- **Recommended Action:** Change `companyDir`/`cacheDir` creation mode to `0700`, add `len(securityKey) == 0` fail-closed guard in `incident_service.go`, and reconcile `ROLLBACK` vs `ROLLBACK_STATE` contract.
