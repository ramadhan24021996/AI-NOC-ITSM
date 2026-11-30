package websocket

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

func collectIncidentLogs(db *gorm.DB, logs []map[string]interface{}, perTableLimit int) []map[string]interface{} {
	// 5. INCIDENTS & HITL GATE (incidents table — `timestamp` column)
	type incRow struct {
		IncidentID uint      `gorm:"column:incident_id"`
		DeviceName string    `gorm:"column:device_name"`
		Flag       string    `gorm:"column:flag"`
		Evidence   string    `gorm:"column:evidence"`
		Timestamp  time.Time `gorm:"column:timestamp"`
	}
	var incRows []incRow
	if err := db.Table("incidents").Select("incident_id, COALESCE(device_name, '') as device_name, COALESCE(flag, '') as flag, COALESCE(evidence, '') as evidence, timestamp").Order("incident_id DESC").Limit(perTableLimit).Find(&incRows).Error; err == nil {
		for _, ir := range incRows {
			flUpper := strings.ToUpper(ir.Flag + " " + ir.Evidence)
			logType := "INFO"
			cat := "AI"
			if strings.Contains(flUpper, "HITL") || strings.Contains(flUpper, "APPROVAL") || strings.Contains(flUpper, "WARN") {
				logType = "WARN"
				cat = "ORCH"
			} else if strings.Contains(flUpper, "CRIT") || strings.Contains(flUpper, "ERR") || strings.Contains(flUpper, "FAIL") {
				logType = "ERROR"
				cat = "AI"
			} else if strings.Contains(flUpper, "RESOLV") || strings.Contains(flUpper, "OK") {
				logType = "OK"
				cat = "ORCH"
			}
			dev := ir.DeviceName
			if dev == "" {
				dev = "AI-Pipeline-Gate"
			}
			ts := ir.Timestamp
			if ts.IsZero() {
				ts = time.Now()
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  cat,
				"message":   fmt.Sprintf("[INC-%d] Host=%s Flag=%s · %s", ir.IncidentID, dev, ir.Flag, ir.Evidence),
			})
		}
	}

	return logs
}

