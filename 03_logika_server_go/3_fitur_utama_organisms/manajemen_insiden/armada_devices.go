package incident

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetDevices(c *gin.Context) {
	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:devices").Result(); err == nil && cachedVal != "" {
			c.Data(http.StatusOK, "application/json", []byte(cachedVal))
			return
		}
	}

	type DeviceRow struct {
		PCName       string    `gorm:"column:pc_name" json:"name"`
		SiteID       string    `gorm:"column:site_id" json:"site_id"`
		Status       string    `gorm:"column:status" json:"status"`
		IP           string    `gorm:"column:ip" json:"ip"`
		RustdeskID   string    `gorm:"column:rustdesk_id" json:"rustdesk_id"`
		LastSeen     time.Time `gorm:"column:last_seen" json:"last_seen"`
		OSVersion    string    `gorm:"column:os_version" json:"os_version"`
		Online       bool      `gorm:"column:online" json:"online"`
		SiteName     string    `gorm:"column:site_name" json:"site_name"`
		SiteGateway  string    `gorm:"column:site_gateway" json:"site_gateway"`
		OSILayer     int       `gorm:"column:osi_layer" json:"osi_layer"`
		HardwareInfo string    `gorm:"column:hardware_info" json:"hardware_info"`
	}

	var devices []DeviceRow
	if h.db != nil {
		if err := h.db.Table("fleet_devices fd").
			Select("fd.pc_name, COALESCE(NULLIF(fd.site_id, ''), fs.site_id, 'HQ') as site_id, fd.status, COALESCE(NULLIF(fd.ip, ''), d.ip) as ip, COALESCE(fd.rustdesk_id, '') as rustdesk_id, fd.last_seen, fd.os_version, fd.online, COALESCE(fs.site_name, 'Kantor Pusat - NUC') as site_name, COALESCE(fs.router_ip, '10.20.0.1') as site_gateway, fd.osi_layer, fd.hardware_info::text").
			Joins("LEFT JOIN fleet_sites fs ON fd.site_id = fs.site_id AND fs.deleted_at IS NULL").
			Joins("LEFT JOIN devices d ON fd.pc_name = d.name").
			Where("fd.deleted_at IS NULL").
			Order("fd.last_seen DESC").
			Scan(&devices).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
			return
		}
	} else {
		devices = []DeviceRow{}
	}

	// Batch load telemetry for all devices
	var pcNames []string
	for _, dev := range devices {
		pcNames = append(pcNames, dev.PCName)
	}

	type MetricRow struct {
		DeviceName  string  `gorm:"column:device_name"`
		MetricType  string  `gorm:"column:metric_type"`
		MetricValue float64 `gorm:"column:metric_value"`
		Metadata    string  `gorm:"column:metadata"`
	}
	var metrics []MetricRow
	metricMap := make(map[string]map[string]float64)

	if len(pcNames) > 0 {
		h.db.Raw(`
			SELECT DISTINCT ON (device_name, metric_type) device_name, metric_type, metric_value, metadata
			FROM telemetry_logs
			WHERE device_name IN ? AND metric_type IN ('cpu_percent','memory_percent','disk','http_telemetry')
			ORDER BY device_name, metric_type, timestamp DESC
		`, pcNames).Scan(&metrics)

		for _, m := range metrics {
			if metricMap[m.DeviceName] == nil {
				metricMap[m.DeviceName] = make(map[string]float64)
			}

			if m.MetricType == "http_telemetry" {
				if m.Metadata != "" {
					var meta map[string]interface{}
					if err := json.Unmarshal([]byte(m.Metadata), &meta); err == nil {
						if d, ok := meta["data"].(map[string]interface{}); ok {
							if v, ok := d["cpu_percent"].(float64); ok {
								metricMap[m.DeviceName]["cpu_percent"] = v
							}
							if v, ok := d["memory_percent"].(float64); ok {
								metricMap[m.DeviceName]["memory_percent"] = v
							}
							if v, ok := d["disk_percent"].(float64); ok {
								metricMap[m.DeviceName]["disk"] = v
							}
						}
					}
				}
			} else {
				metricMap[m.DeviceName][m.MetricType] = m.MetricValue
			}
		}
	}

	// Build enriched response with latest telemetry metrics
	type EnrichedDevice struct {
		Name         string                 `json:"name"`
		PCName       string                 `json:"pc_name"`
		Hostname     string                 `json:"hostname"`
		IP           string                 `json:"ip"`
		RustdeskID   string                 `json:"rustdesk_id"`
		Status       string                 `json:"status"`
		Layer        int                    `json:"layer"`
		SiteID       string                 `json:"site_id"`
		Site         string                 `json:"site"`
		Location     string                 `json:"location"`
		Gateway      string                 `json:"gateway"`
		CPU          float64                `json:"cpu"`
		RAM          float64                `json:"ram"`
		Disk         float64                `json:"disk"`
		LastSeen     string                 `json:"last_seen"`
		Online       bool                   `json:"online"`
		OSType       string                 `json:"os_type"`
		MAC          string                 `json:"mac"`
		Vendor       string                 `json:"vendor"`
		Subnet       string                 `json:"subnet"`
		DNS          string                 `json:"dns"`
		Uptime       int64                  `json:"uptime"`
		Latency      int                    `json:"latency"`
		PacketLoss   float64                `json:"packet_loss"`
		Version      string                 `json:"version"`
		AgentVersion string                 `json:"agent_version"`
		HardwareInfo map[string]interface{} `json:"hardware_info"`
	}

	var enriched []EnrichedDevice
	for _, dev := range devices {
		// Determine if online: last_seen within 90 seconds
		isOnline := time.Since(dev.LastSeen) < 90*time.Second
		statusStr := dev.Status
		if isOnline {
			statusStr = "ONLINE"
		} else {
			statusStr = "OFFLINE"
		}

		// Detect OS type from pc_name prefix
		osType := "windows"
		if len(dev.PCName) >= 6 && dev.PCName[:6] == "LINUX-" {
			osType = "linux"
		}

		// Fetch mapped telemetry metrics
		devMetrics := metricMap[dev.PCName]
		var cpu, ram, disk float64
		if devMetrics != nil {
			cpu = devMetrics["cpu_percent"]
			ram = devMetrics["memory_percent"]
			disk = devMetrics["disk"]
		}

		// Parse HardwareInfo JSON
		var hwMap map[string]interface{}
		if dev.HardwareInfo != "" {
			_ = json.Unmarshal([]byte(dev.HardwareInfo), &hwMap)
		}
		if hwMap == nil {
			hwMap = make(map[string]interface{})
		}

		mac := ""
		gw := dev.SiteGateway
		dns := ""
		subnet := "255.255.255.0"
		vendor := "Enterprise PC"
		latency := 5
		pktLoss := 0.0

		if cpu == 0 {
			if v, ok := hwMap["cpu_percent"].(float64); ok {
				cpu = v
			}
			if v, ok := hwMap["cpu_usage"].(float64); ok && cpu == 0 {
				cpu = v
			}
		}
		if ram == 0 {
			if v, ok := hwMap["mem_percent"].(float64); ok {
				ram = v
			}
			if v, ok := hwMap["ram_usage"].(float64); ok && ram == 0 {
				ram = v
			}
		}
		if disk == 0 {
			if v, ok := hwMap["disk_percent"].(float64); ok {
				disk = v
			}
			if v, ok := hwMap["disk_usage"].(float64); ok && disk == 0 {
				disk = v
			}
		}

		if gTop, ok := hwMap["gateway"].(string); ok && gTop != "" {
			gw = gTop
		}
		for _, netKey := range []string{"network", "network_advanced"} {
			if netInfo, ok := hwMap[netKey].(map[string]interface{}); ok {
				if m, ok := netInfo["mac"].(string); ok && m != "" {
					mac = m
				}
				if g, ok := netInfo["gateway"].(string); ok && g != "" {
					gw = g
				}
				if d, ok := netInfo["dns"].(string); ok && d != "" {
					dns = d
				}
				if s, ok := netInfo["subnet"].(string); ok && s != "" {
					subnet = s
				}
				if l, ok := netInfo["ping_latency_ms"].(float64); ok && l >= 0 {
					latency = int(l)
				}
				if p, ok := netInfo["packet_loss_pct"].(float64); ok && p >= 0 {
					pktLoss = p
				}
			}
		}

		if osVal, ok := hwMap["os"].(string); ok && osVal != "" {
			if strings.EqualFold(osVal, "linux") {
				osType = "linux"
				vendor = "Linux Workstation"
			} else {
				vendor = "Intel / Windows NUC"
			}
		}

		ipAddr := dev.IP
		if ipAddr == "" {
			if hwIP, ok := hwMap["ip"].(string); ok && hwIP != "" {
				ipAddr = hwIP
			}
		}
		locationName := dev.SiteName
		if locationName == "" {
			locationName = "Kantor Pusat - NUC"
		}

		layer := dev.OSILayer
		if layer == 0 {
			layer = 1
		}

		agentVer := "v2.0.0-Go"
		if v, ok := hwMap["agent_version"].(string); ok && v != "" {
			agentVer = v
		} else if dev.OSVersion != "" && strings.HasPrefix(dev.OSVersion, "v") {
			agentVer = dev.OSVersion
		}

		enriched = append(enriched, EnrichedDevice{
			Name:         dev.PCName,
			PCName:       dev.PCName,
			Hostname:     dev.PCName,
			IP:           ipAddr,
			RustdeskID:   dev.RustdeskID,
			Status:       statusStr,
			Layer:        layer,
			SiteID:       dev.SiteID,
			Site:         locationName,
			Location:     locationName,
			Gateway:      gw,
			CPU:          cpu,
			RAM:          ram,
			Disk:         disk,
			LastSeen:     dev.LastSeen.Format(time.RFC3339),
			Online:       isOnline,
			OSType:       osType,
			MAC:          mac,
			Vendor:       vendor,
			Subnet:       subnet,
			DNS:          dns,
			Uptime:       time.Now().Unix() - dev.LastSeen.Unix(),
			Latency:      latency,
			PacketLoss:   pktLoss,
			Version:      agentVer,
			AgentVersion: agentVer,
			HardwareInfo: hwMap,
		})
	}

	if enriched == nil {
		enriched = []EnrichedDevice{}
	}

	if h.rdb != nil {
		if bytesVal, errJson := json.Marshal(enriched); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:devices", string(bytesVal), 15*time.Second)
		}
	}

	c.JSON(http.StatusOK, enriched)
}
