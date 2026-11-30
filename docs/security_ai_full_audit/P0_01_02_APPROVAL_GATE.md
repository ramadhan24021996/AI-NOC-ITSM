# P0-1 / P0-2 Independent Security Approval Gate

**Date:** 2026-11-23  
**Reviewer Mode:** Read-Only Independent Verification Gate  
**Branch:** `master`

---

## FINAL GATE DECISION

# **BLOCKED — FIX REQUIRED**

---

## Decision Rationale

Although P0-1 (`SERVER/go_core/ingestion`) and P0-2 (`CLIENT_DISTRIBUSI_GO/linux_agent`) eliminate the immediate pre-authentication command execution (`handleBypassCommand`), `auditor_probe` bypass, loopback `127.0.0.1`/`::1` bypass, and legacy `cmd:ts` fallback — and all existing Go unit/race tests pass (`go test -race -count=1` exit `0`, `go vet` exit `0`) — the gate is **BLOCKED** due to four concrete defects verified directly in source code:

1. **F-01 (HIGH) — Incomplete HMAC Envelope Binding:** `verifyCommandHMAC` (`CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go:227`) signs only `cmd:ts:paramsHashHex:executionID` and does not cryptographically bind `agent_id`, outer `target`, or a protocol version identifier.
2. **F-02 (MEDIUM) — Replay Store Failure/Eviction Gaps & Missing Tests:** `loadDurableReplayStore` and `persistDurableReplayStoreLocked` fail silently on corruption/I/O errors, `pruneReplayStoreLocked` can evict entries younger than `300s`, and neither persistence failure nor corruption is tested.
3. **F-03 (MEDIUM) — Production Compatibility Regression Risk in Senders:** `fleet_orchestrator.go`, `fleet_diagnostics.go`, `chat_engine.go`, and `server_auditor.go` generate 1-second `execution_id`s (`cmd-%d`, `diag-%d`), which will collide and be rejected as replays by P0-2 when two commands arrive within the same second.
4. **F-04 (MEDIUM) — Unisolated Working Tree:** 170 modified/untracked files exist on `master`, mixing P0-1/P0-2 with unrelated batches.

---

## Status Separation

| Component | Test Exists | Test Executed | Test Assertions Verified | Runtime Verified | Deployment Verified |
|---|---|---|---|---|---|
| **P0-1 (`SERVER/go_core/ingestion`)** | YES | YES (`exit 0`, 0 races) | YES (all P0-1 cases verified) | **NO** | **NO** |
| **P0-2 (`CLIENT_DISTRIBUSI_GO/linux_agent`)** | PARTIAL (missing persistence fail & corruption tests) | YES (`exit 0`, 0 races) | PARTIAL (replay failure/corruption & signed `agent_id` binding missing) | **NO** | **NO** |

---

## Mandatory Remediation Before Re-Review

1. Resolve **F-01** (bind `agent_id`, `target`, and protocol version in canonical HMAC + forbid `:` delimiter ambiguity) and update senders cleanly.
2. Resolve **F-02** (protect `< 300s` entries from eviction, handle persistence/corruption fail-closed with logging, add symlink/permission `0700` checks, and add unit tests for persistence failure & corruption).
3. Resolve **F-03** (switch 1-second `execution_id` generators in Go senders to `uuid.NewString()`).
4. Resolve **F-04** (isolate P0-1/P0-2 changes into a clean commit/branch before staged runtime testing).

**Production deployment is NOT approved.**
