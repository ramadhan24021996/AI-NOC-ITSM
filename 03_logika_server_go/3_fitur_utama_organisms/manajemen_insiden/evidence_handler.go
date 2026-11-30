package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetEvidenceExplorer(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_evidence", "access_governance", "view_audit", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"readiness":  gin.H{"status": "NO EVIDENCE DATA", "level": "none", "reason": "Database tidak terhubung — Evidence Engine tidak dapat menilai readiness.", "quality": "—", "confidence": "—", "conflicts": 0, "missing": 0},
			"stats":      gin.H{"window": "24h", "scope": "none", "scope_label": "24h", "validated_pct": "—", "conflict_pct": "—", "need_more_pct": "—", "rejected_pct": "—", "osi_distribution": []string{}, "pipeline": gin.H{}},
			"collectors": []evidenceCollector{},
			"graph":      gin.H{"nodes": []gin.H{}, "edges": []gin.H{}},
			"logs":       []evidenceLogItem{},
		})
		return
	}

	nowUTC := time.Now().UTC()
	cut1d := nowUTC.Add(-24 * time.Hour)
	cut7d := nowUTC.Add(-7 * 24 * time.Hour)
	warnings := []string{}

	rule6 := h.loadRule6States()

	// Fresh telemetry per device (for STALE detection)
	type telRow struct {
		DeviceName string    `gorm:"column:device_name"`
		LastTs     time.Time `gorm:"column:last_ts"`
	}
	var telRows []telRow
	if err := h.db.Raw(`SELECT device_name, MAX(timestamp) AS last_ts FROM telemetry_logs WHERE timestamp >= ? GROUP BY device_name`, cut1d).Scan(&telRows).Error; err != nil {
		warnings = append(warnings, "telemetry_logs: "+err.Error())
	}
	lastTelemetry := make(map[string]time.Time, len(telRows))
	for _, t := range telRows {
		lastTelemetry[t.DeviceName] = t.LastTs
	}

	logs := []evidenceLogItem{}
	logs, warnings = collectRule6AndQualityEvidence(h.db, rule6, logs, warnings)
	logs, warnings = collectIncidentAnomalyEvidence(h.db, rule6, lastTelemetry, logs, warnings)
	logs, warnings = collectAIForensicEvidence(h.db, logs, warnings)
	logs, warnings = collectVerificationAndFleetEvidence(h.db, rule6, logs, warnings)

	logs, allCounts, windowCounts, windowTotal, qualitySum, confSum, confN, raw24h, rawAll, osiDist := summarizeEvidenceLogsAndLayers(h.db, logs, cut1d, cut7d)
	// Readiness (derived strictly from evaluated evidence)
	conflicts := allCounts[evStatusConflict]
	missing := allCounts[evStatusNeedMore] + allCounts[evStatusStale]
	rejected := allCounts[evStatusRejected]
	readiness := gin.H{"conflicts": conflicts, "missing": missing, "rejected": rejected, "quality": "—", "confidence": "—"}
	avgQuality := 0.0
	if len(logs) > 0 {
		avgQuality = qualitySum / float64(len(logs))
		readiness["quality"] = fmt.Sprintf("%.0f%%", avgQuality)
	}
	if confN > 0 {
		readiness["confidence"] = fmt.Sprintf("%.0f%%", confSum/float64(confN))
	}
	switch {
	case len(logs) == 0 && len(warnings) > 0:
		readiness["status"], readiness["level"] = "DEGRADED — QUERY ERROR", "warning"
		readiness["reason"] = "Sebagian sumber bukti gagal diakses: " + strings.Join(warnings, "; ")
	case len(logs) == 0:
		readiness["status"], readiness["level"] = "NO EVIDENCE DATA", "none"
		readiness["reason"] = "Belum ada jejak bukti (incidents / incident_events / ai_evidence_quality) yang tercatat."
	case conflicts > 0:
		readiness["status"], readiness["level"] = "BLOCKED — EVIDENCE CONFLICT", "critical"
		readiness["reason"] = fmt.Sprintf("%d bukti konflik (termasuk pelanggaran Rule #6). AI reasoning wajib ditinjau manusia.", conflicts)
	case rejected > 0:
		readiness["status"], readiness["level"] = "DEGRADED — EVIDENCE REJECTED", "warning"
		readiness["reason"] = fmt.Sprintf("%d bukti ditolak (< 50%% kualitas) — butuh verifikasi ulang.", rejected)
	case avgQuality < 70:
		readiness["status"], readiness["level"] = "DEGRADED — HUMAN REVIEW", "warning"
		readiness["reason"] = fmt.Sprintf("Kualitas bukti rata-rata %.0f%% (< 70%%).", avgQuality)
	case missing > 0:
		readiness["status"], readiness["level"] = "READY — PARTIAL EVIDENCE", "warning"
		readiness["reason"] = fmt.Sprintf("%d bukti menunggu data tambahan / telemetri segar.", missing)
	default:
		readiness["status"], readiness["level"] = "READY FOR REASONING", "ok"
		readiness["reason"] = "Seluruh bukti tervalidasi, tanpa konflik Rule #6."
	}

	// Evidence relationship graph (incident → execution → post-remediation)
	graphNodes := []gin.H{}
	graphEdges := []gin.H{}
	added := map[string]bool{}
	if len(logs) > 0 {
		graphNodes = append(graphNodes, gin.H{"id": "root", "label": "Evidence Pipeline\n[VALIDATED]", "color": "#8b5cf6", "shape": "ellipse", "font": gin.H{"color": "#ffffff"}})
	}
	statusColor := map[string]string{evStatusPass: "#22c55e", evStatusConflict: "#ef4444", evStatusStale: "#f59e0b", evStatusNeedMore: "#3b82f6", evStatusDup: "#64748b", evStatusRejected: "#b91c1c"}
	for _, l := range logs {
		if l.IncidentID == "" || added[l.IncidentID] || len(added) >= 6 {
			continue
		}
		added[l.IncidentID] = true
		incNode := "inc_" + l.IncidentID
		label := fmt.Sprintf("#%s", l.IncidentID)
		if l.Host != "—" {
			label = fmt.Sprintf("%s\n(#%s)", l.Host, l.IncidentID)
		}
		graphNodes = append(graphNodes, gin.H{"id": incNode, "label": label, "color": statusColor[l.Status], "shape": "box", "font": gin.H{"color": "#ffffff"}, "incident_id": l.IncidentID})
		graphEdges = append(graphEdges, gin.H{"from": "root", "to": incNode, "label": l.Status, "arrows": "to"})
		if st := rule6[l.IncidentID]; st != nil {
			if st.ExecAt != nil {
				graphNodes = append(graphNodes, gin.H{"id": incNode + "_exec", "label": "EXECUTION\n" + st.ExecAt.Format("15:04:05"), "color": "#0ea5e9", "shape": "ellipse"})
				graphEdges = append(graphEdges, gin.H{"from": incNode, "to": incNode + "_exec", "label": "T_exec", "arrows": "to"})
			}
			if st.PostAt != nil {
				col := "#22c55e"
				edgeLbl := "T_post ≥ T_exec"
				if !st.satisfied() {
					col = "#ef4444"
					if st.AssetMismatch {
						edgeLbl = "ASSET MISMATCH"
					} else {
						edgeLbl = "UNBOUND"
					}
				}
				parent := incNode
				if st.ExecAt != nil {
					parent = incNode + "_exec"
				}
				graphNodes = append(graphNodes, gin.H{"id": incNode + "_post", "label": "POST-REMEDIATION\n" + st.PostAt.Format("15:04:05"), "color": col, "shape": "ellipse"})
				graphEdges = append(graphEdges, gin.H{"from": parent, "to": incNode + "_post", "label": edgeLbl, "arrows": "to"})
			}
		}
	}

	pctCounts := windowCounts
	pctDenom := windowTotal
	scope := "24h"
	scopeLabel := "24 Jam"
	if windowTotal == 0 && len(logs) > 0 {
		pctCounts = allCounts
		pctDenom = len(logs)
		scope = "batch"
		scopeLabel = "Batch Evaluasi"
	}

	rawDisplay := raw24h
	if rawDisplay == 0 && rawAll > 0 {
		rawDisplay = rawAll
	}
	normalizedCount := len(logs)
	validatedCount := normalizedCount - allCounts[evStatusDup]

	c.JSON(http.StatusOK, gin.H{
		"readiness": readiness,
		"stats": gin.H{
			"window":           "24h",
			"scope":            scope,
			"scope_label":      scopeLabel,
			"total":            pctDenom,
			"total_24h":        windowTotal,
			"validated_pct":    evPct(pctCounts[evStatusPass], pctDenom),
			"conflict_pct":     evPct(pctCounts[evStatusConflict], pctDenom),
			"need_more_pct":    evPct(pctCounts[evStatusNeedMore]+pctCounts[evStatusStale], pctDenom),
			"rejected_pct":     evPct(pctCounts[evStatusRejected], pctDenom),
			"osi_distribution": osiDist,
			"pipeline": gin.H{
				"raw":        rawDisplay,
				"raw_24h":    raw24h,
				"normalized": normalizedCount,
				"validated":  validatedCount,
				"pass":       allCounts[evStatusPass],
				"conflict":   allCounts[evStatusConflict],
				"stale":      allCounts[evStatusStale],
				"duplicate":  allCounts[evStatusDup],
				"need_more":  allCounts[evStatusNeedMore],
				"rejected":   allCounts[evStatusRejected],
			},
		},
		"collectors": h.loadEvidenceCollectors(),
		"graph":      gin.H{"nodes": graphNodes, "edges": graphEdges},
		"logs":       logs,
		"warnings":   warnings,
	})
}
