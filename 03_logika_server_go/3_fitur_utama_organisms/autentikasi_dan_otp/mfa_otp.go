package auth

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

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
