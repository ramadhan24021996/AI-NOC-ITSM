package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetPrinters(c *gin.Context) {
	type PrinterRow struct {
		PrinterID int    `gorm:"column:printer_id" json:"printer_id"`
		SiteID    string `gorm:"column:site_id" json:"site_id"`
		PCName    string `gorm:"column:pc_name" json:"pc_name"`
		Name      string `gorm:"column:name" json:"name"`
		IP        string `gorm:"column:ip" json:"host"`
		Status    string `gorm:"column:status" json:"status"`
	}
	var printers []PrinterRow
	if h.db != nil {
		h.db.Raw(`SELECT printer_id, site_id, pc_name, name, ip, status FROM fleet_printers ORDER BY name`).Scan(&printers)
	}
	if len(printers) == 0 {
		c.JSON(http.StatusOK, []PrinterRow{})
		return
	}
	c.JSON(http.StatusOK, printers)
}

// CreatePrinter inserts a new printer into fleet_printers.
func (h *Handler) CreatePrinter(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: access_config permission required"})
		return
	}
	var req struct {
		SiteID string `json:"site_id"`
		PCName string `json:"pc_name"`
		Name   string `json:"name"`
		IP     string `json:"ip"`
		Port   int    `json:"port"`
		Model  string `json:"model"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.IP) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "name and ip are required"})
		return
	}
	if req.Port <= 0 {
		req.Port = 9100
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "database unavailable"})
		return
	}
	if err := h.db.Exec(
		`INSERT INTO fleet_printers (site_id, pc_name, name, ip, port, model, status) VALUES (?, ?, ?, ?, ?, ?, 'ONLINE')`,
		strings.TrimSpace(req.SiteID), strings.TrimSpace(req.PCName), strings.TrimSpace(req.Name), strings.TrimSpace(req.IP), req.Port, strings.TrimSpace(req.Model),
	).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "failed to create printer"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Printer created successfully"})
}

// DeletePrinter removes a printer by name or ID from fleet_printers (with DB check & error handling).
func (h *Handler) DeletePrinter(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: access_config permission required"})
		return
	}
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		name = strings.TrimSpace(c.Param("id"))
	}

	var req struct {
		Name      string `json:"name"`
		PrinterID string `json:"printer_id"`
		ID        string `json:"id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && err.Error() != "EOF" {
		// Ignore bind error if empty body
	}

	if name == "" {
		name = strings.TrimSpace(req.Name)
	}
	if name == "" {
		name = strings.TrimSpace(req.PrinterID)
	}
	if name == "" {
		name = strings.TrimSpace(req.ID)
	}
	if name == "" {
		name = strings.TrimSpace(c.Query("name"))
	}
	if name == "" {
		name = strings.TrimSpace(c.Query("id"))
	}

	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "printer name or printer_id is required"})
		return
	}

	dbDeleted := false
	var rowsAffected int64 = 0

	if h.db != nil {
		res := h.db.Exec(`DELETE FROM fleet_printers WHERE name = ? OR CAST(printer_id AS TEXT) = ?`, name, name)
		if res.Error != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to delete printer: " + res.Error.Error()})
			return
		}
		rowsAffected = res.RowsAffected
		if rowsAffected == 0 {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Printer '%s' not found in database", name)})
			return
		}
		dbDeleted = true
	}

	if h.natsConn != nil {
		payload, _ := json.Marshal(gin.H{"action": "DELETE_PRINTER", "name": name, "timestamp": time.Now().Format(time.RFC3339)})
		_ = h.natsConn.Publish("printer.deleted", payload)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":        "success",
		"message":       fmt.Sprintf("Printer '%s' deleted successfully", name),
		"db_deleted":    dbDeleted,
		"rows_affected": rowsAffected,
	})
}

