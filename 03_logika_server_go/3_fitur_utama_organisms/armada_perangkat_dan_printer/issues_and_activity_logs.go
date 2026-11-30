package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"time"
)

func (h *Handler) Issues(c *gin.Context) {
	var payload map[string]interface{}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}
	pcName, _ := payload["pc_name"].(string)
	if pcName == "" {
		pcName, _ = payload["agent_id"].(string)
	}
	if pcName == "" {
		pcName = "unknown-device"
	}
	severity, _ := payload["severity"].(string)
	if severity == "" {
		severity = "medium"
	}
	details, _ := payload["details"].(string)
	if details == "" {
		details, _ = payload["issue"].(string)
	}

	// Use deduplication helper instead of direct INSERT
	if h.db != nil {
		h.dedupAndInsertIssue(pcName, severity, details)

		metaBytes, _ := json.Marshal(payload)
		h.db.Exec(`
		INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id)
		VALUES (?, 'browser_issue', 1.0, ?, 'default_tenant')
	`, pcName, string(metaBytes))
	}

	websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
		"device": pcName,
		"type":   "issue",
		"data":   payload,
	})

	if h.rdb != nil {
		h.rdb.Del(c.Request.Context(), "cache:incidents", "cache:last_telemetry")
	}

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS"})
}

func (h *Handler) BrowserEvents(c *gin.Context) {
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
	issues := []string{}
	loadTime, _ := payload["load_time_ms"].(float64)
	if loadTime > 3000 {
		issues = append(issues, "SLOW_PAGE")
	}
	crash, _ := payload["crash"].(bool)
	tabState, _ := payload["tab_state"].(string)
	if crash || tabState == "crash" {
		issues = append(issues, "TAB_CRASH")
	}
	latency, _ := payload["latency_ms"].(float64)
	if latency > 1000 {
		issues = append(issues, "HIGH_LATENCY")
	}
	dnsFailure, _ := payload["dns_failure"].(bool)
	if dnsFailure {
		issues = append(issues, "DNS_FAILURE")
	}
	if len(issues) > 0 {
		payload["issues"] = issues
	}
	metaBytes, _ := json.Marshal(payload)
	if h.db != nil {
		h.db.Exec(`
		INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id)
		VALUES (?, 'web_activity', ?, ?, 'default_tenant')
	`, pcName, loadTime, string(metaBytes))
	}

	websocket.BroadcastWSEvent("live_telemetry", map[string]interface{}{
		"device": pcName,
		"type":   "web_activity",
		"data":   payload,
	})
	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS"})
}

