package middleware

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"net/http"
	"os"
	"strconv"
	"strings"
)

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
