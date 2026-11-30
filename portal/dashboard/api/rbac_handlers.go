package api

// RBAC & Dashboard Layout HTTP handlers have been consolidated into
// portal/dashboard/auth/auth.go as the single canonical source of truth.
//
// Legacy duplicate handlers in this file (which lacked role checks, hashed
// passwords, and queried mismatched tables/columns such as users,
// security_audit_logs, rbac_role_templates, and timeout_minutes) have been removed.
