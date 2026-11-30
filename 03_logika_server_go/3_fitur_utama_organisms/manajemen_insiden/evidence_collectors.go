package incident

import (
	"fmt"
	"strings"
	"time"
)

func (h *Handler) loadEvidenceCollectors() []evidenceCollector {
	collectors := []evidenceCollector{}
	nowUTC := time.Now().UTC()

	// 1. Fleet endpoint agents (Windows / Linux)
	type fleetAgg struct {
		Total    int        `gorm:"column:total"`
		Online   int        `gorm:"column:online"`
		LastSeen *time.Time `gorm:"column:last_seen"`
	}
	var fa fleetAgg
	cut2m := nowUTC.Add(-2 * time.Minute)
	if err := h.db.Raw(`
		SELECT COUNT(*) AS total,
		        COALESCE(SUM(CASE WHEN last_seen >= ? THEN 1 ELSE 0 END), 0) AS online,
		       MAX(last_seen) AS last_seen
		FROM fleet_devices
	`, cut2m).Scan(&fa).Error; err != nil {
		collectors = append(collectors, evidenceCollector{
			Name: "Fleet Endpoint Agents", Status: "Error", SuccessRate: 0, LastSeen: "—",
			Detail: "Query fleet_devices gagal: " + err.Error(),
		})
	} else {
		collectors = append(collectors, evCollectorFromRatio("Fleet Endpoint Agents", fa.Online, fa.Total, fa.LastSeen,
			fmt.Sprintf("%d/%d agent melapor < 2 menit", fa.Online, fa.Total)))
	}

	// 2. Canonical telemetry ingestion (telemetry_logs)
	type telAgg struct {
		Reporting int        `gorm:"column:reporting"`
		LastSeen  *time.Time `gorm:"column:last_seen"`
	}
	var ta telAgg
	cut15m := nowUTC.Add(-15 * time.Minute)
	cut1d := nowUTC.Add(-24 * time.Hour)
	errTel := h.db.Raw(`
		SELECT COUNT(DISTINCT device_name) AS reporting, MAX(timestamp) AS last_seen
		FROM telemetry_logs
		WHERE timestamp >= ?
	`, cut15m).Scan(&ta).Error
	var totalDevices int
	errDev := h.db.Raw(`SELECT COUNT(*) FROM devices`).Scan(&totalDevices).Error
	if errTel != nil || errDev != nil {
		errMsg := ""
		if errTel != nil {
			errMsg = errTel.Error()
		} else if errDev != nil {
			errMsg = errDev.Error()
		}
		collectors = append(collectors, evidenceCollector{
			Name: "Telemetry Ingestion (telemetry_logs)", Status: "Error", SuccessRate: 0, LastSeen: "—",
			Detail: "Query telemetry_logs gagal: " + errMsg,
		})
	} else {
		if ta.LastSeen == nil {
			_ = h.db.Raw(`SELECT MAX(timestamp) FROM telemetry_logs WHERE timestamp >= ?`, cut1d).Scan(&ta.LastSeen).Error
		}
		collectors = append(collectors, evCollectorFromRatio("Telemetry Ingestion (telemetry_logs)", ta.Reporting, totalDevices, ta.LastSeen,
			fmt.Sprintf("%d/%d device mengirim metrik < 15 menit", ta.Reporting, totalDevices)))
	}

	// 3. Hardware & Enterprise collectors (system_telemetry_events)
	type steAgg struct {
		Total    int        `gorm:"column:total"`
		Healthy  int        `gorm:"column:healthy"`
		LastSeen *time.Time `gorm:"column:last_seen"`
	}
	var sa steAgg
	cut1h := nowUTC.Add(-1 * time.Hour)
	if err := h.db.Raw(`
		SELECT COUNT(*) AS total,
		       COALESCE(SUM(CASE WHEN UPPER(status) NOT IN ('ERROR', 'CRITICAL', 'FAILED') THEN 1 ELSE 0 END), 0) AS healthy,
		       MAX(created_at) AS last_seen
		FROM system_telemetry_events
		WHERE created_at >= ?
	`, cut1h).Scan(&sa).Error; err != nil {
		collectors = append(collectors, evidenceCollector{
			Name: "Hardware & Enterprise Collector", Status: "Error", SuccessRate: 0, LastSeen: "—",
			Detail: "Query system_telemetry_events gagal: " + err.Error(),
		})
	} else {
		collectors = append(collectors, evCollectorFromRatio("Hardware & Enterprise Collector", sa.Healthy, sa.Total, sa.LastSeen,
			fmt.Sprintf("%d/%d sweep sehat (1 jam)", sa.Healthy, sa.Total)))
	}

	// 4. AI agent heartbeats (staleness always wins over self-reported status)
	type hbRow struct {
		Agent    string    `gorm:"column:agent"`
		Status   string    `gorm:"column:status"`
		LastSeen time.Time `gorm:"column:last_seen"`
	}
	var hbs []hbRow
	if err := h.db.Raw(`SELECT agent, status, last_seen FROM agent_heartbeats ORDER BY agent`).Scan(&hbs).Error; err != nil {
		collectors = append(collectors, evidenceCollector{
			Name: "AI Agent Heartbeats", Status: "Error", SuccessRate: 0, LastSeen: "—",
			Detail: "Query agent_heartbeats gagal: " + err.Error(),
		})
	} else {
		for _, hb := range hbs {
			age := time.Since(hb.LastSeen)
			status := "Healthy"
			rate := 100.0
			switch {
			case age > evCollectorErrAfter:
				status, rate = "Error", 0.0
			case age > evCollectorWarnAfter:
				status, rate = "Warning", 50.0
			case strings.ToUpper(hb.Status) != "ONLINE":
				status, rate = "Warning", 50.0
			}
			collectors = append(collectors, evidenceCollector{
				Name:        "AI Agent: " + hb.Agent,
				Status:      status,
				SuccessRate: rate,
				LastSeen:    evHumanAge(hb.LastSeen),
				Detail:      "self-reported: " + hb.Status,
			})
		}
	}
	return collectors
}

func evCollectorFromRatio(name string, ok, total int, lastSeen *time.Time, detail string) evidenceCollector {
	c := evidenceCollector{Name: name, Detail: detail, LastSeen: "—"}
	if lastSeen != nil && !lastSeen.IsZero() {
		c.LastSeen = evHumanAge(*lastSeen)
	}
	if total == 0 {
		c.Status = "No Data"
		return c
	}
	c.SuccessRate = float64(ok) * 100.0 / float64(total)
	switch {
	case lastSeen == nil || lastSeen.IsZero() || time.Since(*lastSeen) > evCollectorErrAfter*3:
		c.Status = "Error"
	case c.SuccessRate >= 90:
		c.Status = "Healthy"
	case c.SuccessRate >= 60:
		c.Status = "Warning"
	default:
		c.Status = "Error"
	}
	return c
}
