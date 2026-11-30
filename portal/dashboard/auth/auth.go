package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v5"
	"go_incident_analysis/portal/dashboard/ldap"
	"go_incident_analysis/portal/dashboard/middleware"
	"go_incident_analysis/portal/dashboard/websocket"
	"gorm.io/gorm"
)

var ldapValidateFn = ldap.ValidateLDAP

type Handler struct {
	db            *gorm.DB
	rdb           *redis.Client
	mfaPending    sync.Map
	otpChallenges sync.Map
	rotatedTokens sync.Map
}

func EnsureAuthSchema(db *gorm.DB) {
	if db == nil {
		return
	}
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS mfa_secret TEXT DEFAULT ''")
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS email TEXT NOT NULL DEFAULT ''")
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS phone_number TEXT NOT NULL DEFAULT ''")
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS telegram_chat_id TEXT NOT NULL DEFAULT ''")
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS mfa_channel TEXT NOT NULL DEFAULT 'totp'")
	db.Exec("ALTER TABLE rbac_users ADD COLUMN IF NOT EXISTS mfa_enabled BOOLEAN NOT NULL DEFAULT FALSE")
	db.Exec("UPDATE rbac_users SET mfa_enabled = TRUE, mfa_channel = 'totp' WHERE COALESCE(mfa_secret, '') != '' AND mfa_enabled = FALSE")
}

func NewHandler(db *gorm.DB, rdb *redis.Client) *Handler {
	EnsureAuthSchema(db)
	SeedDefaultDashboardTemplates(db)
	return &Handler{db: db, rdb: rdb}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.POST("/api/auth/login", h.Login)
	r.POST("/api/auth/login/send-otp", h.SendLoginOTP)
	r.POST("/api/auth/refresh", h.Refresh)
	r.POST("/api/auth/logout", h.Logout)
	r.POST("/api/auth/logout_all", h.LogoutAllDevices)
	r.GET("/api/auth/verify", h.Verify)
	r.GET("/api/auth/mfa/status", h.GetMFAStatus)
	r.POST("/api/auth/mfa/setup", h.SetupMFA)
	r.POST("/api/auth/mfa/send-otp", h.SendMFAOTP)
	r.POST("/api/auth/mfa/enable", h.EnableMFA)
	r.POST("/api/auth/mfa/disable", h.DisableMFA)
	r.GET("/api/rbac/roles", h.GetRoles)
	r.GET("/api/rbac/policies", h.GetPolicies)
	r.POST("/api/rbac/policies", h.SavePolicies)
	r.GET("/api/rbac/users", h.GetUsers)
	r.POST("/api/rbac/users", h.SaveUser)
	r.DELETE("/api/rbac/users/:username", h.DeleteUser)
	r.GET("/api/auth/dashboard_settings", h.GetDashboardSettings)

	// Profile settings routes
	r.POST("/api/auth/profile", h.UpdateProfile)

	// Dashboard Layout routes
	r.GET("/api/dashboard/layout", h.GetDashboardLayout)
	r.POST("/api/dashboard/layout/save", h.SaveDashboardLayout)
	r.POST("/api/dashboard/layout/reset", h.ResetDashboardLayout)
	r.GET("/api/dashboard/layout/overrides", h.GetDashboardLayoutOverrides)

	// Session Policies routes
	r.GET("/api/rbac/session_policies", h.GetSessionPolicies)
	r.POST("/api/rbac/session_policies", h.SaveSessionPolicy)

	// Audit Logs routes
	r.GET("/api/rbac/audit_logs", h.GetAuditLogs)
	r.POST("/api/rbac/audit_logs", h.WriteAuditLog)
}

type RBACUser struct {
	UserID            int    `gorm:"column:user_id;primaryKey;autoIncrement" json:"user_id"`
	Username          string `gorm:"column:username;uniqueIndex;not null" json:"username"`
	Password          string `gorm:"column:password;not null" json:"-"`
	RoleName          string `gorm:"column:role_name;not null" json:"role_name"`
	DisplayName       string `gorm:"column:display_name" json:"display_name"`
	Avatar            string `gorm:"column:avatar" json:"avatar"`
	Email             string `gorm:"column:email" json:"email"`
	PhoneNumber       string `gorm:"column:phone_number" json:"phone_number"`
	TelegramChatID    string `gorm:"column:telegram_chat_id" json:"telegram_chat_id"`
	APIToken          string `gorm:"column:api_token" json:"api_token,omitempty"`
	MFASecret         string `gorm:"column:mfa_secret" json:"-"`
	MFAChannel        string `gorm:"column:mfa_channel" json:"mfa_channel"`
	MFAEnabled        bool   `gorm:"column:mfa_enabled" json:"mfa_enabled"`
	DashboardSettings string `gorm:"column:dashboard_settings;not null;default:'{}'" json:"dashboard_settings"`
}

func effectiveMFAChannel(u RBACUser) string {
	ch := strings.ToLower(strings.TrimSpace(u.MFAChannel))
	if ch != "" {
		if norm, err := NormalizeMFAChannel(ch); err == nil {
			return norm
		}
	}
	return MFAChannelTOTP
}

