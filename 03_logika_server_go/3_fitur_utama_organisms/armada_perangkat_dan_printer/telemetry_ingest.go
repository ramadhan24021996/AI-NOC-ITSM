package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"log"
	"net/http"
	"strings"
)

// processRAMTelemetry evaluates RAM usage, applies 15-minute deduplication cooldown, auto-resolves when recovered.
func (h *Handler) processRAMTelemetry(pcName string, ramVal float64) {
	if ramVal <= 0 {
		return
	}

	// 1. Recovery Check: If RAM drops below 75%, auto-resolve any open HIGH_RAM incident
	if ramVal < 75.0 {
		var openCount int64
		h.db.Raw(`
			SELECT COUNT(*) FROM fleet_incidents 
			WHERE LOWER(pc_name) = LOWER(?) AND status = 'OPEN' AND (description LIKE '%RAM%' OR description LIKE '%Memory%')
		`, pcName).Scan(&openCount)

		if openCount > 0 {
			h.db.Exec(`
				UPDATE fleet_incidents 
				SET status = 'RESOLVED', resolved_at = CURRENT_TIMESTAMP
				WHERE LOWER(pc_name) = LOWER(?) AND status = 'OPEN' AND (description LIKE '%RAM%' OR description LIKE '%Memory%')
			`, pcName)

			websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
				"device": pcName,
				"type":   "issue_recovered",
				"data": map[string]interface{}{
					"pc_name":     pcName,
					"issue":       "HIGH_RAM",
					"status":      "RECOVERED",
					"ram":         ramVal,
					"description": fmt.Sprintf("RAM Usage normal kembali (%.1f%%)", ramVal),
				},
			})
		}
		return
	}

	// 2. High RAM Threshold Check (>= 85.0%)
	if ramVal >= 85.0 {
		severity := "HIGH"
		if ramVal >= 92.0 {
			severity = "CRITICAL"
		}
		desc := fmt.Sprintf("Penggunaan RAM tinggi terdeteksi: %.1f%% pada %s", ramVal, pcName)

		// Check for an existing OPEN incident within the last 15 minutes (900s cooldown)
		var existingID int64
		h.db.Raw(`
			SELECT incident_id FROM fleet_incidents
			WHERE LOWER(pc_name) = LOWER(?) 
			  AND status = 'OPEN' 
			  AND (description LIKE '%RAM%' OR description LIKE '%Memory%')
			  AND created_at >= NOW() - INTERVAL '15 minutes'
			LIMIT 1
		`, pcName).Scan(&existingID)

		// ⚡ JARVIS Proactive Alert Voice: trigger proactive announcement (Python cooldown will filter repeat spam)
		log.Printf("[JARVIS-PROACTIVE-GO] Triggering proactive RAM alert for %s (sev=%s, ram=%.1f%%)", pcName, severity, ramVal)
		if h.ProactiveAlertFn != nil {
			go h.ProactiveAlertFn(
				"incident_new", severity,
				fmt.Sprintf("Insiden %s Terdeteksi di %s", severity, pcName),
				desc, pcName, "", "",
				map[string]interface{}{"ram_percent": ramVal, "metric_type": "RAM"},
			)
		}

		if existingID > 0 {
			// Cooldown active: DEDUP & update description with latest timestamp
			h.db.Exec(`
				UPDATE fleet_incidents 
				SET description = ?, created_at = CURRENT_TIMESTAMP
				WHERE incident_id = ?
			`, desc, existingID)
			return
		}

		// Create NEW Incident in fleet_incidents
		h.db.Exec(`
			INSERT INTO fleet_incidents (site_id, pc_name, severity, status, description, created_at)
			VALUES (NULL, ?, ?, 'OPEN', ?, CURRENT_TIMESTAMP)
		`, pcName, severity, desc)

		// Broadcast live telemetry WebSocket event
		websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
			"device": pcName,
			"type":   "issue",
			"data": map[string]interface{}{
				"pc_name":     pcName,
				"issue":       "HIGH_RAM",
				"severity":    severity,
				"ram":         ramVal,
				"description": desc,
			},
		})
	}
}

// dedupAndInsertIssue avoids inserting duplicate rows for open issues within 15 minutes.
func (h *Handler) dedupAndInsertIssue(pcName string, severity string, details string) {
	sev := strings.ToUpper(severity)
	if sev != "HIGH" && sev != "CRITICAL" {
		return
	}

	prefix := details
	if idx := strings.Index(details, ":"); idx > 0 {
		prefix = details[:idx]
	} else if len(details) > 20 {
		prefix = details[:20]
	}

	var existingID int64
	h.db.Raw(`
		SELECT incident_id FROM fleet_incidents
		WHERE LOWER(pc_name) = LOWER(?)
		  AND status = 'OPEN'
		  AND (
		    LOWER(description) = LOWER(?)
		    OR description LIKE ?
		    OR (description LIKE '%RAM%' AND ? LIKE '%RAM%')
		    OR (description LIKE '%CPU%' AND ? LIKE '%CPU%')
		    OR (description LIKE '%Disk%' AND ? LIKE '%Disk%')
		  )
		  AND created_at >= NOW() - INTERVAL '15 minutes'
		ORDER BY incident_id DESC
		LIMIT 1
	`, pcName, details, prefix+"%", details, details, details).Scan(&existingID)

	if existingID > 0 {
		// Cooldown active (15 minutes): Update existing incident timestamp & latest description to prevent duplicate row creation
		h.db.Exec(`UPDATE fleet_incidents SET description = ?, created_at = CURRENT_TIMESTAMP WHERE incident_id = ?`, details, existingID)
		return
	}

	h.db.Exec(`
		INSERT INTO fleet_incidents (site_id, pc_name, severity, status, description, created_at)
		VALUES (NULL, ?, ?, 'OPEN', ?, CURRENT_TIMESTAMP)
	`, pcName, sev, details)

	// ⚡ JARVIS Proactive Alert Voice: callback injected from main package
	fmt.Printf("[JARVIS-DEBUG] dedupAndInsertIssue: sev=%s, pcName=%s, ProactiveAlertFn is nil? %v\n", sev, pcName, h.ProactiveAlertFn == nil)
	if h.ProactiveAlertFn != nil {
		fmt.Printf("[JARVIS-DEBUG] Launching ProactiveAlertFn goroutine from dedupAndInsertIssue for %s...\n", pcName)
		go h.ProactiveAlertFn(
			"incident_new", sev,
			fmt.Sprintf("Insiden %s: %s", sev, pcName),
			details, pcName, "", "", nil,
		)
	}
}