func (h *Handler) ActivityLog(c *gin.Context) {
	type LogRow struct {
		LogID      int64     `gorm:"column:log_id"`
		DeviceName string    `gorm:"column:device_name"`
		MetricType string    `gorm:"column:metric_type"`
		MetricVal  float64   `gorm:"column:metric_value"`
		Timestamp  time.Time `gorm:"column:timestamp"`
		Metadata   string    `gorm:"column:metadata"`
	}

	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:last_telemetry").Result(); err == nil && cachedVal != "" {
			var cachedResp map[string]interface{}
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedResp); errJson == nil {
				c.JSON(http.StatusOK, cachedResp)
				return
			}
		}
	}

	var activities []LogRow
	var webEvents []LogRow
	var issues []LogRow

	if h.db != nil {
		h.db.Raw(`
			SELECT log_id, device_name, metric_type, metric_value, timestamp, metadata::text
			FROM telemetry_logs
			WHERE metric_type = 'active_app'
			ORDER BY log_id DESC LIMIT 50
		`).Scan(&activities)

		h.db.Raw(`
			SELECT log_id, device_name, metric_type, metric_value, timestamp, metadata::text
			FROM telemetry_logs
			WHERE metric_type = 'web_activity'
			ORDER BY log_id DESC LIMIT 50
		`).Scan(&webEvents)

		h.db.Raw(`
			SELECT log_id, device_name, metric_type, metric_value, timestamp, metadata
			FROM (
				SELECT log_id, device_name, metric_type, metric_value, timestamp, metadata::text
				FROM telemetry_logs
				WHERE metric_type = 'browser_issue'
				UNION ALL
				SELECT incident_id AS log_id, COALESCE(pc_name, 'UNKNOWN') AS device_name, 'fleet_incident' AS metric_type, 1.0 AS metric_value, created_at AS timestamp,
				       json_build_object('type', 'WATCHDOG_ALERT', 'severity', LOWER(severity), 'details', description, 'pc_name', pc_name, 'source', 'Fleet Incident')::text AS metadata
				FROM fleet_incidents
			) combined
			ORDER BY timestamp DESC LIMIT 50
		`).Scan(&issues)
	}

	toItems := func(rows []LogRow) []map[string]interface{} {
		result := make([]map[string]interface{}, 0, len(rows))
		for _, r := range rows {
			var meta map[string]interface{}
			_ = json.Unmarshal([]byte(r.Metadata), &meta)
			if meta == nil {
				meta = make(map[string]interface{})
			}

			// Enrich all items with device info if missing
			var fd struct {
				IP           string `gorm:"column:ip"`
				HardwareInfo string `gorm:"column:hardware_info"`
			}
			h.db.Raw(`SELECT ip, hardware_info FROM fleet_devices WHERE pc_name = ? LIMIT 1`, r.DeviceName).Scan(&fd)
			if fd.IP != "" && meta["ip_address"] == nil {
				meta["ip_address"] = fd.IP
			}
			if fd.HardwareInfo != "" {
				var hw map[string]interface{}
				if err := json.Unmarshal([]byte(fd.HardwareInfo), &hw); err == nil {
					for _, k := range []string{"os_version", "cpu", "ram", "disk", "gateway", "dns", "mac"} {
						if meta[k] == nil && hw[k] != nil {
							meta[k] = hw[k]
						}
					}
				}
			}

			// ENRICH METADATA IF IT IS A WATCHDOG ALERT, NOTIFICATION OR MISSING FIELDS
			if meta["type"] != nil || r.MetricType == "browser_issue" || r.MetricType == "fleet_incident" {
				var lastWeb struct{ Metadata string }
				h.db.Raw(`SELECT metadata::text FROM telemetry_logs WHERE device_name = ? AND metric_type = 'web_activity' AND timestamp <= ? ORDER BY timestamp DESC LIMIT 1`, r.DeviceName, r.Timestamp).Scan(&lastWeb)
				if lastWeb.Metadata != "" {
					var webMeta map[string]interface{}
					if err := json.Unmarshal([]byte(lastWeb.Metadata), &webMeta); err == nil {
						for k, v := range webMeta {
							if meta[k] == nil {
								meta[k] = v
							}
						}
					}
				}

				var lastSys struct{ Metadata string }
				h.db.Raw(`SELECT metadata::text FROM telemetry_logs WHERE device_name = ? AND metric_type = 'telemetry_bundle' AND timestamp <= ? ORDER BY timestamp DESC LIMIT 1`, r.DeviceName, r.Timestamp).Scan(&lastSys)
				if lastSys.Metadata != "" {
					var sysMeta map[string]interface{}
					if err := json.Unmarshal([]byte(lastSys.Metadata), &sysMeta); err == nil {
						for k, v := range sysMeta {
							if meta[k] == nil {
								meta[k] = v
							}
						}
					}
				}

				var rca struct {
					RootCause    string  `gorm:"column:root_cause"`
					Resolution   string  `gorm:"column:resolution"`
					AiConfidence float64 `gorm:"column:ai_confidence"`
				}
				h.db.Raw(`SELECT root_cause, resolution, ai_confidence FROM incident_post_mortems WHERE incident_id = ? LIMIT 1`, r.LogID).Scan(&rca)
				if rca.RootCause != "" && meta["suggested_rca"] == nil {
					meta["suggested_rca"] = rca.RootCause
				}
				if rca.Resolution != "" && meta["recommended_action"] == nil {
					meta["recommended_action"] = rca.Resolution
				}
				if rca.AiConfidence > 0 && meta["ai_confidence"] == nil {
					meta["ai_confidence"] = fmt.Sprintf("%.1f%%", rca.AiConfidence)
				}
			}

			result = append(result, map[string]interface{}{
				"log_id":       r.LogID,
				"device":       r.DeviceName,
				"metric_type":  r.MetricType,
				"metric_value": r.MetricVal,
				"timestamp":    r.Timestamp.Format("15:04:05"),
				"data":         meta,
			})
		}
		return result
	}

	respPayload := gin.H{
		"activities": toItems(activities),
		"web_events": toItems(webEvents),
		"issues":     toItems(issues),
	}

	if h.rdb != nil {
		if bytesVal, errJson := json.Marshal(respPayload); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:last_telemetry", string(bytesVal), 30*time.Second)
		}
	}

	c.JSON(http.StatusOK, respPayload)
}
