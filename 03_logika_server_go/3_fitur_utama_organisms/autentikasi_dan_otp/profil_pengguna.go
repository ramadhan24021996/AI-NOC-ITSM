package auth

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetDashboardSettings(c *gin.Context) {
	userVal, _ := c.Get("user")
	username, _ := userVal.(string)
	if username == "" {
		c.JSON(http.StatusOK, gin.H{"dashboard_settings": "{}"})
		return
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"dashboard_settings": "{}"})
		return
	}

	var dbSettings string
	err := h.db.Table("rbac_users").Where("username = ?", username).Select("dashboard_settings").Row().Scan(&dbSettings)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"dashboard_settings": "{}"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"dashboard_settings": dbSettings})
}

func (h *Handler) UpdateProfile(c *gin.Context) {
	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var req struct {
		DisplayName    *string `json:"display_name"`
		Username       string  `json:"username"`
		OldPassword    string  `json:"old_password"`
		NewPassword    string  `json:"new_password"`
		Avatar         *string `json:"avatar"`
		Email          *string `json:"email"`
		PhoneNumber    *string `json:"phone_number"`
		TelegramChatID *string `json:"telegram_chat_id"`
		APIToken       string  `json:"api_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Profil berhasil diperbarui"})
		return
	}

	var dbUser RBACUser
	if err := h.db.Table("rbac_users").Where("username = ?", currentUser).First(&dbUser).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "User not found"})
		return
	}

	updates := map[string]interface{}{}
	auditDetails := []string{}
	targetUsername := dbUser.Username
	rotateSession := false
	activeCh := effectiveMFAChannel(dbUser)
	mfaActive := userHasMFAEnabled(dbUser)

	verifyOldPassword := func() bool {
		return req.OldPassword != "" && strings.HasPrefix(dbUser.Password, "$2") && bcrypt.CompareHashAndPassword([]byte(dbUser.Password), []byte(req.OldPassword)) == nil
	}

	if req.DisplayName != nil {
		dn := strings.TrimSpace(*req.DisplayName)
		if dn != dbUser.DisplayName {
			updates["display_name"] = dn
			auditDetails = append(auditDetails, fmt.Sprintf("Display name changed from '%s' to '%s'", dbUser.DisplayName, dn))
		}
	}

	if req.Avatar != nil {
		av := strings.TrimSpace(*req.Avatar)
		if av != dbUser.Avatar {
			updates["avatar"] = av
			auditDetails = append(auditDetails, "Avatar updated")
		}
	}

	updateContactField := func(col, label, rawNew, curVal, mfaChannel string) bool {
		trimmed := strings.TrimSpace(rawNew)
		var normNew string
		if trimmed != "" {
			var vErr error
			normNew, vErr = ValidateChannelDestination(mfaChannel, trimmed)
			if vErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": vErr.Error()})
				return false
			}
		}
		if normNew == strings.TrimSpace(curVal) {
			return true
		}
		if mfaActive && activeCh == mfaChannel {
			if normNew == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Tidak dapat mengosongkan %s karena sedang aktif digunakan untuk OTP 2FA.", label)})
				return false
			}
			if !verifyOldPassword() {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Password lama wajib diisi untuk mengubah %s yang terhubung ke 2FA.", label)})
				return false
			}
		}
		updates[col] = normNew
		auditDetails = append(auditDetails, label+" updated")
		return true
	}

	if req.Email != nil && !updateContactField("email", "Email", *req.Email, dbUser.Email, MFAChannelEmail) {
		return
	}
	if req.PhoneNumber != nil && !updateContactField("phone_number", "Phone Number", *req.PhoneNumber, dbUser.PhoneNumber, MFAChannelPhone) {
		return
	}
	if req.TelegramChatID != nil && !updateContactField("telegram_chat_id", "Telegram Chat ID", *req.TelegramChatID, dbUser.TelegramChatID, MFAChannelTelegram) {
		return
	}

	if req.APIToken != "" && req.APIToken != dbUser.APIToken {
		if !verifyOldPassword() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password lama tidak valid untuk mengganti API Token"})
			return
		}
		if strings.HasPrefix(req.APIToken, "eyJ") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "API Token tidak boleh menggunakan format JWT sesi login"})
			return
		}
		updates["api_token"] = req.APIToken
		auditDetails = append(auditDetails, "API Token updated")
	}

	reqUsername := strings.TrimSpace(req.Username)
	if reqUsername != "" && reqUsername != dbUser.Username {
		if !verifyOldPassword() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password lama tidak valid"})
			return
		}
		var count int64
		h.db.Table("rbac_users").Where("username = ?", reqUsername).Count(&count)
		if count > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Username sudah digunakan oleh akun lain"})
			return
		}
		updates["username"] = reqUsername
		targetUsername = reqUsername
		rotateSession = true
		auditDetails = append(auditDetails, fmt.Sprintf("Username changed from '%s' to '%s'", dbUser.Username, reqUsername))
	}

	if req.NewPassword != "" {
		if req.OldPassword == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password lama wajib diisi untuk mengubah password"})
			return
		}
		if !verifyOldPassword() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password lama tidak valid"})
			return
		}
		if !validatePassword(req.NewPassword) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Password baru minimal 8 karakter, serta harus mengandung huruf besar, huruf kecil, angka, dan simbol",
			})
			return
		}
		hashed, _ := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
		updates["password"] = string(hashed)
		rotateSession = true
		auditDetails = append(auditDetails, "Password changed")
	}

	respBody := gin.H{
		"status":  "SUCCESS",
		"success": true,
		"message": "Profil berhasil diperbarui",
	}

	if len(updates) > 0 {
		if err := h.db.Table("rbac_users").Where("username = ?", currentUser).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		detailsStr := strings.Join(auditDetails, ", ")
		h.LogAudit(targetUsername, "PROFILE_CHANGE", targetUsername, detailsStr, c.ClientIP())

		if rotateSession {
			h.revokeUserSessions(c.Request.Context(), currentUser)
			if targetUsername != currentUser {
				h.revokeUserSessions(c.Request.Context(), targetUsername)
			}
			policy := h.getRoleSessionPolicy(dbUser.RoleName)
			if newToken, _, _, expiresInSec, err := h.issueSessionToken(c.Request.Context(), targetUsername, dbUser.RoleName, policy); err == nil {
				respBody["token"] = newToken
				respBody["expires_in"] = expiresInSec
				respBody["user_id"] = targetUsername
			}
		}
	}

	c.JSON(http.StatusOK, respBody)
}

func (h *Handler) GetDashboardLayoutOverrides(c *gin.Context) {
	if _, _, ok := requireAdminRole(c, "Only administrators can view dashboard overrides"); !ok {
		return
	}
	type Override struct {
		Username  string    `json:"username"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	overrides := make([]Override, 0)
	if h.db != nil {
		if err := h.db.Table("rbac_user_dashboard_overrides").Select("username, updated_at").Order("updated_at DESC, username ASC").Find(&overrides).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, overrides)
}
