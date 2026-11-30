package auth

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/ldap"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"sync"
	"time"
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
