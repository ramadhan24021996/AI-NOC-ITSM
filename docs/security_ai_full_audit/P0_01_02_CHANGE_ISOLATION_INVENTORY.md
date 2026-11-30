# P0-1 / P0-2 Change Isolation & Working Tree Inventory

**Audit Date:** 2026-11-23  
**Mode:** Strict Read-Only Inventory (No Git state or source files modified)

---

## 1. Git Repository State

| Field | Verified Value |
|---|---|
| **Current Branch** | `master` |
| **HEAD Commit** | `aa1c5c5` (`fix(governance): enforce Rule #6/RBAC/XSS, fix SQL/metrics/SLA, wire Chaos/ORR/WS & sync templates`) |
| **Remote Tracking (`origin/master`)** | `0d411bd` (`master` is 1 local commit ahead of `origin/master`) |
| **Active Worktrees** | 1 (`/home/it-itsm/AI/incident-analysis` at `aa1c5c5 [master]`) |
| **Other Local Branches** | None (only `master`) |
| **Staged Changes** | `0` |
| **Tracked Modifications (` M`)** | `140` files |
| **Untracked Files (`??` via `-uall`)** | `56` files (`30` collapsed entries in `git status --short` = `170` total lines before expanding `docs/security_ai_full_audit/` containing `26` files; `140 + 56 = 196` individual paths) |
| **Renames (`R`) / Deletes (`D`)** | `0` renames, `0` deletes |
| **P0-1/P0-2 Already Committed?** | **NO** — Neither `HEAD` (`aa1c5c5`) nor `origin/master` (`0d411bd`) contains the P0-1/P0-2 remediation; all P0-1/P0-2 changes exist exclusively as uncommitted working-tree edits and untracked files. |

---

## 2. P0-1 & P0-2 Security Remediation Files (7 Files)

| File | Git Status | Scope | Overlap / Dependency Warning |
|---|---|---|---|
| `SERVER/go_core/ingestion/ingestion_server.go` | ` M` | P0-1 | Contains P0-1 TCP command/bypass/auth fixes **plus** ingestion HTTP chat/uploads/WS/CORS/relay hardening (self-contained within `SERVER/go_core/ingestion`). |
| `SERVER/go_core/ingestion/incident_service.go` | ` M` | P0-1 | Modern `cmd:ts:paramsHash:execution_id` signing for `SHOW_NOTIFICATION`/`SHOW_CHAT`. Self-contained. |
| `SERVER/go_core/ingestion/telegram_service.go` | ` M` | P0-1 | Relay HMAC fallback removal & attachment path sanitization. Self-contained. |
| `SERVER/go_core/ingestion/p0_security_test.go` | `??` | P0-1 | Security regression test suite for P0-1. Self-contained. |
| `CLIENT_DISTRIBUSI_GO/linux_agent/main.go` | ` M` | P0-2 + **P1-3 OVERLAP** | **CRITICAL OVERLAP:** Lines `1250-1289` (`UPDATE_AGENT`) were modified for P1-3 ECDSA OTA signing and call `verifyAndStageOTA(...)`. |
| `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go` | `??` | P0-2 + **P1-3 OVERLAP** | **CRITICAL DEPENDENCY:** Line `16` imports untracked `go_incident_analysis/portal/pkg/otacrypto`, which does **NOT** exist in `HEAD` (`aa1c5c5`). |
| `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation_test.go` | `??` | P0-2 + **P1-3 OVERLAP** | Contains `TestLinuxVerifyAndStageOTA_RejectsUnsignedOrHTTP` (P1-3) alongside P0-2 HMAC/loopback/replay tests. |

---

## 3. Categorized Inventory of All Remaining Dirty / Untracked Files (189 Files)

### A. P0-3 Telegram Gateway & DB Hygiene (4 files + shared test)
- ` M SERVER/go_core/telegram_bot/telegram_bot_listener.go`
- `?? SERVER/go_core/telegram_bot/telegram_bot_security_test.go`
- ` M SERVER/integration/telegram/telegram_bot_adapter.py`
- ` M SERVER/database/migration_telegram_live_reply.sql`
- `?? tests/test_p0_security_gates.py` (shared between P0-3 & P0-4/P0-6 Python gates)

### B. P0-4 Portal RBAC, Governance & Jarvis Voice Auth (22 files)
- ` M portal/dashboard/api/{ai_handlers.go, api.go, chat_handlers.go, fleet_crud.go, fleet_orchestrator.go, printer_hardware_discovery.go, rbac_handlers.go, sop_handlers.go, storage_handlers.go}`
- `?? portal/dashboard/api/{rbac_helper.go, p0_rbac_test.go}`
- ` M portal/dashboard/incident/{incident.go, governance_test.go, evidence_explorer.go, evidence_explorer_test.go}`
- ` M portal/dashboard/middleware/{middleware.go, middleware_test.go}`
- ` M portal/jarvis_api.go`, ` M portal/jarvis_api_test.go`
- ` M SERVER/jarvis/api/jarvis_voice_server.py`
- ` M tests/test_ai_incident_analysis_governance.py`

### C. P0-5 Server Auditor, Launcher Service & Windows Agent (9 files)
- ` M portal/server_auditor.go`
- ` M LAUNCHER_SERVICE_GO/{main.go, helpers_unix.go, helpers_windows.go, main_test.go}`, `?? LAUNCHER_SERVICE_GO/validation.go`
- ` M CLIENT_DISTRIBUSI_GO/agent/{main.go, main_test.go, security_validation.go}` *(also overlaps with P1-3 `otacrypto`)*

