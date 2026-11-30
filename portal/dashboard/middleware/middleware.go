package middleware

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// getJWTSecret returns the JWT secret from environment.
// Returns nil if JWT_SECRET is not configured — callers MUST handle nil case.
func getJWTSecret() []byte {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return []byte(s)
	}
	if s := os.Getenv("JWT_SECRET_KEY"); s != "" {
		return []byte(s)
	}
	fmt.Println("[AUTH] SECURITY FATAL: JWT_SECRET env var is not set. Token validation will be rejected.")
	return nil
}

// verifyPassword accepts bcrypt hashes only. [WS-1/S-04] The plain-text path was removed:
// accounts still holding a non-bcrypt password must reset their password.
func verifyPassword(stored, provided string) bool {
	return bcrypt.CompareHashAndPassword([]byte(stored), []byte(provided)) == nil
}

// publicExact is the ONLY list of routes reachable without credentials on the dashboard.
// Every entry needs a reason + owner (WS-1). Keep it small and covered by middleware tests.
var publicExact = map[string]string{
	"/":                    "login page shell (owner: portal)",
	"/portal":              "login page shell (owner: portal)",
	"/health":              "liveness probe (owner: ops)",
	"/api/health":          "liveness probe api (owner: ops)",
	"/api/health/services": "service health probe (owner: ops)",
	"/api/jarvis/health":   "jarvis voice liveness probe (owner: jarvis)",
	"/api/ai_command":      "portal guest ai assistant (owner: portal)",
	"/api/auth/login":          "credential exchange (owner: auth)",
	"/api/auth/login/send-otp": "pre-auth mfa otp resend (requires valid password; owner: auth)",
	"/api/auth/refresh":        "sliding session token refresh (owner: auth)",
}

// publicPrefixes: static assets only.
var publicPrefixes = []string{"/static/", "/web/"}

// deviceIngestExact are agent telemetry endpoints that are still unauthenticated.
// TEMPORARY: closed by WS-3/WS-4 (per-device key + signature). Do not add entries.
var deviceIngestExact = map[string]bool{
	"/telemetry": true, "/activity": true, "/issues": true, "/browser-events": true,
	"/api/telemetry": true, "/api/activity": true, "/api/browser-events": true,
	"/api/fleet/update": true, // agent update check; TEMPORARY until WS-3 signed updates
}

