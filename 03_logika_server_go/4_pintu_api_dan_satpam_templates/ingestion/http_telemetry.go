package ingestion

import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func handleHTTPTelemetryEvent(w http.ResponseWriter, r *http.Request) {
	// [K-03/S-05] CORS: restrict to configured origin only, never wildcard.
	allowedOrigin := os.Getenv("AGENT_ALLOWED_ORIGIN")
	if allowedOrigin == "" {
		allowedOrigin = "null" // block cross-origin by default; override via env
	}
	origin := r.Header.Get("Origin")
	if origin == allowedOrigin || origin == "" {
		w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
	}
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	// [K-03] Require Authorization header — empty or missing → 401 (fail-closed, P8).
	// [K-01] Literal fallback key removed. Expected token is derived from per-device
	// securityKey loaded at runtime; NOT from a hardcoded constant.
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized","message":"Authorization header required"}`))
		return
	}
	expectedToken := []byte("Bearer " + string(securityKey))
	providedToken := []byte(authHeader)
	// [K-03] constant-time comparison to prevent timing oracle.
	if !hmac.Equal(expectedToken, providedToken) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized","message":"Invalid token"}`))
		return
	}

	// [T-16] Limit body to 1 MB to prevent resource exhaustion.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	body, err := io.ReadAll(r.Body)
	if err != nil {
		// Includes http.ErrBodyReadAfterClose and MaxBytesError (413).
		if strings.Contains(err.Error(), "http: request body too large") {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = w.Write([]byte(`{"error":"Request Entity Too Large"}`))
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}

	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	// Try to get target agent / PC name
	pcName, _ := data["pc_name"].(string)
	if pcName == "" {
		pcName, _ = data["agent_id"].(string)
	}
	if pcName == "" {
		pcName = "unknown-device"
	}

	// Phase 3 Hardening: OpenTelemetry Trace Context & SLA Pipeline
	traceID := r.Header.Get("X-Trace-Id")
	if traceID != "" {
		data["trace_id"] = traceID
		data["span_id"] = r.Header.Get("X-Span-Id")
		data["agent_timestamp"] = r.Header.Get("X-Agent-Timestamp")
		data["ingestion_timestamp"] = fmt.Sprintf("%d", time.Now().UnixNano())
	}

	// Setup values to save to telemetry_logs
	metricType := "http_telemetry"
	var metricVal float64 = 1.0

	path := r.URL.Path
	if strings.Contains(path, "activity") {
		metricType = "active_app"
	} else if strings.Contains(path, "issues") {
		metricType = "browser_issue"
		// If severe, trigger incident workflow (ignore NOTIFICATION telemetry/ACK events to prevent infinite loop)
		sev, _ := data["severity"].(string)
		desc, _ := data["details"].(string)
		evType, _ := data["type"].(string)
		isNotifEvent := strings.Contains(strings.ToUpper(evType), "NOTIFICATION") || strings.Contains(strings.ToUpper(evType), "ACK")
		if (strings.ToUpper(sev) == "HIGH" || strings.ToUpper(sev) == "CRITICAL") && !isNotifEvent {
			DefaultIncidentService.TriggerIncidentWorkflow(pcName, strings.ToUpper(sev), desc)
		}
	} else if strings.Contains(path, "browser-events") {
		metricType = "web_activity"
		if lat, ok := data["load_time_ms"].(float64); ok {
			metricVal = lat
		}

		// Domain blacklist/whitelist validation filter for anomaly detection
		urlStr, _ := data["url"].(string)
		if urlStr != "" {
			domain := urlStr
			if strings.Contains(domain, "://") {
				parts := strings.Split(domain, "://")
				if len(parts) > 1 {
					domain = parts[1]
				}
			}
			if strings.Contains(domain, "/") {
				domain = strings.Split(domain, "/")[0]
			}
			if strings.Contains(domain, ":") {
				domain = strings.Split(domain, ":")[0]
			}
			domain = strings.ToLower(strings.TrimSpace(domain))

			blacklist := []string{"malware", "phishing", "torrent", "exploit", "hack", "bypass", "unauthorized-download"}
			isBlacklisted := false
			for _, b := range blacklist {
				if strings.Contains(domain, b) {
					isBlacklisted = true
					break
				}
			}

			if isBlacklisted {
				fmt.Printf("[WEB ANOMALY] Blacklisted domain visited on %s: %s\n", pcName, domain)
				data["anomaly"] = true
				data["anomaly_reason"] = "Blacklisted domain keyword matched: " + domain
				metricVal = 999.0 // High anomaly flag value
				DefaultIncidentService.TriggerIncidentWorkflow(pcName, "HIGH", fmt.Sprintf("Suspicious web browsing anomaly: Device %s visited blacklisted domain: %s", pcName, domain))
			}
		}
	}

	metaBytes, _ := json.Marshal(data)

	// Auto-register device to prevent foreign key constraint violations
	remoteIP := r.Header.Get("X-Forwarded-For")
	if remoteIP == "" {
		remoteIP = strings.Split(r.RemoteAddr, ":")[0]
	}
	_ = database.DB.Exec(`
		INSERT INTO devices (name, ip, layer, status) 
		VALUES (?, ?, 1, 'ONLINE')
		ON CONFLICT (name) DO UPDATE SET ip = EXCLUDED.ip, status = 'ONLINE'
	`, pcName, remoteIP)

	_ = database.DB.Exec(`
		INSERT INTO fleet_devices (pc_name, status, is_approved, last_seen)
		VALUES (?, 'ACTIVE', true, NOW())
		ON CONFLICT (pc_name) DO UPDATE SET last_seen = NOW(), status = 'ACTIVE'
	`, pcName)

	enrichFleetDeviceFromHTTPTelemetry(body, remoteIP)

	_ = database.DB.Exec(`
		INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id)
		VALUES (?, ?, ?, ?, ?)
	`, pcName, metricType, metricVal, string(metaBytes), "default_tenant")

	// Also publish to Redis if available so the live dashboard receives updates
	if redisClient != nil {
		pubPayload := map[string]interface{}{
			"event": "live_telemetry",
			"data":  data,
			"path":  path,
		}
		pubBytes, _ := json.Marshal(pubPayload)
		_ = redisClient.Publish(ctx, "telemetry_channel", string(pubBytes)).Err()
	}

	// FIX-01: Relay active_app telemetry to Dashboard Server /api/activity
	if metricType == "active_app" || strings.Contains(path, "activity") {
		go func(pData map[string]interface{}) {
			payloadBytes, err := json.Marshal(pData)
			if err != nil {
				return
			}
			client := &http.Client{Timeout: 3 * time.Second}
			for _, targetPort := range []string{"80", "9999"} {
				req, err := http.NewRequest("POST", "http://127.0.0.1:"+targetPort+"/api/activity", bytes.NewBuffer(payloadBytes))
				if err == nil {
					req.Header.Set("Content-Type", "application/json")
					resp, err := client.Do(req)
					if err == nil {
						resp.Body.Close()
						break
					}
				}
			}
		}(data)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"SUCCESS"}`))
}
