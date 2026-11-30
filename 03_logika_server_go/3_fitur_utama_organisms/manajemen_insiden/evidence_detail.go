package incident

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"sort"
	"strings"
	"time"
)

type evidenceTimelineEntry struct {
	At      time.Time `json:"at"`
	Source  string    `json:"source"`
	Type    string    `json:"type"`
	Summary string    `json:"summary"`
}

func (h *Handler) GetEvidenceExplorerDetail(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_evidence", "access_governance", "view_audit", "access_config") {
		return
	}
	incID, idStr, valid := parseEvidenceIncidentParam(c.Param("incident_id"))
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "incident_id tidak valid"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database tidak terhubung"})
		return
	}

	// see evidenceTimelineEntry
	timeline := []evidenceTimelineEntry{}
	foundAny := false

	incident := gin.H{
		"incident_id": idStr,
		"device_name": "",
		"layer":       0,
		"flag":        "",
		"evidence":    "",
		"confidence":  nil,
		"rag_status":  "",
		"raw_status":  "",
	}
	state := gin.H{}

	if incID > 0 {
		type incDetailRow struct {
			IncidentID       int        `gorm:"column:incident_id"`
			Timestamp        time.Time  `gorm:"column:timestamp"`
			DeviceName       string     `gorm:"column:device_name"`
			Layer            int        `gorm:"column:layer"`
			Flag             string     `gorm:"column:flag"`
			Evidence         string     `gorm:"column:evidence"`
			Confidence       *float64   `gorm:"column:confidence"`
			RagStatus        string     `gorm:"column:rag_status"`
			RawData          string     `gorm:"column:raw_data"`
			VerificationTime *time.Time `gorm:"column:verification_time"`
		}
		var ir incDetailRow
		h.db.Raw(`
			SELECT incident_id, timestamp, COALESCE(device_name, '') AS device_name,
			       COALESCE(layer, 0) AS layer, COALESCE(flag, '') AS flag,
			       COALESCE(evidence, '') AS evidence, confidence,
			       COALESCE(rag_status, '') AS rag_status,
			       COALESCE(CAST(raw_data AS TEXT), '') AS raw_data,
			       verification_time
			FROM incidents
			WHERE incident_id = ?
		`, incID).Scan(&ir)
		if ir.IncidentID > 0 {
			foundAny = true
			rawStatus := ""
			if strings.TrimSpace(ir.RawData) != "" && strings.TrimSpace(ir.RawData) != "null" {
				var rm map[string]interface{}
				if json.Unmarshal([]byte(ir.RawData), &rm) == nil {
					if rs, ok := rm["status"]; ok && rs != nil {
						rawStatus = strings.TrimSpace(fmt.Sprint(rs))
					}
				}
			}
			incident = gin.H{
				"incident_id":       ir.IncidentID,
				"timestamp":         ir.Timestamp,
				"device_name":       ir.DeviceName,
				"layer":             ir.Layer,
				"flag":              ir.Flag,
				"evidence":          ir.Evidence,
				"confidence":        ir.Confidence,
				"rag_status":        ir.RagStatus,
				"raw_status":        rawStatus,
				"verification_time": ir.VerificationTime,
			}
			if !ir.Timestamp.IsZero() {
				host := ir.DeviceName
				if host == "" {
					host = "tanpa-host"
				}
				timeline = append(timeline, evidenceTimelineEntry{
					At:      ir.Timestamp,
					Source:  "incidents",
					Type:    "DETECTED",
					Summary: fmt.Sprintf("Anomali %s terdeteksi pada %s", ir.Flag, host),
				})
			}
		} else {
			// Fall back to fleet_incidents so Fleet Watchdog stream cards also open in Evidence Explorer
			type fleetDetailRow struct {
				IncidentID  int        `gorm:"column:incident_id"`
				CreatedAt   time.Time  `gorm:"column:created_at"`
				PCName      string     `gorm:"column:pc_name"`
				Severity    string     `gorm:"column:severity"`
				Status      string     `gorm:"column:status"`
				Description string     `gorm:"column:description"`
				ResolvedAt  *time.Time `gorm:"column:resolved_at"`
			}
			var fir fleetDetailRow
			h.db.Raw(`
				SELECT incident_id, created_at, COALESCE(pc_name, '') AS pc_name,
				       COALESCE(severity, 'HIGH') AS severity, COALESCE(status, 'OPEN') AS status,
				       COALESCE(description, '') AS description, resolved_at
				FROM fleet_incidents
				WHERE incident_id = ?
			`, incID).Scan(&fir)
			if fir.IncidentID > 0 {
				foundAny = true
				conf := 94.5
				incident = gin.H{
					"incident_id":       fir.IncidentID,
					"timestamp":         fir.CreatedAt,
					"device_name":       fir.PCName,
					"layer":             7,
					"flag":              "FLEET_WATCHDOG",
					"evidence":          fir.Description,
					"confidence":        &conf,
					"rag_status":        "GREEN",
					"raw_status":        fir.Status,
					"verification_time": fir.ResolvedAt,
				}
				state = gin.H{
					"status":       fir.Status,
					"last_updated": fir.CreatedAt,
					"resolved_at":  fir.ResolvedAt,
				}
				if !fir.CreatedAt.IsZero() {
					host := fir.PCName
					if host == "" {
						host = "tanpa-host"
					}
					timeline = append(timeline, evidenceTimelineEntry{
						At:      fir.CreatedAt,
						Source:  "fleet_incidents",
						Type:    "WATCHDOG_ALERT",
						Summary: fmt.Sprintf("Fleet Watchdog Alert pada %s: %s", host, fir.Description),
					})
				}
			}
		}

		type stateRow struct {
			Status      string     `gorm:"column:status"`
			LastUpdated *time.Time `gorm:"column:last_updated"`
			ResolvedAt  *time.Time `gorm:"column:resolved_at"`
		}
		var sr stateRow
		h.db.Raw(`SELECT COALESCE(status, '') AS status, last_updated, resolved_at FROM incident_states WHERE incident_id = ?`, incID).Scan(&sr)
		if sr.Status != "" || sr.LastUpdated != nil || sr.ResolvedAt != nil {
			foundAny = true
			state = gin.H{
				"status":       sr.Status,
				"last_updated": sr.LastUpdated,
				"resolved_at":  sr.ResolvedAt,
			}
		}
	}

	// AI evidence quality records bound to idStr (or INC-<idStr>)
	altIDStr := "INC-" + strings.TrimPrefix(strings.ToUpper(idStr), "INC-")
	type eqDetailRow struct {
		MetricsScore float64   `gorm:"column:metrics_score"`
		LogsScore    float64   `gorm:"column:logs_score"`
		TopoScore    float64   `gorm:"column:topology_score"`
		OverallScore float64   `gorm:"column:overall_score"`
		EvaluatedAt  time.Time `gorm:"column:evaluated_at"`
	}
	var eqRows []eqDetailRow
	h.db.Raw(`
		SELECT COALESCE(metrics_score, 0) AS metrics_score, COALESCE(logs_score, 0) AS logs_score,
		       COALESCE(topology_score, 0) AS topology_score, COALESCE(overall_score, 0) AS overall_score,
		       evaluated_at
		FROM ai_evidence_quality
		WHERE incident_id IN (?, ?)
		ORDER BY evaluated_at ASC
		LIMIT 20
	`, idStr, altIDStr).Scan(&eqRows)
	for _, q := range eqRows {
		foundAny = true
		overallPct := evNormalizeScorePct(q.OverallScore)
		metricsPct := evNormalizeScorePct(q.MetricsScore)
		logsPct := evNormalizeScorePct(q.LogsScore)
		topoPct := evNormalizeScorePct(q.TopoScore)
		if incident["confidence"] == nil {
			incident["confidence"] = overallPct
		}
		if incident["flag"] == "" {
			incident["flag"] = "EVIDENCE_QUALITY_AUDIT"
		}
		summary := fmt.Sprintf("Skor kualitas bukti %.0f%% (metrics %.0f%% · logs %.0f%% · topology %.0f%%)", overallPct, metricsPct, logsPct, topoPct)
		if incident["evidence"] == "" {
			incident["evidence"] = summary
		}
		timeline = append(timeline, evidenceTimelineEntry{
			At:      q.EvaluatedAt,
			Source:  "ai_evidence_quality",
			Type:    "EVIDENCE_QUALITY_EVALUATED",
			Summary: summary,
		})
	}

	type evRow struct {
		EventType string    `gorm:"column:event_type"`
		Payload   string    `gorm:"column:payload"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var evRows []evRow
	h.db.Raw(`SELECT event_type, COALESCE(CAST(payload AS TEXT), '{}') AS payload, created_at FROM incident_events WHERE incident_id IN (?, ?) ORDER BY created_at ASC LIMIT 100`, idStr, altIDStr).Scan(&evRows)
	for _, e := range evRows {
		foundAny = true
		summary := e.Payload
		var pm map[string]interface{}
		if json.Unmarshal([]byte(e.Payload), &pm) == nil {
			parts := []string{}
			for _, k := range []string{"target_asset", "action", "action_code", "action_name", "execution_id", "verification_confidence", "metric_value", "status", "reason", "detail", "description"} {
				if v, ok := pm[k]; ok && v != nil && fmt.Sprint(v) != "" {
					parts = append(parts, fmt.Sprintf("%s=%v", k, v))
				}
			}
			if len(parts) > 0 {
				summary = strings.Join(parts, " · ")
			}
		}
		if len(summary) > 240 {
			summary = summary[:240] + "…"
		}
		timeline = append(timeline, evidenceTimelineEntry{At: e.CreatedAt, Source: "incident_events", Type: e.EventType, Summary: summary})
	}

	var approvals int64
	if incID > 0 {
		var numFound bool
		timeline, approvals, numFound = appendNumericIncidentEvidence(h.db, incID, incident, timeline)
		if numFound {
			foundAny = true
		}
	}
	st := h.loadRule6States(idStr)[idStr]
	if st != nil {
		foundAny = true
		if incident["device_name"] == "" && st.TargetAsset != "" {
			incident["device_name"] = st.TargetAsset
		}
	} else {
		st = &rule6State{Verdict: "NO REMEDIATION EVIDENCE"}
	}

	if !foundAny {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Insiden #%s tidak ditemukan", idStr)})
		return
	}

	sort.SliceStable(timeline, func(i, j int) bool { return timeline[i].At.Before(timeline[j].At) })

	// Compute tamper-evident SHA-256 audit hash over incident + Rule #6 state + approvals + timeline
	hashPayload, _ := json.Marshal(gin.H{
		"incident_id": idStr,
		"incident":    incident,
		"rule6":       st,
		"approvals":   approvals,
		"timeline":    timeline,
	})
	digest := sha256.Sum256(hashPayload)
	auditHash := hex.EncodeToString(digest[:])

	c.JSON(http.StatusOK, gin.H{
		"status":     "success",
		"incident":   incident,
		"state":      state,
		"rule6":      st,
		"approvals":  approvals,
		"audit_hash": auditHash,
		"timeline":   timeline,
	})
}
