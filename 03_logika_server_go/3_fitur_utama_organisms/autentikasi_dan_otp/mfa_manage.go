package auth

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strings"
	"time"
)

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
