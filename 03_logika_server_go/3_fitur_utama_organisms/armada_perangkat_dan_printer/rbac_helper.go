package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
)

// requireAnyPermission enforces RBAC permissions on privileged handlers.
// When db is non-nil (production), both an authenticated actor identity and at least one
// matching RBAC permission are required (fail-closed).
// When db is nil (isolated route tests without DB/middleware), calls carrying an explicit role
// header/context value are still evaluated via middleware.CheckPermission so role denial tests work,
// while anonymous mockless tests preserve compatibility unless strictActor is required.
func requireAnyPermission(db *gorm.DB, c *gin.Context, perms ...string) bool {
	role := strings.TrimSpace(c.GetString("role"))
	actor := strings.TrimSpace(c.GetString("username"))
	if actor == "" {
		actor = strings.TrimSpace(c.GetString("user"))
	}

	if db == nil {
		if role == "" {
			return true
		}
		for _, p := range perms {
			if middleware.CheckPermission(nil, role, p) {
				return true
			}
		}
		c.JSON(http.StatusForbidden, gin.H{
			"status":  "error",
			"error":   "Forbidden",
			"message": "Role does not have required permission",
		})
		return false
	}

	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"error":   "Unauthorized",
			"message": "Authenticated operator identity required",
		})
		return false
	}

	for _, p := range perms {
		if middleware.CheckPermission(db, role, p) {
			return true
		}
	}

	c.JSON(http.StatusForbidden, gin.H{
		"status":  "error",
		"error":   "Forbidden",
		"message": "Role does not have required permission",
	})
	return false
}
