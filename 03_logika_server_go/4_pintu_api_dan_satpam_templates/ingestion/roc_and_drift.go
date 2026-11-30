package ingestion

import (
	"context"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/hardening"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// startAdaptiveRoCDetector scans the sliding RoC windows every 3 minutes.
// For each device+metric it computes the mean and stddev of historical RoC,
// then checks if the most recent RoC exceeds mean + 3σ (z-score > 3.0).
// Requires at least 10 samples to avoid false positives during warm-up.
func startAdaptiveRoCDetector() {
	const (
		checkInterval   = 3 * time.Minute
		minSamples      = 10
		zScoreThreshold = 3.0
		cooldown        = 15 * time.Minute
	)
	criticalMetrics := map[string]bool{
		"cpu": true, "ram": true, "disk": true,
		"cpu_percent": true, "mem_percent": true,
		"cpu_usage": true, "memory_usage": true,
	}

	hardening.GoSafe(func() {
		ticker := time.NewTicker(checkInterval)
		for range ticker.C {
			now := time.Now()
			rocWindowsMu.Lock()
			for key, win := range rocWindows {
				parts := strings.SplitN(key, "::", 2)
				if len(parts) != 2 {
					continue
				}
				deviceName, metricType := parts[0], parts[1]
				if !criticalMetrics[metricType] {
					continue
				}
				if len(win.Samples) < minSamples {
					continue
				}

				// Compute mean
				var sum float64
				for _, s := range win.Samples {
					sum += s.RoC
				}
				mean := sum / float64(len(win.Samples))

				// Compute stddev
				var variance float64
				for _, s := range win.Samples {
					d := s.RoC - mean
					variance += d * d
				}
				stddev := math.Sqrt(variance / float64(len(win.Samples)))

				// Latest RoC sample
				latestRoC := win.Samples[len(win.Samples)-1].RoC

				if stddev < 0.001 {
					continue // avoid divide-by-zero on perfectly stable metrics
				}
				zScore := (latestRoC - mean) / stddev
				if zScore <= zScoreThreshold {
					continue
				}

				// Cooldown check
				if now.Sub(win.AlertedAt) < cooldown {
					continue
				}
				win.AlertedAt = now

				fmt.Printf(" [ROC DETECTOR] Device=%s metric=%s RoC=%.4f z=%.2f (mean=%.4f σ=%.4f)\n",
					deviceName, metricType, latestRoC, zScore, mean, stddev)

				desc := fmt.Sprintf(
					"ROC_ANOMALY: metric '%s' on '%s' spiked/dropped %.4f units (z-score=%.2f, threshold=%.1f). Possible anomaly.",
					metricType, deviceName, latestRoC, zScore, zScoreThreshold,
				)
				_ = database.DB.Exec(
					`INSERT INTO incidents (device_name, flag, evidence, raw_data, confidence)
					 VALUES (?, 'ROC_ANOMALY', ?, ?::jsonb, 0.88)`,
					deviceName, desc,
					fmt.Sprintf(`{"metric":%q,"roc":%.4f,"z_score":%.2f,"mean":%.4f,"stddev":%.4f,"detector":"adaptive_roc"}`,
						metricType, latestRoC, zScore, mean, stddev),
				).Error

				if natsConn != nil {
					payload := fmt.Sprintf(
						`{"agent":%q,"flag":"ROC_ANOMALY","metric":%q,"roc":%.4f,"z_score":%.2f,"site_id":"unknown","status":"ROC_ANOMALY","layer":3,"evidence":%q}`,
						deviceName, metricType, latestRoC, zScore, desc,
					)
					_, _ = natsJS.Publish(fmt.Sprintf("incident.site.unknown.%s", deviceName), []byte(payload))
				}
			}
			rocWindowsMu.Unlock()
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Adaptive RoC detector panic: %s\n", cat, msg)
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Phase 3 — Item 9: State Hash Drift Detector
// ─────────────────────────────────────────────────────────────────────────────

// startStateHashDriftDetector checks every 5 minutes whether a device's
// recent state hash has drifted significantly from its baseline (oldest hash).
// Drift is measured as the fraction of unique hashes in the ring vs. ring size.
// A perfectly stable device produces identical hashes; a drifting device
// produces mostly unique hashes, indicating progressive state change.
//
// Threshold: >= 70% unique hashes in the ring → DRIFT_DETECTED incident.
func startStateHashDriftDetector() {
	const (
		checkInterval  = 5 * time.Minute
		driftThreshold = 0.70 // fraction of distinct hashes in ring
		cooldown       = 30 * time.Minute
		minRingFill    = 6 // need at least 6 data points
	)

	hardening.GoSafe(func() {
		ticker := time.NewTicker(checkInterval)
		for range ticker.C {
			now := time.Now()
			deviceStateRingsMu.Lock()
			for devName, ring := range deviceStateRings {
				if ring.Head < minRingFill {
					continue // not enough data points yet
				}

				// Count distinct non-empty hashes in ring
				seen := make(map[string]struct{})
				nonEmpty := 0
				for _, h := range ring.Hashes {
					if h == "" {
						continue
					}
					nonEmpty++
					seen[h] = struct{}{}
				}
				if nonEmpty < minRingFill {
					continue
				}

				driftRatio := float64(len(seen)) / float64(nonEmpty)
				if driftRatio < driftThreshold {
					continue
				}

				// Cooldown
				if now.Sub(ring.AlertedAt) < cooldown {
					continue
				}
				ring.AlertedAt = now

				fmt.Printf(" [DRIFT DETECTOR] Device=%s drift_ratio=%.2f (%.0f%% unique hashes in ring)\n",
					devName, driftRatio, driftRatio*100)

				desc := fmt.Sprintf(
					"STATE_DRIFT: device '%s' shows %.0f%% state hash change over last %d snapshots. "+
						"System state is shifting — possible config drift, memory leak, or progressive failure.",
					devName, driftRatio*100, nonEmpty,
				)
				_ = database.DB.Exec(
					`INSERT INTO incidents (device_name, flag, evidence, raw_data, confidence)
					 VALUES (?, 'STATE_DRIFT', ?, ?::jsonb, 0.82)`,
					devName, desc,
					fmt.Sprintf(`{"drift_ratio":%.3f,"unique_hashes":%d,"ring_size":%d,"detector":"state_hash_drift"}`,
						driftRatio, len(seen), nonEmpty),
				).Error

				if natsConn != nil {
					payload := fmt.Sprintf(
						`{"agent":%q,"flag":"STATE_DRIFT","drift_ratio":%.3f,"site_id":"unknown","status":"STATE_DRIFT","layer":3,"evidence":%q}`,
						devName, driftRatio, desc,
					)
					_, _ = natsJS.Publish(fmt.Sprintf("incident.site.unknown.%s", devName), []byte(payload))
				}
			}
			deviceStateRingsMu.Unlock()
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] State hash drift detector panic: %s\n", cat, msg)
	})
}

// ─────────────────────────────────────────────────────────────────────────────
// Fix P0.2 — Anomaly State Persistence (Redis)
// Eliminates warm-up blind window after ingestion server restart.
// All three Phase 2/3 detector caches are snapshotted to Redis every 30s
// and restored on startup.
// ─────────────────────────────────────────────────────────────────────────────

const (
	redisKeyRoCWindows     = "anomaly:roc_windows"
	redisKeyFlatlineHist   = "anomaly:flatline_history"
	redisKeyStateRings     = "anomaly:state_rings"
	anomalyPersistInterval = 30 * time.Second
)

// loadAnomalyStateFromRedis restores all anomaly detector caches from Redis.
// Called once on startup before detectors begin running.
func loadAnomalyStateFromRedis() {
	if redisClient == nil {
		fmt.Println(" [ANOMALY PERSIST] Redis unavailable — starting with empty baselines")
		return
	}
	ctx2 := context.Background()

	// Restore rocWindows
	fields, err := redisClient.HGetAll(ctx2, redisKeyRoCWindows).Result()
	if err == nil {
		rocWindowsMu.Lock()
		for k, v := range fields {
			var w rocWindow
			if json.Unmarshal([]byte(v), &w) == nil {
				rocWindows[k] = &w
			}
		}
		rocWindowsMu.Unlock()
		fmt.Printf(" [ANOMALY PERSIST] Restored %d RoC windows from Redis\n", len(fields))
	}

	// Restore deviceMetricHistory (flat-line detector)
	fields, err = redisClient.HGetAll(ctx2, redisKeyFlatlineHist).Result()
	if err == nil {
		deviceMetricHistoryMu.Lock()
		for k, v := range fields {
			var snap metricSnapshot
			if json.Unmarshal([]byte(v), &snap) == nil {
				deviceMetricHistory[k] = snap
			}
		}
		deviceMetricHistoryMu.Unlock()
		fmt.Printf(" [ANOMALY PERSIST] Restored %d flat-line snapshots from Redis\n", len(fields))
	}

	// Restore deviceStateRings
	fields, err = redisClient.HGetAll(ctx2, redisKeyStateRings).Result()
	if err == nil {
		deviceStateRingsMu.Lock()
		for k, v := range fields {
			var ring stateRing
			if json.Unmarshal([]byte(v), &ring) == nil {
				deviceStateRings[k] = &ring
			}
		}
		deviceStateRingsMu.Unlock()
		fmt.Printf(" [ANOMALY PERSIST] Restored %d state rings from Redis\n", len(fields))
	}
}

// startAnomalyStatePersistor snapshots all detector caches to Redis every 30s.
func startAnomalyStatePersistor() {
	if redisClient == nil {
		fmt.Println(" [ANOMALY PERSIST] Redis unavailable — persistence disabled")
		return
	}
	hardening.GoSafe(func() {
		ticker := time.NewTicker(anomalyPersistInterval)
		ctx2 := context.Background()
		for range ticker.C {
			// Snapshot rocWindows
			rocWindowsMu.Lock()
			rocSnapshot := make(map[string]string, len(rocWindows))
			for k, w := range rocWindows {
				if b, err := json.Marshal(w); err == nil {
					rocSnapshot[k] = string(b)
				}
			}
			rocWindowsMu.Unlock()
			if len(rocSnapshot) > 0 {
				args := make([]interface{}, 0, len(rocSnapshot)*2)
				for k, v := range rocSnapshot {
					args = append(args, k, v)
				}
				_ = redisClient.HMSet(ctx2, redisKeyRoCWindows, rocSnapshot).Err()
			}

			// Snapshot flat-line history
			deviceMetricHistoryMu.Lock()
			flatSnapshot := make(map[string]string, len(deviceMetricHistory))
			for k, snap := range deviceMetricHistory {
				if b, err := json.Marshal(snap); err == nil {
					flatSnapshot[k] = string(b)
				}
			}
			deviceMetricHistoryMu.Unlock()
			if len(flatSnapshot) > 0 {
				_ = redisClient.HMSet(ctx2, redisKeyFlatlineHist, flatSnapshot).Err()
			}

			// Snapshot state rings
			deviceStateRingsMu.Lock()
			ringSnapshot := make(map[string]string, len(deviceStateRings))
			for k, ring := range deviceStateRings {
				if b, err := json.Marshal(ring); err == nil {
					ringSnapshot[k] = string(b)
				}
			}
			deviceStateRingsMu.Unlock()
			if len(ringSnapshot) > 0 {
				_ = redisClient.HMSet(ctx2, redisKeyStateRings, ringSnapshot).Err()
			}
		}
	}, func(cat, msg string) {
		fmt.Printf("[%s] Anomaly state persistor panic: %s\n", cat, msg)
	})
}

func loadKBSync() map[string]interface{} {
	kbStatic := map[string]interface{}{}
	kbDynamic := map[string]interface{}{}

	// Load dynamic file if available
	_, filename, _, _ := runtime.Caller(0)
	projectRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(filename))))
	kbFile := filepath.Join(projectRoot, "local_knowledge_base.json")
	if data, err := os.ReadFile(kbFile); err == nil {
		_ = json.Unmarshal(data, &kbDynamic)
	}

	return map[string]interface{}{
		"status":     "SUCCESS",
		"kb_static":  kbStatic,
		"kb_dynamic": kbDynamic,
	}
}
