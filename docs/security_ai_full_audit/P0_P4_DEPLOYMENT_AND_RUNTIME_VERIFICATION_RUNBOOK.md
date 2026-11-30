# Staged Deployment & Runtime Verification Runbook (`P0 → P4`)

**Target Branch:** `sec/p4-01-enterprise-rls-containers-ci` (includes `P0-1..P0-6`, `P1-1..P1-3`, `P2-1`, `P3-1`, `P4-1`)  
**Baseline Commit:** `aa1c5c5`  
**Verified Pre-Change Backup:** `/home/it-itsm/AI/backups/incident-analysis-phase-a-20261123-120543` (`SHA256SUMS` verified)  
**Governance Rule (#6):** Do **NOT** mark `RUNTIME VERIFIED = YES` or `DEPLOYMENT VERIFIED = YES` until every check in Section 5 produces live post-deployment evidence.

---

## 1. Pre-Deployment Gate & Mandatory Environment Variables

Before rebuilding or restarting any service, run the automated ORR Security Gate in the target checkout:

```bash
cd /home/it-itsm/AI/incident-analysis-p4-1
python3 scripts/deployment_gate.py
```

Verify that all mandatory runtime secrets are populated in the deployment `.env` (all services now **fail closed** if unset — zero hardcoded fallbacks remain):

| Variable | Consumer(s) | Requirement |
| :--- | :--- | :--- |
| `OSI_SECURITY_KEY` | Ingestion Server, Portal, Agents, NATS, Redis | >= 32-byte random hex/base64 secret |
| `JWT_SECRET` | Portal Auth, Middleware, JARVIS Voice Server | >= 32-byte random secret |
| `JARVIS_INTERNAL_TOKEN` | Portal → JARVIS Voice Server proxy | >= 32-byte random secret |
| `LAUNCHER_SESSION_TOKEN` | `LAUNCHER_SERVICE_GO` | Non-empty session token (fails closed `503` if unset) |
| `TELEGRAM_BOT_TOKEN` | Go Telegram Bot & Python Gateway | BotFather token (never logged in errors) |
| `TELEGRAM_WEBHOOK_SECRET` | Python `JarvisTelegramGateway` | Non-empty secret (`X-Telegram-Bot-Api-Secret-Token`) |
| `TELEGRAM_ALLOWED_IDS` | Python `JarvisTelegramGateway` | Comma-separated numeric operator `user_id`s |
| `TELEGRAM_ADMIN_IDS` | Python `JarvisTelegramGateway` | Comma-separated numeric admin `user_id`s (for HITL `APPROVE`/`REJECT`) |
| `SOP_SIGNING_SECRET` | `SOPRegistryEngine` | HMAC-SHA256 signing key for Obsidian Vault SOPs |
| `REDIS_AUTH_PASSWORD` | `redis-auth` (`redis_auth.conf`) | Dedicated non-eviction auth Redis password |
| `OTA_SIGNING_PRIVATE_KEY_FILE` | Portal `TriggerOTAUpdate` (`otacrypto`) | ECDSA P-256 PEM private key (matching agent embedded public key) |
| `ENTERPRISE_LDAP_URL` | Portal LDAP auth (if LDAP enabled) | `ldaps://...` or `ldap://...` (mandatory StartTLS TLS 1.2+) |
| `ENABLE_AI_FILE_WRITE` | Portal `SaveAIFile` | Keep **unset** or `false` in production (disabled by default) |

---

## 2. Controlled Git Integration & Rollback Plan

1. **Confirm backup integrity** before touching the main repository:
   ```bash
   cd /home/it-itsm/AI/backups/incident-analysis-phase-a-20261123-120543 && sha256sum -c SHA256SUMS
   ```
2. **Deploy from a clean staging/release branch** (`sec/p4-01-enterprise-rls-containers-ci`) rather than the dirty development tree.
3. **Instant Rollback Procedure:**
   - Code rollback: redeploy `aa1c5c5` tag/commit (or previous container image digests).
   - Database rollback: restore pre-change dump created in Section 3.
   - Nginx/Compose rollback: `docker compose -f docker-compose.ha.yml up -d` with prior config.

---

## 3. Authorized Live PostgreSQL Cleanup (`P03-F05`) & RLS Migration (`P4-1`)

> **Execute ONLY during an approved maintenance window after taking a verified backup.**

```bash
# 3.1 Full logical backup prior to any SQL mutation
docker exec osi-postgres pg_dump -U postgres -d osi_system -Fc > /home/it-itsm/AI/backups/osi_system_pre_p0_p4_$(date +%Y%m%d_%H%M%S).dump

# 3.2 Export dummy Telegram rows for audit/rollback before deletion
docker exec -i osi-postgres psql -U postgres -d osi_system -c \
  "COPY (SELECT * FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321)) TO STDOUT WITH CSV HEADER;" \
  > /home/it-itsm/AI/backups/telegram_dummy_rows_backup.csv

# 3.3 Execute P03-F05 dummy-row cleanup
docker exec -i osi-postgres psql -U postgres -d osi_system -c \
  "BEGIN; DELETE FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321); COMMIT;"

# 3.4 Verify 0 dummy rows remain
docker exec -i osi-postgres psql -U postgres -d osi_system -c \
  "SELECT COUNT(*) AS remaining_dummy_rows FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);"

# 3.5 (Optional P4-1 — coordinate with app session SET LOCAL app.current_site_id / app.bypass_rls)
# docker exec -i osi-postgres psql -U postgres -d osi_system < SERVER/database/migration_p4_row_level_security.sql
```

---

## 4. Staged Rebuild & Rollout Sequence

Execute in strict dependency order so canonical v2 HMAC senders and receivers stay synchronized:

1. **Upgrade Agents First or Simultaneously with Senders (`P0-2`, `P0-5`, `P1-3`):**
   ```bash
   # Build Linux Agent (with embedded ECDSA P-256 OTA public key if OTA enabled)
   go build -o build/bin/linux_agent ./CLIENT_DISTRIBUSI_GO/linux_agent

   # Build Windows Agent
   GOOS=windows GOARCH=amd64 go build -o build/bin/agent.exe ./CLIENT_DISTRIBUSI_GO/agent

   # Build Launcher Service
   go build -o build/bin/launcher_service ./LAUNCHER_SERVICE_GO
   ```
2. **Build & Deploy Core Go Backends (`P0-1`, `P0-3`, `P0-4`, `P0-5`, `P1-1`, `P1-3`):**
   ```bash
   go build -o build/bin/ingestion_server ./SERVER/go_core/ingestion
   go build -o build/bin/telegram_bot ./SERVER/go_core/telegram_bot
   go build -o build/bin/dashboard_portal ./portal
   go build -o build/bin/telegram_relay ./portal/relay
   ```
3. **Reload Infrastructure & Python AI Core (`P0-3`, `P0-4`, `P0-6`, `P1-2`, `P2-1`, `P3-1`, `P4-1`):**
   ```bash
   # Validate Nginx syntax before reload
   docker exec osi-nginx-ha nginx -t && docker exec osi-nginx-ha nginx -s reload

   # Apply hardened Compose definitions (loopback-bound DB/NATS, non-root, cap_drop, redis-auth)
   docker compose -f docker-compose.ha.yml up -d --build
   docker compose -f config/nats_cluster/docker-compose.nats-cluster.yml up -d
   ```

---

## 5. Post-Deployment Runtime Verification Matrix (Rule #6 Evidence Gate)

Capture output of every command below and attach to the change ticket before marking `RUNTIME VERIFIED = YES`:

| Gate ID | Verification Command / Probe | Expected Pass Result |
| :--- | :--- | :--- |
| **RT-01 (P0-1)** | Send unauthenticated `EXECUTE_COMMAND` or `auditor_probe` TCP JSON to `:18800` | `{"status":"FORBIDDEN"}` / `{"status":"UNAUTHORIZED"}` |
| **RT-02 (P0-2)** | Send unauthenticated JSON from `127.0.0.1` to Linux agent `:10000` | `{"status":"error", ...}` (zero loopback bypass) |
| **RT-03 (P0-2)** | Send legacy `cmd:ts` or v1 HMAC to Linux agent `:10000` | `{"status":"error", ...}` (v2 canonical envelope enforced) |
| **RT-04 (P0-3)** | `SELECT COUNT(*) FROM telegram_chat_mappings WHERE telegram_user_id IN (123456789, 987654321);` | `0` |
| **RT-05 (P0-4)** | `curl -sk -o /dev/null -w "%{http_code}\n" -X POST https://<host>:9443/api/jarvis/voice/query` | `401` |
| **RT-06 (P0-4)** | `curl -sk -H "Authorization: Bearer <viewer_jwt>" -o /dev/null -w "%{http_code}\n" https://<host>:9443/api/ai/file?name=ai_config.json` | `403` |
| **RT-07 (P0-6)** | `curl -sk -o /dev/null -w "%{http_code}\n" https://<host>:9443/uploads/test.txt` and `.../webhook/test` | `403` on both |
| **RT-08 (P0-6)** | `ss -tln \| grep -E ':(4222\|4223\|5432\|5433\|9000\|9444)\b'` | Bound strictly to `127.0.0.1` (no `0.0.0.0` or `*`) |
| **RT-09 (P1-2)** | `curl -skI https://<host>:9443/ \| grep -iE 'strict-transport-security\|content-security-policy\|x-frame-options'` | HSTS present, CSP without `unsafe-eval`, `X-Frame-Options: DENY` |
| **RT-10 (P0-6)** | `POST /api/v1/remediations/execute` without `post_telemetry` | HTTP `202` with `"status":"PENDING_VERIFICATION"`, `"health_verified":false` |
