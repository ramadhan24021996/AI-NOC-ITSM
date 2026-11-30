package auth

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"net/http"
	"os"
	"strings"
)

func isAdminRole(role string) bool {
	return role == "admin" || role == "superadmin"
}

func isValidRoleName(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "superadmin", "admin", "noc_engineering", "operator", "viewer":
		return true
	default:
		return false
	}
}

func requireAdminRole(c *gin.Context, msg string) (string, string, bool) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || !isAdminRole(role) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": msg})
		return "", "", false
	}
	return currentUser, role, true
}

func defaultRoleLayoutJSON(roleName string) string {
	superadminLayout := `[
		{"id": "widget-online", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-incidents", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-health", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-total", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-mttr", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-avail", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-aiconf", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-hitl-summary", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-rag-summary", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-ai-cost", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-prod-readiness", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-active-observer", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-live-incidents", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-pipeline", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-trend", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-osi", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-global-topology", "col_span": 4, "visible": true, "favorite": false},
		{"id": "widget-critical-alert", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-active-sessions", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-storage-usage", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-cpu-usage", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-ram-usage", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-database-health", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-redis-health", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-queue-health", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-audit-activity", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-login-activity", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-security-event", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-prediction", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-executive-analytics", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-global-live-incidents", "col_span": 4, "visible": true, "favorite": false}
	]`
	otherLayout := `[
		{"id": "widget-online", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-incidents", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-health", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-total", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-mttr", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-avail", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-aiconf", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-hitl-summary", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-rag-summary", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-ai-cost", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-prod-readiness", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-active-observer", "col_span": 1, "visible": true, "favorite": false},
		{"id": "widget-live-incidents", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-pipeline", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-trend", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-osi", "col_span": 2, "visible": true, "favorite": false},
		{"id": "widget-global-topology", "col_span": 4, "visible": true, "favorite": false},
		{"id": "widget-global-live-incidents", "col_span": 4, "visible": true, "favorite": false}
	]`
	if strings.EqualFold(strings.TrimSpace(roleName), "superadmin") {
		return superadminLayout
	}
	return otherLayout
}

func SeedDefaultDashboardTemplates(db *gorm.DB) {
	if db == nil {
		return
	}
	roles := []string{"superadmin", "admin", "noc_engineering", "operator", "viewer"}
	for _, r := range roles {
		layout := defaultRoleLayoutJSON(r)
		// Preserve customized role templates across server restarts.
		db.Table("rbac_dashboard_templates").Exec(
			"INSERT INTO rbac_dashboard_templates (role_name, layout) VALUES (?, ?) ON CONFLICT (role_name) DO NOTHING",
			r, layout,
		)
	}

	// Seed default users if rbac_users table is empty
	var userCount int64
	db.Table("rbac_users").Count(&userCount)
	if userCount == 0 {
		// [WS-1/K-05] No hardcoded accounts. First admin comes from a one-time env var.
		initialPass := os.Getenv("OSI_INITIAL_ADMIN_PASSWORD")
		if len(initialPass) < 12 {
			fmt.Println("[AUTH] No users exist and OSI_INITIAL_ADMIN_PASSWORD (min 12 chars) is not set: no admin created. Login will be unavailable until it is provided.")
			return
		}
		hashedAdmin, err := bcrypt.GenerateFromPassword([]byte(initialPass), bcrypt.DefaultCost)
		if err != nil {
			fmt.Printf("[AUTH] Failed to hash initial admin password: %v\n", err)
			return
		}
		db.Table("rbac_users").Create(&RBACUser{
			Username:    "admin",
			Password:    string(hashedAdmin),
			RoleName:    "superadmin",
			DisplayName: "System Administrator",
		})
		fmt.Println("[AUTH] Initial admin created from OSI_INITIAL_ADMIN_PASSWORD. Unset the variable and change the password after first login.")
	}
}

