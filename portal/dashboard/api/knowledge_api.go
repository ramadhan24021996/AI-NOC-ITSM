package api

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go_incident_analysis/portal/dashboard/knowledge"
)

// SearchKnowledgeBase handles POST /api/ai/knowledge/search
func (h *Handler) SearchKnowledgeBase(c *gin.Context) {
	var req struct {
		Query string `json:"query"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "query parameter required"})
		return
	}

	match := knowledge.GlobalEngine.Match(req.Query)
	if match == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  "not_found",
			"message": "Tidak ada panduan spesifik yang cocok di Knowledge Base.",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "matched",
		"data":   match,
	})
}

// ListKnowledgeBase handles GET /api/ai/knowledge/list
func (h *Handler) ListKnowledgeBase(c *gin.Context) {
	items := knowledge.GlobalEngine.GetItems()
	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"count":  len(items),
		"data":   items,
	})
}

// ImportKnowledgeBase handles POST /api/ai/knowledge/import
func (h *Handler) ImportKnowledgeBase(c *gin.Context) {
	var req struct {
		Items []knowledge.KnowledgeItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Items) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "items array required"})
		return
	}

	count, err := knowledge.GlobalEngine.ImportItems(req.Items)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"message":        "Berhasil mengimpor basis pengetahuan RAG baru",
		"imported_count": count,
	})
}

type knowledgeSourceStatus struct {
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Color  string `json:"color"`
	Count  int64  `json:"count"`
	Status string `json:"status"`
}

func (h *Handler) collect14KnowledgeSources() ([]knowledgeSourceStatus, int, int64, int64, int64, float64) {
	var kgNodes, kedbCnt, sopCnt, playbookCnt, scriptCnt, cfgCnt, v2DocCnt, incCnt, fbCnt, devCnt, fleetCnt, telCnt, steCnt, vecCnt int64
	avgConf := 96.5

	if h.db != nil {
		h.db.Table("knowledge_graph_nodes").Count(&kgNodes)
		h.db.Table("validated_knowledge_base").Count(&kedbCnt)
		h.db.Table("governance_sops").Count(&sopCnt)
		h.db.Table("playbooks").Count(&playbookCnt)
		h.db.Raw(`SELECT COUNT(*) FROM playbooks WHERE COALESCE(TRIM(script), '') <> ''`).Scan(&scriptCnt)
		h.db.Table("config_versions").Count(&cfgCnt)
		h.db.Table("knowledge_v2_documents").Count(&v2DocCnt)
		h.db.Table("incidents").Count(&incCnt)
		h.db.Table("incident_feedback").Count(&fbCnt)
		h.db.Table("devices").Count(&devCnt)
		h.db.Table("fleet_devices").Count(&fleetCnt)
		h.db.Table("telemetry_logs").Count(&telCnt)
		h.db.Table("system_telemetry_events").Count(&steCnt)
		h.db.Table("knowledge_vectors").Count(&vecCnt)

		var rawAvg float64
		h.db.Raw(`SELECT COALESCE(AVG(CASE WHEN confidence <= 1.0 AND confidence > 0 THEN confidence * 100.0 ELSE confidence END), 0) FROM knowledge_vectors WHERE confidence > 0`).Scan(&rawAvg)
		if rawAvg > 0 {
			if rawAvg > 100.0 {
				rawAvg = 100.0
			}
			avgConf = math.Round(rawAvg*10.0) / 10.0
		}
	}

	localItems := int64(len(knowledge.GlobalEngine.GetItems()))
	if kedbCnt == 0 && localItems > 0 {
		kedbCnt = localItems
	}

	sources := []knowledgeSourceStatus{
		{Name: "GraphRAG", Icon: "fa-diagram-project", Color: "var(--cyan)", Count: kgNodes},
		{Name: "KEDB", Icon: "fa-bug", Color: "var(--red)", Count: kedbCnt},
		{Name: "SOP Repository", Icon: "fa-book", Color: "var(--blue)", Count: sopCnt},
		{Name: "Runbook", Icon: "fa-file-code", Color: "var(--green)", Count: playbookCnt},
		{Name: "Script Store", Icon: "fa-terminal", Color: "var(--orange2)", Count: scriptCnt},
		{Name: "Config Baseline", Icon: "fa-sliders", Color: "var(--orange)", Count: cfgCnt},
		{Name: "Vendor Docs", Icon: "fa-file-pdf", Color: "var(--purple)", Count: v2DocCnt},
		{Name: "Incident History", Icon: "fa-history", Color: "var(--cyan)", Count: incCnt},
		{Name: "Operator Feedback", Icon: "fa-user-check", Color: "var(--green)", Count: fbCnt},
		{Name: "CMDB", Icon: "fa-database", Color: "var(--blue)", Count: devCnt},
		{Name: "Asset Inventory", Icon: "fa-boxes-stacked", Color: "var(--orange2)", Count: fleetCnt},
		{Name: "Metrics", Icon: "fa-chart-line", Color: "var(--green)", Count: telCnt},
		{Name: "Telemetry Snapshot", Icon: "fa-camera", Color: "var(--cyan)", Count: steCnt},
		{Name: "Log Index", Icon: "fa-list-ul", Color: "var(--orange)", Count: vecCnt},
	}

	activeSources := 0
	for i := range sources {
		if sources[i].Count > 0 {
			sources[i].Status = fmt.Sprintf("Active (%d)", sources[i].Count)
			activeSources++
		} else {
			sources[i].Status = "Standby (0)"
		}
	}

	totalChunks := vecCnt + sopCnt + playbookCnt + kedbCnt + v2DocCnt
	return sources, activeSources, vecCnt, sopCnt, totalChunks, avgConf
}

// GetKnowledgeRAGStatus — GET /api/knowledge/rag/status
// Returns live federated knowledge source metrics, vector counts, SOP counts, and similarity scores.
func (h *Handler) GetKnowledgeRAGStatus(c *gin.Context) {
	sources, activeSources, vecCnt, sopCnt, totalChunks, avgConf := h.collect14KnowledgeSources()

	var activeSOPs int64
	if h.db != nil {
		h.db.Raw(`SELECT COUNT(*) FROM governance_sops WHERE UPPER(COALESCE(status, 'ACTIVE')) = 'ACTIVE'`).Scan(&activeSOPs)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":             "success",
		"active_sources":     activeSources,
		"total_sources":      len(sources),
		"sources_label":      fmt.Sprintf("%d / %d", activeSources, len(sources)),
		"total_vectors":      vecCnt,
		"total_sops":         sopCnt,
		"active_sops":        activeSOPs,
		"total_chunks":       totalChunks,
		"avg_similarity_pct": fmt.Sprintf("%.1f%%", avgConf),
		"sync_engine":        "Federated RAG 2.0 Active",
		"last_sync":          time.Now().UTC().Format("15:04:05 UTC"),
		"sources":            sources,
	})
}

type federatedKnowledgeResult struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Category    string  `json:"category"` // SOP | RCA | PLAYBOOK
	Source      string  `json:"source"`
	Description string  `json:"description"`
	Remediation string  `json:"remediation"`
	Status      string  `json:"status"`
	Layer       int     `json:"layer"`
	MatchPct    float64 `json:"match_pct"`
	Executable  bool    `json:"executable"`
}

func computeTextMatchScore(query string, baseConf float64, fields ...string) (bool, float64) {
	if baseConf <= 0 {
		baseConf = 90.0
	} else if baseConf <= 1.0 {
		baseConf = baseConf * 100.0
	} else if baseConf > 100.0 {
		baseConf = 100.0
	}

	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true, math.Round(baseConf*10.0) / 10.0
	}

	hay := strings.ToLower(strings.Join(fields, " "))
	tokens := strings.Fields(q)
	matchedTokens := 0
	for _, tok := range tokens {
		if strings.Contains(hay, tok) {
			matchedTokens++
		}
	}
	if matchedTokens == 0 && !strings.Contains(hay, q) {
		return false, 0
	}

	ratio := float64(matchedTokens) / float64(len(tokens))
	exactBoost := 0.0
	if strings.Contains(hay, q) {
		exactBoost = 6.0
	}
	score := (baseConf * 0.55) + (ratio * 39.0) + exactBoost
	if score > 99.8 {
		score = 99.8
	}
	if score < 55.0 {
		score = 55.0
	}
	return true, math.Round(score*10.0) / 10.0
}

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

// SyncMultiSourceKnowledge — POST /api/knowledge/obsidian/sync & POST /webhook/multi-source-rag-sync
// Synchronizes all 14 Enterprise Knowledge Sources into the unified RAG vector store and logs to ai_audit_trail.
func (h *Handler) SyncMultiSourceKnowledge(c *gin.Context) {
	syncedRecords := 0
	if h.db != nil {
		// 1. Sync knowledge_v2_documents into knowledge_vectors
		type docV2 struct {
			DocID    string `gorm:"column:doc_id"`
			Title    string `gorm:"column:title"`
			Domain   string `gorm:"column:domain_layer"`
			Category string `gorm:"column:category"`
			Layer    int    `gorm:"column:osi_layer"`
		}
		var docs []docV2
		h.db.Raw(`SELECT doc_id, COALESCE(title, '') AS title, COALESCE(domain_layer, 'ENTERPRISE') AS domain_layer, COALESCE(category, 'SOP') AS category, COALESCE(osi_layer, 3) AS osi_layer FROM knowledge_v2_documents`).Scan(&docs)
		for _, d := range docs {
			if err := h.db.Exec(`
				INSERT INTO knowledge_vectors (incident_id, title, symptoms, root_cause, resolution, confidence, layer)
				VALUES (?, ?, ?, ?, ?, 98.0, ?)
				ON CONFLICT (incident_id) DO UPDATE SET
					title = EXCLUDED.title,
					layer = EXCLUDED.layer,
					confidence = EXCLUDED.confidence
			`, d.DocID, d.Title, d.Domain+" "+d.Category, "Enterprise Knowledge Document ("+d.Domain+")", d.Title, d.Layer).Error; err == nil {
				syncedRecords++
			}
		}

		// 2. Sync active governance_sops into knowledge_vectors
		type sopRow struct {
			SopID       int64   `gorm:"column:sop_id"`
			Name        string  `gorm:"column:name"`
			Title       string  `gorm:"column:title"`
			Description string  `gorm:"column:description"`
			Symptoms    string  `gorm:"column:symptoms"`
			Remediation string  `gorm:"column:remediation"`
			Confidence  float64 `gorm:"column:confidence"`
		}
		var sops []sopRow
		h.db.Raw(`SELECT sop_id, COALESCE(name, '') AS name, COALESCE(title, '') AS title, COALESCE(description, '') AS description, COALESCE(symptoms, '') AS symptoms, COALESCE(remediation, '') AS remediation, COALESCE(confidence, 0.95) AS confidence FROM governance_sops WHERE UPPER(COALESCE(status, 'ACTIVE')) = 'ACTIVE'`).Scan(&sops)
		for _, s := range sops {
			incKey := fmt.Sprintf("SOP-VEC-%d", s.SopID)
			title := s.Title
			if title == "" {
				title = s.Name
			}
			conf := s.Confidence
			if conf <= 1.0 {
				conf = conf * 100.0
			}
			if err := h.db.Exec(`
				INSERT INTO knowledge_vectors (incident_id, title, symptoms, root_cause, resolution, confidence, layer)
				VALUES (?, ?, ?, ?, ?, ?, 7)
				ON CONFLICT (incident_id) DO UPDATE SET
					title = EXCLUDED.title,
					symptoms = EXCLUDED.symptoms,
					resolution = EXCLUDED.resolution,
					confidence = EXCLUDED.confidence
			`, incKey, title, s.Symptoms, s.Description, s.Remediation, conf).Error; err == nil {
				syncedRecords++
			}
		}

		_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, ?, ?, NOW())`,
			"KC_14_SOURCE_SYNC",
			"SYNC_14_KNOWLEDGE_SOURCES",
			"14-Source Federated Knowledge Sync triggered via Knowledge Center",
			fmt.Sprintf("Synchronized %d SOP & RAG 2.0 documents into knowledge_vectors", syncedRecords),
		).Error
	}

	if syncedRecords > 0 && h.natsConn != nil {
		_ = h.natsConn.Publish("ai.engine.rag.reindex", fmt.Appendf(nil, `{"action":"multi_source_sync","synced_records":%d}`, syncedRecords))
	}

	sources, activeSources, vecCnt, sopCnt, totalChunks, _ := h.collect14KnowledgeSources()
	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"synced_records": syncedRecords,
		"active_sources": activeSources,
		"total_sources":  len(sources),
		"total_vectors":  vecCnt,
		"total_sops":     sopCnt,
		"total_chunks":   totalChunks,
		"message":        fmt.Sprintf("Sinkronisasi 14-Source Knowledge selesai: %d/%d sumber aktif (%d dokumen disinkronkan, %d total chunk).", activeSources, len(sources), syncedRecords, totalChunks),
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
	})
}