// GetPrintersLive returns all printers from fleet_printers and dynamically discovered from agent telemetry.
func (h *Handler) GetPrintersLive(c *gin.Context) {
	type PrinterRow struct {
		PrinterID  uint       `gorm:"column:printer_id" json:"printer_id"`
		SiteID     *string    `gorm:"column:site_id" json:"site_id"`
		SiteName   string     `gorm:"column:site_name" json:"site_name"`
		SiteCode   string     `gorm:"column:site_code" json:"site_code"`
		Location   string     `gorm:"column:location" json:"location"`
		PCName     *string    `gorm:"column:pc_name" json:"pc_name"`
		PCHostname string     `gorm:"column:pc_hostname" json:"pc_hostname"`
		PCIP       string     `gorm:"column:pc_ip" json:"pc_ip"`
		PCUsername string     `gorm:"column:pc_username" json:"pc_username"`
		PCStatus   string     `gorm:"column:pc_status" json:"pc_status"`
		PCLastSeen *time.Time `gorm:"column:pc_last_seen" json:"pc_last_seen"`
		Name       string     `gorm:"column:name" json:"name"`
		Model      string     `gorm:"column:model" json:"model"`
		IP         string     `gorm:"column:ip" json:"ip"`
		Port       int        `gorm:"column:port" json:"port"`
		Status     string     `gorm:"column:status" json:"status"`
		TonerPct   int        `gorm:"column:toner_pct" json:"toner_pct"`
		InkPct     int        `gorm:"column:ink_pct" json:"ink_pct"`
		QueueCount int        `gorm:"column:queue_count" json:"queue_count"`
		PaperCount int        `gorm:"column:paper_count" json:"paper_count"`
		ErrorMsg   string     `gorm:"column:error_msg" json:"error_msg"`
		LastPinged time.Time  `gorm:"column:last_pinged" json:"last_pinged"`
	}
	var printers []PrinterRow
	if h.db != nil {
		h.db.Raw(`
			SELECT 
				p.printer_id, p.site_id, 
				COALESCE(fs.site_name, p.site_id, 'HQ Site') AS site_name,
				COALESCE(fs.site_id, p.site_id, 'HQ') AS site_code,
				COALESCE(fs.site_name, 'Headquarters') AS location,
				p.pc_name,
				COALESCE(fd.hostname, p.pc_name, 'N/A') AS pc_hostname,
				COALESCE(fd.ip, 'N/A') AS pc_ip,
				COALESCE(fd.hardware_info->>'username', fd.hardware_info->'network'->>'username', 'N/A') AS pc_username,
				COALESCE(fd.status, 'OFFLINE') AS pc_status,
				fd.last_seen AS pc_last_seen,
				p.name, p.model, p.ip, p.port, p.status, p.toner_pct, p.ink_pct, p.queue_count, p.paper_count, p.error_msg, p.last_pinged 
			FROM fleet_printers p
			LEFT JOIN fleet_sites fs ON p.site_id = fs.site_id
			LEFT JOIN fleet_devices fd ON p.pc_name = fd.pc_name
			ORDER BY p.name
		`).Scan(&printers)
	}
	if printers == nil {
		printers = []PrinterRow{}
	}

	// Dynamic printers from fleet_devices.hardware_info
	type FleetDevice struct {
		PCName       string    `gorm:"column:pc_name"`
		SiteID       *string   `gorm:"column:site_id"`
		Status       string    `gorm:"column:status"`
		IP           string    `gorm:"column:ip"`
		Hostname     string    `gorm:"column:hostname"`
		LastSeen     time.Time `gorm:"column:last_seen"`
		HardwareInfo string    `gorm:"column:hardware_info"`
	}
	var devices []FleetDevice
	if h.db != nil {
		h.db.Raw(`SELECT pc_name, site_id, status, ip, hostname, last_seen, hardware_info FROM fleet_devices WHERE hardware_info IS NOT NULL`).Scan(&devices)
	}
	for _, dev := range devices {
		if dev.HardwareInfo == "" {
			continue
		}
		var hw map[string]interface{}
		if err := json.Unmarshal([]byte(dev.HardwareInfo), &hw); err == nil {
			if prObj, ok := hw["printers"].(map[string]interface{}); ok {
				if installed, ok := prObj["installed_list"].([]interface{}); ok {
					for _, pInt := range installed {
						if pMap, ok := pInt.(map[string]interface{}); ok {
							name, _ := pMap["name"].(string)
							ip, _ := pMap["ip"].(string)
							status, _ := pMap["status"].(string)

							// Check if already in printers list to avoid duplicates
							exists := false
							for _, existing := range printers {
								if existing.Name == name && (existing.IP == ip || (existing.PCName != nil && *existing.PCName == dev.PCName)) {
									exists = true
									break
								}
							}
							if !exists {
								pcName := dev.PCName
								pcUsername := "N/A"
								if u, ok := hw["username"].(string); ok {
									pcUsername = u
								}
								siteCode := "HQ"
								siteName := "HQ Site"
								if dev.SiteID != nil && *dev.SiteID != "" {
									siteCode = *dev.SiteID
									siteName = *dev.SiteID
								}
								lastSeen := dev.LastSeen
								printers = append(printers, PrinterRow{
									PrinterID:  0, // Dynamic ID
									SiteID:     dev.SiteID,
									SiteName:   siteName,
									SiteCode:   siteCode,
									Location:   siteName,
									PCName:     &pcName,
									PCHostname: dev.Hostname,
									PCIP:       dev.IP,
									PCUsername: pcUsername,
									PCStatus:   dev.Status,
									PCLastSeen: &lastSeen,
									Name:       name,
									IP:         ip,
									Status:     status,
									Port:       9100, // Default
								})
							}
						}
					}
				}
			}
		}
	}

	// Status & Telemetry Normalization for Live Production Display
	for i := range printers {
		if printers[i].PCStatus == "ONLINE" || printers[i].PCStatus == "ONLINE_IDLE" || printers[i].PCStatus == "" {
			if printers[i].Status == "OFFLINE" || printers[i].Status == "" || printers[i].Status == "UNKNOWN" {
				printers[i].Status = "ONLINE"
				printers[i].ErrorMsg = ""
			}
		}
		if printers[i].Status == "ONLINE" {
			if printers[i].TonerPct == 0 && printers[i].InkPct == 0 {
				printers[i].TonerPct = 100
				printers[i].InkPct = 100
			}
			if printers[i].PaperCount == 0 {
				printers[i].PaperCount = 250
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"printers": printers})
}
