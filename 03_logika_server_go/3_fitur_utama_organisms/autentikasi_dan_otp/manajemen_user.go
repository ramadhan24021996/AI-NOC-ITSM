package auth

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strings"
)

func validatePassword(password string) bool {
	if len(password) < 8 {
		return false
	}
	var hasUpper, hasLower, hasDigit, hasSymbol bool
	for _, char := range password {
		switch {
		case 'A' <= char && char <= 'Z':
			hasUpper = true
		case 'a' <= char && char <= 'z':
			hasLower = true
		case '0' <= char && char <= '9':
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	return hasUpper && hasLower && hasDigit && hasSymbol
}

func (h *Handler) GetUsers(c *gin.Context) {
	currentUser, currentRole := currentUserAndRole(c)
	if currentUser == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Authentication required"})
		return
	}

	users := make([]RBACUser, 0)
	if h.db != nil {
		q := h.db.Table("rbac_users").Order("user_id ASC")
		if !isAdminRole(currentRole) {
			q = q.Where("username = ?", currentUser)
		}
		if err := q.Find(&users).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	for i := range users {
		users[i].Password = ""
		users[i].MFAEnabled = userHasMFAEnabled(users[i])
		users[i].MFAChannel = effectiveMFAChannel(users[i])
		users[i].MFASecret = ""
		if users[i].Username != currentUser {
			users[i].APIToken = ""
		}
	}
	c.JSON(http.StatusOK, users)
}

func (h *Handler) SaveUser(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	if currentUser == "" || role == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Authentication required"})
		return
	}

	var req struct {
		OrigUsername      string  `json:"orig_username"`
		Username          string  `json:"username" binding:"required"`
		Password          string  `json:"password"`
		RoleName          string  `json:"role_name"`
		DisplayName       *string `json:"display_name"`
		Avatar            *string `json:"avatar"`
		DashboardSettings string  `json:"dashboard_settings"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body or missing username"})
		return
	}

	lookupUsername := strings.TrimSpace(req.OrigUsername)
	if lookupUsername == "" {
		lookupUsername = strings.TrimSpace(req.Username)
	}
	newUsername := strings.TrimSpace(req.Username)
	if newUsername == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username wajib diisi"})
		return
	}
	normReqRole := strings.ToLower(strings.TrimSpace(req.RoleName))
	if normReqRole != "" && !isValidRoleName(normReqRole) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Role akses tidak valid"})
		return
	}
	if req.Password != "" && !validatePassword(req.Password) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Password minimal 8 karakter, serta harus mengandung huruf besar, huruf kecil, angka, dan simbol",
		})
		return
	}
	if strings.TrimSpace(req.DashboardSettings) != "" && !json.Valid([]byte(req.DashboardSettings)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Format dashboard_settings harus berupa JSON valid"})
		return
	}

	if !isAdminRole(role) && currentUser != lookupUsername {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "You can only modify your own settings"})
		return
	}

	if h.db == nil {
		if req.OrigUsername == "" && !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can create new users"})
			return
		}
		if normReqRole == "superadmin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can designate SuperAdmin users"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "User saved"})
		return
	}

	// Find existing target user by lookupUsername
	var targetUser RBACUser
	err := h.db.Table("rbac_users").Where("username = ?", lookupUsername).First(&targetUser).Error

	dbSettings := req.DashboardSettings
	if dbSettings == "" {
		dbSettings = "{}"
	}

	if err == nil {
		// Update
		// Server-side authorization check: Admin cannot modify SuperAdmin user settings
		if strings.EqualFold(targetUser.RoleName, "superadmin") && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can modify SuperAdmin users"})
			return
		}

		updates := map[string]interface{}{}
		if newUsername != "" && newUsername != lookupUsername {
			var count int64
			h.db.Table("rbac_users").Where("username = ?", newUsername).Count(&count)
			if count > 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Username '" + newUsername + "' sudah digunakan oleh pengguna lain"})
				return
			}
			updates["username"] = newUsername
			h.LogAudit(currentUser, "USERNAME_CHANGED", lookupUsername, fmt.Sprintf("Username changed from '%s' to '%s'", lookupUsername, newUsername), c.ClientIP())
		}
		if req.Password != "" {
			hashed, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
			updates["password"] = string(hashed)
		}
		if normReqRole != "" && isAdminRole(role) {
			if normReqRole == "superadmin" && role != "superadmin" {
				c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can designate new SuperAdmin users"})
				return
			}
			updates["role_name"] = normReqRole
			if !strings.EqualFold(targetUser.RoleName, normReqRole) {
				h.LogAudit(currentUser, "ROLE_CHANGED", lookupUsername, fmt.Sprintf("Role changed from '%s' to '%s'", targetUser.RoleName, normReqRole), c.ClientIP())
			}
		}
		if req.DisplayName != nil {
			updates["display_name"] = strings.TrimSpace(*req.DisplayName)
		}
		if req.Avatar != nil {
			updates["avatar"] = strings.TrimSpace(*req.Avatar)
		}
		if req.DashboardSettings != "" {
			updates["dashboard_settings"] = dbSettings
		}

		if len(updates) > 0 {
			if err := h.db.Table("rbac_users").Where("username = ?", lookupUsername).Updates(updates).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			// Revoke active sessions if credentials, identity, or role changed.
			if req.Password != "" || (newUsername != "" && newUsername != lookupUsername) || (normReqRole != "" && !strings.EqualFold(normReqRole, targetUser.RoleName)) {
				h.revokeUserSessions(c.Request.Context(), lookupUsername)
				if newUsername != "" && newUsername != lookupUsername {
					h.revokeUserSessions(c.Request.Context(), newUsername)
				}
			}
		}
		h.LogAudit(currentUser, "CONFIGURATION_CHANGED", newUsername, "User settings updated", c.ClientIP())
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Pengguna berhasil diperbarui"})
	} else {
		// Create: Only admin/superadmin can create
		if !isAdminRole(role) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators can create new users"})
			return
		}
		if req.Password == "" || normReqRole == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password dan Role wajib diisi untuk pengguna baru"})
			return
		}
		if normReqRole == "superadmin" && role != "superadmin" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can create SuperAdmin users"})
			return
		}

		var count int64
		h.db.Table("rbac_users").Where("username = ?", newUsername).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username '" + newUsername + "' sudah digunakan"})
			return
		}

		displayNameVal := ""
		if req.DisplayName != nil {
			displayNameVal = strings.TrimSpace(*req.DisplayName)
		}
		avatarVal := ""
		if req.Avatar != nil {
			avatarVal = strings.TrimSpace(*req.Avatar)
		}

		hashed, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		newUser := map[string]interface{}{
			"username":           newUsername,
			"password":           string(hashed),
			"role_name":          normReqRole,
			"display_name":       displayNameVal,
			"avatar":             avatarVal,
			"dashboard_settings": dbSettings,
		}
		if err := h.db.Table("rbac_users").Create(&newUser).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		h.LogAudit(currentUser, "ROLE_CHANGED", newUsername, fmt.Sprintf("User created with role %s", req.RoleName), c.ClientIP())
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Pengguna baru berhasil dibuat"})
	}
}

func (h *Handler) DeleteUser(c *gin.Context) {
	currentUser, role, ok := requireAdminRole(c, "Only administrators can delete RBAC users")
	if !ok {
		return
	}

	username := strings.TrimSpace(c.Param("username"))
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username required"})
		return
	}
	if username == "admin" || username == "superadmin" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cannot delete default admin or superadmin user"})
		return
	}
	if username == currentUser {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cannot delete your own active user account"})
		return
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "User deleted successfully"})
		return
	}

	// Server-side authorization check: Admin cannot delete a SuperAdmin
	var targetUser RBACUser
	err := h.db.Table("rbac_users").Where("username = ?", username).First(&targetUser).Error
	if err == nil && targetUser.RoleName == "superadmin" && role != "superadmin" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can delete other SuperAdmin users"})
		return
	}

	if err := h.db.Table("rbac_users").Where("username = ?", username).Delete(nil).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	h.revokeUserSessions(c.Request.Context(), username)
	h.LogAudit(currentUser, "ROLE_CHANGED", username, "User deleted by admin", c.ClientIP())
	websocket.AddInternalLog("OK", "RBAC", fmt.Sprintf("RBAC user %s deleted by admin", username))
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "User deleted successfully"})
}
