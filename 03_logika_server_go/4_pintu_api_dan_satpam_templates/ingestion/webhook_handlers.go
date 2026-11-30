package ingestion

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func ensureDeviceRegistered(item TelemetryItem) {
	if item.Agent == "" {
		return
	}

	// Do NOT use memory cache as early-return guard.
	// The cache can be stale if a device was manually deleted from fleet_devices
	// via the dashboard. Always do a DB check for fleet_devices.

	// Prepare metadata (fall back to data field if metadata is empty)
	meta := item.Metadata
	if len(meta) == 0 && len(item.Data) > 0 {
		meta = item.Data
	}

	// 1. Ensure device exists in `devices` table
	var devExists int64
	database.DB.Table("devices").Where("name = ?", item.Agent).Count(&devExists)
	if devExists == 0 {
		layerInt := 0
		if lFloat, ok := item.Layer.(float64); ok {
			layerInt = int(lFloat)
		} else if lStr, ok := item.Layer.(string); ok {
			layerInt, _ = strconv.Atoi(lStr)
		} else if lInt, ok := item.Layer.(int); ok {
			layerInt = lInt
		}

		loc := item.Location
		if loc == "" {
			loc = item.SiteID
		}

		metaBytes, _ := json.Marshal(meta)
		devStatus := "ONLINE" // Default to ONLINE since it's active telemetry

		err := database.DB.Exec("INSERT INTO devices (name, ip, layer, location, status, metadata) VALUES (?, ?, ?, ?, ?, ?)",
			item.Agent, item.IPAddress, layerInt, loc, devStatus, string(metaBytes)).Error
		if err == nil {
			fmt.Printf(" [INGESTOR DB] Auto-registered device from alert flow: %s\n", item.Agent)
		} else {
			fmt.Printf(" [INGESTOR DB ERROR] Registration error for %s in alert flow: %v\n", item.Agent, err)
		}
	}

	// 2. ALWAYS ensure device exists in `fleet_devices` (independent of `devices` table check).
	// This handles the case where a device is deleted from fleet_devices via the dashboard.
	var rustdeskID string
	var rustdeskRunning bool
	var anydeskID string

	var rd, ad map[string]interface{}
	if item.Metadata != nil {
		rd, _ = item.Metadata["rustdesk"].(map[string]interface{})
		ad, _ = item.Metadata["anydesk"].(map[string]interface{})
	}
	if rd == nil && item.Data != nil {
		rd, _ = item.Data["rustdesk"].(map[string]interface{})
	}
	if ad == nil && item.Data != nil {
		ad, _ = item.Data["anydesk"].(map[string]interface{})
	}
	if rd != nil {
		rustdeskID, _ = rd["id"].(string)
		rustdeskRunning, _ = rd["running"].(bool)
	}
	if ad != nil {
		anydeskID, _ = ad["id"].(string)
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
		"ip":          item.IPAddress,
		"os":          osName,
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
		fmt.Printf(" [INGESTOR DB] Auto-registered fleet device for remote access in alert flow: %s\n", item.Agent)
	} else {
		// Update last_seen and status even if already registered
		database.DB.Exec("UPDATE fleet_devices SET last_seen = NOW(), status = 'ACTIVE' WHERE pc_name = ?", item.Agent)
	}

	registeredDevicesCacheMu.Lock()
	registeredDevicesCache[item.Agent] = true
	registeredDevicesCacheMu.Unlock()
}

// authorizeWebhook enforces [K-03] auth for machine webhooks (Netdata/Topology).
// Token comes from WEBHOOK_TOKEN env, sent as "Authorization: Bearer <token>"
// or "X-Webhook-Token". Empty WEBHOOK_TOKEN => reject all (fail-closed, P8).
// Caps body at 1 MB [T-16]; no wildcard CORS [S-05].
func authorizeWebhook(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return false
	}
	expected := os.Getenv("WEBHOOK_TOKEN")
	provided := r.Header.Get("X-Webhook-Token")
	if provided == "" {
		provided = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if expected == "" || provided == "" ||
		subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	return true
}

func handleNetdataWebhook(w http.ResponseWriter, r *http.Request) {
	if !authorizeWebhook(w, r) {
		return
	}

	ipAddr, _, _ := net.SplitHostPort(r.RemoteAddr)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Parse Webhook payload
	telemetryItem, err := ParseNetdataPayload(body, ipAddr)
	if err != nil {
		fmt.Printf(" [INGESTOR ERROR] Failed to parse Netdata webhook: %v\n", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// Push to NATS
	if natsConn != nil {
		telemetryBytes, _ := json.Marshal(telemetryItem)
		_, err = natsJS.Publish("telemetry.netdata", telemetryBytes)
		if err != nil {
			fmt.Printf(" [INGESTOR ERROR] Failed to publish Netdata Telemetry: %v\n", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Printf(" [INGESTOR INFO] Processed Netdata Webhook for Host: %s, Alarm: %s\n", telemetryItem.Agent, telemetryItem.Description)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"success"}`))
}

func handleTopologyWebhook(w http.ResponseWriter, r *http.Request) {
	if !authorizeWebhook(w, r) {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Parse Topology payload
	telemetryItem, err := ParseTopologyPayload(body)
	if err != nil {
		// Just ignore non-established connections silently
		if err.Error() == "ignoring non-established connection" {
			w.WriteHeader(http.StatusOK)
			return
		}
		fmt.Printf(" [INGESTOR ERROR] Failed to parse Topology webhook: %v\n", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// Push to NATS
	if natsConn != nil {
		telemetryBytes, _ := json.Marshal(telemetryItem)
		_, err = natsJS.Publish("telemetry.topology", telemetryBytes)
		if err != nil {
			fmt.Printf(" [INGESTOR ERROR] Failed to publish Topology Telemetry: %v\n", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Printf(" [INGESTOR INFO] Processed Dynamic Topology Edge: %s -> %s\n", telemetryItem.Metadata["source_component"], telemetryItem.Metadata["target_component"])
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"success"}`))
}