func (h *Handler) Telemetry(c *gin.Context) {
	var payload map[string]interface{}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	pcName, _ := payload["pc_name"].(string)
	if pcName == "" {
		pcName, _ = payload["device"].(string)
	}
	if pcName == "" {
		pcName, _ = payload["device_name"].(string)
	}
	if pcName == "" {
		pcName, _ = payload["agent_id"].(string)
	}
	if pcName == "" {
		pcName = "unknown-device"
	}
	metaBytes, _ := json.Marshal(payload)

	clientIP := c.ClientIP()
	if clientIP == "::1" || clientIP == "127.0.0.1" {
		clientIP = ""
	}
	if ipPayload, ok := payload["ip"].(string); ok && ipPayload != "" && ipPayload != "127.0.0.1" {
		clientIP = ipPayload
	}

	// Ensure the device is marked as ONLINE with current IP in fleet_devices (MUST be before telemetry_logs due to FK constraint)
	if h.db != nil {
		h.db.Exec(`
		INSERT INTO fleet_devices (pc_name, ip, status, online, last_seen)
		VALUES (?, ?, 'ONLINE', true, CURRENT_TIMESTAMP)
		ON CONFLICT (pc_name) DO UPDATE SET
			ip = CASE WHEN EXCLUDED.ip != '' THEN EXCLUDED.ip ELSE fleet_devices.ip END,
			status = 'ONLINE',
			online = true,
			last_seen = CURRENT_TIMESTAMP
	`, pcName, clientIP)

		h.db.Exec(`
		INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id)
		VALUES (?, 'telemetry_bundle', 1.0, ?, 'default_tenant')
	`, pcName, string(metaBytes))

		// Extract RAM value & evaluate alert / cooldown
		var ramVal float64
		if r, ok := payload["memory_percent"].(float64); ok {
			ramVal = r
		} else if r, ok := payload["mem_percent"].(float64); ok {
			ramVal = r
		} else if r, ok := payload["ram"].(float64); ok {
			ramVal = r
		} else if r, ok := payload["ram_usage"].(float64); ok {
			ramVal = r
		} else if dataMap, ok := payload["data"].(map[string]interface{}); ok {
			if r, ok := dataMap["memory_percent"].(float64); ok {
				ramVal = r
			} else if r, ok := dataMap["mem_percent"].(float64); ok {
				ramVal = r
			} else if r, ok := dataMap["ram"].(float64); ok {
				ramVal = r
			}
		}

		fmt.Printf("[JARVIS-DEBUG] Telemetry received for %s: ramVal=%.2f\n", pcName, ramVal)
		if ramVal > 0 {
			h.processRAMTelemetry(pcName, ramVal)
		}
	} // end if h.db != nil

	websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
		"device": pcName,
		"type":   "telemetry",
		"data":   payload,
	})

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents", "cache:last_telemetry")
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS"})
}

func (h *Handler) Activity(c *gin.Context) {
	var payload map[string]interface{}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	pcName, _ := payload["pc_name"].(string)
	if pcName == "" {
		pcName, _ = payload["device"].(string)
	}
	if pcName == "" {
		pcName, _ = payload["device_name"].(string)
	}
	if pcName == "" {
		pcName, _ = payload["agent_id"].(string)
	}
	if pcName == "" {
		pcName = "unknown-device"
	}
	metaBytes, _ := json.Marshal(payload)

	clientIP := c.ClientIP()
	if clientIP == "::1" || clientIP == "127.0.0.1" {
		clientIP = ""
	}

	// Update device status & IP in fleet_devices
	if h.db != nil {
		h.db.Exec(`
		INSERT INTO fleet_devices (pc_name, ip, status, last_seen)
		VALUES (?, ?, 'ONLINE', CURRENT_TIMESTAMP)
		ON CONFLICT (pc_name) DO UPDATE SET
			ip = CASE WHEN EXCLUDED.ip != '' THEN EXCLUDED.ip ELSE fleet_devices.ip END,
			status = 'ONLINE',
			last_seen = CURRENT_TIMESTAMP
	`, pcName, clientIP)

		metricType := "active_app"
		if pType, ok := payload["type"].(string); ok && pType == "web_activity" {
			metricType = "web_activity"
		} else if payload["url"] != nil || payload["domain"] != nil {
			metricType = "web_activity"
		}

		h.db.Exec(`
		INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id)
		VALUES (?, ?, 1.0, ?, 'default_tenant')
	`, pcName, metricType, string(metaBytes))
	} // end if h.db != nil

	websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
		"device": pcName,
		"type":   "activity",
		"data":   payload,
	})

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents", "cache:last_telemetry")
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS"})
}
