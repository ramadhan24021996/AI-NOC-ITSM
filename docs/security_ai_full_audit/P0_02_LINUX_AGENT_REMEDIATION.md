# P0-2 Remediation Report — Linux Agent (`CLIENT_DISTRIBUSI_GO/linux_agent`)

**Date:** 2026-11-23  
**Scope:** P0-2 Controlled Code Remediation (`CLIENT_DISTRIBUSI_GO/linux_agent/`)  
**Branch:** `master`  
**Status:** FIXED IN CODE | TESTED (Unit/Concurrency) | NOT RUNTIME VERIFIED | NOT DEPLOYMENT VERIFIED

---

## 1. Verified Root Causes

1. **Loopback Authentication Bypass (`127.0.0.1` / `::1`)**:
   - `CLIENT_DISTRIBUSI_GO/linux_agent/main.go` (`handleCommandConnection`) previously trusted requests originating from `127.0.0.1` / `::1` without cryptographic verification.
2. **Legacy `cmd:ts` HMAC Fallback**:
   - Previous command verification accepted legacy `cmd:ts` signatures that did not bind `params` or `execution_id`, enabling parameter tampering and replay.
3. **Authentication Ordering & Non-Atomic Unbounded Replay Cache**:
   - `handleCommandConnection` checked `idempotencyCache` **before** verifying HMAC, lacked atomic in-flight reservation (allowing concurrent duplicate `execution_id` race conditions), lacked disk persistence across restarts, and allowed unbounded map growth.
4. **Missing Oversized Payload Limit & Envelope/Target Validation**:
   - TCP `:10000` accepted arbitrarily large JSON lines, did not validate optional `agent_id` / `target_agent` identity bindings or envelope-vs-params target mismatches, and did not validate `{target}` against wildcards (`*`), leading `-` flags, or service allowlists.
5. **World-Writable `/tmp/state.bak` Snapshot Path**:
   - `FLUSH_DNS` / `RESTART_NATS` wrote pre-execution state snapshots to `/tmp/state.bak` (`0644`).

---

## 2. Exact Files Changed

- `CLIENT_DISTRIBUSI_GO/linux_agent/main.go`
- `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go` (added)
- `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation_test.go` (added)

---

## 3. Protocol Contract & Compatibility Analysis

Verified all legitimate Go senders (`portal/dashboard/api/fleet_orchestrator.go`, `fleet_diagnostics.go`, `printer_handlers.go`, `portal/chat_engine.go`, `portal/server_auditor.go`, and `SERVER/go_core/ingestion/incident_service.go`):
- **Canonical Modern Format (Enforced)**:
  - Canonical message: `fmt.Sprintf("%s:%d:%s:%s", cmd, ts, sha256Hex(json.Marshal(params)), executionID)`
  - Signature: `HMAC-SHA256(securityKey, canonicalMessage)` hex-encoded, verified via constant-time `hmac.Equal`.
  - Envelope JSON fields: `command`, `params`, `timestamp` (Unix seconds, `±300s`), `execution_id` (required, `[A-Za-z0-9._:@-]{1,128}`), `token`, plus optional `agent_id` and `target`.
- **Legacy Format (`cmd:ts`)**: Permanently rejected with zero fallback.

---

## 4. Summary of Code Changes & Security Controls Added

- **Loopback Bypass Eliminated (`main.go`)**:
  - `handleCommandConnection` unconditionally verifies HMAC for ALL connections including `127.0.0.1` and `::1`.
- **Strict HMAC & Timestamp Skew Enforcement (`security_validation.go`)**:
  - `verifyCommandHMAC` fails closed on empty `securityKey`, missing/malformed `command`/`token`/`timestamp`/`execution_id`, expired (`> 300s` past) or future (`> 300s` ahead) timestamps, tampered `params`, or invalid HMAC.
- **Envelope Identity & Target Validation (`security_validation.go`, `main.go`)**:
  - `validateCommandEnvelope` enforces `agent_id` / `target_agent` matching against local `agentName`, rejects target mismatches between `payload.Target` and `params["target"]`, and forbids wildcard `*` targets.
  - `isValidNetworkTarget`, `isAllowedLinuxServiceName`, and `isAllowedServerHost` strictly validate diagnostic targets, `systemctl` service names, and `SHOW_CHAT` host overrides.
- **Atomic, Bounded, Persistent Replay Protection (`security_validation.go`, `main.go`)**:
  - Moved replay checks **after** HMAC and envelope validation.
  - Implemented `tryAcquireExecutionSlot` / `completeExecutionSlot` with `inFlightExecutions` (preventing concurrent TOCTOU races), bounded `maxReplayEntries = 4096` with `24h` TTL pruning, and atomic `0600` disk persistence (`<cacheDir>/replay_store.json`) loaded on startup via `loadDurableReplayStore()`.
  - Bounded `idempotencyCache` in `saveDurableIdempotencyEntry` to `maxReplayEntries`.
- **Oversized Payload Cap & Safe Snapshot Storage (`main.go`)**:
  - Capped TCP `:10000` reads at `256 KiB` (`io.LimitReader`).
  - Moved state snapshot from `/tmp/state.bak` (`0644`) to `filepath.Join(cacheDir, "state.bak")` (`0600`).
- **Command Execution Boundary (`main.go`)**:
  - `CMD`, `BASH`, and `POWERSHELL` remain hard-blocked (`[GUARDRAIL P0] BLOCKED`); capabilities execute fixed binaries with argument arrays (`exec.Command(capDef.Cmd, finalArgs...)`), never `sh -c`.

---

## 5. Privilege Reduction Assessment (Phase 3G — OS Changes NOT Applied)

- `linux_agent` currently invokes privileged OS operations (`systemctl restart <service>`, `reboot`, `shutdown -h now`, `sudo -u <user> ...`) which require root or scoped privileges.
- **Per Phase 3G rules, no systemd unit files, sudoers rules, or OS-level configs were modified.**
- **Recommended OS Hardening (Requires Operator Approval Before Deployment)**:
  1. Run `osi-agent` under a dedicated service user (`osi-agent`) with `NoNewPrivileges=no` only where scoped `sudoers` rules permit specific fixed commands (`systemctl restart cups`, `systemctl restart osi-agent`, etc.), or drop unnecessary Linux capabilities (`CapabilityBoundingSet=CAP_NET_RAW CAP_SYS_BOOT`).
  2. Restrict `/etc/osi-agent/.key` and `/var/cache/osi-agent/` to `0700`/`0600` owned by the agent user.

---

## 6. Deployment Prerequisites, Runtime Verification & Rollback

- **Prerequisites**:
  1. Rebuild `osi_linux_agent` binary from the updated `CLIENT_DISTRIBUSI_GO/linux_agent` source.
  2. Verify `/etc/osi-agent/.key` is provisioned (`0600`) and host NTP clock skew is `< 300s`.
  3. Ensure all dispatchers use modern `cmd:ts:paramsHash:execution_id` signing (verified for Go portal & ingestion senders).
- **Required Runtime Verification (Post-Deploy)**:
  1. Connect from `127.0.0.1` and `::1` to `:10000` without HMAC -> confirm `{"status":"error",...}`.
  2. Send legacy `cmd:ts` command -> confirm rejected.
  3. Send valid signed `PING` with unique `execution_id` -> confirm `PONG` + attestation; replay same `execution_id` -> confirm rejected before and after `systemctl restart osi-agent`.
- **Rollback Strategy**:
  - Restore the prior signed `osi_linux_agent` binary and restart `osi-agent` via authorized change control.