### D. P0-6 Infrastructure / Nginx / Compose / Python API Router (5 files)
- ` M docker/nginx/nginx_ha.conf`
- ` M docker-compose.ha.yml`
- ` M config/nats_cluster/docker-compose.nats-cluster.yml`
- ` M portal/dashboard_server.go`
- ` M SERVER/python_ai_core/routers/api_router.py`, ` M tests/integration/test_e2e_incident_lifecycle.py`

### E. P1 Auth/MFA/LDAP, Frontend XSS, Relay & OTA Crypto (23 files)
- ` M portal/dashboard/auth/auth.go`, `?? portal/dashboard/auth/{auth_test.go, totp.go}`
- ` M portal/dashboard/ldap/ldap.go`, `?? portal/dashboard/ldap/ldap_test.go`, ` M portal/pkg/auth/ldap.go`
- ` M portal/relay/main.go`, `?? portal/relay/main_test.go`
- ` M portal/dashboard/api/{fleet_ota.go, fleet_ota_test.go}`, `?? portal/pkg/otacrypto/{otacrypto.go, otacrypto_test.go}`
- ` M portal/static/js/components/atoms/a-dom-purify.js`
- ` M portal/static/js/components/molecules/{m-modal.js, m-notify.js}`
- ` M portal/static/js/components/organisms/{o-decision-dag.js, o-evidence-dag.js, o-noc-chat.js, o-remote.js}`
- ` M portal/static/js/services/api-interceptor.service.js`
- ` M portal/static/js/modules/5_security_governance/rbac.js`
- ` M portal/templates/components/templates/t-head.html`, ` M portal/templates/index.html`

### F. Prior Feature / RAG / Jarvis / Dashboard / AI Core Uncommitted Work (~100 files)
- **Jarvis & Hologram / Voice / RAG (`SERVER/jarvis/*`, `portal/static/js/components/organisms/o-jarvis-hologram-3d.js`, `jarvis-*.service.js`):** 18 tracked + untracked files (`SERVER/jarvis/{__init__.py, agentic/*, cognition/*, conversation/*, memory/*, noc/*, runtime/*, session/*, sessions/*, voice/*, knowledge/graph_rag_engine.py, tests/test_phase2_*, test_phase3_*, test_voice_*}`)
- **Python AI Core (`SERVER/python_ai_core/*`):** 38 tracked + untracked files (`agents/`, `cognition/`, `cognitive_memory/`, `core/`, `engines/`, `governance/`, `learning/`, `planning/`, `services/`, `supervisor/`, `verification/`, `shared/{command_guard.py, nats_helper.py}`, `tests/{test_ai_security_and_daemons_hardening.py, test_rag_server_fixes.py, test_security_policies_runtime.py}`)
- **Portal Backend / DB / UI (`portal/*`, `SERVER/go_core/database/schema.go`):** 38 tracked + untracked files (`chat_engine.go`, `sprint_o_api.go`, `dashboard/core/seeder.go`, `dashboard/api/{e2e_panels_audit_test.go, fleet_diagnostics.go, fleet_remote.go, knowledge_api.go, knowledge_api_test.go, routes_reconciliation_test.go, routes_runtime_audit_test.go, security_gateway.go, security_gateway_test.go}`, `dashboard/incident/{self_learning.go, self_learning_test.go, smart_stream.go, smart_stream_test.go}`, `static/css/global.css`, `static/js/{o-ai-live-flow.js, o-login.js, o-nav-router.js, o-sidebar-manager.js, modules/1_overview/*, modules/5_security_governance/*, modules/6_telemetry_stream/*, services/ws.service.js}`, `templates/*`)

### G. Audit & Remediation Documentation Artifacts (26 untracked files)
- `?? docs/security_ai_full_audit/01_EXECUTIVE_SUMMARY.md` .. `15_SECURITY_HARDENING_CHECKLIST.md` (15 files)
- `?? docs/security_ai_full_audit/P0_01_INGESTION_SERVER_REMEDIATION.md`
- `?? docs/security_ai_full_audit/P0_02_LINUX_AGENT_REMEDIATION.md`
- `?? docs/security_ai_full_audit/P0_01_02_VALIDATION_REPORT.md`
- `?? docs/security_ai_full_audit/P0_01_02_INDEPENDENT_SECURITY_REVIEW.md`
- `?? docs/security_ai_full_audit/P0_01_02_REVIEW_FINDINGS.md`
- `?? docs/security_ai_full_audit/P0_01_02_APPROVAL_GATE.md`
- `?? docs/security_ai_full_audit/P0_03_TELEGRAM_GATEWAY_REMEDIATION.md`
- `?? docs/security_ai_full_audit/P0_03_INDEPENDENT_SECURITY_REVIEW.md`
- `?? docs/security_ai_full_audit/P0_03_REVIEW_FINDINGS.md`
- `?? docs/security_ai_full_audit/P0_03_APPROVAL_GATE.md`
- `?? docs/security_ai_full_audit/P0_PROGRESS_TRACKER.md`

---

## 4. Explicit Confirmation

- **No Git state was modified** (no branch, commit, stash, reset, restore, add, or worktree command was executed).
- **No source files were edited.**
