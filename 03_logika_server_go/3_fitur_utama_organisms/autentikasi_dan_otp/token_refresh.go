package auth

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) Refresh(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	tokenString := ""
	if strings.HasPrefix(authHeader, "Bearer ") {
		tokenString = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if tokenString == "" {
		tokenString = strings.TrimSpace(c.GetHeader("X-CSRF-Token"))
	}
	if tokenString == "" {
		var body struct {
			Token string `json:"token"`
		}
		if err := c.ShouldBindJSON(&body); err == nil {
			tokenString = strings.TrimSpace(body.Token)
		}
	}
	if tokenString == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Missing session token"})
		return
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = os.Getenv("JWT_SECRET_KEY")
	}
	if jwtSecret == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Server security misconfiguration"})
		return
	}

	if h.rdb != nil {
		if isBlacklisted, err := h.rdb.Exists(c.Request.Context(), "blacklist:token:"+tokenString).Result(); err == nil && isBlacklisted > 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Token has been revoked"})
			return
		}
	}

	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(jwtSecret), nil
	}, jwt.WithoutClaimsValidation())
	if err != nil || token == nil || !token.Valid {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Invalid token signature"})
		return
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Invalid token claims"})
		return
	}

	expFloat, expOK := claims["exp"].(float64)
	if !expOK || time.Since(time.Unix(int64(expFloat), 0)) > 24*time.Hour {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Session expired beyond renewal window"})
		return
	}

	oldJTI, _ := claims["jti"].(string)
	if h.isTokenRotated(c.Request.Context(), oldJTI, tokenString) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Token has been revoked or already rotated"})
		return
	}

	userID, _ := claims["user_id"].(string)
	role, _ := claims["role"].(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Missing user identity"})
		return
	}

	if h.rdb != nil {
		if rbStr, err := h.rdb.Get(c.Request.Context(), "revoked_before:user:"+userID).Result(); err == nil && rbStr != "" {
			if revokedBeforeNs, parseErr := strconv.ParseInt(strings.TrimSpace(rbStr), 10, 64); parseErr == nil {
				if middleware.IsTokenRevokedByTimestamp(claims, revokedBeforeNs) {
					c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Session has been revoked"})
					return
				}
			}
		}
	}

	mfaEnrollOnly, _ := claims["mfa_enroll_only"].(bool)
	if h.db != nil {
		var dbUser RBACUser
		if err := h.db.Table("rbac_users").Where("username = ?", userID).First(&dbUser).Error; err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "User not found"})
			return
		}
		if strings.TrimSpace(dbUser.RoleName) != "" {
			role = strings.ToLower(strings.TrimSpace(dbUser.RoleName))
		}
		if pol := h.getRoleSessionPolicy(role); pol.EnforceMFA && strings.TrimSpace(dbUser.MFASecret) == "" {
			mfaEnrollOnly = true
		}
	}

	policy := h.getRoleSessionPolicy(role)
	newToken, _, expUnix, expiresInSec, err := h.issueSessionTokenWithScope(c.Request.Context(), userID, role, policy, mfaEnrollOnly)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to issue refreshed token"})
		return
	}
	h.markTokenRotated(c.Request.Context(), userID, oldJTI, tokenString, expFloat)

	resp := gin.H{
		"token":      newToken,
		"token_type": "Bearer",
		"expires_in": expiresInSec,
		"expires_at": expUnix,
		"user_id":    userID,
		"role":       role,
	}
	if mfaEnrollOnly {
		resp["mfa_enrollment_required"] = true
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) Verify(c *gin.Context) {
	user, role := currentUserAndRole(c)
	if user == "" || role == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"valid": false, "error": "Unauthorized"})
		return
	}

	var expiresAt int64
	if expVal, exists := c.Get("token_exp"); exists {
		if expInt, ok := expVal.(int64); ok && expInt > 0 {
			expiresAt = expInt
		}
	}
	policy := h.getRoleSessionPolicy(role)
	if expiresAt == 0 {
		expiresAt = time.Now().Add(time.Duration(policy.SessionTimeoutMinutes) * time.Minute).Unix()
	}

	displayName := ""
	avatar := ""
	email := ""
	phoneNumber := ""
	telegramChatID := ""
	mfaEnabled := false
	mfaChannel := MFAChannelTOTP
	mfaDestMasked := ""
	permsMap := map[string]bool{}
	if isAdminRole(role) {
		permsMap["all"] = true
	}
	if h.db != nil {
		var dbUser RBACUser
		if err := h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error; err == nil {
			displayName = dbUser.DisplayName
			avatar = dbUser.Avatar
			email = dbUser.Email
			phoneNumber = dbUser.PhoneNumber
			telegramChatID = dbUser.TelegramChatID
			mfaEnabled = userHasMFAEnabled(dbUser)
			mfaChannel = effectiveMFAChannel(dbUser)
			if mfaEnabled && mfaChannel != MFAChannelTOTP {
				mfaDestMasked = MaskDestination(mfaChannel, userMFADestination(dbUser, mfaChannel))
			}
		}
		var rawPerms []byte
		if err := h.db.Table("rbac_policies").Where("role_name = ?", strings.ToLower(strings.TrimSpace(role))).Select("permissions").Row().Scan(&rawPerms); err == nil && len(rawPerms) > 0 {
			var decoded map[string]interface{}
			if json.Unmarshal(rawPerms, &decoded) == nil {
				for k, rawVal := range decoded {
					if bVal, ok := rawVal.(bool); ok && bVal {
						permsMap[k] = true
					}
				}
			}
		}
	}

	mfaEnrollOnly := false
	if v, ok := c.Get("mfa_enroll_only"); ok {
		mfaEnrollOnly, _ = v.(bool)
	}

	c.JSON(http.StatusOK, gin.H{
		"valid":                   true,
		"user_id":                 user,
		"role":                    role,
		"expires_at":              expiresAt,
		"display_name":            displayName,
		"avatar":                  avatar,
		"email":                   email,
		"phone_number":            phoneNumber,
		"telegram_chat_id":        telegramChatID,
		"mfa_enabled":             mfaEnabled,
		"mfa_channel":             mfaChannel,
		"mfa_destination_masked":  mfaDestMasked,
		"mfa_enforced":            policy.EnforceMFA,
		"mfa_enrollment_required": mfaEnrollOnly,
		"available_channels":      GetAvailableMFAChannels(),
		"session_timeout_minutes": policy.SessionTimeoutMinutes,
		"permissions":             permsMap,
	})
}

