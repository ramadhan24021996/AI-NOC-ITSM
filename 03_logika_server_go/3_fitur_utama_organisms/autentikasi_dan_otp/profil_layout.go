package auth

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
)

func (h *Handler) GetDashboardLayout(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || role == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	queryUser := strings.TrimSpace(c.Query("username"))
	queryRole := strings.ToLower(strings.TrimSpace(c.Query("role_name")))

	if queryUser != "" && queryUser != currentUser {
		if !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can inspect another user's dashboard layout"})
			return
		}
		if role == "admin" && h.db != nil {
			var targetUser RBACUser
			if err := h.db.Table("rbac_users").Where("username = ?", queryUser).First(&targetUser).Error; err == nil {
				if strings.EqualFold(targetUser.RoleName, "superadmin") {
					c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can inspect SuperAdmin user layouts"})
					return
				}
			}
		}
	}
	if queryRole != "" && queryRole != role && !isAdminRole(role) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can inspect other role layout templates"})
		return
	}

	var layout string
	targetRoleForFallback := role
	if queryRole != "" {
		targetRoleForFallback = queryRole
	}

	if h.db != nil {
		if queryUser != "" {
			h.db.Table("rbac_user_dashboard_overrides").Where("username = ?", queryUser).Select("layout").Row().Scan(&layout)
		} else if queryRole != "" {
			h.db.Table("rbac_dashboard_templates").Where("role_name = ?", queryRole).Select("layout").Row().Scan(&layout)
		} else {
			h.db.Table("rbac_user_dashboard_overrides").Where("username = ?", currentUser).Select("layout").Row().Scan(&layout)
			if layout == "" && role != "" {
				h.db.Table("rbac_dashboard_templates").Where("role_name = ?", role).Select("layout").Row().Scan(&layout)
			}
		}
	}

	if layout == "" {
		layout = defaultRoleLayoutJSON(targetRoleForFallback)
	}

	c.JSON(http.StatusOK, gin.H{"layout": layout})
}

func (h *Handler) SaveDashboardLayout(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || role == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Authentication required"})
		return
	}

	var req struct {
		TargetType string `json:"target_type"` // "user" or "role"
		TargetName string `json:"target_name"` // username or role_name
		Layout     string `json:"layout"`      // JSON string
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	req.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))
	req.TargetName = strings.TrimSpace(req.TargetName)

	switch req.TargetType {
	case "role":
		req.TargetName = strings.ToLower(req.TargetName)
		if !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can modify role layouts"})
			return
		}
		if !isValidRoleName(req.TargetName) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid role target_name"})
			return
		}
		if req.TargetName == "superadmin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can modify SuperAdmin layouts"})
			return
		}
	case "user":
		if req.TargetName == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Target username required"})
			return
		}
		if req.TargetName != currentUser && !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "You can only modify your own layout"})
			return
		}
		if req.TargetName != currentUser && role == "admin" && h.db != nil {
			var targetUser RBACUser
			if err := h.db.Table("rbac_users").Where("username = ?", req.TargetName).First(&targetUser).Error; err == nil {
				if strings.EqualFold(targetUser.RoleName, "superadmin") {
					c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can modify SuperAdmin user layouts"})
					return
				}
			}
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid target type"})
		return
	}

	if !json.Valid([]byte(req.Layout)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Layout must be valid JSON"})
		return
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Layout berhasil disimpan"})
		return
	}

	switch req.TargetType {
	case "user":
		err := h.db.Exec(
			"INSERT INTO rbac_user_dashboard_overrides (username, layout, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP) ON CONFLICT (username) DO UPDATE SET layout = EXCLUDED.layout, updated_at = CURRENT_TIMESTAMP",
			req.TargetName, req.Layout,
		).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		h.LogAudit(currentUser, "DASHBOARD_CHANGED", req.TargetName, "User dashboard override layout updated", c.ClientIP())
	case "role":
		err := h.db.Exec(
			"INSERT INTO rbac_dashboard_templates (role_name, layout, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP) ON CONFLICT (role_name) DO UPDATE SET layout = EXCLUDED.layout, updated_at = CURRENT_TIMESTAMP",
			req.TargetName, req.Layout,
		).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		h.LogAudit(currentUser, "DASHBOARD_CHANGED", req.TargetName, "Role dashboard template layout updated", c.ClientIP())
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Layout berhasil disimpan"})
}

func (h *Handler) ResetDashboardLayout(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || role == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Authentication required"})
		return
	}

	var req struct {
		TargetType string `json:"target_type"`
		TargetName string `json:"target_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	req.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))
	req.TargetName = strings.TrimSpace(req.TargetName)

	switch req.TargetType {
	case "role":
		req.TargetName = strings.ToLower(req.TargetName)
		if !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can reset role layouts"})
			return
		}
		if !isValidRoleName(req.TargetName) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid role target_name"})
			return
		}
		if req.TargetName == "superadmin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can reset SuperAdmin layouts"})
			return
		}
	case "user":
		if req.TargetName == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Target username required"})
			return
		}
		if req.TargetName != currentUser && !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "You can only reset your own layout"})
			return
		}
		if req.TargetName != currentUser && role == "admin" && h.db != nil {
			var targetUser RBACUser
			if err := h.db.Table("rbac_users").Where("username = ?", req.TargetName).First(&targetUser).Error; err == nil {
				if strings.EqualFold(targetUser.RoleName, "superadmin") {
					c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can reset SuperAdmin user layouts"})
					return
				}
			}
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid target type"})
		return
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Layout berhasil direset"})
		return
	}

	switch req.TargetType {
	case "user":
		h.db.Table("rbac_user_dashboard_overrides").Where("username = ?", req.TargetName).Delete(nil)
		h.LogAudit(currentUser, "DASHBOARD_CHANGED", req.TargetName, "User dashboard override layout reset", c.ClientIP())
	case "role":
		defaultLayout := defaultRoleLayoutJSON(req.TargetName)
		if err := h.db.Exec(
			"INSERT INTO rbac_dashboard_templates (role_name, layout, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP) ON CONFLICT (role_name) DO UPDATE SET layout = EXCLUDED.layout, updated_at = CURRENT_TIMESTAMP",
			req.TargetName, defaultLayout,
		).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		h.LogAudit(currentUser, "DASHBOARD_CHANGED", req.TargetName, "Role dashboard template layout reset to system default", c.ClientIP())
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Layout berhasil direset"})
}
