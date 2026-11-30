package ingestion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func serveHTTPDispatcher() {
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy","service":"OSI Ingestion Server"}`))
	})

	// DedupFilter stats endpoint — dipantau oleh Grafana/Dashboard
	mux.HandleFunc("/health/dedup", func(w http.ResponseWriter, r *http.Request) {
		active, suppressed := globalDedupFilter.Stats()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":              "ok",
			"active_fingerprints": active,
			"total_suppressed":    suppressed,
			"dedup_window_sec":    dedupWindowSec,
		})
	})

	mux.HandleFunc("/telemetry", handleHTTPTelemetryEvent)
	mux.HandleFunc("/api/telemetry", handleHTTPTelemetryEvent)
	mux.HandleFunc("/ingest", handleHTTPTelemetryEvent) // Linux agent uses /ingest
	mux.HandleFunc("/api/ingest", handleHTTPTelemetryEvent)
	mux.HandleFunc("/api/v1/netdata", handleNetdataWebhook)   // Netdata Anomaly Endpoint
	mux.HandleFunc("/api/v1/topology", handleTopologyWebhook) // Auto-Discovery Endpoint
	mux.HandleFunc("/activity", handleHTTPTelemetryEvent)
	mux.HandleFunc("/api/activity", handleHTTPTelemetryEvent)
	mux.HandleFunc("/issues", handleHTTPTelemetryEvent)
	mux.HandleFunc("/api/issues", handleHTTPTelemetryEvent)

	// TASK 11: Watchdog Failed Endpoint (authenticated + body-bounded)
	mux.HandleFunc("/watchdog/failed", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !requireIngestionBearerAuth(w, r) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}

		payloadBytes, _ := json.Marshal(payload)
		fmt.Printf("[WATCHDOG] Publishing agent.watchdog.failed: %s\n", string(payloadBytes))
		if natsJS != nil {
			_, _ = natsJS.Publish("agent.watchdog.failed", payloadBytes)
		}

		// Publish to Redis for real-time dashboard UI (Live Telemetry)
		if redisClient != nil {
			pubPayload := map[string]interface{}{
				"event": "live_telemetry",
				"data":  payload,
				"path":  "/watchdog/failed",
			}
			pubBytes, _ := json.Marshal(pubPayload)
			_ = redisClient.Publish(context.Background(), "telemetry_channel", string(pubBytes)).Err()
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"published"}`))
	})
	mux.HandleFunc("/browser-events", handleHTTPTelemetryEvent)

	mux.HandleFunc("/api/chat/ws", handleClientWebSocket)
	mux.HandleFunc("/api/chat/upload", handleFileUpload)
	mux.HandleFunc("/api/chat/history", handleChatHistory)
	mux.HandleFunc("/api/chat/search", handleChatSearch)
	mux.HandleFunc("/api/chat/poll", handleChatPoll)
	mux.HandleFunc("/api/chat/diagnostics", handleDiagnostics)
	mux.HandleFunc("/api/chat/send", handleChatSend)

	// Serve protected uploads directory for chat attachments (auth required, directory listing disabled)
	uploadDirRoot := "/app/uploads"
	if runtime.GOOS == "windows" {
		uploadDirRoot = filepath.Join(".", "uploads")
	}
	mux.HandleFunc("/uploads/", handleProtectedUploads(uploadDirRoot))

	mux.HandleFunc("/api/agent_version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		hashStr := "unknown"

		_, filename, _, _ := runtime.Caller(0)
		projectRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filename))))
		agentPath := filepath.Join(projectRoot, "02_program_siap_jalan_apps", "paket_siap_sebar_dist", "agent.exe")
		if data, err := os.ReadFile(agentPath); err == nil {
			h := sha256.Sum256(data)
			hashStr = hex.EncodeToString(h[:])
		}

		_ = json.NewEncoder(w).Encode(map[string]string{"version": hashStr})
	})

	mux.HandleFunc("/download/PC_HEALTH_AGENT.py", func(w http.ResponseWriter, r *http.Request) {
		_, filename, _, _ := runtime.Caller(0)
		projectRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filename))))
		agentPath := filepath.Join(projectRoot, "02_program_siap_jalan_apps", "paket_siap_sebar_dist", "agent.exe")

		data, err := os.ReadFile(agentPath)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Agent binary not found"))
			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename=\"agent.exe\"")
		_, _ = w.Write(data)
	})

	// [K-07] /api/approval on the ingestion server is DISABLED.
	// Approval is a privileged action that requires authenticated identity from a
	// JWT token.  Role MUST come from a verified claim, not from a request body
	// field that any caller can forge.  The authoritative approval endpoint is on
	// the dashboard server behind AuthMiddleware (WS-5).
	// Clients that still call this URL will receive 410 Gone so they update their
	// integration; 404 would silently succeed for non-POST verbs.
	mux.HandleFunc("/api/approval", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte(`{"error":"Gone","message":"This endpoint has been removed. Use the dashboard approval API with a valid Bearer token (WS-5)."}`))
	})

	mux.HandleFunc("/api/agent/version/latest", HandleAgentVersionLatest)

	secureHandler := security.WrapHTTPHandler(mux)
	server := &http.Server{Handler: secureHandler}
	_ = server.Serve(httpDispatcher)
}

func flushMetricsBatch(buffer []TelemetryItem, workerID int) {
	if len(buffer) == 0 {
		return
	}
	startTime := time.Now()

	query := "INSERT INTO telemetry_logs (device_name, metric_type, metric_value, metadata, tenant_id) VALUES "
	vals := []interface{}{}
	rowCount := 0

	for _, item := range buffer {
		tenantID := "MEGA KREASI TEACH"
		if t, ok := item.Metadata["tenant_id"].(string); ok && t != "" {
			tenantID = t
		}

		// Insert latency metric if present
		if lat, ok := item.Metadata["latency_ms"].(float64); ok {
			metaBytes, _ := json.Marshal(map[string]interface{}{"hit_golden": false, "is_idk": false})
			query += "(?, ?, ?, ?, ?),"
			vals = append(vals, item.Agent, "ai_agent_performance", lat, string(metaBytes), tenantID)
			rowCount++
		}

		for k, v := range item.Metadata {
			if k == "latency_ms" || k == "tenant_id" {
				continue
			}
			// Check if float
			var val float64
			var isFloat bool
			switch valType := v.(type) {
			case float64:
				val = valType
				isFloat = true
			case int:
				val = float64(valType)
				isFloat = true
			case int64:
				val = float64(valType)
				isFloat = true
			}

			if isFloat {
				metaBytes, _ := json.Marshal(item.Metadata)
				query += "(?, ?, ?, ?, ?),"
				vals = append(vals, item.Agent, k, val, string(metaBytes), tenantID)

				// V6 Feature Store Integration: Cache critical metrics for instant Prediction AI access
				if redisClient != nil && (strings.Contains(strings.ToLower(k), "cpu") || strings.Contains(strings.ToLower(k), "memory") || strings.Contains(strings.ToLower(k), "ram")) {
					fsKey := fmt.Sprintf("feature_store:%s:%s", item.Agent, k)
					_ = redisClient.Set(ctx, fsKey, val, 24*time.Hour).Err()
				}

				// Phase 2 — Feed Flat-line Detector: update metric snapshot if value changed
				metricKey := item.Agent + "::" + k
				deviceMetricHistoryMu.Lock()
				existing, hasPrev := deviceMetricHistory[metricKey]
				if !hasPrev || existing.Value != val {
					deviceMetricHistory[metricKey] = metricSnapshot{
						Value:     val,
						LastAt:    time.Now(),
						AlertedAt: existing.AlertedAt,
					}
				}
				deviceMetricHistoryMu.Unlock()

				// Phase 2 — Feed Stale Telemetry Detector: record last telemetry time per device
				deviceLastTelemetryMu.Lock()
				deviceLastTelemetry[item.Agent] = time.Now()
				deviceLastTelemetryMu.Unlock()

				// Phase 3 — Feed Adaptive RoC Model: compute rate of change sample
				rocKey := item.Agent + "::" + k
				rocWindowsMu.Lock()
				win, winExists := rocWindows[rocKey]
				if !winExists {
					win = &rocWindow{PrevValue: val}
					rocWindows[rocKey] = win
				} else {
					roc := math.Abs(val - win.PrevValue)
					win.Samples = append(win.Samples, rocEntry{RoC: roc, At: time.Now()})
					// Keep only last 60 samples (~1 hour at 1-min intervals)
					if len(win.Samples) > 60 {
						win.Samples = win.Samples[len(win.Samples)-60:]
					}
					win.PrevValue = val
				}
				rocWindowsMu.Unlock()

				rowCount++
			}
		}
	}

	if rowCount > 0 {
		query = query[:len(query)-1] // trim trailing comma
		err := database.DB.Exec(query, vals...).Error
		if err != nil {
			fmt.Printf(" [INGESTOR METRIC WORKER %d ERROR] Batch insert failed: %v\n", workerID, err)
			for _, item := range buffer {
				routeToDLQ(item, "BATCH_DB_WRITE_ERROR: "+err.Error())
			}
			incrementInternalMetrics(0, 1, len(buffer), 0)
			return
		}

		latencyMs := time.Since(startTime).Seconds() * 1000.0
		incrementInternalMetrics(len(buffer), 0, 0, latencyMs)
		fmt.Printf(" [INGESTOR METRIC WORKER %d] Successfully flushed batch of %d payloads (%d rows).\n", workerID, len(buffer), rowCount)

		// Phase 3+Fix4 — Feed State Hash Drift Detector (STRUCTURAL ONLY)
		// Volatile metrics (CPU/RAM/disk/bytes/latency) are excluded — only
		// structural state (service counts, port numbers, process IDs, config
		// fields) contribute to the hash. This prevents normal performance
		// fluctuations from triggering false-positive drift alerts.
		const maxRingSize = 12
		isVolatileMetric := func(k string) bool {
			kl := strings.ToLower(k)
			return strings.Contains(kl, "cpu") || strings.Contains(kl, "mem") ||
				strings.Contains(kl, "ram") || strings.Contains(kl, "disk") ||
				strings.Contains(kl, "bytes") || strings.Contains(kl, "packet") ||
				strings.Contains(kl, "latency") || strings.Contains(kl, "throughput") ||
				strings.Contains(kl, "percent") || strings.Contains(kl, "usage") ||
				strings.Contains(kl, "rate") || strings.Contains(kl, "bandwidth") ||
				k == "integrity_score"
		}
		deviceSnapshots := make(map[string][]string)
		for _, item := range buffer {
			for k, v := range item.Metadata {
				if isVolatileMetric(k) {
					continue // skip volatile — structural only
				}
				switch fv := v.(type) {
				case float64:
					deviceSnapshots[item.Agent] = append(
						deviceSnapshots[item.Agent],
						fmt.Sprintf("%s=%.0f", k, fv), // integer-precision for counts
					)
				case string:
					deviceSnapshots[item.Agent] = append(
						deviceSnapshots[item.Agent],
						fmt.Sprintf("%s=%s", k, fv),
					)
				case bool:
					deviceSnapshots[item.Agent] = append(
						deviceSnapshots[item.Agent],
						fmt.Sprintf("%s=%v", k, fv),
					)
				}
			}
		}
		deviceStateRingsMu.Lock()
		for devName, pairs := range deviceSnapshots {
			if len(pairs) == 0 {
				continue
			}
			for i := 1; i < len(pairs); i++ {
				for j := i; j > 0 && pairs[j] < pairs[j-1]; j-- {
					pairs[j], pairs[j-1] = pairs[j-1], pairs[j]
				}
			}
			h := sha256.Sum256([]byte(strings.Join(pairs, "|")))
			hashStr := hex.EncodeToString(h[:])
			ring, ringExists := deviceStateRings[devName]
			if !ringExists {
				ring = &stateRing{
					Hashes:   make([]string, maxRingSize),
					BaseHash: hashStr,
					Head:     0,
				}
				deviceStateRings[devName] = ring
			}
			ring.Hashes[ring.Head%maxRingSize] = hashStr
			ring.Head++
		}
		deviceStateRingsMu.Unlock()
	}
}