func userHasMFAEnabled(u RBACUser) bool {
	return u.MFAEnabled || strings.TrimSpace(u.MFASecret) != ""
}

func userMFADestination(u RBACUser, channel string) string {
	switch channel {
	case MFAChannelEmail:
		return strings.TrimSpace(u.Email)
	case MFAChannelPhone:
		return strings.TrimSpace(u.PhoneNumber)
	case MFAChannelTelegram:
		return strings.TrimSpace(u.TelegramChatID)
	default:
		return ""
	}
}

type SessionPolicy struct {
	RoleName              string `gorm:"column:role_name;primaryKey" json:"role_name"`
	SessionTimeoutMinutes int    `gorm:"column:session_timeout_minutes" json:"session_timeout_minutes"`
	MaxConcurrentSessions int    `gorm:"column:max_concurrent_sessions" json:"max_concurrent_sessions"`
	EnforceMFA            bool   `gorm:"column:enforce_mfa" json:"enforce_mfa"`
}

type AuditLogEntry struct {
	LogID     int       `gorm:"column:log_id;primaryKey;autoIncrement" json:"log_id"`
	Username  string    `gorm:"column:username" json:"username"`
	Action    string    `gorm:"column:action" json:"action"`
	Target    string    `gorm:"column:target" json:"target"`
	Details   string    `gorm:"column:details" json:"details"`
	IPAddress string    `gorm:"column:ip_address" json:"ip_address"`
	CreatedAt time.Time `gorm:"column:created_at" json:"created_at"`
}

func (h *Handler) LogAudit(username, action, target, details, ipAddress string) {
	if h.db == nil {
		return
	}
	logEntry := map[string]interface{}{
		"username":   username,
		"action":     action,
		"target":     target,
		"details":    details,
		"ip_address": ipAddress,
	}
	h.db.Table("rbac_audit_logs").Create(&logEntry)
}

func currentUserAndRole(c *gin.Context) (string, string) {
	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	return strings.TrimSpace(currentUser), strings.ToLower(strings.TrimSpace(role))
}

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

func defaultSessionPolicy(role string) SessionPolicy {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "superadmin":
		return SessionPolicy{RoleName: "superadmin", SessionTimeoutMinutes: 15, MaxConcurrentSessions: 2, EnforceMFA: true}
	case "admin":
		return SessionPolicy{RoleName: "admin", SessionTimeoutMinutes: 30, MaxConcurrentSessions: 3, EnforceMFA: false}
	case "noc_engineering":
		return SessionPolicy{RoleName: "noc_engineering", SessionTimeoutMinutes: 60, MaxConcurrentSessions: 5, EnforceMFA: false}
	case "operator":
		return SessionPolicy{RoleName: "operator", SessionTimeoutMinutes: 120, MaxConcurrentSessions: 10, EnforceMFA: false}
	case "viewer":
		return SessionPolicy{RoleName: "viewer", SessionTimeoutMinutes: 240, MaxConcurrentSessions: 99, EnforceMFA: false}
	default:
		return SessionPolicy{RoleName: role, SessionTimeoutMinutes: 30, MaxConcurrentSessions: 5, EnforceMFA: false}
	}
}

func (h *Handler) getRoleSessionPolicy(role string) SessionPolicy {
	def := defaultSessionPolicy(role)
	if h.db != nil {
		var sp SessionPolicy
		if err := h.db.Table("rbac_session_policies").Where("LOWER(role_name) = LOWER(?)", strings.TrimSpace(role)).First(&sp).Error; err == nil {
			def = sp
		}
	}
	if def.SessionTimeoutMinutes < 1 {
		def.SessionTimeoutMinutes = 30
	} else if def.SessionTimeoutMinutes > 1440 {
		def.SessionTimeoutMinutes = 1440
	}
	if def.MaxConcurrentSessions < 1 {
		def.MaxConcurrentSessions = 1
	} else if def.MaxConcurrentSessions > 100 {
		def.MaxConcurrentSessions = 100
	}
	return def
}

func enforceConcurrentSessionLimit(ctx context.Context, rdb *redis.Client, username, newJTI string, expUnix int64, maxConcurrent int, ttl time.Duration) {
	if rdb == nil || username == "" || newJTI == "" {
		return
	}
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	key := "active_sessions:user:" + username
	nowUnix := time.Now().Unix()

	_ = rdb.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(nowUnix, 10)).Err()

	if cnt, err := rdb.ZCard(ctx, key).Result(); err == nil && cnt >= int64(maxConcurrent) {
		evictCount := cnt - int64(maxConcurrent) + 1
		if evicted, popErr := rdb.ZPopMin(ctx, key, evictCount).Result(); popErr == nil {
			for _, z := range evicted {
				oldJTI, _ := z.Member.(string)
				if oldJTI == "" {
					continue
				}
				rem := time.Until(time.Unix(int64(z.Score), 0))
				if rem <= 0 {
					rem = ttl
				}
				_ = rdb.Set(ctx, "blacklist:jti:"+oldJTI, "superseded", rem).Err()
			}
		}
	}

	_ = rdb.ZAdd(ctx, key, &redis.Z{
		Score:  float64(expUnix),
		Member: newJTI,
	}).Err()
	_ = rdb.Expire(ctx, key, ttl+time.Hour).Err()
}

