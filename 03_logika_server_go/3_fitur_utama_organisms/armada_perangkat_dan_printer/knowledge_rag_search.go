package api

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"net/http"
	"sort"
	"strings"
)

// SearchKnowledgeRAG — GET/POST /api/knowledge/rag/search
// Performs federated single-pane search across governance_sops, knowledge_v2_documents,
// validated_knowledge_base, knowledge_vectors, incident_post_mortems, playbooks, and custom_knowledge.json.
func (h *Handler) SearchKnowledgeRAG(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	category := strings.ToUpper(strings.TrimSpace(c.Query("category")))
	if c.Request.Method == http.MethodPost {
		var body struct {
			Query    string `json:"query"`
			Category string `json:"category"`
		}
		if err := c.ShouldBindJSON(&body); err == nil {
			if body.Query != "" {
				query = strings.TrimSpace(body.Query)
			}
			if body.Category != "" {
				category = strings.ToUpper(strings.TrimSpace(body.Category))
			}
		}
	}
	if category == "" {
		category = "ALL"
	}
	wantSOP := category == "ALL" || category == "SOP"
	wantRCA := category == "ALL" || category == "RCA"
	wantPlaybook := category == "ALL" || category == "PLAYBOOK"

	results := make([]federatedKnowledgeResult, 0)
	likeParam := "%" + query + "%"

	if h.db != nil {
		// 1. SOP Lifecycle (governance_sops + knowledge_v2_documents + validated_knowledge_base)
		if wantSOP {
			type sopRow struct {
				SopID       int64   `gorm:"column:sop_id"`
				Name        string  `gorm:"column:name"`
				Title       string  `gorm:"column:title"`
				Description string  `gorm:"column:description"`
				Symptoms    string  `gorm:"column:symptoms"`
				Trigger     string  `gorm:"column:trigger"`
				Remediation string  `gorm:"column:remediation"`
				Status      string  `gorm:"column:status"`
				Confidence  float64 `gorm:"column:confidence"`
			}
			var sops []sopRow
			h.db.Raw(`
				SELECT sop_id, COALESCE(name, '') AS name, COALESCE(title, '') AS title,
				       COALESCE(description, '') AS description, COALESCE(symptoms, '') AS symptoms,
				       COALESCE(trigger, '') AS trigger, COALESCE(remediation, '') AS remediation,
				       COALESCE(status, 'ACTIVE') AS status, COALESCE(confidence, 0.95) AS confidence
				FROM governance_sops
				ORDER BY CASE WHEN UPPER(COALESCE(status, '')) = 'ACTIVE' THEN 0 ELSE 1 END, sop_id ASC
				LIMIT 50
			`).Scan(&sops)
			for _, s := range sops {
				title := s.Title
				if title == "" {
					title = s.Name
				}
				ok, score := computeTextMatchScore(query, s.Confidence, title, s.Name, s.Description, s.Symptoms, s.Trigger, s.Remediation)
				if !ok {
					continue
				}
				desc := s.Description
				if desc == "" {
					desc = fmt.Sprintf("Trigger: %s · Remediation: %s", s.Trigger, s.Remediation)
				}
				results = append(results, federatedKnowledgeResult{
					ID:          fmt.Sprintf("SOP-%d", s.SopID),
					Title:       title,
					Category:    "SOP",
					Source:      "governance_sops",
					Description: desc,
					Remediation: s.Remediation,
					Status:      s.Status,
					Layer:       7,
					MatchPct:    score,
					Executable:  true,
				})
			}

			type docV2Row struct {
				DocID    string `gorm:"column:doc_id"`
				Title    string `gorm:"column:title"`
				Domain   string `gorm:"column:domain_layer"`
				Category string `gorm:"column:category"`
				Layer    int    `gorm:"column:osi_layer"`
				Status   string `gorm:"column:status"`
				Severity string `gorm:"column:severity"`
			}
			var v2Docs []docV2Row
			h.db.Raw(`SELECT doc_id, COALESCE(title, '') AS title, COALESCE(domain_layer, '') AS domain_layer, COALESCE(category, 'SOP') AS category, COALESCE(osi_layer, 3) AS osi_layer, COALESCE(status, 'APPROVED') AS status, COALESCE(severity, 'HIGH') AS severity FROM knowledge_v2_documents LIMIT 25`).Scan(&v2Docs)
			for _, d := range v2Docs {
				ok, score := computeTextMatchScore(query, 96.0, d.DocID, d.Title, d.Domain, d.Category, d.Severity)
				if !ok {
					continue
				}
				results = append(results, federatedKnowledgeResult{
					ID:          d.DocID,
					Title:       d.Title,
					Category:    "SOP",
					Source:      "knowledge_v2_documents · " + d.Domain,
					Description: fmt.Sprintf("RAG 2.0 Document (%s · Layer %d · Severity %s)", d.Domain, d.Layer, d.Severity),
					Remediation: d.DocID,
					Status:      d.Status,
					Layer:       d.Layer,
					MatchPct:    score,
					Executable:  true,
				})
			}
		}

		// 2. RCA Postmortem & Vector Embeddings (knowledge_vectors + incident_post_mortems)
		if wantRCA {
			type vecRow struct {
				IncidentID string  `gorm:"column:incident_id"`
				Title      string  `gorm:"column:title"`
				Symptoms   string  `gorm:"column:symptoms"`
				RootCause  string  `gorm:"column:root_cause"`
				Resolution string  `gorm:"column:resolution"`
				Confidence float64 `gorm:"column:confidence"`
				Layer      int     `gorm:"column:layer"`
			}
			var vecs []vecRow
			if query != "" {
				h.db.Raw(`
					SELECT incident_id, COALESCE(title, '') AS title, COALESCE(symptoms, '') AS symptoms,
					       COALESCE(root_cause, '') AS root_cause, COALESCE(resolution, '') AS resolution,
					       COALESCE(confidence, 95) AS confidence, COALESCE(layer, 7) AS layer
					FROM knowledge_vectors
					WHERE UPPER(COALESCE(status, 'ACTIVE')) NOT IN ('ARCHIVED', 'REJECTED', 'REJECTED_SANDBOX', 'PENDING_HITL_REVIEW', 'DEPRECATED')
					  AND (title ILIKE ? OR symptoms ILIKE ? OR root_cause ILIKE ? OR resolution ILIKE ? OR incident_id ILIKE ?)
					ORDER BY
						CASE WHEN UPPER(COALESCE(status, '')) IN ('GOLDEN', 'CANONICAL_GOLDEN_SOP') THEN 0 ELSE 1 END,
						confidence DESC
					LIMIT 25
				`, likeParam, likeParam, likeParam, likeParam, likeParam).Scan(&vecs)
			} else {
				h.db.Raw(`
					SELECT incident_id, COALESCE(title, '') AS title, COALESCE(symptoms, '') AS symptoms,
					       COALESCE(root_cause, '') AS root_cause, COALESCE(resolution, '') AS resolution,
					       COALESCE(confidence, 95) AS confidence, COALESCE(layer, 7) AS layer
					FROM knowledge_vectors
					WHERE UPPER(COALESCE(status, 'ACTIVE')) NOT IN ('ARCHIVED', 'REJECTED', 'REJECTED_SANDBOX', 'PENDING_HITL_REVIEW', 'DEPRECATED')
					ORDER BY
						CASE WHEN UPPER(COALESCE(status, '')) IN ('GOLDEN', 'CANONICAL_GOLDEN_SOP') THEN 0 ELSE 1 END,
						confidence DESC
					LIMIT 15
				`).Scan(&vecs)
			}
			for _, v := range vecs {
				ok, score := computeTextMatchScore(query, v.Confidence, v.IncidentID, v.Title, v.Symptoms, v.RootCause, v.Resolution)
				if !ok {
					continue
				}
				title := v.Title
				if title == "" {
					title = "RAG Vector · " + v.IncidentID
				}
				desc := fmt.Sprintf("Gejala: %s | Root Cause: %s", v.Symptoms, v.RootCause)
				if len(desc) > 220 {
					desc = desc[:220] + "…"
				}
				results = append(results, federatedKnowledgeResult{
					ID:          v.IncidentID,
					Title:       title,
					Category:    "RCA",
					Source:      "knowledge_vectors",
					Description: desc,
					Remediation: v.Resolution,
					Status:      "INDEXED",
					Layer:       v.Layer,
					MatchPct:    score,
					Executable:  false,
				})
			}

			type pmRow struct {
				ID         int    `gorm:"column:post_mortem_id"`
				IncidentID int    `gorm:"column:incident_id"`
				DeviceName string `gorm:"column:device_name"`
				Flag       string `gorm:"column:flag"`
				Summary    string `gorm:"column:rca_summary"`
				Effect     string `gorm:"column:remediation_effectiveness"`
			}
			var pms []pmRow
			h.db.Raw(`SELECT post_mortem_id, COALESCE(incident_id, 0) AS incident_id, COALESCE(device_name, '') AS device_name, COALESCE(flag, '') AS flag, COALESCE(rca_summary, '') AS rca_summary, COALESCE(remediation_effectiveness, '') AS remediation_effectiveness FROM incident_post_mortems ORDER BY post_mortem_id DESC LIMIT 15`).Scan(&pms)
			for _, pm := range pms {
				ok, score := computeTextMatchScore(query, 94.0, pm.DeviceName, pm.Flag, pm.Summary, pm.Effect)
				if !ok {
					continue
				}
				results = append(results, federatedKnowledgeResult{
					ID:          fmt.Sprintf("PM-%d", pm.ID),
					Title:       fmt.Sprintf("Postmortem #%d · %s (%s)", pm.IncidentID, pm.Flag, pm.DeviceName),
					Category:    "RCA",
					Source:      "incident_post_mortems",
					Description: pm.Summary,
					Remediation: pm.Effect,
					Status:      "VERIFIED",
					Layer:       3,
					MatchPct:    score,
					Executable:  false,
				})
			}
		}

		// 3. Playbooks (playbooks)
		if wantPlaybook {
			type pbRow struct {
				ID          int    `gorm:"column:id"`
				Name        string `gorm:"column:name"`
				Description string `gorm:"column:description"`
				Category    string `gorm:"column:category"`
				Script      string `gorm:"column:script"`
				Layer       int    `gorm:"column:target_layer"`
				Status      string `gorm:"column:status"`
				RiskLevel   string `gorm:"column:risk_level"`
			}
			var pbs []pbRow
			if query != "" {
				h.db.Raw(`
					SELECT id, COALESCE(name, '') AS name, COALESCE(description, '') AS description,
					       COALESCE(category, 'General') AS category, COALESCE(script, '') AS script,
					       COALESCE(target_layer, 3) AS target_layer, COALESCE(status, 'ACTIVE') AS status,
					       COALESCE(risk_level, 'LOW') AS risk_level
					FROM playbooks
					WHERE name ILIKE ? OR description ILIKE ? OR category ILIKE ? OR script ILIKE ?
					ORDER BY id DESC
					LIMIT 20
				`, likeParam, likeParam, likeParam, likeParam).Scan(&pbs)
			} else {
				h.db.Raw(`
					SELECT id, COALESCE(name, '') AS name, COALESCE(description, '') AS description,
					       COALESCE(category, 'General') AS category, COALESCE(script, '') AS script,
					       COALESCE(target_layer, 3) AS target_layer, COALESCE(status, 'ACTIVE') AS status,
					       COALESCE(risk_level, 'LOW') AS risk_level
					FROM playbooks
					ORDER BY id DESC
					LIMIT 15
				`).Scan(&pbs)
			}
			for _, pb := range pbs {
				ok, score := computeTextMatchScore(query, 93.0, pb.Name, pb.Description, pb.Category, pb.Script)
				if !ok {
					continue
				}
				results = append(results, federatedKnowledgeResult{
					ID:          fmt.Sprintf("PB-%d", pb.ID),
					Title:       pb.Name,
					Category:    "PLAYBOOK",
					Source:      "playbooks · " + pb.Category,
					Description: fmt.Sprintf("[%s Risk · L%d] %s", pb.RiskLevel, pb.Layer, pb.Description),
					Remediation: pb.Name,
					Status:      pb.Status,
					Layer:       pb.Layer,
					MatchPct:    score,
					Executable:  true,
				})
			}
		}
	}

	// 4. Local KnowledgeEngine (custom_knowledge.json) fallback/augmentation
	if wantSOP || wantRCA {
		for _, item := range knowledge.GlobalEngine.GetItems() {
			ok, score := computeTextMatchScore(query, 92.0, item.ID, item.Category, item.Symptom, item.RootCause, strings.Join(item.Keywords, " "), strings.Join(item.RemediationSteps, " "))
			if !ok {
				continue
			}
			results = append(results, federatedKnowledgeResult{
				ID:          item.ID,
				Title:       item.Symptom,
				Category:    "SOP",
				Source:      "custom_knowledge · " + item.Category,
				Description: "Root Cause: " + item.RootCause + " | Steps: " + strings.Join(item.RemediationSteps, "; "),
				Remediation: item.ID,
				Status:      "ACTIVE",
				Layer:       7,
				MatchPct:    score,
				Executable:  true,
			})
		}
	}

	if len(results) > 0 {
		dedup := make([]federatedKnowledgeResult, 0, len(results))
		seen := make(map[string]bool, len(results))
		for _, r := range results {
			sig := strings.ToLower(strings.TrimSpace(r.Title)) + "|" + strings.ToLower(strings.TrimSpace(r.Remediation))
			if seen[sig] {
				continue
			}
			seen[sig] = true
			dedup = append(dedup, r)
		}
		results = dedup
	}

	sort.SliceStable(results, func(i, j int) bool {
		return results[i].MatchPct > results[j].MatchPct
	})
	if len(results) > 35 {
		results = results[:35]
	}

	c.JSON(http.StatusOK, gin.H{
		"status":   "success",
		"query":    query,
		"category": category,
		"count":    len(results),
		"results":  results,
	})
}
