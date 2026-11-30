# P0-1 / P0-2 Safe Isolation & Preservation Plan

**Plan Date:** 2026-11-23  
**Mode:** Proposal Only — **NOT EXECUTED** (Requires Explicit Operator Approval)

---

## 1. Worktree Strategy & Conflict Analysis

### Can `git worktree` Safely Isolate P0-1/P0-2?
**YES — with one mandatory dependency adjustment.**

Creating a separate Git worktree from current `HEAD` (`aa1c5c5`) into a sibling directory (e.g., `/home/it-itsm/AI/incident-analysis-p0-1-2`) leaves the entire existing working tree (`/home/it-itsm/AI/incident-analysis`, all 140 tracked modifications + 56 untracked files) **100% untouched** — zero risk of `git reset`, `git stash`, or overwriting user work.

### Critical Risks Identified Before Porting Files Into a Clean Worktree
1. **Uncommitted changes do NOT automatically appear in a new worktree:** A worktree created from `HEAD` (`aa1c5c5`) starts clean at `aa1c5c5`. P0-1/P0-2 changes must be explicitly exported via patch/file copy into the new worktree.
2. **Compilation Failure Risk from P1-3 Overlap (`portal/pkg/otacrypto`):**
   - `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation.go` imports `go_incident_analysis/portal/pkg/otacrypto` (untracked in main tree, absent in `HEAD`).
   - `CLIENT_DISTRIBUSI_GO/linux_agent/main.go` (`L1250-1289`, `UPDATE_AGENT`) calls `verifyAndStageOTA(...)`.
   - `CLIENT_DISTRIBUSI_GO/linux_agent/security_validation_test.go` includes `TestLinuxVerifyAndStageOTA_RejectsUnsignedOrHTTP`.
   - **Resolution in isolated worktree:** Keep P0-2 strictly decoupled from P1-3 by removing the P1-3 `otacrypto` import, `verifyAndStageOTA` wrapper, `UPDATE_AGENT` P1-3 hunk, and `TestLinuxVerifyAndStageOTA_RejectsUnsignedOrHTTP` inside the isolated P0-1/P0-2 worktree (preserving the original `UPDATE_AGENT` from `HEAD` until P1-3 is isolated in its own batch).
3. **Go Sender `execution_id` Collision Dependency (Review Finding F-03):**
   - When fixing F-01/F-02/F-03 inside the isolated P0-1/P0-2 worktree, updating `execution_id` generation to `uuid.NewString()` in `portal/dashboard/api/fleet_orchestrator.go`, `fleet_diagnostics.go`, `portal/chat_engine.go`, and `portal/server_auditor.go` should be applied cleanly against `HEAD` (`aa1c5c5`) inside the worktree — **not** by copying those dirty files wholesale from the main tree (because those files also contain P0-4/P0-5/feature edits!).

---

## 2. Mandatory Preservation & Verifiable Backup Procedure (Step 0)

Before running any isolation step, create an immutable, verifiable snapshot of the entire current working tree outside the repo:

```bash
BACKUP_DIR="/home/it-itsm/AI/backups/incident-analysis-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$BACKUP_DIR"

# 1. Capture exact tracked diff against HEAD
git -C /home/it-itsm/AI/incident-analysis diff HEAD > "$BACKUP_DIR/tracked_changes.patch"

# 2. Archive all tracked-modified AND untracked files (excluding .git and large runtime dirs)
git -C /home/it-itsm/AI/incident-analysis status --porcelain=v1 -uall \
  | awk '{print substr($0,4)}' \
  | tar -C /home/it-itsm/AI/incident-analysis -czf "$BACKUP_DIR/dirty_and_untracked_files.tar.gz" -T -

# 3. Record metadata and SHA-256 checksums for verification
git -C /home/it-itsm/AI/incident-analysis rev-parse HEAD > "$BACKUP_DIR/HEAD_commit.txt"
git -C /home/it-itsm/AI/incident-analysis status --porcelain=v1 -uall > "$BACKUP_DIR/git_status_snapshot.txt"
sha256sum "$BACKUP_DIR/tracked_changes.patch" "$BACKUP_DIR/dirty_and_untracked_files.tar.gz" > "$BACKUP_DIR/SHA256SUMS"
sha256sum -c "$BACKUP_DIR/SHA256SUMS"
```