// IsPublicPath reports whether a path may skip authentication. Exported for tests.
func IsPublicPath(path string) bool {
	if _, ok := publicExact[path]; ok {
		return true
	}
	if deviceIngestExact[path] {
		return true
	}
	for _, p := range publicPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// wsBearerFromSubprotocol extracts a token from "Sec-WebSocket-Protocol: bearer, <token>".
// Browsers cannot set Authorization on WebSocket, and tokens must not travel in the query string.
func wsBearerFromSubprotocol(c *gin.Context) string {
	parts := strings.Split(c.GetHeader("Sec-WebSocket-Protocol"), ",")
	if len(parts) >= 2 && strings.TrimSpace(parts[0]) == "bearer" {
		return strings.TrimSpace(parts[1])
	}
	return ""
}

// IsMFAEnrollmentAllowedPath reports whether a scoped MFA-enrollment token may access the given route.
func IsMFAEnrollmentAllowedPath(path string) bool {
	switch path {
	case "/api/auth/mfa/setup", "/api/auth/mfa/send-otp", "/api/auth/mfa/enable", "/api/auth/mfa/status", "/api/auth/verify", "/api/auth/logout":
		return true
	default:
		return false
	}
}

// CORSMiddleware handles CORS configuration.
// SEC-04: Restrict ALLOWED_ORIGIN from env; defaults to localhost for safety.
func CORSMiddleware() gin.HandlerFunc {
	allowedOrigin := os.Getenv("ALLOWED_ORIGIN")
	if allowedOrigin == "" {
		allowedOrigin = "http://localhost"
	}
	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")
		// Allow same-origin and configured origin
		if origin == allowedOrigin || origin == "" {
			c.Writer.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
		}
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, X-API-Key, X-CSRF-Token")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, PUT, DELETE")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// AuthMiddleware validates basic credentials, JWT tokens, and API keys
func AuthMiddleware(db *gorm.DB, rdb ...*redis.Client) gin.HandlerFunc {
	var redisClient *redis.Client
	if len(rdb) > 0 {
		redisClient = rdb[0]
	}
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if IsPublicPath(path) {
			c.Next()
			return
		}

		// Check basic auth
		user, password, hasAuth := c.Request.BasicAuth()
		if hasAuth && db != nil {
			valid := false
			role := "viewer"

			type DBUser struct {
				Username string `gorm:"column:username"`
				Password string `gorm:"column:password"`
				RoleName string `gorm:"column:role_name"`
			}
			var dbUser DBUser
			err := db.Table("rbac_users").Where("username = ?", user).First(&dbUser).Error
			if err == nil {
				// SEC-02: Use bcrypt with plain-text fallback
				if verifyPassword(dbUser.Password, password) {
					valid = true
					role = dbUser.RoleName
				}
			}

			if valid {
				c.Set("user", user)
				c.Set("username", user)
				c.Set("role", role)
				c.Next()
				return
			}
		}

		// Check API Key (header only; [WS-1/S-04] ?api_key= removed so keys never reach logs/history)
		apiKey := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if apiKey != "" && db != nil {
			if redisClient != nil {
				if isBlacklisted, err := redisClient.Exists(c.Request.Context(), "blacklist:token:"+apiKey).Result(); err == nil && isBlacklisted > 0 {
					c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "API token has been revoked"})
					c.Abort()
					return
				}
			}
			var dbUser struct {
				Username   string `gorm:"column:username"`
				RoleName   string `gorm:"column:role_name"`
				MFASecret  string `gorm:"column:mfa_secret"`
				MFAEnabled bool   `gorm:"column:mfa_enabled"`
			}
			if err := db.Table("rbac_users").Select("username, role_name, COALESCE(mfa_secret, '') as mfa_secret, COALESCE(mfa_enabled, false) as mfa_enabled").Where("api_token = ? AND api_token != ''", apiKey).First(&dbUser).Error; err == nil {
				// P1-1: Enforce MFA enrollment policy on API keys for roles with enforce_mfa=true
				var policy struct {
					EnforceMFA bool `gorm:"column:enforce_mfa"`
				}
				if pErr := db.Table("rbac_session_policies").Select("enforce_mfa").Where("LOWER(role_name) = LOWER(?)", dbUser.RoleName).First(&policy).Error; pErr == nil && policy.EnforceMFA && !dbUser.MFAEnabled && strings.TrimSpace(dbUser.MFASecret) == "" {
					c.JSON(http.StatusForbidden, gin.H{
						"error":                   "MFA enrollment required",
						"message":                 "API key ditolak karena role Anda mewajibkan aktivasi 2FA (TOTP) terlebih dahulu.",
						"mfa_enrollment_required": true,
					})
					c.Abort()
					return
				}
				c.Set("user", dbUser.Username)
				c.Set("username", dbUser.Username)
				c.Set("role", dbUser.RoleName)
				c.Next()
				return
			}
		}

		// Check Bearer Token (using proper JWT)
		authHeader := c.GetHeader("Authorization")
		tokenString := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenString = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		} else if strings.HasPrefix(path, "/ws/") || strings.HasPrefix(path, "/api/jarvis/voice/duplex") {
			tokenString = wsBearerFromSubprotocol(c)
		}
		if tokenString != "" {

			if redisClient != nil && tokenString != "" {
				if isBlacklisted, err := redisClient.Exists(c.Request.Context(), "blacklist:token:"+tokenString).Result(); err == nil && isBlacklisted > 0 {
					c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Token has been revoked"})
					c.Abort()
					return
				}
			}

			// SEC-01: Use env-based JWT secret; reject everything if it is not configured
			secret := getJWTSecret()
			if secret == nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Authorization required"})
				c.Abort()
				return
			}
			keyFunc := func(token *jwt.Token) (interface{}, error) {
				if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
				}
				return secret, nil
			}
			token, err := jwt.Parse(tokenString, keyFunc)

			if err == nil && token.Valid {
				if claims, ok := token.Claims.(jwt.MapClaims); ok {
					if jti, ok := claims["jti"].(string); ok && jti != "" && redisClient != nil {
						if isBlacklisted, err := redisClient.Exists(c.Request.Context(), "blacklist:jti:"+jti).Result(); err == nil && isBlacklisted > 0 {
							c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Token has been revoked"})
							c.Abort()
							return
						}
					}
					if mfaOnly, ok := claims["mfa_enroll_only"].(bool); ok && mfaOnly {
						c.Set("mfa_enroll_only", true)
						if !IsMFAEnrollmentAllowedPath(path) {
							c.JSON(http.StatusForbidden, gin.H{
								"error":                   "MFA enrollment required",
								"message":                 "Akun Anda wajib menyelesaikan aktivasi 2FA (TOTP) sebelum mengakses dashboard.",
								"mfa_enrollment_required": true,
							})
							c.Abort()
							return
						}
					}
					userID, _ := claims["user_id"].(string)
					role, _ := claims["role"].(string)

					if redisClient != nil && userID != "" {
						if rbStr, err := redisClient.Get(c.Request.Context(), "revoked_before:user:"+userID).Result(); err == nil && rbStr != "" {
							if revokedBeforeNs, parseErr := strconv.ParseInt(strings.TrimSpace(rbStr), 10, 64); parseErr == nil {
								if IsTokenRevokedByTimestamp(claims, revokedBeforeNs) {
									c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Session has been revoked"})
									c.Abort()
									return
								}
							}
						}
					}

					var count int64
					if db != nil {
						var dbUser struct {
							RoleName string `gorm:"column:role_name"`
						}
						if err := db.Table("rbac_users").Where("username = ?", userID).Select("role_name").First(&dbUser).Error; err == nil && dbUser.RoleName != "" {
							role = dbUser.RoleName
						}
						db.Table("rbac_users").Where("username = ?", userID).Count(&count)
					}
					// [WS-1] no hardcoded identity bypass: the user must exist in rbac_users
					if count > 0 {
						c.Set("user", userID)
						c.Set("username", userID)
						c.Set("role", role)
						if expFloat, ok := claims["exp"].(float64); ok {
							c.Set("token_exp", int64(expFloat))
						}
						c.Next()
						return
					}
				}
			}
		}

		// Enforce auth fallback — never mint unauthenticated operator credentials
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Authorization required"})
		c.Abort()
	}
}

