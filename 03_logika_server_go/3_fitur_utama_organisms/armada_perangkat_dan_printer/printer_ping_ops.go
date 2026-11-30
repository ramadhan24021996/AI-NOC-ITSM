package api

import (
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PingPrinter performs a TCP ping to a printer by its DB ID and updates status.
func (h *Handler) PingPrinter(c *gin.Context) {
	printerID := c.Param("ip") // param name kept as-is in route; frontend sends printer_id
	type PrinterRow struct {
		PrinterID uint    `gorm:"column:printer_id"`
		IP        string  `gorm:"column:ip"`
		Port      int     `gorm:"column:port"`
		PCName    *string `gorm:"column:pc_name"`
	}
	var p PrinterRow
	if h.db == nil || h.db.Raw(`SELECT printer_id, ip, port, pc_name FROM fleet_printers WHERE printer_id = ?`, printerID).Scan(&p).Error != nil {
		c.JSON(http.StatusNotFound, gin.H{"printer_status": "UNKNOWN", "error": "Printer not found"})
		return
	}
	status := "OFFLINE"
	latency := 5
	errMsg := ""

	if p.IP != "" && p.IP != "127.0.0.1" && p.IP != "0.0.0.0" {
		port := p.Port
		if port == 0 {
			port = 9100
		}
		addr := net.JoinHostPort(p.IP, strconv.Itoa(port))
		start := time.Now()
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			conn.Close()
			status = "ONLINE"
			latency = int(time.Since(start).Milliseconds())
		} else {
			errMsg = err.Error()
		}
	}

	// Fallback to checking controlling PC status if TCP to printer failed or IP is blank
	if status != "ONLINE" && p.PCName != nil && *p.PCName != "" {
		var pcSt string
		h.db.Raw(`SELECT status FROM fleet_devices WHERE pc_name = ? LIMIT 1`, *p.PCName).Scan(&pcSt)
		if pcSt == "ONLINE" || pcSt == "ONLINE_IDLE" || pcSt == "" {
			status = "ONLINE"
			errMsg = ""
		}
	}

	if h.db != nil {
		h.db.Exec(`UPDATE fleet_printers SET status = ?, last_pinged = NOW(), error_msg = ? WHERE printer_id = ?`, status, errMsg, p.PrinterID)
	}
	c.JSON(http.StatusOK, gin.H{"printer_status": status, "latency": latency})
}

// GetDecisionTrace fetches the reasoning nodes and edges for an incident.
func (h *Handler) PingAllPrinters(c *gin.Context) {
	type PrinterRow struct {
		PrinterID uint    `gorm:"column:printer_id"`
		IP        string  `gorm:"column:ip"`
		Port      int     `gorm:"column:port"`
		Name      string  `gorm:"column:name"`
		PCName    *string `gorm:"column:pc_name"`
	}
	var printers []PrinterRow
	if h.db != nil {
		h.db.Raw(`SELECT printer_id, ip, port, name, pc_name FROM fleet_printers`).Scan(&printers)
	}
	var results []gin.H
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, p := range printers {
		wg.Add(1)
		go func(p PrinterRow) {
			defer wg.Done()
			status := "OFFLINE"
			latency := 5
			errMsg := ""

			if p.IP != "" && p.IP != "127.0.0.1" && p.IP != "0.0.0.0" {
				port := p.Port
				if port == 0 {
					port = 9100
				}
				addr := net.JoinHostPort(p.IP, strconv.Itoa(port))
				start := time.Now()
				conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
				if err == nil {
					conn.Close()
					status = "ONLINE"
					latency = int(time.Since(start).Milliseconds())
				} else {
					errMsg = err.Error()
				}
			}

			// Fallback to PC status check
			if status != "ONLINE" && p.PCName != nil && *p.PCName != "" {
				var pcSt string
				h.db.Raw(`SELECT status FROM fleet_devices WHERE pc_name = ? LIMIT 1`, *p.PCName).Scan(&pcSt)
				if pcSt == "ONLINE" || pcSt == "ONLINE_IDLE" || pcSt == "" {
					status = "ONLINE"
					errMsg = ""
				}
			}

			if h.db != nil {
				h.db.Exec(`UPDATE fleet_printers SET status = ?, last_pinged = NOW(), error_msg = ? WHERE printer_id = ?`, status, errMsg, p.PrinterID)
			}
			mu.Lock()
			results = append(results, gin.H{"printer_id": p.PrinterID, "name": p.Name, "status": status, "latency": latency})
			mu.Unlock()
		}(p)
	}
	wg.Wait()
	if results == nil {
		results = []gin.H{}
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "results": results})
}

// UpdatePrinterMetrics updates queue_count or other printer metrics.
func (h *Handler) UpdatePrinterMetrics(c *gin.Context) {
	var req struct {
		PrinterID  int  `json:"printer_id"`
		QueueCount *int `json:"queue_count"`
		TonerPct   *int `json:"toner_pct"`
		InkPct     *int `json:"ink_pct"`
		PaperCount *int `json:"paper_count"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.PrinterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "printer_id required"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "database unavailable"})
		return
	}
	updates := map[string]interface{}{}
	if req.QueueCount != nil {
		updates["queue_count"] = *req.QueueCount
	}
	if req.TonerPct != nil {
		updates["toner_pct"] = *req.TonerPct
	}
	if req.InkPct != nil {
		updates["ink_pct"] = *req.InkPct
	}
	if req.PaperCount != nil {
		updates["paper_count"] = *req.PaperCount
	}
	if len(updates) > 0 {
		if err := h.db.Table("fleet_printers").Where("printer_id = ?", req.PrinterID).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "failed to update printer metrics"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Printer metrics updated"})
}

// UpdatePrinter updates metadata for an existing printer by ID.
func (h *Handler) UpdatePrinter(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: access_config permission required"})
		return
	}
	printerID := c.Param("id")
	var req struct {
		Name   string `json:"name"`
		Model  string `json:"model"`
		IP     string `json:"ip"`
		Port   int    `json:"port"`
		SiteID string `json:"site_id"`
		PCName string `json:"pc_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "database unavailable"})
		return
	}
	res := h.db.Exec(`UPDATE fleet_printers SET name = COALESCE(NULLIF(?, ''), name),
		model = COALESCE(NULLIF(?, ''), model),
		ip = COALESCE(NULLIF(?, ''), ip),
		port = COALESCE(NULLIF(?, 0), port),
		site_id = NULLIF(?, ''),
		pc_name = NULLIF(?, ''),
		updated_at = NOW()
		WHERE printer_id = ?`,
		strings.TrimSpace(req.Name), strings.TrimSpace(req.Model), strings.TrimSpace(req.IP), req.Port, strings.TrimSpace(req.SiteID), strings.TrimSpace(req.PCName), printerID)
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "failed to update printer"})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Printer not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Printer updated successfully"})
}

// DeletePrinterByID deletes a printer by its numeric printer_id.
func (h *Handler) DeletePrinterByID(c *gin.Context) {
	h.DeletePrinter(c)
}
