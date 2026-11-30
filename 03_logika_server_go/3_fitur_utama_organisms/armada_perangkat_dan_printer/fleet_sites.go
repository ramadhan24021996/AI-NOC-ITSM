package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"strings"
	"time"
)

// DeleteDevice removes a device from fleet_devices & devices by pc_name, logs to audit log, and invalidates Redis cache.
func (h *Handler) DeleteDevice(c *gin.Context) {
	role := c.GetString("role")
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: access_config permission required"})
		return
	}

	// pc_name may arrive as route param or JSON body
	pcName := strings.TrimSpace(c.Param("device"))
	if pcName == "" {
		pcName = strings.TrimSpace(c.Param("pc_name"))
	}
	if pcName == "" {
		var req struct {
			PCName string `json:"pc_name"`
		}
		if err := c.ShouldBindJSON(&req); err == nil {
			pcName = strings.TrimSpace(req.PCName)
		}
	}
	if pcName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "device name required"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "database unavailable"})
		return
	}

	resFleet := h.db.Exec(`DELETE FROM fleet_devices WHERE pc_name = ?`, pcName)
	resDev := h.db.Exec(`DELETE FROM devices WHERE name = ?`, pcName)
	if resFleet.Error != nil && resDev.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "failed to delete device"})
		return
	}
	if resFleet.RowsAffected == 0 && resDev.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Device %s not found", pcName)})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "admin"
	}
	auditPayload, _ := json.Marshal(gin.H{"pc_name": pcName, "role": role, "ip": c.ClientIP()})
	sum := sha256.Sum256(auditPayload)
	_ = h.db.Exec(
		`INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature) VALUES (?, ?, ?, ?::jsonb, ?)`,
		"DELETE_DEVICE", actor, pcName, string(auditPayload), hex.EncodeToString(sum[:]),
	)

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:devices")
	}
	if h.natsConn != nil {
		msg, _ := json.Marshal(gin.H{"type": "device_deleted", "device": pcName})
		_ = h.natsConn.Publish("fleet.device.deleted", msg)
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": fmt.Sprintf("Device %s deleted", pcName)})
}

// GetFleetSites returns the list of registered sites and router configurations.
func (h *Handler) GetFleetSites(c *gin.Context) {
	type SiteRow struct {
		SiteID            string    `json:"site_id" gorm:"column:site_id"`
		SiteName          string    `json:"site_name" gorm:"column:site_name"`
		RouterIP          string    `json:"router_ip" gorm:"column:router_ip"`
		RouterPort        int       `json:"router_port" gorm:"column:router_port"`
		DNSPrimary        string    `json:"dns_primary" gorm:"column:dns_primary"`
		DNSSecondary      string    `json:"dns_secondary" gorm:"column:dns_secondary"`
		DefaultRemoteTool string    `json:"default_remote_tool" gorm:"column:default_remote_tool"`
		CreatedAt         time.Time `json:"created_at" gorm:"column:created_at"`
	}
	var sites []SiteRow
	if h.db != nil {
		h.db.Exec(`CREATE TABLE IF NOT EXISTS fleet_sites (
			site_id TEXT PRIMARY KEY,
			site_name TEXT NOT NULL,
			router_ip TEXT,
			router_port INTEGER DEFAULT 10001,
			dns_primary TEXT,
			dns_secondary TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			default_remote_tool TEXT DEFAULT 'rustdesk'
		)`)
		h.db.Raw(`SELECT site_id, site_name, COALESCE(router_ip, '') AS router_ip, COALESCE(router_port, 10001) AS router_port, COALESCE(dns_primary, '') AS dns_primary, COALESCE(dns_secondary, '') AS dns_secondary, COALESCE(default_remote_tool, 'rustdesk') AS default_remote_tool, created_at FROM fleet_sites ORDER BY site_id`).Scan(&sites)
	}

	if len(sites) == 0 {
		sites = []SiteRow{
			{SiteID: "Kantor Pusat - NUC", SiteName: "Kantor Pusat - NUC", RouterIP: "10.20.0.1", RouterPort: 10001, DNSPrimary: "10.20.0.0/24", DefaultRemoteTool: "rustdesk", CreatedAt: time.Now()},
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"sites":  sites,
	})
}

// SaveFleetSite creates or updates a site in fleet_sites table.
func (h *Handler) SaveFleetSite(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	var req struct {
		SiteID            string `json:"site_id"`
		SiteName          string `json:"site_name"`
		RouterIP          string `json:"router_ip"`
		RouterPort        int    `json:"router_port"`
		DNSPrimary        string `json:"dns_primary"`
		DefaultRemoteTool string `json:"default_remote_tool"`
	}

	if err := c.ShouldBindJSON(&req); err != nil || req.SiteName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "site_name required"})
		return
	}

	if req.SiteID == "" {
		req.SiteID = strings.ToLower(strings.ReplaceAll(req.SiteName, " ", "-"))
	}
	if req.RouterPort <= 0 {
		req.RouterPort = 10001
	}
	if req.DefaultRemoteTool == "" {
		req.DefaultRemoteTool = "rustdesk"
	}

	if h.db != nil {
		h.db.Exec(`CREATE TABLE IF NOT EXISTS fleet_sites (
			site_id TEXT PRIMARY KEY,
			site_name TEXT NOT NULL,
			router_ip TEXT,
			router_port INTEGER DEFAULT 10001,
			dns_primary TEXT,
			dns_secondary TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			default_remote_tool TEXT DEFAULT 'rustdesk'
		)`)

		h.db.Exec(`INSERT INTO fleet_sites (site_id, site_name, router_ip, router_port, dns_primary, default_remote_tool, created_at)
			VALUES (?, ?, ?, ?, ?, ?, NOW())
			ON CONFLICT (site_id) DO UPDATE SET site_name = EXCLUDED.site_name, router_ip = EXCLUDED.router_ip, router_port = EXCLUDED.router_port, dns_primary = EXCLUDED.dns_primary, default_remote_tool = EXCLUDED.default_remote_tool`,
			req.SiteID, req.SiteName, req.RouterIP, req.RouterPort, req.DNSPrimary, req.DefaultRemoteTool)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":    "success",
		"message":   fmt.Sprintf("Site '%s' berhasil disimpan di database.", req.SiteName),
		"site_id":   req.SiteID,
		"site_name": req.SiteName,
	})
}

// DeleteFleetSite removes a site from fleet_sites table.
func (h *Handler) DeleteFleetSite(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	siteID := c.Param("site_id")
	if siteID == "" {
		siteID = c.Query("site_id")
	}
	if siteID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "site_id required"})
		return
	}

	if h.db != nil {
		h.db.Exec(`DELETE FROM fleet_sites WHERE site_id = ?`, siteID)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": fmt.Sprintf("Site '%s' berhasil dihapus.", siteID),
	})
}
