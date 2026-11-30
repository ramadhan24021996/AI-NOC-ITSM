package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/go-redis/redis/v8"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"strconv"
	"strings"
	"time"
)

func processEventItem(item TelemetryItem) {
	// Sequence ordering lock per device name
	lock := getDeviceLock(item.Agent)
	lock.Lock()
	defer lock.Unlock()

	// Enforce Agent 05 version checks for ALL packets from non-auditor devices
	if !isVersionAllowed(item) {
		fmt.Printf(" [INGESTOR BLOCKED] Rejected telemetry from %s — unsupported agent version (agent_version: %s, schema: %s)\n",
			item.Agent, getAgentVersionString(item), item.SchemaVersion)
		return
	}

	// 1. Device Registration checks
	// Always check fleet_devices directly in DB to handle cases where a device
	// was manually deleted from fleet_devices via the dashboard (cache becomes stale).
	registeredDevicesCacheMu.RLock()
	registered := registeredDevicesCache[item.Agent]
	registeredDevicesCacheMu.RUnlock()

	if !registered {
		var devExists int64
		database.DB.Table("devices").Where("name = ?", item.Agent).Count(&devExists)
		if devExists == 0 {

			layerInt := 0
			if lFloat, ok := item.Layer.(float64); ok {
				layerInt = int(lFloat)
			} else if lStr, ok := item.Layer.(string); ok {
				layerInt, _ = strconv.Atoi(lStr)
			}

			loc := item.Location
			if loc == "" {
				loc = item.SiteID
			}
			metaBytes, _ := json.Marshal(item.Metadata)

			devStatus := "FAULTY"
			if strings.ToUpper(item.Status) == "OK" || strings.ToUpper(item.Status) == "ONLINE" {
				devStatus = "ONLINE"
			}

			err := database.DB.Exec("INSERT INTO devices (name, ip, layer, location, status, metadata) VALUES (?, ?, ?, ?, ?, ?)",
				item.Agent, item.IPAddress, layerInt, loc, devStatus, string(metaBytes)).Error
			if err == nil {
				fmt.Printf(" [INGESTOR DB] Registered new device: %s\n", item.Agent)
			} else {
				fmt.Printf(" [INGESTOR DB ERROR] Registration error for %s: %v\n", item.Agent, err)
			}
		}

		// ALWAYS ensure device is in fleet_devices, independent of the devices table check.
		// This prevents FK violations when pc_name is missing from fleet_devices
		// (e.g. after a manual delete via dashboard).
		{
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

			hwInfo := map[string]interface{}{
				"ip":          item.IPAddress,
				"os":          "Windows",
				"hostname":    item.Agent,
				"anydesk_id":  anydeskID,
				"rustdesk_id": rustdeskID,
			}
			hwBytes, _ := json.Marshal(hwInfo)

			var fleetDevExists int64
			database.DB.Table("fleet_devices").Where("pc_name = ?", item.Agent).Count(&fleetDevExists)
			if fleetDevExists == 0 {
				database.DB.Exec("INSERT INTO fleet_devices (pc_name, site_id, status, is_approved, hardware_info, last_seen, rustdesk_id, rustdesk_running) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
					item.Agent, nil, "ACTIVE", true, string(hwBytes), time.Now(), rustdeskID, rustdeskRunning)
				fmt.Printf(" [INGESTOR DB] Auto-registered fleet device for remote access: %s\n", item.Agent)
			}
		}

		registeredDevicesCacheMu.Lock()
		registeredDevicesCache[item.Agent] = true
		registeredDevicesCacheMu.Unlock()
	}

	// 2. Dead Man Switch registration
	deviceLastSeenMu.Lock()
	deviceLastSeen[item.Agent] = time.Now()
	deviceLastSeenMu.Unlock()

	// 3. Keep device status ONLINE
	deviceStatusCacheMu.RLock()
	status := deviceStatusCache[item.Agent]
	deviceStatusCacheMu.RUnlock()

	if status != "ONLINE" {
		database.DB.Exec("UPDATE devices SET status = 'ONLINE' WHERE name = ? AND status != 'ONLINE'", item.Agent)
		deviceStatusCacheMu.Lock()
		deviceStatusCache[item.Agent] = "ONLINE"
		deviceStatusCacheMu.Unlock()
		fmt.Printf(" [INGESTOR DB] Restored device status to ONLINE for: %s\n", item.Agent)
	}

	// Auto-update fleet_devices: dedicated scalar columns + full hardware_info JSONB
	{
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

		// Extract scalable scalar fields from agent payload
		hostname := item.Agent
		ip := item.IPAddress
		telVer := item.SchemaVersion
		if telVer == "" {
			telVer, _ = item.Data["agent_version"].(string)
		}

		// agent_collected_at: timestamp when data was actually collected on the PC
		agentCollectedAt := time.Now() // fallback = now
		if item.Timestamp != "" {
			if tsInt, err2 := strconv.ParseInt(item.Timestamp, 10, 64); err2 == nil {
				agentCollectedAt = time.Unix(tsInt, 0)
			}
		}

		// OS version from hardware_info (sent by new agent)
		osVersion := ""
		hwRaw, _ := item.Data["hardware_info"].(map[string]interface{})
		if hwRaw != nil {
			osVersion, _ = hwRaw["os_version"].(string)
			// Extract ip from hardware_info.network.ip if not in payload root
			if ip == "" {
				if netMap, ok := hwRaw["network"].(map[string]interface{}); ok {
					ip, _ = netMap["ip"].(string)
				}
			}
		}
		if osVersion == "" {
			osVersion, _ = item.Data["os_version"].(string)
		}

		// Build full hardware_info JSONB (merged: agent hardware_info + top-level fields)
		hwInfo := map[string]interface{}{
			"ip":          ip,
			"hostname":    hostname,
			"os":          "Windows",
			"os_version":  osVersion,
			"anydesk_id":  anydeskID,
			"rustdesk_id": rustdeskID,
		}
		// If agent sent complete hardware_info, use it directly (richer data)
		if hwRaw != nil {
			for k, v := range hwRaw {
				hwInfo[k] = v
			}
			// Always ensure ip at top level
			hwInfo["ip"] = ip
		} else {
			// Legacy agent: enrich with whatever we can pull from Data
			if cpu, ok := item.Data["cpu"]; ok {
				hwInfo["cpu_usage"] = cpu
				hwInfo["cpu_percent"] = cpu
			}
			if ram, ok := item.Data["ram"]; ok {
				hwInfo["ram_usage"] = ram
				hwInfo["mem_percent"] = ram
			}
			if disk, ok := item.Data["disk"]; ok {
				hwInfo["disk_usage"] = disk
				hwInfo["disk_percent"] = disk
			}
			if rd != nil {
				hwInfo["rustdesk"] = map[string]interface{}{"id": rustdeskID, "running": rustdeskRunning}
			}
			if ad != nil {
				hwInfo["anydesk"] = map[string]interface{}{"id": anydeskID}
			}
		}
		hwBytes, _ := json.Marshal(hwInfo)

		// online = seen within last 3 minutes
		isOnline := true

		metaBytes, _ := json.Marshal(item.Metadata)
		if ip != "" {
			database.DB.Exec("UPDATE devices SET ip = ?, metadata = ? WHERE name = ?", ip, string(metaBytes), item.Agent)
			database.DB.Exec(`UPDATE fleet_devices SET
				last_seen = NOW(),
				agent_collected_at = ?,
				status = 'ACTIVE',
				online = ?,
				ip = ?,
				hostname = ?,
				telemetry_version = ?,
				os_version = ?,
				rustdesk_id = ?,
				rustdesk_running = ?,
				hardware_info = ?
				WHERE pc_name = ?`,
				agentCollectedAt, isOnline, ip, hostname, telVer, osVersion,
				rustdeskID, rustdeskRunning, string(hwBytes), item.Agent)
		} else {
			database.DB.Exec("UPDATE devices SET metadata = ? WHERE name = ?", string(metaBytes), item.Agent)
			database.DB.Exec(`UPDATE fleet_devices SET
				last_seen = NOW(),
				agent_collected_at = ?,
				status = 'ACTIVE',
				online = ?,
				hostname = ?,
				telemetry_version = ?,
				os_version = ?,
				rustdesk_id = ?,
				rustdesk_running = ?,
				hardware_info = ?
				WHERE pc_name = ?`,
				agentCollectedAt, isOnline, hostname, telVer, osVersion,
				rustdeskID, rustdeskRunning, string(hwBytes), item.Agent)
		}
	}
}

// helpers
func checkRateLimit(ip string) bool {
	if redisClient == nil {
		return true
	}
	key := fmt.Sprintf("rate_limit:%s", ip)
	now := time.Now().UnixNano()
	nowSec := float64(now) / 1e9

	pipe := redisClient.TxPipeline()
	pipe.ZAdd(ctx, key, &redis.Z{Score: nowSec, Member: strconv.FormatInt(now, 10)})
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatFloat(nowSec-60.0, 'f', 6, 64))
	pipe.ZCard(ctx, key)
	pipe.Expire(ctx, key, 60*time.Second)

	res, err := pipe.Exec(ctx)
	if err != nil {
		return true
	}

	cardRes, ok := res[2].(*redis.IntCmd)
	if ok {
		count := cardRes.Val()
		return count <= 60
	}
	return true
}
