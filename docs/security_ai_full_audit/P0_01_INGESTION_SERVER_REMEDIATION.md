# P0-1 Remediation Report — Go Ingestion Server (`SERVER/go_core/ingestion`)

**Date:** 2026-11-23  
**Scope:** P0-1 Controlled Code Remediation (`SERVER/go_core/ingestion/`)  
**Branch:** `master`  
**Status:** FIXED IN CODE | TESTED (Unit/Integration) | NOT RUNTIME VERIFIED | NOT DEPLOYMENT VERIFIED

---

## 1. Verified Root Causes

1. **Pre-Authentication Command Dispatch & Signing Oracle (`handleBypassCommand` / `EXECUTE_COMMAND` / `EXECUTE_PROBE`)**:
   - `SERVER/go_core/ingestion/ingestion_server.go` previously accepted `EXECUTE_COMMAND` and `EXECUTE_PROBE` on public TCP `:18800` before authentication and invoked `handleBypassCommand`, acting as an unauthenticated command dispatch / HMAC signing oracle.
2. **Unauthenticated Knowledge Sync (`SYNC_KB`)**:
   - `SYNC_KB` previously returned knowledge base data on `:18800` without verifying an HMAC signature (`verifyToken`).
3. **Identity-Based Authentication & Processing Bypasses (`auditor_probe`)**:
   - `ingestion_server.go` contained special-case exemptions for `item.Agent == "auditor_probe"` across version checks, device registration, online status updates, and HTTP telemetry enrichment.
4. **Timestamp Validation Edge Cases (`verifyToken`)**:
   - `verifyToken` did not fail closed when `len(securityKey) == 0`, shadowed `err` on `time.Parse(time.RFC3339, timestamp)`, and did not reject IEEE-754 `NaN`/`±Inf` or `<= 0` float timestamps (`math.Abs(now - NaN) > 300` evaluates to `false`).
5. **Unbounded TCP Payload & Weak Schema Checks**:
   - `handleConnection` read JSON frames from TCP `:18800` without a maximum byte cap, and `validateTelemetrySchema` did not reject wildcard agent identities or disallowed privileged command types.
6. **Hardcoded Relay HMAC Fallback & Legacy Agent Notification Signing**:
   - `ingestion_server.go` and `telegram_service.go` contained a hardcoded relay HMAC fallback literal, and `incident_service.go` dispatched `SHOW_NOTIFICATION` / `SHOW_CHAT` using legacy `cmd:ts` signatures instead of `cmd:ts:paramsHash:execution_id`.

---

## 2. Exact Files Changed

- `SERVER/go_core/ingestion/ingestion_server.go`
- `SERVER/go_core/ingestion/incident_service.go`
- `SERVER/go_core/ingestion/telegram_service.go`
- `SERVER/go_core/ingestion/p0_security_test.go` (added)

---

## 3. Summary of Code Changes & Security Controls Added

- **Pre-Auth Command Bypass & Signing Oracle Eliminated (`ingestion_server.go`)**:
  - Removed `handleBypassCommand`.
  - Unconditionally blocked `EXECUTE_COMMAND`, `EXECUTE_PROBE`, `BYPASS_COMMAND`, `RUN_COMMAND`, and `EXEC_SHELL` (case-insensitive) in `processVerifyTask` **before** `isVersionAllowed`, returning `{"status":"FORBIDDEN","message":"Command dispatch is disabled on ingestion port"}` and logging to DLQ.
- **Authenticated `SYNC_KB` (`ingestion_server.go`)**:
  - Enforced `verifyToken(item.Agent, item.Timestamp, item.Token)` before calling `loadKBSync()`; unauthorized requests fail closed with `{"status":"UNAUTHORIZED"}` and DLQ audit record without leaking secrets.
- **All `auditor_probe` Exceptions Removed (`ingestion_server.go`)**:
  - Removed every `auditor_probe` bypass in `isVersionAllowed`, `ensureDeviceRegistered`, `processVerifyTask`, and HTTP telemetry enrichment.
- **Hardened `verifyToken` & `validateTelemetrySchema` (`ingestion_server.go`)**:
  - Fail closed when `len(securityKey) == 0`.
  - Fixed `err` shadowing in RFC3339 parsing and explicitly rejected `math.IsNaN`, `math.IsInf`, and `<= 0` timestamps alongside strict `±300s` skew and constant-time `subtle.ConstantTimeCompare`.
  - Enforced `validChatClientIDRe` (no wildcards `*`, max 128 chars) and disallowed privileged command types in `validateTelemetrySchema`.
- **TCP Payload Size Cap (`ingestion_server.go`)**:
  - Enforced a strict `1 MiB` (`1 << 20`) limit in both `handleConnection` and `processVerifyTask`, returning `BAD_REQUEST` for oversized frames.
- **Ingestion Auxiliary Endpoint Hardening (`ingestion_server.go`, `telegram_service.go`, `incident_service.go`)**:
  - Removed hardcoded relay HMAC key fallback in favor of runtime `getRelayHMACSecret()`.
  - Gated `/uploads/`, `/watchdog/failed`, `/api/chat/ws`, and `/api/chat/*` behind authentication, safe path validation, and non-wildcard CORS/WebSocket origin checks.
  - Upgraded `TriggerIncidentWorkflow` (`incident_service.go`) `SHOW_NOTIFICATION` and `SHOW_CHAT` dispatch signing to modern `cmd:ts:paramsHash:execution_id`.

---

## 4. Compatibility & Protocol Impact

- Legitimate telemetry agents sending signed `telemetry` / `incident_report` packets with `agent:timestamp` HMAC-SHA256 within `±300s` and valid `schema_version` remain fully compatible.
- Any legacy script relying on unauthenticated `EXECUTE_COMMAND`, `EXECUTE_PROBE`, `SYNC_KB`, or `"agent": "auditor_probe"` bypasses will now be rejected with `FORBIDDEN` or `UNAUTHORIZED` (intended security behavior).

---

## 5. Remaining Risks

- **Not yet deployed/restarted**: Running container `osi-ingestion` still executes the pre-fix binary until rebuilt and redeployed through change control.
- **Shared key model**: `verifyToken` currently authenticates agents against runtime `securityKey`; migrating to per-device asymmetric/rotated keys remains a P1/P2 hardening item.

---

## 6. Deployment Prerequisites, Runtime Verification & Rollback

- **Prerequisites**:
  1. Ensure `OSI_SECURITY_KEY` (and `HMAC_SECRET` if Telegram relay is enabled) is configured in the runtime environment.
  2. Ensure all active agents use NTP-synchronized clocks (`±300s`) and modern `2.x` schema versions.
- **Required Runtime Verification (Post-Deploy)**:
  1. Send unauthenticated `EXECUTE_COMMAND`, `EXECUTE_PROBE`, `SYNC_KB`, and `auditor_probe` TCP payloads to `:18800` -> confirm `FORBIDDEN`/`UNAUTHORIZED`.
  2. Confirm live agent telemetry packets continue ingesting cleanly in logs and database.
- **Rollback Strategy**:
  - Revert the `SERVER/go_core/ingestion/` commit and redeploy the previous container image tag if an unexpected legitimate client incompatibility is observed.
