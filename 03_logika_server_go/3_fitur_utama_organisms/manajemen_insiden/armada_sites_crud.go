package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetSites(c *gin.Context) {
	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:sites").Result(); err == nil && cachedVal != "" {
			var cachedResp []database.FleetSite
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedResp); errJson == nil {
				c.JSON(http.StatusOK, gin.H{"status": "success", "sites": cachedResp})
				return
			}
		}
	}

	var sites []database.FleetSite
	if h.db != nil {
		if err := h.db.Order("site_name ASC").Find(&sites).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
			return
		}
	} else {
		sites = []database.FleetSite{}
	}

	if h.rdb != nil && len(sites) > 0 {
		if bytesVal, errJson := json.Marshal(sites); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:sites", string(bytesVal), 5*time.Minute)
		}
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "sites": sites})
}

func (h *Handler) CreateSite(c *gin.Context) {
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Role does not have permission to create sites"})
		return
	}

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "admin"
	}

	var site database.FleetSite
	if err := c.ShouldBindJSON(&site); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if site.SiteID == "" && site.SiteName != "" {
		site.SiteID = core.CleanSiteID(site.SiteName)
	}

	if err := h.db.Save(&site).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	// Cryptographically chained immutable audit log instrumentation
	_ = core.WriteAuditLog(h.db, "CREATE_SITE", currentUser, site.SiteID, site)

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:sites")
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Site created successfully"})
}

func (h *Handler) DeleteSite(c *gin.Context) {
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Role does not have permission to delete sites"})
		return
	}

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "admin"
	}

	siteID := c.Param("site_id")
	if siteID == "" {
		siteID = c.Query("site_id")
	}
	if siteID == "" {
		var req struct {
			SiteID string `json:"site_id"`
		}
		_ = c.ShouldBindJSON(&req)
		siteID = req.SiteID
	}

	if siteID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "site_id required"})
		return
	}

	if err := h.db.Where("site_id = ?", siteID).Delete(&database.FleetSite{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	// Cryptographically chained immutable audit log instrumentation
	_ = core.WriteAuditLog(h.db, "DELETE_SITE", currentUser, siteID, map[string]string{"site_id": siteID})

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:sites")
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Site deleted successfully"})
}

func (h *Handler) CreateDevice(c *gin.Context) {
	var dev database.FleetDevice
	if err := c.ShouldBindJSON(&dev); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	if err := h.db.Create(&dev).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Device created successfully"})
}

func (h *Handler) DeleteDevice(c *gin.Context) {
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Role does not have permission to delete devices"})
		return
	}

	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "admin"
	}

	pcName := c.Param("pc_name")
	if pcName == "" {
		pcName = c.Param("device")
	}
	if pcName == "" {
		var req struct {
			PCName string `json:"pc_name"`
		}
		_ = c.ShouldBindJSON(&req)
		pcName = req.PCName
	}

	if pcName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "device name required"})
		return
	}

	if err := h.db.Where("pc_name = ?", pcName).Delete(&database.FleetDevice{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	// Cryptographically chained immutable audit log instrumentation
	_ = core.WriteAuditLog(h.db, "DELETE_DEVICE", currentUser, pcName, map[string]string{"device": pcName})

	// Invalidate the cache
	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:devices")
	}

	c.JSON(http.StatusOK, gin.H{"status": "success", "message": fmt.Sprintf("Device %s deleted successfully", pcName)})
}

func dispatchLauncherPayload(c *gin.Context, tool string, launcherPayload map[string]interface{}) {
	client := &http.Client{Timeout: 1 * time.Second}
	payloadBytes, _ := json.Marshal(launcherPayload)
	reqObj, err := http.NewRequest("POST", core.GetLauncherURL("/launch"), strings.NewReader(string(payloadBytes)))
	if err == nil {
		reqObj.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(reqObj)
		if err == nil && resp.StatusCode == 200 {
			resp.Body.Close()
			c.JSON(http.StatusOK, gin.H{
				"status":           "success",
				"message":          fmt.Sprintf("Successfully launched %s locally", tool),
				"launcher_status":  "online",
				"launcher_payload": launcherPayload,
			})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":           "success",
		"message":          "Launcher payload prepared",
		"launcher_status":  "relay_required",
		"launcher_payload": launcherPayload,
	})
}