func (h *Handler) GetSessionPolicies(c *gin.Context) {
	if _, _, ok := requireAdminRole(c, "Only administrators can view session policies"); !ok {
		return
	}
	policies := make([]SessionPolicy, 0)
	if h.db != nil {
		if err := h.db.Table("rbac_session_policies").Order("CASE role_name WHEN 'superadmin' THEN 1 WHEN 'admin' THEN 2 WHEN 'noc_engineering' THEN 3 WHEN 'operator' THEN 4 WHEN 'viewer' THEN 5 ELSE 6 END, role_name ASC").Find(&policies).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, policies)
}

func (h *Handler) SaveSessionPolicy(c *gin.Context) {
	currentUser, role, ok := requireAdminRole(c, "Only administrators can modify session policies")
	if !ok {
		return
	}

	var req SessionPolicy
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	req.RoleName = strings.ToLower(strings.TrimSpace(req.RoleName))
	if !isValidRoleName(req.RoleName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid role_name"})
		return
	}
	if req.SessionTimeoutMinutes < 1 || req.SessionTimeoutMinutes > 1440 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Session timeout must be between 1 and 1440 minutes"})
		return
	}
	if req.MaxConcurrentSessions < 1 || req.MaxConcurrentSessions > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Max concurrent sessions must be between 1 and 100"})
		return
	}
	if req.RoleName == "superadmin" && role != "superadmin" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only SuperAdmin can modify SuperAdmin session policies"})
		return
	}

	if h.db != nil {
		err := h.db.Exec(
			"INSERT INTO rbac_session_policies (role_name, session_timeout_minutes, max_concurrent_sessions, enforce_mfa) VALUES (?, ?, ?, ?) ON CONFLICT (role_name) DO UPDATE SET session_timeout_minutes = EXCLUDED.session_timeout_minutes, max_concurrent_sessions = EXCLUDED.max_concurrent_sessions, enforce_mfa = EXCLUDED.enforce_mfa",
			req.RoleName, req.SessionTimeoutMinutes, req.MaxConcurrentSessions, req.EnforceMFA,
		).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}

	h.LogAudit(currentUser, "POLICY_CHANGED", req.RoleName, fmt.Sprintf("Session policy updated: Timeout=%d, MaxSessions=%d, MFA=%t", req.SessionTimeoutMinutes, req.MaxConcurrentSessions, req.EnforceMFA), c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "Session policy saved"})
}