func (h *Handler) revokeUserSessions(ctx context.Context, username string) {
	if h.rdb == nil || strings.TrimSpace(username) == "" {
		return
	}
	username = strings.TrimSpace(username)
	revokedNs := strconv.FormatInt(time.Now().UnixNano(), 10)
	_ = h.rdb.Set(ctx, "revoked_before:user:"+username, revokedNs, 25*time.Hour).Err()
	_ = h.rdb.Del(ctx, "active_sessions:user:"+username).Err()
}

func tokenDigest(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (h *Handler) isTokenRotated(ctx context.Context, jti, rawToken string) bool {
	if jti != "" {
		if expVal, ok := h.rotatedTokens.Load("jti:" + jti); ok {
			if expAt, okT := expVal.(time.Time); okT && time.Now().Before(expAt) {
				return true
			}
			h.rotatedTokens.Delete("jti:" + jti)
		}
		if h.rdb != nil {
			if val, err := h.rdb.Get(ctx, "blacklist:jti:"+jti).Result(); err == nil && val != "" {
				return true
			}
		}
	}
	if rawToken != "" {
		digKey := "tok:" + tokenDigest(rawToken)
		if expVal, ok := h.rotatedTokens.Load(digKey); ok {
			if expAt, okT := expVal.(time.Time); okT && time.Now().Before(expAt) {
				return true
			}
			h.rotatedTokens.Delete(digKey)
		}
		if h.rdb != nil {
			if exists, err := h.rdb.Exists(ctx, "blacklist:token:"+rawToken).Result(); err == nil && exists > 0 {
				return true
			}
		}
	}
	return false
}

func (h *Handler) markTokenRotated(ctx context.Context, userID, jti, rawToken string, expUnix float64) {
	revokeTTL := 25 * time.Hour
	if rem := time.Until(time.Unix(int64(expUnix), 0)) + 25*time.Hour; rem > revokeTTL {
		revokeTTL = rem
	}
	expAt := time.Now().Add(revokeTTL)
	if jti != "" {
		h.rotatedTokens.Store("jti:"+jti, expAt)
		if h.rdb != nil {
			_ = h.rdb.Set(ctx, "blacklist:jti:"+jti, "rotated", revokeTTL).Err()
			if userID != "" {
				_ = h.rdb.ZRem(ctx, "active_sessions:user:"+userID, jti).Err()
			}
		}
	}
	if rawToken != "" {
		h.rotatedTokens.Store("tok:"+tokenDigest(rawToken), expAt)
		if h.rdb != nil {
			_ = h.rdb.Set(ctx, "blacklist:token:"+rawToken, "rotated", revokeTTL).Err()
		}
	}
}

func (h *Handler) issueSessionToken(ctx context.Context, username, role string, policy SessionPolicy) (string, string, int64, int, error) {
	return h.issueSessionTokenWithScope(ctx, username, role, policy, false)
}

func (h *Handler) issueSessionTokenWithScope(ctx context.Context, username, role string, policy SessionPolicy, mfaEnrollOnly bool) (string, string, int64, int, error) {
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		jwtSecret = os.Getenv("JWT_SECRET_KEY")
	}
	if jwtSecret == "" {
		return "", "", 0, 0, fmt.Errorf("JWT_SECRET not configured")
	}

	timeoutMin := policy.SessionTimeoutMinutes
	if mfaEnrollOnly && timeoutMin > 10 {
		timeoutMin = 10
	}
	if timeoutMin < 1 {
		timeoutMin = 1
	}

	now := time.Now()
	ttl := time.Duration(timeoutMin) * time.Minute
	expTime := now.Add(ttl)
	jti := fmt.Sprintf("%s-%d", username, now.UnixNano())
	claims := jwt.MapClaims{
		"jti":     jti,
		"user_id": username,
		"role":    role,
		"exp":     expTime.Unix(),
		"iat":     now.Unix(),
		"iat_ns":  strconv.FormatInt(now.UnixNano(), 10),
	}
	if mfaEnrollOnly {
		claims["mfa_enroll_only"] = true
	}
	tokenObj := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token, err := tokenObj.SignedString([]byte(jwtSecret))
	if err != nil {
		return "", "", 0, 0, err
	}

	enforceConcurrentSessionLimit(ctx, h.rdb, username, jti, expTime.Unix(), policy.MaxConcurrentSessions, ttl)
	return token, jti, expTime.Unix(), timeoutMin * 60, nil
}

func (h *Handler) authenticateUserCredentials(userID, password string) (RBACUser, string, bool) {
	var dbUser RBACUser
	if userID == "" || password == "" {
		return dbUser, "", false
	}
	if h.db != nil {
		_ = h.db.Table("rbac_users").Where("username = ?", userID).First(&dbUser).Error
	}
	if role, ok := ldapValidateFn(userID, password); ok {
		return dbUser, role, true
	}
	if h.db != nil && dbUser.Username != "" {
		// Enforce bcrypt hashes only; locked (!LOCKED-RESET-REQUIRED) or non-bcrypt passwords cannot log in.
		if strings.HasPrefix(dbUser.Password, "$2") && bcrypt.CompareHashAndPassword([]byte(dbUser.Password), []byte(password)) == nil {
			return dbUser, dbUser.RoleName, true
		}
	}
	return dbUser, "", false
}

