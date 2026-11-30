package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"math"
	"strings"
	"time"
)

func loadSmartDeviceProfiles(db *gorm.DB) map[string]smartDeviceProfile {
	deviceMap := make(map[string]smartDeviceProfile)

	type devRow struct {
		Name     string `gorm:"column:name"`
		IP       string `gorm:"column:ip"`
		Layer    int    `gorm:"column:layer"`
		Location string `gorm:"column:location"`
		Status   string `gorm:"column:status"`
		Metadata string `gorm:"column:metadata"`
	}
	var devRows []devRow
	_ = db.Raw(`
		SELECT name, COALESCE(ip, '') AS ip, COALESCE(layer, 1) AS layer,
		       COALESCE(NULLIF(location, ''), 'Jakarta_Head_Office') AS location,
		       COALESCE(status, 'ONLINE') AS status,
		       COALESCE(metadata::text, '{}') AS metadata
		FROM devices
		WHERE deleted_at IS NULL
	`).Scan(&devRows).Error

	for _, d := range devRows {
		key := strings.ToLower(strings.TrimSpace(d.Name))
		if key == "" {
			continue
		}
		var meta map[string]interface{}
		_ = json.Unmarshal([]byte(d.Metadata), &meta)
		cpuPct, _ := meta["cpu_percent"].(float64)
		ramPct, _ := meta["ram_percent"].(float64)
		diskPct, _ := meta["disk"].(float64)
		_, hasPrinters := meta["printers"]
		osType := "windows"
		if strings.HasPrefix(strings.ToUpper(d.Name), "LINUX-") {
			osType = "linux"
		}
		deviceMap[key] = smartDeviceProfile{
			Name:        d.Name,
			IP:          d.IP,
			Location:    d.Location,
			Layer:       d.Layer,
			OSType:      osType,
			Online:      strings.EqualFold(d.Status, "ONLINE"),
			CPUPercent:  cpuPct,
			RAMPercent:  ramPct,
			DiskPercent: diskPct,
			HasPrinters: hasPrinters,
		}
	}

	type fleetDevRow struct {
		PCName       string    `gorm:"column:pc_name"`
		SiteID       string    `gorm:"column:site_id"`
		Status       string    `gorm:"column:status"`
		Online       bool      `gorm:"column:online"`
		IP           string    `gorm:"column:ip"`
		LastSeen     time.Time `gorm:"column:last_seen"`
		OSILayer     int       `gorm:"column:osi_layer"`
		HardwareInfo string    `gorm:"column:hardware_info"`
	}
	var fDevs []fleetDevRow
	_ = db.Raw(`
		SELECT pc_name, COALESCE(site_id, 'HQ') AS site_id, COALESCE(status, 'OFFLINE') AS status,
		       COALESCE(online, false) AS online, COALESCE(ip, '') AS ip, last_seen,
		       COALESCE(osi_layer, 1) AS osi_layer, COALESCE(hardware_info::text, '{}') AS hardware_info
		FROM fleet_devices
		WHERE deleted_at IS NULL
	`).Scan(&fDevs).Error

	for _, fd := range fDevs {
		key := strings.ToLower(strings.TrimSpace(fd.PCName))
		if key == "" {
			continue
		}
		existing, exists := deviceMap[key]
		if !exists {
			existing = smartDeviceProfile{
				Name:     fd.PCName,
				IP:       fd.IP,
				Location: fd.SiteID,
				Layer:    fd.OSILayer,
				OSType:   "windows",
				Online:   fd.Online || time.Since(fd.LastSeen) < 90*time.Second,
			}
		} else {
			if existing.IP == "" && fd.IP != "" {
				existing.IP = fd.IP
			}
			if existing.Location == "" && fd.SiteID != "" {
				existing.Location = fd.SiteID
			}
		}
		var hw map[string]interface{}
		_ = json.Unmarshal([]byte(fd.HardwareInfo), &hw)
		if osStr, ok := hw["os"].(string); ok && osStr != "" {
			existing.OSType = strings.ToLower(osStr)
		}
		if existing.CPUPercent == 0 {
			if v, ok := hw["cpu_percent"].(float64); ok {
				existing.CPUPercent = v
			}
		}
		if existing.RAMPercent == 0 {
			if v, ok := hw["mem_percent"].(float64); ok {
				existing.RAMPercent = v
			}
		}
		if existing.DiskPercent == 0 {
			if v, ok := hw["disk_percent"].(float64); ok {
				existing.DiskPercent = v
			}
		}
		deviceMap[key] = existing
	}
	return deviceMap
}