---

## 3. Proposed Step-by-Step Safe Isolation Plan (Awaiting Approval)

1. **Execute Step 0 Backup** and verify `sha256sum -c "$BACKUP_DIR/SHA256SUMS"` returns `OK`.
2. **Create Clean Isolated Worktree & Branch from `HEAD` (`aa1c5c5`):**
   ```bash
   git -C /home/it-itsm/AI/incident-analysis worktree add \
     -b sec/p0-01-02-command-exec-remediation \
     /home/it-itsm/AI/incident-analysis-p0-1-2 \
     aa1c5c5
   ```
   *(Main working tree `/home/it-itsm/AI/incident-analysis` remains completely untouched.)*
3. **Port ONLY P0-1 & P0-2 Files Into `/home/it-itsm/AI/incident-analysis-p0-1-2`:**
   - Copy `SERVER/go_core/ingestion/{ingestion_server.go, incident_service.go, telegram_service.go, p0_security_test.go}`.
   - Copy `CLIENT_DISTRIBUSI_GO/linux_agent/{main.go, security_validation.go, security_validation_test.go}` and **strip the P1-3 `otacrypto` hunks** so `linux_agent` compiles cleanly against `aa1c5c5` with zero P1-3 leakage.
   - Copy P0-1/P0-2 audit & review docs (`docs/security_ai_full_audit/P0_01_*`, `P0_02_*`, `P0_PROGRESS_TRACKER.md`).
4. **Apply Blocking Review Gate Fixes (F-01, F-02, F-03, F-05, F-06) Inside the Isolated Worktree:**
   - **F-01:** Canonical versioned HMAC envelope binding `version`, `agent_id`, `command`, `target`, `timestamp`, `execution_id`, `params_hash` + remove `:` from `validExecutionIDRegex`.
   - **F-02:** Protect `< 300s` replay entries from eviction, fail-closed/log on persistence & corruption errors, enforce `0700` dir permissions + symlink checks, and add persistence-failure & corruption unit tests.
   - **F-03:** Update `execution_id` generation to `uuid.NewString()` (and new canonical HMAC helper) cleanly on `aa1c5c5` in `fleet_orchestrator.go`, `fleet_diagnostics.go`, `chat_engine.go`, `server_auditor.go`, `printer_handlers.go`, and `incident_service.go`.
   - **F-05/F-06:** Replace per-8KiB `json.Unmarshal` loop with newline/framed bounded reader in `ingestion_server.go`; add empty-key guard in `incident_service.go`.
5. **Verify Strictly Inside the Isolated Worktree:**
   ```bash
   cd /home/it-itsm/AI/incident-analysis-p0-1-2
   git status --short
   go test -v -race -count=1 ./SERVER/go_core/ingestion ./CLIENT_DISTRIBUSI_GO/linux_agent ./portal/dashboard/api ./portal
   go vet ./SERVER/go_core/ingestion ./CLIENT_DISTRIBUSI_GO/linux_agent
   ```
6. **Re-Run Independent Security Review Gate** on `/home/it-itsm/AI/incident-analysis-p0-1-2` before any commit, merge, or staged deployment.

---

## 4. Rollback & Recovery Procedure

- **If the isolated worktree needs to be discarded:**
  ```bash
  git -C /home/it-itsm/AI/incident-analysis worktree remove /home/it-itsm/AI/incident-analysis-p0-1-2
  git -C /home/it-itsm/AI/incident-analysis branch -D sec/p0-01-02-command-exec-remediation
  ```
  The main working tree `/home/it-itsm/AI/incident-analysis` is unaffected at every step.
- **If any file in the main working tree ever needs restoration:**
  Extract specific files from `$BACKUP_DIR/dirty_and_untracked_files.tar.gz` after verifying `sha256sum -c "$BACKUP_DIR/SHA256SUMS"`.

---

## 5. Explicit Confirmation

- **No Git command that mutates state was executed.**
- **No source file was modified.**
- **Awaiting operator approval before executing any isolation step.**