func (h *Handler) GetRoles(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || role == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	type RoleSummary struct {
		RoleName              string `json:"role_name"`
		Description           string `json:"description"`
		DefaultLandingPanel   string `json:"default_landing_panel"`
		DefaultLandingPath    string `json:"default_landing_path"`
		SessionTimeoutMinutes int    `json:"session_timeout_minutes"`
		MaxConcurrentSessions int    `json:"max_concurrent_sessions"`
		EnforceMFA            bool   `json:"enforce_mfa"`
		UserCount             int64  `json:"user_count"`
	}

	roles := []RoleSummary{
		{RoleName: "superadmin", Description: "Akses penuh tanpa batasan untuk semua konfigurasi dan management data.", DefaultLandingPanel: "overview", DefaultLandingPath: "/dashboard/executive", SessionTimeoutMinutes: 15, MaxConcurrentSessions: 2, EnforceMFA: true},
		{RoleName: "admin", Description: "Manajemen user, monitoring insiden, approval, non-critical configs, dan audit.", DefaultLandingPanel: "overview", DefaultLandingPath: "/dashboard/admin", SessionTimeoutMinutes: 30, MaxConcurrentSessions: 3, EnforceMFA: false},
		{RoleName: "noc_engineering", Description: "Aktivitas teknis: monitoring live, health, RCA, fleet, dan live logs.", DefaultLandingPanel: "monitoring", DefaultLandingPath: "/dashboard/monitoring", SessionTimeoutMinutes: 60, MaxConcurrentSessions: 5, EnforceMFA: false},
		{RoleName: "operator", Description: "Monitoring live, membuat/mengupdate insiden, ticket, dan approval request.", DefaultLandingPanel: "overview", DefaultLandingPath: "/dashboard/operator", SessionTimeoutMinutes: 120, MaxConcurrentSessions: 10, EnforceMFA: false},
		{RoleName: "viewer", Description: "Hak akses baca-saja (read-only) untuk monitoring, report, dan analytics.", DefaultLandingPanel: "overview", DefaultLandingPath: "/dashboard/viewer", SessionTimeoutMinutes: 240, MaxConcurrentSessions: 99, EnforceMFA: false},
	}

	if h.db != nil {
		var sp []SessionPolicy
		if err := h.db.Table("rbac_session_policies").Find(&sp).Error; err == nil {
			spMap := make(map[string]SessionPolicy, len(sp))
			for _, p := range sp {
				spMap[strings.ToLower(strings.TrimSpace(p.RoleName))] = p
			}
			for i := range roles {
				if p, ok := spMap[roles[i].RoleName]; ok {
					roles[i].SessionTimeoutMinutes = p.SessionTimeoutMinutes
					roles[i].MaxConcurrentSessions = p.MaxConcurrentSessions
					roles[i].EnforceMFA = p.EnforceMFA
				}
			}
		}

		type roleCount struct {
			RoleName string `gorm:"column:role_name"`
			Total    int64  `gorm:"column:total"`
		}
		var counts []roleCount
		if err := h.db.Table("rbac_users").Select("LOWER(role_name) as role_name, COUNT(*) as total").Group("LOWER(role_name)").Scan(&counts).Error; err == nil {
			cntMap := make(map[string]int64, len(counts))
			for _, rc := range counts {
				cntMap[rc.RoleName] = rc.Total
			}
			for i := range roles {
				roles[i].UserCount = cntMap[roles[i].RoleName]
			}
		}
	}

	c.JSON(http.StatusOK, roles)
}