func (h *Handler) Login(c *gin.Context) {
	var req struct {
		UserID   string `json:"user_id" binding:"required"`
		Password string `json:"password" binding:"required"`
		APIKey   string `json:"api_key"`
		MFACode  string `json:"mfa_code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Missing credentials"})
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)

	dbUser, role, ok := h.authenticateUserCredentials(req.UserID, req.Password)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	}

	policy := h.getRoleSessionPolicy(role)
	mfaStatus := "NOT_REQUIRED"
	mfaEnrollmentRequired := false
	activeChannel := effectiveMFAChannel(dbUser)

	if userHasMFAEnabled(dbUser) {
		mfaCode := strings.TrimSpace(req.MFACode)
		if activeChannel == MFAChannelTOTP {
			if mfaCode == "" {
				c.JSON(http.StatusForbidden, gin.H{
					"error":        "MFA code required",
					"message":      "Autentikasi 2FA (Authenticator TOTP) diwajibkan untuk akun ini.",
					"mfa_required": true,
					"mfa_channel":  MFAChannelTOTP,
					"mfa_status":   "REQUIRED_TOTP",
				})
				return
			}
			validMFA, step := VerifyTOTPCode(dbUser.MFASecret, mfaCode, time.Now())
			if !validMFA {
				h.LogAudit(req.UserID, "LOGIN_MFA_FAILED", req.UserID, "Invalid MFA TOTP code", c.ClientIP())
				c.JSON(http.StatusUnauthorized, gin.H{
					"error":        "Invalid MFA code",
					"message":      "Kode OTP / Authenticator tidak valid.",
					"mfa_required": true,
					"mfa_channel":  MFAChannelTOTP,
				})
				return
			}
			if h.rdb != nil {
				usedKey := fmt.Sprintf("mfa_used:%s:%d", req.UserID, step)
				fresh, setErr := h.rdb.SetNX(c.Request.Context(), usedKey, "1", 90*time.Second).Result()
				if setErr == nil && !fresh {
					c.JSON(http.StatusUnauthorized, gin.H{
						"error":        "MFA code already used",
						"message":      "Kode OTP sudah dipakai. Tunggu kode berikutnya.",
						"mfa_required": true,
						"mfa_channel":  MFAChannelTOTP,
					})
					return
				}
			}
			mfaStatus = "VERIFIED"
		} else {
			dest := userMFADestination(dbUser, activeChannel)
			masked := MaskDestination(activeChannel, dest)
			label := ChannelDisplayLabel(activeChannel)
			if dest == "" {
				c.JSON(http.StatusPreconditionFailed, gin.H{
					"error":        "MFA destination missing",
					"message":      fmt.Sprintf("Tujuan OTP 2FA (%s) belum terdaftar pada akun ini. Hubungi administrator.", label),
					"mfa_required": true,
					"mfa_channel":  activeChannel,
				})
				return
			}
			if mfaCode == "" {
				sentMasked, sendErr := h.issueAndSendOTP(c.Request.Context(), req.UserID, "login", activeChannel, dest)
				if errors.Is(sendErr, ErrOTPCooldown) {
					c.JSON(http.StatusForbidden, gin.H{
						"error":                  "MFA code required",
						"message":                fmt.Sprintf("Kode OTP sudah dikirim sebelumnya ke %s (%s). Masukkan kode atau tunggu 30 detik untuk kirim ulang.", label, sentMasked),
						"mfa_required":           true,
						"mfa_channel":            activeChannel,
						"mfa_destination_masked": sentMasked,
						"mfa_can_resend":         true,
						"mfa_status":             "REQUIRED_OTP",
					})
					return
				}
				if sendErr != nil {
					h.LogAudit(req.UserID, "LOGIN_MFA_SEND_FAILED", req.UserID, sendErr.Error(), c.ClientIP())
					c.JSON(http.StatusForbidden, gin.H{
						"error":                  "MFA OTP delivery failed",
						"message":                fmt.Sprintf("Gagal mengirim kode OTP ke %s (%s): %v", label, masked, sendErr),
						"mfa_required":           true,
						"mfa_channel":            activeChannel,
						"mfa_destination_masked": masked,
						"mfa_can_resend":         true,
						"mfa_delivery_failed":    true,
						"mfa_status":             "DELIVERY_FAILED",
					})
					return
				}
				h.LogAudit(req.UserID, "LOGIN_MFA_OTP_SENT", req.UserID, fmt.Sprintf("Login OTP sent via %s to %s", activeChannel, sentMasked), c.ClientIP())
				c.JSON(http.StatusForbidden, gin.H{
					"error":                  "MFA code required",
					"message":                fmt.Sprintf("Kode OTP 6-digit telah dikirim ke %s (%s). Berlaku 5 menit.", label, sentMasked),
					"mfa_required":           true,
					"mfa_channel":            activeChannel,
					"mfa_destination_masked": sentMasked,
					"mfa_can_resend":         true,
					"mfa_status":             "REQUIRED_OTP",
				})
				return
			}

			_, validOTP, errMsg := h.verifyAndConsumeOTP(c.Request.Context(), req.UserID, "login", activeChannel, mfaCode)
			if !validOTP {
				h.LogAudit(req.UserID, "LOGIN_MFA_FAILED", req.UserID, "Invalid login OTP ("+activeChannel+"): "+errMsg, c.ClientIP())
				c.JSON(http.StatusUnauthorized, gin.H{
					"error":                  "Invalid MFA code",
					"message":                errMsg,
					"mfa_required":           true,
					"mfa_channel":            activeChannel,
					"mfa_destination_masked": masked,
					"mfa_can_resend":         true,
				})
				return
			}
			mfaStatus = "VERIFIED"
		}
	} else if policy.EnforceMFA {
		mfaStatus = "ENROLLMENT_REQUIRED"
		mfaEnrollmentRequired = true
	}

	token, _, _, expiresInSec, err := h.issueSessionTokenWithScope(c.Request.Context(), req.UserID, role, policy, mfaEnrollmentRequired)
	if err != nil {
		fmt.Printf("[AUTH] SECURITY FATAL: %v. Refusing to sign token.\n", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Server security misconfiguration. Contact administrator."})
		return
	}

	if mfaEnrollmentRequired {
		h.LogAudit(req.UserID, "MFA_ENROLLMENT_TOKEN_ISSUED", req.UserID, "Issued scoped MFA enrollment-only session", c.ClientIP())
	} else {
		// Do NOT overwrite rbac_users.api_token on login so persistent agent API keys remain intact.
		h.LogAudit(req.UserID, "LOGIN", req.UserID, "User login successful", c.ClientIP())
	}

	c.JSON(http.StatusOK, gin.H{
		"token":                   token,
		"token_type":              "Bearer",
		"expires_in":              expiresInSec,
		"user_id":                 req.UserID,
		"role":                    role,
		"mfa_status":              mfaStatus,
		"mfa_channel":             activeChannel,
		"mfa_enrollment_required": mfaEnrollmentRequired,
	})
}

func (h *Handler) SendLoginOTP(c *gin.Context) {
	var req struct {
		UserID   string `json:"user_id" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Username dan password wajib diisi"})
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)

	dbUser, _, ok := h.authenticateUserCredentials(req.UserID, req.Password)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	}
	if !userHasMFAEnabled(dbUser) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Akun ini belum mengaktifkan 2FA"})
		return
	}

	activeChannel := effectiveMFAChannel(dbUser)
	if activeChannel == MFAChannelTOTP {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":       "TOTP mode active",
			"message":     "Akun ini menggunakan Authenticator App (TOTP) offline; buka aplikasi Authenticator Anda untuk melihat kode 6-digit.",
			"mfa_channel": MFAChannelTOTP,
		})
		return
	}

	dest := userMFADestination(dbUser, activeChannel)
	if dest == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":       "MFA destination missing",
			"message":     fmt.Sprintf("Tujuan OTP %s belum terdaftar pada akun ini.", ChannelDisplayLabel(activeChannel)),
			"mfa_channel": activeChannel,
		})
		return
	}

	masked, err := h.issueAndSendOTP(c.Request.Context(), req.UserID, "login", activeChannel, dest)
	if errors.Is(err, ErrOTPCooldown) {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":                  "Cooldown active",
			"message":                fmt.Sprintf("Tunggu 30 detik sebelum mengirim ulang OTP ke %s.", masked),
			"mfa_channel":            activeChannel,
			"mfa_destination_masked": masked,
		})
		return
	}
	if errors.Is(err, ErrOTPProviderNotConfigured) {
		c.JSON(http.StatusPreconditionFailed, gin.H{
			"error":       "OTP provider not configured",
			"message":     err.Error(),
			"channel":     activeChannel,
			"mfa_channel": activeChannel,
		})
		return
	}
	if err != nil {
		h.LogAudit(req.UserID, "LOGIN_MFA_SEND_FAILED", req.UserID, err.Error(), c.ClientIP())
		c.JSON(http.StatusFailedDependency, gin.H{
			"error":       "OTP delivery failed",
			"message":     err.Error(),
			"mfa_channel": activeChannel,
		})
		return
	}

	h.LogAudit(req.UserID, "LOGIN_MFA_OTP_SENT", req.UserID, fmt.Sprintf("Resent login OTP via %s to %s", activeChannel, masked), c.ClientIP())
	c.JSON(http.StatusOK, gin.H{
		"status":                 "SUCCESS",
		"success":                true,
		"mfa_channel":            activeChannel,
		"mfa_destination_masked": masked,
		"expires_in":             otpTTLSeconds,
		"message":                fmt.Sprintf("Kode OTP baru telah dikirim ke %s (%s).", ChannelDisplayLabel(activeChannel), masked),
	})
}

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