func resolveSmartDeviceProfile(deviceMap map[string]smartDeviceProfile, rawName, flag, firstHyp string, incID int) smartDeviceProfile {
	clean := strings.TrimSpace(rawName)
	if clean != "" && !strings.EqualFold(clean, "UNKNOWN-DEVICE") && !strings.EqualFold(clean, "UnknownDevice") && !strings.EqualFold(clean, "unknown-device") {
		if prof, ok := deviceMap[strings.ToLower(clean)]; ok {
			return prof
		}
		return smartDeviceProfile{
			Name: clean, IP: "10.20.0.1", Location: "Jakarta_Head_Office", Layer: 7, OSType: "windows", Online: true,
		}
	}
	flagUpper := strings.ToUpper(strings.TrimSpace(flag))
	hypUpper := strings.ToUpper(strings.TrimSpace(firstHyp))
	if strings.Contains(hypUpper, "PRINTER") || strings.Contains(hypUpper, "SPOOLER") {
		if prof, ok := deviceMap["pc-mkt-nuc"]; ok {
			return prof
		}
	}
	if flagUpper == "HIGH_LATENCY" || flagUpper == "PACKET_LOSS" || flagUpper == "PORT_CLOSED" || strings.Contains(hypUpper, "OFFLINE") {
		if prof, ok := deviceMap["auditor_probe"]; ok {
			return prof
		}
	}
	if strings.Contains(hypUpper, "ARP") || strings.Contains(hypUpper, "VLAN") {
		if prof, ok := deviceMap["linux-it-mkt-nuc12wsh-b"]; ok {
			return prof
		}
	}
	if strings.Contains(hypUpper, "REDIS") || strings.Contains(hypUpper, "CACHE") {
		if prof, ok := deviceMap["linux-it-itsm-vostro-5470"]; ok {
			return prof
		}
	}
	if strings.Contains(hypUpper, "TCP") || strings.Contains(hypUpper, "SOCKET") {
		if prof, ok := deviceMap["linux-pc-tms"]; ok {
			return prof
		}
	}
	rotation := []string{"pc-mkt-nuc", "linux-it-mkt-nuc12wsh-b", "linux-pc-tms", "linux-it-itsm-vostro-5470", "auditor_probe"}
	if prof, ok := deviceMap[rotation[incID%len(rotation)]]; ok {
		return prof
	}
	return smartDeviceProfile{
		Name: "PC-MKT-NUC", IP: "10.20.0.44", Location: "Jakarta_Head_Office", Layer: 7, OSType: "windows", Online: true,
	}
}

func loadVerifiedIncidentIDs(db *gorm.DB) map[int]bool {
	verifiedIncidents := make(map[int]bool)
	var verIDs []int
	_ = db.Raw(`SELECT DISTINCT incident_id FROM verification_logs WHERE UPPER(COALESCE(verification_status, '')) IN ('SUCCESS', 'PASSED', 'VERIFIED') AND incident_id IS NOT NULL`).Scan(&verIDs).Error
	for _, id := range verIDs {
		verifiedIncidents[id] = true
	}
	return verifiedIncidents
}

func buildSmartStreamKPI(items []SmartStreamItem) (gin.H, float64) {
	total := len(items)
	autoResolved := 0
	waitingHITL := 0
	failedCount := 0
	runningCount := 0
	var sumConf float64

	for _, it := range items {
		sumConf += it.Confidence
		switch it.Status {
		case "AUTO_RESOLVED":
			autoResolved++
		case "WAITING_APPROVAL":
			waitingHITL++
		case "FAILED":
			failedCount++
		default:
			runningCount++
		}
	}

	avgConf := 0.0
	if total > 0 {
		avgConf = math.Round((sumConf/float64(total))*10) / 10
	}
	return gin.H{
		"total": total, "auto_resolved": autoResolved, "waiting_hitl": waitingHITL,
		"playbook_running": runningCount, "failed": failedCount, "avg_confidence": avgConf,
	}, avgConf
}
