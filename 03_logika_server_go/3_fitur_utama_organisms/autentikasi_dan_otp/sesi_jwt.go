package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v5"
	"os"
	"strconv"
	"strings"
	"time"
)

type SessionPolicy struct {
	RoleName              string `gorm:"column:role_name;primaryKey" json:"role_name"`
	SessionTimeoutMinutes int    `gorm:"column:session_timeout_minutes" json:"session_timeout_minutes"`
	MaxConcurrentSessions int    `gorm:"column:max_concurrent_sessions" json:"max_concurrent_sessions"`
	EnforceMFA            bool   `gorm:"column:enforce_mfa" json:"enforce_mfa"`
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