func (h *Handler) GetMFAStatus(c *gin.Context) {
	user, role := currentUserAndRole(c)
	if user == "" || role == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	policy := h.getRoleSessionPolicy(role)
	mfaEnabled := false
	mfaChannel := MFAChannelTOTP
	mfaDestMasked := ""
	email := ""
	phoneNumber := ""
	telegramChatID := ""
	if h.db != nil {
		var dbUser RBACUser
		if err := h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error; err == nil {
			mfaEnabled = userHasMFAEnabled(dbUser)
			mfaChannel = effectiveMFAChannel(dbUser)
			email = dbUser.Email
			phoneNumber = dbUser.PhoneNumber
			telegramChatID = dbUser.TelegramChatID
			if mfaEnabled && mfaChannel != MFAChannelTOTP {
				mfaDestMasked = MaskDestination(mfaChannel, userMFADestination(dbUser, mfaChannel))
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"mfa_enabled":            mfaEnabled,
		"mfa_channel":            mfaChannel,
		"mfa_destination_masked": mfaDestMasked,
		"email":                  email,
		"phone_number":           phoneNumber,
		"telegram_chat_id":       telegramChatID,
		"role_enforced":          policy.EnforceMFA,
		"available_channels":     GetAvailableMFAChannels(),
	})
}

func (h *Handler) SetupMFA(c *gin.Context) {
	user, _ := currentUserAndRole(c)
	if user == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	var req struct {
		Channel string `json:"channel"`
	}
	_ = c.ShouldBindJSON(&req)
	channel, err := NormalizeMFAChannel(req.Channel)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var dbUser RBACUser
	if h.db != nil {
		_ = h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error
	}

	resp := gin.H{
		"status":             "SUCCESS",
		"channel":            channel,
		"email":              dbUser.Email,
		"phone_number":       dbUser.PhoneNumber,
		"telegram_chat_id":   dbUser.TelegramChatID,
		"available_channels": GetAvailableMFAChannels(),
	}

	if channel == MFAChannelTOTP {
		secret, sErr := GenerateTOTPSecret()
		if sErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate MFA secret"})
			return
		}
		if h.rdb != nil {
			if rErr := h.rdb.Set(c.Request.Context(), "mfa_pending:"+user, secret, 10*time.Minute).Err(); rErr != nil {
				h.mfaPending.Store(user, secret)
			}
		} else {
			h.mfaPending.Store(user, secret)
		}
		resp["secret"] = secret
		resp["otpauth_url"] = BuildOTPAuthURI("NOC-IT-AI", user, secret)
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) SendMFAOTP(c *gin.Context) {
	user, _ := currentUserAndRole(c)
	if user == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	var req struct {
		Channel     string `json:"channel"`
		Destination string `json:"destination"`
		Purpose     string `json:"purpose"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Payload pengiriman OTP tidak valid"})
		return
	}

	purpose := strings.ToLower(strings.TrimSpace(req.Purpose))
	if purpose == "" {
		purpose = "enroll"
	}
	if purpose != "enroll" && purpose != "disable" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Purpose OTP harus 'enroll' atau 'disable'"})
		return
	}

	var dbUser RBACUser
	if h.db != nil {
		if err := h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "User not found"})
			return
		}
	}

	var channel, cleanDest string
	var chErr error
	if purpose == "disable" {
		channel = effectiveMFAChannel(dbUser)
		if channel == MFAChannelTOTP {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Akun menggunakan TOTP Authenticator; ambil kode 6-digit dari aplikasi Authenticator Anda."})
			return
		}
		cleanDest = userMFADestination(dbUser, channel)
		if cleanDest == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Tujuan OTP 2FA aktif tidak ditemukan pada akun"})
			return
		}
	} else {
		channel, chErr = NormalizeMFAChannel(req.Channel)
		if chErr != nil || channel == MFAChannelTOTP {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pilih metode pengiriman OTP: 'email', 'phone', atau 'telegram'"})
			return
		}
		rawDest := strings.TrimSpace(req.Destination)
		if rawDest == "" && h.db != nil {
			rawDest = userMFADestination(dbUser, channel)
		}
		cleanDest, chErr = ValidateChannelDestination(channel, rawDest)
		if chErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": chErr.Error()})
			return
		}
	}

	masked, err := h.issueAndSendOTP(c.Request.Context(), user, purpose, channel, cleanDest)
	if errors.Is(err, ErrOTPCooldown) {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":              "Cooldown active",
			"message":            fmt.Sprintf("Kode OTP sudah dikirim. Tunggu 30 detik sebelum mengirim ulang ke %s.", masked),
			"channel":            channel,
			"destination_masked": masked,
		})
		return
	}
	if errors.Is(err, ErrOTPProviderNotConfigured) {
		c.JSON(http.StatusPreconditionFailed, gin.H{
			"error":   "OTP provider not configured",
			"message": err.Error(),
			"channel": channel,
		})
		return
	}
	if err != nil {
		h.LogAudit(user, "MFA_OTP_SEND_FAILED", user, fmt.Sprintf("Failed sending %s OTP via %s: %v", purpose, channel, err), c.ClientIP())
		c.JSON(http.StatusFailedDependency, gin.H{
			"error":   "OTP delivery failed",
			"message": err.Error(),
			"channel": channel,
		})
		return
	}

	h.LogAudit(user, "MFA_OTP_SENT", user, fmt.Sprintf("Sent %s OTP via %s to %s", purpose, channel, masked), c.ClientIP())
	c.JSON(http.StatusOK, gin.H{
		"status":             "SUCCESS",
		"success":            true,
		"channel":            channel,
		"destination_masked": masked,
		"expires_in":         otpTTLSeconds,
		"message":            fmt.Sprintf("Kode OTP 6-digit telah dikirim ke %s (%s). Berlaku 5 menit.", ChannelDisplayLabel(channel), masked),
	})
}

func (h *Handler) EnableMFA(c *gin.Context) {
	user, role := currentUserAndRole(c)
	if user == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	var req struct {
		Channel     string `json:"channel"`
		Destination string `json:"destination"`
		Code        string `json:"code" binding:"required"`
		Password    string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Password and 6-digit MFA code are required"})
		return
	}
	channel, chErr := NormalizeMFAChannel(req.Channel)
	if chErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": chErr.Error()})
		return
	}

	if h.db != nil {
		var dbUser RBACUser
		if err := h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "User not found in local directory"})
			return
		}
		if !strings.HasPrefix(dbUser.Password, "$2") || bcrypt.CompareHashAndPassword([]byte(dbUser.Password), []byte(req.Password)) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password lama tidak valid"})
			return
		}
		if role == "" {
			role = dbUser.RoleName
		}
	}

	updates := map[string]interface{}{
		"mfa_enabled": true,
		"mfa_channel": channel,
	}
	var verifiedDest string

	if channel == MFAChannelTOTP {
		var pendingSecret string
		if h.rdb != nil {
			if val, err := h.rdb.Get(c.Request.Context(), "mfa_pending:"+user).Result(); err == nil {
				pendingSecret = val
			}
		}
		if pendingSecret == "" {
			if val, ok := h.mfaPending.Load(user); ok {
				pendingSecret, _ = val.(string)
			}
		}
		if pendingSecret == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Tidak ada setup MFA tertunda. Klik Setup 2FA terlebih dahulu."})
			return
		}

		valid, _ := VerifyTOTPCode(pendingSecret, req.Code, time.Now())
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Kode TOTP tidak valid atau kedaluwarsa"})
			return
		}
		updates["mfa_secret"] = pendingSecret
	} else {
		dest, okOTP, errMsg := h.verifyAndConsumeOTP(c.Request.Context(), user, "enroll", channel, req.Code)
		if !okOTP {
			c.JSON(http.StatusBadRequest, gin.H{"error": errMsg})
			return
		}
		if strings.TrimSpace(req.Destination) != "" {
			normReqDest, dErr := ValidateChannelDestination(channel, req.Destination)
			if dErr != nil || normReqDest != dest {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Tujuan Email/No. HP berubah setelah OTP dikirim. Silakan kirim ulang kode OTP baru."})
				return
			}
		}
		verifiedDest = dest
		updates["mfa_secret"] = ""
		switch channel {
		case MFAChannelEmail:
			updates["email"] = dest
		case MFAChannelPhone:
			updates["phone_number"] = dest
		case MFAChannelTelegram:
			updates["telegram_chat_id"] = dest
		}
	}

	if h.db != nil {
		if err := h.db.Table("rbac_users").Where("username = ?", user).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	if channel == MFAChannelTOTP {
		if h.rdb != nil {
			_ = h.rdb.Del(c.Request.Context(), "mfa_pending:"+user).Err()
		}
		h.mfaPending.Delete(user)
	}
	h.revokeUserSessions(c.Request.Context(), user)
	auditMsg := fmt.Sprintf("Two-Factor Authentication (%s) activated", strings.ToUpper(channel))
	if verifiedDest != "" {
		auditMsg += " for " + MaskDestination(channel, verifiedDest)
	}
	h.LogAudit(user, "MFA_ENABLED", user, auditMsg, c.ClientIP())

	resp := gin.H{
		"status":                 "SUCCESS",
		"success":                true,
		"mfa_enabled":            true,
		"mfa_channel":            channel,
		"mfa_destination_masked": MaskDestination(channel, verifiedDest),
		"message":                fmt.Sprintf("2FA (%s) berhasil diaktifkan.", ChannelDisplayLabel(channel)),
	}
	if role != "" {
		policy := h.getRoleSessionPolicy(role)
		if fullTok, _, _, expSec, tokErr := h.issueSessionToken(c.Request.Context(), user, role, policy); tokErr == nil {
			resp["token"] = fullTok
			resp["expires_in"] = expSec
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) DisableMFA(c *gin.Context) {
	user, role := currentUserAndRole(c)
	if user == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	var req struct {
		Password string `json:"password" binding:"required"`
		Code     string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Password wajib diisi untuk menonaktifkan 2FA"})
		return
	}

	policy := h.getRoleSessionPolicy(role)
	if policy.EnforceMFA {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Role Anda mewajibkan MFA aktif sesuai Session Policy"})
		return
	}

	if h.db != nil {
		var dbUser RBACUser
		if err := h.db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "User not found"})
			return
		}
		if !strings.HasPrefix(dbUser.Password, "$2") || bcrypt.CompareHashAndPassword([]byte(dbUser.Password), []byte(req.Password)) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Password tidak valid"})
			return
		}
		activeCh := effectiveMFAChannel(dbUser)
		if userHasMFAEnabled(dbUser) {
			if activeCh == MFAChannelTOTP || strings.TrimSpace(dbUser.MFASecret) != "" {
				if valid, _ := VerifyTOTPCode(dbUser.MFASecret, req.Code, time.Now()); !valid {
					c.JSON(http.StatusBadRequest, gin.H{"error": "Kode TOTP saat ini wajib valid untuk menonaktifkan 2FA"})
					return
				}
			} else {
				if _, okOTP, errMsg := h.verifyAndConsumeOTP(c.Request.Context(), user, "disable", activeCh, req.Code); !okOTP {
					c.JSON(http.StatusBadRequest, gin.H{"error": errMsg})
					return
				}
			}
		}
		if err := h.db.Table("rbac_users").Where("username = ?", user).Updates(map[string]interface{}{
			"mfa_secret":  "",
			"mfa_enabled": false,
			"mfa_channel": MFAChannelTOTP,
		}).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	h.LogAudit(user, "MFA_DISABLED", user, "Two-Factor Authentication disabled", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "message": "2FA berhasil dinonaktifkan."})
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

func (h *Handler) GetAuditLogs(c *gin.Context) {
	currentUser, role := currentUserAndRole(c)
	allowed := currentUser != "" && isAdminRole(role)
	if !allowed && currentUser != "" && h.db != nil {
		allowed = middleware.CheckPermission(h.db, role, "view_audit")
	}
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Only administrators or auditors can view RBAC audit logs"})
		return
	}

	logs := make([]AuditLogEntry, 0)
	if h.db != nil {
		if err := h.db.Table("rbac_audit_logs").Order("created_at DESC, log_id DESC").Limit(100).Find(&logs).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, logs)
}

func (h *Handler) WriteAuditLog(c *gin.Context) {
	currentUser, _, ok := requireAdminRole(c, "Only administrators can write audit logs")
	if !ok {
		return
	}

	var req struct {
		Action  string `json:"action"`
		Target  string `json:"target"`
		Details string `json:"details"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request"})
		return
	}
	req.Action = strings.TrimSpace(req.Action)
	req.Target = strings.TrimSpace(req.Target)
	if req.Action == "" || req.Target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "action and target are required"})
		return
	}

	h.LogAudit(currentUser, req.Action, req.Target, req.Details, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true})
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

