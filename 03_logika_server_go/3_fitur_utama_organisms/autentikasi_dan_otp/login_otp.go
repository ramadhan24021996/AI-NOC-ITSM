package auth

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"net/http"
	"strings"
	"time"
)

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