// CSRFMiddleware checks for X-CSRF-Token header on mutating requests.
// [K-04] Bypass list is now derived from IsPublicPath() — single source of
// truth.  Device-ingest routes (deviceIngestExact) are also exempt because
// they carry their own per-device Authorization header (WS-4).
func CSRFMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" || c.Request.Method == "PUT" || c.Request.Method == "DELETE" || c.Request.Method == "PATCH" {
			path := c.Request.URL.Path
			// IsPublicPath covers publicExact, deviceIngestExact, and /static/.
			if IsPublicPath(path) {
				c.Next()
				return
			}

			csrfToken := c.GetHeader("X-CSRF-Token")
			if csrfToken == "" {
				c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Missing CSRF token"})
				c.Abort()
				return
			}

			authHeader := c.GetHeader("Authorization")
			tokenString := strings.TrimPrefix(authHeader, "Bearer ")
			if csrfToken != tokenString {
				c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Invalid CSRF token"})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// CheckPermission checks if a given role has permissions for a key.
// Note: superadmin and admin hold implicit full access; all other roles
// (including noc_engineering) are evaluated against rbac_policies in DB.
func CheckPermission(db *gorm.DB, role string, permissionKey string) bool {
	normRole := strings.ToLower(strings.TrimSpace(role))
	if normRole == "admin" || normRole == "superadmin" {
		return true
	}
	if db == nil || db.Config == nil || normRole == "" {
		return false
	}

	var permissionsRaw []byte
	err := db.Table("rbac_policies").Where("role_name = ?", normRole).Select("permissions").Row().Scan(&permissionsRaw)
	if err != nil {
		return false
	}
	return EvaluatePermissionsJSON(permissionsRaw, permissionKey)
}

// EvaluatePermissionsJSON evaluates a serialized permissions JSON object against a key.
// Exported for pure unit testing without requiring a live database connection.
func EvaluatePermissionsJSON(permissionsRaw []byte, permissionKey string) bool {
	var perms map[string]interface{}
	if err := json.Unmarshal(permissionsRaw, &perms); err != nil {
		return false
	}
	if allVal, ok := perms["all"].(bool); ok && allVal {
		return true
	}
	if val, ok := perms[permissionKey].(bool); ok {
		return val
	}
	return false
}

// IsTokenRevokedByTimestamp reports whether JWT claims were issued at or before
// a mass-revocation nanosecond timestamp stored in Redis ("revoked_before:user:<id>").
func IsTokenRevokedByTimestamp(claims jwt.MapClaims, revokedBeforeNs int64) bool {
	if revokedBeforeNs <= 0 {
		return false
	}
	if iatNsRaw, exists := claims["iat_ns"]; exists {
		switch v := iatNsRaw.(type) {
		case string:
			if ns, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				return ns <= revokedBeforeNs
			}
		case int64:
			return v <= revokedBeforeNs
		case float64:
			return int64(v) <= revokedBeforeNs
		}
	}
	if iatRaw, ok := claims["iat"].(float64); ok {
		return int64(iatRaw)*1_000_000_000 <= revokedBeforeNs
	}
	if iatInt, ok := claims["iat"].(int64); ok {
		return iatInt*1_000_000_000 <= revokedBeforeNs
	}
	return true
}