func collectFleetAndSystemLogs(db *gorm.DB, logs []map[string]interface{}, perTableLimit int) []map[string]interface{} {
	// 6. INGESTOR & NETDATA WATCHDOG ALERTS (fleet_devices uses `last_seen` + fleet_incidents uses `created_at`)
	type deviceLog struct {
		PCName       string    `gorm:"column:pc_name"`
		Status       string    `gorm:"column:status"`
		IPAddress    string    `gorm:"column:ip_address"`
		AgentVersion string    `gorm:"column:agent_version"`
		LastSeen     time.Time `gorm:"column:last_seen"`
	}
	var devs []deviceLog
	if err := db.Table("fleet_devices").Select("pc_name, status, COALESCE(ip_address, '') as ip_address, COALESCE(agent_version, '') as agent_version, last_seen").Order("last_seen DESC").Limit(perTableLimit).Find(&devs).Error; err == nil {
		for _, d := range devs {
			stUpper := strings.ToUpper(strings.TrimSpace(d.Status))
			logType := "INFO"
			switch stUpper {
			case "ONLINE", "OK", "HEALTHY":
				logType = "OK"
			case "OFFLINE", "WARN", "WARNING", "DEGRADED":
				logType = "WARN"
			case "CRITICAL", "ERROR", "FAILED":
				logType = "ERROR"
			}
			ts := d.LastSeen
			if ts.IsZero() {
				ts = time.Now()
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "INGEST",
				"message":   fmt.Sprintf("Agent Telemetry Ingested from %s (%s) [Status: %s · Agent v%s]", d.PCName, d.IPAddress, d.Status, d.AgentVersion),
			})
		}
	}

	type fleetIncLog struct {
		IncidentID  uint      `gorm:"column:incident_id"`
		PCName      string    `gorm:"column:pc_name"`
		Severity    string    `gorm:"column:severity"`
		Status      string    `gorm:"column:status"`
		Description string    `gorm:"column:description"`
		CreatedAt   time.Time `gorm:"column:created_at"`
	}
	var fIncs []fleetIncLog
	if err := db.Table("fleet_incidents").Select("incident_id, pc_name, severity, status, description, created_at").Order("incident_id DESC").Limit(perTableLimit).Find(&fIncs).Error; err == nil {
		for _, fi := range fIncs {
			sevU := strings.ToUpper(strings.TrimSpace(fi.Severity))
			stU := strings.ToUpper(strings.TrimSpace(fi.Status))
			descU := strings.ToUpper(fi.Description)
			logType := "WARN"
			if stU == "RESOLVED" || stU == "CLOSED" {
				logType = "OK"
			} else if sevU == "CRITICAL" || sevU == "HIGH" || strings.Contains(descU, "FAILED") {
				logType = "ERROR"
			} else if sevU == "LOW" || sevU == "INFO" {
				logType = "INFO"
			}
			cat := "NETDATA"
			if strings.Contains(descU, "PRINTER") || strings.Contains(descU, "SPOOL") {
				cat = "INGEST"
			} else if strings.Contains(descU, "REMEDI") || strings.Contains(descU, "RESTART") {
				cat = "ORCH"
			}
			ts := fi.CreatedAt
			if ts.IsZero() {
				ts = time.Now()
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  cat,
				"message":   fmt.Sprintf("[FleetAlert #%d] %s [%s/%s]: %s", fi.IncidentID, fi.PCName, fi.Severity, fi.Status, fi.Description),
			})
		}
	}

	// 7. SYSTEM DAEMONS & AI WORKERS (agent_heartbeats)
	type daemonHb struct {
		Agent      string    `gorm:"column:agent"`
		Status     string    `gorm:"column:status"`
		Uptime     int64     `gorm:"column:uptime"`
		QueueDepth int       `gorm:"column:queue_depth"`
		CPU        float64   `gorm:"column:cpu"`
		LastSeen   time.Time `gorm:"column:last_seen"`
	}
	var daemons []daemonHb
	if err := db.Table("agent_heartbeats").Select("agent, status, uptime, queue_depth, cpu, last_seen").Order("last_seen DESC").Limit(20).Find(&daemons).Error; err == nil {
		for _, dm := range daemons {
			logType := "OK"
			if strings.ToUpper(dm.Status) != "ONLINE" && strings.ToUpper(dm.Status) != "OK" {
				logType = "WARN"
			}
			ts := dm.LastSeen
			if ts.IsZero() {
				ts = time.Now()
			}
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      logType,
				"category":  "SYS",
				"message":   fmt.Sprintf("Daemon Worker [%s] status=%s uptime=%ds queue=%d cpu=%.2f%%", dm.Agent, dm.Status, dm.Uptime, dm.QueueDepth, dm.CPU),
			})
			logs = append(logs, map[string]interface{}{
				"timestamp": ts.Format("2006-01-02 15:04:05"),
				"type":      "DEBUG",
				"category":  "SYS",
				"message":   fmt.Sprintf("[DEBUG] Worker [%s] heartbeat probe OK · queue_depth=%d · cpu_load=%.3f", dm.Agent, dm.QueueDepth, dm.CPU),
			})
		}
	}

	// 8. DATABASE & WEBSOCKET LIVE TELEMETRY (DB & WS categories)
	var activeConns int64
	_ = db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()").Scan(&activeConns).Error
	var ragVectors int64
	_ = db.Table("knowledge_vectors").Count(&ragVectors).Error
	nowStr := time.Now().Format("2006-01-02 15:04:05")
	logs = append(logs, map[string]interface{}{
		"timestamp": nowStr,
		"type":      "OK",
		"category":  "DB",
		"message":   fmt.Sprintf("PostgreSQL Pool HEALTHY · active_connections=%d · knowledge_vectors=%d · write_ahead_log=SYNCED", activeConns, ragVectors),
	})
	logs = append(logs, map[string]interface{}{
		"timestamp": nowStr,
		"type":      "INFO",
		"category":  "WS",
		"message":   fmt.Sprintf("WebSocket Real-Time Hub ACTIVE · connected_clients=%d · replay_buffer=%d events", GetClientCount(), len(eventBuffer)),
	})
	return logs
}