func (h *Handler) LogoutAllDevices(c *gin.Context) {
	h.logoutWithScope(c, true)
}

func (h *Handler) Logout(c *gin.Context) {
	var body struct {
		AllDevices bool `json:"all_devices"`
	}
	_ = c.ShouldBindJSON(&body)
	h.logoutWithScope(c, body.AllDevices)
}

func (h *Handler) logoutWithScope(c *gin.Context, allDevices bool) {
	authHeader := c.GetHeader("Authorization")
	tokenString := strings.TrimPrefix(authHeader, "Bearer ")
	tokenString = strings.TrimSpace(tokenString)

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	currentUser = strings.TrimSpace(currentUser)

	// Blacklist this session token & JTI without clearing rbac_users.api_token,
	// so persistent NOC agent API keys remain active across user logouts.
	if tokenString != "" && tokenString != authHeader {
		ttl := 25 * time.Hour
		var jti string
		var expFloat float64
		token, _, err := new(jwt.Parser).ParseUnverified(tokenString, jwt.MapClaims{})
		if err == nil {
			if claims, ok := token.Claims.(jwt.MapClaims); ok {
				if ef, ok := claims["exp"].(float64); ok {
					expFloat = ef
					remaining := time.Until(time.Unix(int64(ef), 0)) + 25*time.Hour
					if remaining > ttl {
						ttl = remaining
					}
				}
				jti, _ = claims["jti"].(string)
				if jti != "" && h.rdb != nil {
					_ = h.rdb.Set(c.Request.Context(), "blacklist:jti:"+jti, "revoked", ttl).Err()
					if currentUser != "" {
						_ = h.rdb.ZRem(c.Request.Context(), "active_sessions:user:"+currentUser, jti).Err()
					}
				}
			}
		}
		h.markTokenRotated(c.Request.Context(), currentUser, jti, tokenString, expFloat)
		if h.rdb != nil {
			_ = h.rdb.Set(c.Request.Context(), "blacklist:token:"+tokenString, "revoked", ttl).Err()
		}
	}

	if currentUser != "" {
		if allDevices {
			h.revokeUserSessions(c.Request.Context(), currentUser)
			h.LogAudit(currentUser, "LOGOUT_ALL_DEVICES", currentUser, "All active device sessions revoked", c.ClientIP())
		} else {
			h.LogAudit(currentUser, "LOGOUT", currentUser, "User logged out successfully", c.ClientIP())
		}
	}

	msg := "Logged out successfully"
	if allDevices {
		msg = "Semua sesi device telah dihentikan"
	}
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "success": true, "all_devices": allDevices, "message": msg})
}
