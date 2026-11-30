package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type rcaKBMatch struct {
	RootCause        string     `gorm:"column:root_cause"`
	RemediationSteps string     `gorm:"column:remediation_steps"`
	SuccessRate      float64    `gorm:"column:success_rate"`
	OSVersion        string     `gorm:"column:os_version"`
	Site             string     `gorm:"column:site"`
	LastVerified     *time.Time `gorm:"column:last_verified"`
	SimScore         float64    `gorm:"column:sim_score"`
}

func (h *Handler) applyKnowledgeValidationOverride(inc rcaIncidentInfo, audit *rcaAuditTrail, rootCause, actionLabel string) (string, string, string, bool) {
	var knowledges []rcaKBMatch
	var devContext struct {
		OSVersion string `gorm:"column:os_version"`
		SiteID    string `gorm:"column:site_id"`
	}
	if h.db != nil {
		h.db.Raw(`SELECT os_version, site_id FROM fleet_devices WHERE pc_name = ?`, inc.DeviceName).Scan(&devContext)
		searchQuery := inc.Flag
		if inc.Evidence != "" && inc.Evidence != inc.Flag {
			searchQuery += " " + inc.Evidence
		}
		h.db.Raw(`
			SELECT root_cause, remediation_steps, success_rate, os_version, site, last_verified,
			       similarity(issue_type || ' ' || COALESCE(symptoms::text, ''), ?) as sim_score
			FROM validated_knowledge_base
			WHERE (issue_type = ? OR similarity(issue_type || ' ' || COALESCE(symptoms::text, ''), ?) > 0.3)
			  AND success_rate >= 50.0
			ORDER BY sim_score DESC
		`, searchQuery, inc.Flag, searchQuery).Scan(&knowledges)
	}
	if len(knowledges) == 0 {
		return rootCause, actionLabel, "", false
	}

	baseThreshold := 0.85
	flagLower := strings.ToLower(inc.Flag)
	if strings.Contains(flagLower, "printer") || strings.Contains(flagLower, "spooler") {
		baseThreshold = 0.90
	} else if strings.Contains(flagLower, "browser") || strings.Contains(flagLower, "chrome") {
		baseThreshold = 0.75
	} else if strings.Contains(flagLower, "db") || strings.Contains(flagLower, "postgres") {
		baseThreshold = 0.92
	}

	var bestMatch *rcaKBMatch
	highestConf := -1.0
	var bestWarnings []string

	for i, kb := range knowledges {
		if kb.SimScore < baseThreshold && kb.SimScore > 0 {
			continue
		}
		baseSuccess := kb.SuccessRate / 100.0
		envFactor := 1.0
		recencyFactor := 1.0
		simFactor := kb.SimScore
		if simFactor > 1.0 {
			simFactor = 1.0
		}
		if simFactor <= 0.01 {
			simFactor = 1.0
		}

		var warnings []string
		if kb.OSVersion != "" && devContext.OSVersion != "" && kb.OSVersion != devContext.OSVersion {
			envFactor *= 0.85
			warnings = append(warnings, fmt.Sprintf("OS Mismatch (%s vs %s)", kb.OSVersion, devContext.OSVersion))
		}
		if kb.Site != "" && devContext.SiteID != "" && kb.Site != devContext.SiteID {
			envFactor *= 0.95
			warnings = append(warnings, "Site/Topology Mismatch")
		}
		if kb.LastVerified != nil {
			ageDays := time.Since(*kb.LastVerified).Hours() / 24
			if ageDays > 30 {
				decay := (ageDays / 30.0) * 0.02
				if decay > 0.5 {
					decay = 0.5
				}
				recencyFactor = 1.0 - decay
				warnings = append(warnings, fmt.Sprintf("Stale Knowledge (%.0f days old)", ageDays))
			}
		}
		if simFactor < 0.99 {
			warnings = append(warnings, fmt.Sprintf("Imperfect Similarity (%.0f%% Match)", simFactor*100))
		}

		effectiveConf := baseSuccess * recencyFactor * envFactor * simFactor * 100.0
		if effectiveConf > highestConf {
			highestConf = effectiveConf
			bestMatch = &knowledges[i]
			bestWarnings = warnings
		}
	}

	if bestMatch == nil || highestConf < 75.0 {
		return rootCause, actionLabel, "", false
	}

	priority := "P3"
	if highestConf >= 90.0 {
		priority = "P1"
	} else if highestConf >= 80.0 {
		priority = "P2"
	}
	warningSuffix := ""
	if len(bestWarnings) > 0 {
		warningSuffix = fmt.Sprintf(" | 🔻 Reasons: %s", strings.Join(bestWarnings, ", "))
	}
	newRoot := fmt.Sprintf("[%s] %s (Orig Success: %.1f%% ➔ Adj Conf: %.1f%%%s)",
		priority, bestMatch.RootCause, bestMatch.SuccessRate, highestConf, warningSuffix)

	var stepsArr []string
	newAction := bestMatch.RemediationSteps
	if err := json.Unmarshal([]byte(bestMatch.RemediationSteps), &stepsArr); err == nil && len(stepsArr) > 0 {
		newAction = strings.Join(stepsArr, " → ")
	}
	if audit.ConfidenceScore < (highestConf / 100.0) {
		audit.ConfidenceScore = highestConf / 100.0
	}
	return newRoot, newAction, warningSuffix, true
}