func (h *Handler) GetPolicies(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	allowed := currentUser != "" && isAdminRole(role)
	if !allowed && currentUser != "" && h.db != nil {
		allowed = middleware.CheckPermission(h.db, role, "user_management") || middleware.CheckPermission(h.db, role, "view_audit")
	}
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can view RBAC policies"})
		return
	}

	type PolicyRow struct {
		RoleID      int    `gorm:"column:role_id"`
		RoleName    string `gorm:"column:role_name"`
		Permissions string `gorm:"column:permissions"`
	}
	var rows []PolicyRow
	if h.db != nil {
		if err := h.db.Table("rbac_policies").Order("role_id ASC").Find(&rows).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	if len(rows) == 0 {
		defaults := []struct {
			Role string
			Perm map[string]bool
		}{
			{"superadmin", map[string]bool{"all": true, "access_config": true, "remote_access": true, "access_governance": true, "restart_containers": true}},
			{"admin", map[string]bool{"all": true, "access_config": true, "remote_access": true, "access_governance": true, "restart_containers": true}},
			{"noc_engineering", map[string]bool{"all": true, "access_config": true, "remote_access": true, "access_governance": true, "restart_containers": true}},
			{"operator", map[string]bool{"all": false, "access_config": false, "remote_access": true, "access_governance": false, "restart_containers": true}},
			{"viewer", map[string]bool{"all": false, "access_config": false, "remote_access": false, "access_governance": false, "restart_containers": false}},
		}
		for i, d := range defaults {
			permBytes, _ := json.Marshal(d.Perm)
			rows = append(rows, PolicyRow{
				RoleID:      i + 1,
				RoleName:    d.Role,
				Permissions: string(permBytes),
			})
		}
	}

	type PolicyResponse struct {
		RoleID      int                    `json:"role_id"`
		RoleName    string                 `json:"role_name"`
		Permissions map[string]interface{} `json:"permissions"`
	}
	policies := make([]PolicyResponse, 0, len(rows))
	for _, r := range rows {
		var perms map[string]interface{}
		_ = json.Unmarshal([]byte(r.Permissions), &perms)
		policies = append(policies, PolicyResponse{
			RoleID:      r.RoleID,
			RoleName:    r.RoleName,
			Permissions: perms,
		})
	}
	c.JSON(http.StatusOK, policies)
}

// MergePermissions merges incoming permission toggles onto an existing permissions JSON map
// so backend-only capability keys (e.g. monitoring, incident) are never accidentally wiped.
func MergePermissions(existingRaw []byte, updates map[string]interface{}) ([]byte, error) {
	merged := make(map[string]interface{})
	if len(existingRaw) > 0 {
		_ = json.Unmarshal(existingRaw, &merged)
	}
	for k, v := range updates {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if b, ok := v.(bool); ok {
			merged[key] = b
		}
	}
	return json.Marshal(merged)
}

func (h *Handler) SavePolicies(c *gin.Context) {
	currentUser, role, ok := requireAdminRole(c, "Only administrators can modify RBAC policies")
	if !ok {
		return
	}

	var req struct {
		RoleName    string                 `json:"role_name" binding:"required"`
		Permissions map[string]interface{} `json:"permissions" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body or missing required fields"})
		return
	}
	req.RoleName = strings.ToLower(strings.TrimSpace(req.RoleName))
	if !isValidRoleName(req.RoleName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid role_name"})
		return
	}

	// Server-side authorization check: Admin cannot change SuperAdmin or Admin policy
	if (req.RoleName == "superadmin" || req.RoleName == "admin") && role != "superadmin" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can modify SuperAdmin or Admin permissions"})
		return
	}

	var existingRaw []byte
	if h.db != nil {
		_ = h.db.Table("rbac_policies").Where("role_name = ?", req.RoleName).Select("permissions").Row().Scan(&existingRaw)
	}
	permBytes, err := MergePermissions(existingRaw, req.Permissions)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if h.db != nil {
		if err := h.db.Exec(
			`INSERT INTO rbac_policies (role_name, permissions) VALUES (?, ?::jsonb)
			 ON CONFLICT (role_name) DO UPDATE SET permissions = EXCLUDED.permissions`,
			req.RoleName, string(permBytes),
		).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	h.LogAudit(currentUser, "POLICY_CHANGED", req.RoleName, "Permissions policy updated", c.ClientIP())
	websocket.AddInternalLog("OK", "RBAC", fmt.Sprintf("RBAC policy for role %s updated by %s", req.RoleName, currentUser))
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Policy updated successfully"})
}
