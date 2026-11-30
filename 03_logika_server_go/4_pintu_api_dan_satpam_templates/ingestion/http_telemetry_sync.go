package ingestion

import (
	"encoding/json"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"strconv"
	"strings"
	"time"
)

func enrichFleetDeviceFromHTTPTelemetry(body []byte, remoteIP string) {
	var item TelemetryItem
	if err := json.Unmarshal(body, &item); err == nil && item.Agent != "" {
		var rustdeskID string
		var rustdeskRunning bool
		var anydeskID string

		rd, _ := item.Metadata["rustdesk"].(map[string]interface{})
		if rd == nil && item.Data != nil {
			rd, _ = item.Data["rustdesk"].(map[string]interface{})
		}
		if rd != nil {
			rustdeskID, _ = rd["id"].(string)
			rustdeskRunning, _ = rd["running"].(bool)
		}

		ad, _ := item.Metadata["anydesk"].(map[string]interface{})
		if ad == nil && item.Data != nil {
			ad, _ = item.Data["anydesk"].(map[string]interface{})
		}
		if ad != nil {
			anydeskID, _ = ad["id"].(string)
		}

		hostname := item.Agent
		ip := item.IPAddress
		if ip == "" {
			ip = remoteIP
		}
		telVer := item.SchemaVersion
		if telVer == "" {
			telVer, _ = item.Data["agent_version"].(string)
		}

		agentCollectedAt := time.Now()
		if item.Timestamp != "" {
			if tsInt, err2 := strconv.ParseInt(item.Timestamp, 10, 64); err2 == nil {
				agentCollectedAt = time.Unix(tsInt, 0)
			}
		}

		osVersion := ""
		hwRaw, _ := item.Data["hardware_info"].(map[string]interface{})
		if hwRaw != nil {
			osVersion, _ = hwRaw["os_version"].(string)
			if ip == "" {
				if netMap, ok := hwRaw["network"].(map[string]interface{}); ok {
					ip, _ = netMap["ip"].(string)
				}
			}
		}
		if osVersion == "" {
			osVersion, _ = item.Data["os_version"].(string)
		}

		osName := "Windows"
		if item.Metadata != nil {
			if o, ok := item.Metadata["os"].(string); ok && o != "" {
				osName = o
			}
		}
		if osName == "Windows" && item.Data != nil {
			if o, ok := item.Data["os"].(string); ok && o != "" {
				osName = o
			}
		}
		if strings.ToLower(osName) == "linux" {
			osName = "Linux"
		} else if strings.ToLower(osName) == "darwin" {
			osName = "macOS"
		}

		hwInfo := map[string]interface{}{
			"ip":            ip,
			"hostname":      hostname,
			"os":            osName,
			"os_version":    osVersion,
			"anydesk_id":    anydeskID,
			"rustdesk_id":   rustdeskID,
			"agent_version": telVer,
			"agent_build":   "05_SIAP_DISTRIBUSI",
		}
		if hwRaw != nil {
			for k, v := range hwRaw {
				hwInfo[k] = v
			}
		} else {
			// For Linux agents, the fields are placed directly at the root of item.Data
			for k, v := range item.Data {
				hwInfo[k] = v
			}
			// Map network_advanced to network for dashboard compatibility
			if netAdv, ok := item.Data["network_advanced"]; ok {
				hwInfo["network"] = netAdv
			}
			// Map deep_telemetry to service_status and apps for Linux dashboard parity
			if dt, ok := item.Data["deep_telemetry"].(map[string]interface{}); ok {
				if linuxServices, ok := dt["linux_services"].(map[string]interface{}); ok {
					serviceStatus := make(map[string]interface{})
					for sname, sdet := range linuxServices {
						if detMap, ok2 := sdet.(map[string]interface{}); ok2 {
							if status, ok3 := detMap["status"].(string); ok3 {
								if status == "active" {
									serviceStatus[sname] = "Running"
								} else {
									serviceStatus[sname] = "Stopped"
								}
							}
						}
					}
					hwInfo["service_status"] = serviceStatus
				}

				if topProcs, ok := dt["top_processes"].([]interface{}); ok {
					var apps []map[string]interface{}
					for _, p := range topProcs {
						if procMap, ok2 := p.(map[string]interface{}); ok2 {
							apps = append(apps, map[string]interface{}{
								"Id":              procMap["pid"],
								"Name":            procMap["name"],
								"MainWindowTitle": procMap["name"],
							})
						}
					}
					if len(apps) > 0 {
						hwInfo["apps"] = apps
					}
				}
			}
		}
		hwInfo["ip"] = ip
		hwInfo["agent_version"] = telVer
		hwInfo["agent_build"] = "05_SIAP_DISTRIBUSI"
		hwBytes, _ := json.Marshal(hwInfo)

		_ = database.DB.Exec(`UPDATE fleet_devices SET
			agent_collected_at = ?,
			online = true,
			ip = ?,
			hostname = ?,
			telemetry_version = ?,
			os_version = ?,
			rustdesk_id = ?,
			rustdesk_running = ?,
			hardware_info = ?
			WHERE pc_name = ?`,
			agentCollectedAt, ip, hostname, telVer, osVersion,
			rustdeskID, rustdeskRunning, string(hwBytes), item.Agent)
	}
}
