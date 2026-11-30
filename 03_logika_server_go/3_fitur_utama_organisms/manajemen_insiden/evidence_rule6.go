package incident

import (
	"strconv"
	"strings"
	"time"
)

// loadRule6States evaluates Rule #6 dual-evidence binding and causal asset correlation.
// When filterIncID is non-empty, queries are scoped to that incident only.
func (h *Handler) loadRule6States(filterIncID ...string) map[string]*rule6State {
	states := make(map[string]*rule6State)
	if h.db == nil {
		return states
	}
	targetID := ""
	if len(filterIncID) > 0 {
		targetID = strings.TrimSpace(filterIncID[0])
	}

	allEvTypes := append(append([]string{}, execEvidenceTypes...), postEvidenceTypes...)
	type evEventRow struct {
		IncidentID string    `gorm:"column:incident_id"`
		EventType  string    `gorm:"column:event_type"`
		Payload    string    `gorm:"column:payload"`
		IncAsset   string    `gorm:"column:inc_asset"`
		CreatedAt  time.Time `gorm:"column:created_at"`
	}
	var rows []evEventRow
	if targetID != "" {
		altID := "INC-" + strings.TrimPrefix(strings.ToUpper(targetID), "INC-")
		h.db.Raw(`
			SELECT e.incident_id, e.event_type,
			       COALESCE(CAST(e.payload AS TEXT), '{}') AS payload,
			       COALESCE(i.device_name, '') AS inc_asset,
			       e.created_at
			FROM incident_events e
			LEFT JOIN incidents i ON CAST(i.incident_id AS TEXT) = e.incident_id
			WHERE e.incident_id IN (?, ?) AND e.event_type IN ?
			ORDER BY e.created_at ASC
		`, targetID, altID, allEvTypes).Scan(&rows)
		for i := range rows {
			rows[i].IncidentID = targetID
		}
	} else {
		h.db.Raw(`
			SELECT e.incident_id, e.event_type,
			       COALESCE(CAST(e.payload AS TEXT), '{}') AS payload,
			       COALESCE(i.device_name, '') AS inc_asset,
			       e.created_at
			FROM incident_events e
			LEFT JOIN incidents i ON CAST(i.incident_id AS TEXT) = e.incident_id
			WHERE e.event_type IN ?
			ORDER BY e.created_at ASC
			LIMIT 1000
		`, allEvTypes).Scan(&rows)
	}

	type assetTracker struct {
		incAsset  string
		execAsset string
		postAsset string
	}
	trackers := make(map[string]*assetTracker)

	for _, r := range rows {
		st, ok := states[r.IncidentID]
		if !ok {
			st = &rule6State{}
			states[r.IncidentID] = st
		}
		tr, ok := trackers[r.IncidentID]
		if !ok {
			tr = &assetTracker{incAsset: strings.TrimSpace(r.IncAsset)}
			trackers[r.IncidentID] = tr
		}
		if tr.incAsset == "" && strings.TrimSpace(r.IncAsset) != "" {
			tr.incAsset = strings.TrimSpace(r.IncAsset)
		}

		evAsset, _ := evExtractPayloadAssetAndConf(r.Payload)
		if tr.incAsset != "" && evAsset != "" && !strings.EqualFold(tr.incAsset, evAsset) {
			st.AssetMismatch = true
			continue
		}

		ts := r.CreatedAt
		if isExecEvidenceType(r.EventType) {
			if evAsset != "" {
				if tr.execAsset != "" && !strings.EqualFold(tr.execAsset, evAsset) {
					st.AssetMismatch = true
					continue
				}
				tr.execAsset = evAsset
			}
			if st.ExecAt == nil || ts.Before(*st.ExecAt) {
				tCopy := ts
				st.ExecAt = &tCopy
			}
		} else if isPostEvidenceType(r.EventType) {
			if evAsset != "" {
				if tr.postAsset != "" && !strings.EqualFold(tr.postAsset, evAsset) {
					st.AssetMismatch = true
					continue
				}
				tr.postAsset = evAsset
			}
			if st.PostAt == nil || ts.After(*st.PostAt) {
				tCopy := ts
				st.PostAt = &tCopy
			}
		}
	}

	for id, tr := range trackers {
		st := states[id]
		if tr.execAsset != "" && tr.postAsset != "" && !strings.EqualFold(tr.execAsset, tr.postAsset) {
			st.AssetMismatch = true
		}
		switch {
		case tr.incAsset != "":
			st.TargetAsset = tr.incAsset
		case tr.postAsset != "":
			st.TargetAsset = tr.postAsset
		case tr.execAsset != "":
			st.TargetAsset = tr.execAsset
		}
	}

	// Correlate verification_logs as post-remediation telemetry evidence (consistent with GuardTransition)
	type verRow struct {
		IncidentID int       `gorm:"column:incident_id"`
		Status     string    `gorm:"column:verification_status"`
		Alive      bool      `gorm:"column:service_alive"`
		Rollback   bool      `gorm:"column:rollback_needed"`
		CreatedAt  time.Time `gorm:"column:created_at"`
	}
	var vRows []verRow
	if targetID != "" {
		if incNum, err := strconv.Atoi(targetID); err == nil && incNum > 0 {
			h.db.Raw(`
				SELECT incident_id, COALESCE(verification_status, '') AS verification_status,
				       COALESCE(service_alive, true) AS service_alive,
				       COALESCE(rollback_needed, false) AS rollback_needed,
				       created_at
				FROM verification_logs
				WHERE incident_id = ?
				ORDER BY created_at ASC
			`, incNum).Scan(&vRows)
		}
	} else {
		h.db.Raw(`
			SELECT incident_id, COALESCE(verification_status, '') AS verification_status,
			       COALESCE(service_alive, true) AS service_alive,
			       COALESCE(rollback_needed, false) AS rollback_needed,
			       created_at
			FROM verification_logs
			ORDER BY created_at DESC
			LIMIT 200
		`).Scan(&vRows)
	}
	for _, v := range vRows {
		if v.IncidentID <= 0 {
			continue
		}
		up := strings.ToUpper(strings.TrimSpace(v.Status))
		validPost := !v.Rollback && (v.Alive || up == "SUCCESS" || up == "PASSED" || up == "VERIFIED")
		if !validPost {
			continue
		}
		idStr := strconv.Itoa(v.IncidentID)
		st, ok := states[idStr]
		if !ok {
			st = &rule6State{}
			states[idStr] = st
		}
		if st.PostAt == nil || v.CreatedAt.After(*st.PostAt) {
			tCopy := v.CreatedAt
			st.PostAt = &tCopy
		}
	}

	var passed []string
	if targetID != "" {
		h.db.Raw(`SELECT DISTINCT CAST(incident_id AS TEXT) FROM autonomous_decision_records WHERE CAST(incident_id AS TEXT) = ? AND verification_result = 'PASSED'`, targetID).Scan(&passed)
	} else {
		h.db.Raw(`SELECT DISTINCT CAST(incident_id AS TEXT) FROM autonomous_decision_records WHERE verification_result = 'PASSED'`).Scan(&passed)
	}
	for _, id := range passed {
		st, ok := states[id]
		if !ok {
			st = &rule6State{}
			states[id] = st
		}
		st.DecisionPassed = true
	}

	for _, st := range states {
		st.Bound = !st.AssetMismatch && st.ExecAt != nil && st.PostAt != nil && !st.PostAt.Before(*st.ExecAt)
		switch {
		case st.AssetMismatch:
			st.Verdict = "INVALID: target_asset mismatch (causal correlation Rule #6)"
		case st.Bound:
			st.Verdict = "DUAL-EVIDENCE BOUND (T_post ≥ T_exec)"
		case st.ExecAt != nil && st.PostAt == nil:
			st.Verdict = "AWAITING post_remediation_evidence"
		case st.ExecAt == nil && st.PostAt != nil:
			st.Verdict = "INVALID: post_remediation_evidence tanpa execution_evidence"
		case st.ExecAt != nil && st.PostAt != nil:
			st.Verdict = "INVALID: T_post < T_exec"
		case st.DecisionPassed:
			st.Verdict = "ADR PASSED — MENUNGGU dual-evidence T_exec & T_post Rule #6"
		default:
			st.Verdict = "NO REMEDIATION EVIDENCE"
		}
	}
	return states
}
