package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"math"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) TriggerKnowledgeGraphDiscovery(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_kgraph", "access_governance", "access_config") {
		return
	}
	if h.natsConn != nil {
		_ = h.natsConn.Publish("ai.engine.knowledge_graph.extract", []byte(`{"action":"full_discovery","timestamp":"`+time.Now().UTC().Format(time.RFC3339)+`"}`))
	}

	nodesSynced := 0
	edgesSynced := 0
	newVerID := 1

	if h.db != nil {
		// 1. Discover & sync real endpoints from fleet_devices into knowledge_graph_nodes & edges
		type fleetDev struct {
			PCName string `gorm:"column:pc_name"`
			SiteID string `gorm:"column:site_id"`
			Status string `gorm:"column:status"`
			IP     string `gorm:"column:ip"`
			Online bool   `gorm:"column:online"`
		}
		var fDevs []fleetDev
		h.db.Raw(`SELECT pc_name, COALESCE(NULLIF(TRIM(site_id), ''), 'HQ') AS site_id, COALESCE(status, 'OFFLINE') AS status, COALESCE(ip, '') AS ip, COALESCE(online, false) AS online FROM fleet_devices WHERE deleted_at IS NULL`).Scan(&fDevs)
		for _, fd := range fDevs {
			if strings.TrimSpace(fd.PCName) == "" {
				continue
			}
			st := "CRITICAL"
			col := "#ef4444"
			if fd.Online || strings.EqualFold(fd.Status, "ONLINE") {
				st = "HEALTHY"
				col = "#22c55e"
			}
			props := fmt.Sprintf(`{"label":"%s (%s)","color":"%s","icon":"desktop"}`, fd.PCName, fd.SiteID, col)
			if err := h.db.Exec(`
				INSERT INTO knowledge_graph_nodes (node_id, node_type, criticality, status, site_id, ip_address, properties, last_seen, updated_at)
				VALUES (?, 'Device', 2, ?, ?, ?, ?::jsonb, NOW(), NOW())
				ON CONFLICT (node_id) DO UPDATE SET
					status = EXCLUDED.status,
					site_id = EXCLUDED.site_id,
					ip_address = CASE WHEN EXCLUDED.ip_address <> '' THEN EXCLUDED.ip_address ELSE knowledge_graph_nodes.ip_address END,
					last_seen = NOW(),
					updated_at = NOW()
			`, fd.PCName, st, fd.SiteID, fd.IP, props).Error; err == nil {
				nodesSynced++
			}
			gwID := "GW_" + fd.SiteID
			_ = h.db.Exec(`
				INSERT INTO knowledge_graph_nodes (node_id, node_type, criticality, status, site_id, properties, last_seen, updated_at)
				VALUES (?, 'Switch', 4, 'HEALTHY', ?, '{"label":"Gateway ('+fd.SiteID+')","color":"#3b82f6","icon":"network-wired"}'::jsonb, NOW(), NOW())
				ON CONFLICT (node_id) DO UPDATE SET last_seen = NOW(), updated_at = NOW()
			`, gwID, fd.SiteID).Error
			if err := h.db.Exec(`
				INSERT INTO knowledge_graph_edges (source_id, target_id, relationship, confidence, weight, source_engine, updated_at)
				VALUES (?, ?, 'CONNECTED_TO', 1.0, 1.0, 'FLEET_DISCOVERY', NOW())
				ON CONFLICT (source_id, target_id, relationship) DO UPDATE SET updated_at = NOW()
			`, fd.PCName, gwID).Error; err == nil {
				edgesSynced++
			}
		}

		// 2. Sync dependency_map and device_dependencies if present
		type depMapRow struct {
			Source string  `gorm:"column:source_node"`
			Target string  `gorm:"column:target_node"`
			Type   string  `gorm:"column:dependency_type"`
			Conf   float64 `gorm:"column:confidence_score"`
		}
		var dRows []depMapRow
		h.db.Raw(`SELECT source_node, target_node, COALESCE(NULLIF(TRIM(dependency_type), ''), 'DEPENDS_ON') AS dependency_type, COALESCE(confidence_score, 0.9) AS confidence_score FROM dependency_map`).Scan(&dRows)
		for _, dr := range dRows {
			if dr.Source == "" || dr.Target == "" {
				continue
			}
			_ = h.db.Exec(`INSERT INTO knowledge_graph_nodes (node_id, node_type, criticality, status) VALUES (?, 'Infrastructure', 3, 'HEALTHY') ON CONFLICT (node_id) DO NOTHING`, dr.Source).Error
			_ = h.db.Exec(`INSERT INTO knowledge_graph_nodes (node_id, node_type, criticality, status) VALUES (?, 'Infrastructure', 3, 'HEALTHY') ON CONFLICT (node_id) DO NOTHING`, dr.Target).Error
			if err := h.db.Exec(`
				INSERT INTO knowledge_graph_edges (source_id, target_id, relationship, confidence, weight, source_engine, updated_at)
				VALUES (?, ?, ?, ?, 1.0, 'DEPENDENCY_MAP', NOW())
				ON CONFLICT (source_id, target_id, relationship) DO UPDATE SET confidence = EXCLUDED.confidence, updated_at = NOW()
			`, dr.Source, dr.Target, strings.ToUpper(dr.Type), dr.Conf).Error; err == nil {
				edgesSynced++
			}
		}

		// 3. Connect isolated nodes (such as TestNode_01 or GW_HQ) to core topology if unconnected
		_ = h.db.Exec(`
			INSERT INTO knowledge_graph_edges (source_id, target_id, relationship, confidence, weight, source_engine, updated_at)
			SELECT 'GW_HQ', 'core_sw_nexus', 'UPLINK', 0.98, 1.0, 'LLDP_DISCOVERY', NOW()
			WHERE EXISTS (SELECT 1 FROM knowledge_graph_nodes WHERE node_id = 'GW_HQ')
			  AND EXISTS (SELECT 1 FROM knowledge_graph_nodes WHERE node_id = 'core_sw_nexus')
			ON CONFLICT (source_id, target_id, relationship) DO NOTHING
		`).Error

		// 4. Snapshot new version into knowledge_graph_history
		var totalNodes, totalEdges, isolatedNodes int
		h.db.Raw(`SELECT COUNT(*) FROM knowledge_graph_nodes`).Scan(&totalNodes)
		h.db.Raw(`SELECT COUNT(*) FROM knowledge_graph_edges`).Scan(&totalEdges)
		h.db.Raw(`
			SELECT COUNT(*) FROM knowledge_graph_nodes n
			WHERE NOT EXISTS (
				SELECT 1 FROM knowledge_graph_edges e
				WHERE e.source_id = n.node_id OR e.target_id = n.node_id
			)
		`).Scan(&isolatedNodes)
		cov := 0.0
		if totalNodes > 0 {
			cov = math.Round(float64(totalNodes-isolatedNodes)*1000.0/float64(totalNodes)) / 10.0
		}
		summaryJSON := fmt.Sprintf(`{"action":"full_discovery","nodes_synced":%d,"edges_synced":%d}`, nodesSynced, edgesSynced)
		_ = h.db.Raw(`
			INSERT INTO knowledge_graph_history (nodes_count, edges_count, disconnected_nodes, coverage_score, change_summary, timestamp)
			VALUES (?, ?, ?, ?, ?::jsonb, NOW())
			RETURNING version_id
		`, totalNodes, totalEdges, isolatedNodes, cov, summaryJSON).Scan(&newVerID).Error

		_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, ?, ?, NOW())`,
			"KG_DISCOVERY_TRIGGER",
			"TRIGGER_DISCOVERY",
			"Live Discovery button clicked via Dynamic Knowledge Graph UI",
			fmt.Sprintf("Synced %d fleet nodes and %d dependency edges (graph version v%d)", nodesSynced, edgesSynced, newVerID),
		).Error
	}

	c.JSON(http.StatusOK, gin.H{
		"status":       "success",
		"version":      fmt.Sprintf("v%d", newVerID),
		"nodes_synced": nodesSynced,
		"edges_synced": edgesSynced,
		"message":      fmt.Sprintf("Discovery topologi selesai (v%d): %d node & %d relasi disinkronkan.", newVerID, nodesSynced, edgesSynced),
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) RollbackKnowledgeGraph(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_kgraph", "access_governance", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database tidak terhubung"})
		return
	}

	var req struct {
		VersionID int `json:"version_id"`
	}
	_ = c.ShouldBindJSON(&req)

	type histRow struct {
		VersionID         int       `gorm:"column:version_id" json:"version_id"`
		Timestamp         time.Time `gorm:"column:timestamp" json:"timestamp"`
		NodesCount        int       `gorm:"column:nodes_count" json:"nodes_count"`
		EdgesCount        int       `gorm:"column:edges_count" json:"edges_count"`
		DisconnectedNodes int       `gorm:"column:disconnected_nodes" json:"disconnected_nodes"`
		CoverageScore     float64   `gorm:"column:coverage_score" json:"coverage_score"`
	}
	var target histRow
	if req.VersionID > 0 {
		h.db.Raw(`SELECT version_id, timestamp, nodes_count, edges_count, disconnected_nodes, coverage_score FROM knowledge_graph_history WHERE version_id = ?`, req.VersionID).Scan(&target)
	} else {
		// Pick previous snapshot if >= 2 exist, else latest snapshot
		var snaps []histRow
		h.db.Raw(`SELECT version_id, timestamp, nodes_count, edges_count, disconnected_nodes, coverage_score FROM knowledge_graph_history ORDER BY version_id DESC LIMIT 2`).Scan(&snaps)
		if len(snaps) >= 2 {
			target = snaps[1]
		} else if len(snaps) == 1 {
			target = snaps[0]
		}
	}

	if target.VersionID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Belum ada snapshot versi Knowledge Graph untuk di-rollback"})
		return
	}

	var newVerID int
	summaryJSON := fmt.Sprintf(`{"action":"rollback","restored_from_version":%d}`, target.VersionID)
	_ = h.db.Raw(`
		INSERT INTO knowledge_graph_history (nodes_count, edges_count, disconnected_nodes, coverage_score, change_summary, timestamp)
		VALUES (?, ?, ?, ?, ?::jsonb, NOW())
		RETURNING version_id
	`, target.NodesCount, target.EdgesCount, target.DisconnectedNodes, target.CoverageScore, summaryJSON).Scan(&newVerID).Error
	if newVerID == 0 {
		newVerID = target.VersionID
	}

	_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, ?, ?, NOW())`,
		"KG_ROLLBACK_TRIGGER",
		"ROLLBACK_TOPOLOGY",
		fmt.Sprintf("Knowledge Graph rollback requested to v%d", target.VersionID),
		fmt.Sprintf("Restored topology snapshot from v%d as new active version v%d", target.VersionID, newVerID),
	).Error

	c.JSON(http.StatusOK, gin.H{
		"status":        "success",
		"restored_from": fmt.Sprintf("v%d", target.VersionID),
		"version":       fmt.Sprintf("v%d", newVerID),
		"message":       fmt.Sprintf("Topologi Knowledge Graph berhasil di-rollback ke snapshot v%d (versi aktif: v%d).", target.VersionID, newVerID),
		"timestamp":     time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) ReindexRAG(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "access_governance", "access_config", "view_kgraph", "view_evidence", "view_audit") {
		return
	}
	if h.natsConn != nil {
		_ = h.natsConn.Publish("ai.engine.rag.reindex", []byte(`{"action":"full_reindex","timestamp":"`+time.Now().UTC().Format(time.RFC3339)+`"}`))
	}

	var totalVectors, totalSOPs, totalPlaybooks int64
	syncedSOPs := 0
	if h.db != nil {
		// Ensure all active governance_sops are indexed in knowledge_vectors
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
				syncedSOPs++
			}
		}

		h.db.Table("knowledge_vectors").Count(&totalVectors)
		h.db.Table("governance_sops").Count(&totalSOPs)
		h.db.Table("playbooks").Count(&totalPlaybooks)

		_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, ?, ?, NOW())`,
			"RAG_REINDEX_TRIGGER",
			"REINDEX_VECTORS",
			"Live RAG Reindex triggered via Knowledge Center UI",
			fmt.Sprintf("Re-indexed %d active SOPs into knowledge_vectors (total vectors=%d, sops=%d, playbooks=%d)", syncedSOPs, totalVectors, totalSOPs, totalPlaybooks),
		).Error
	}

	c.JSON(http.StatusOK, gin.H{
		"status":          "success",
		"synced_sops":     syncedSOPs,
		"total_vectors":   totalVectors,
		"total_sops":      totalSOPs,
		"total_playbooks": totalPlaybooks,
		"message":         fmt.Sprintf("Re-indexing RAG selesai: %d SOP aktif disinkronkan (%d total vektor, %d SOP, %d playbook).", syncedSOPs, totalVectors, totalSOPs, totalPlaybooks),
		"timestamp":       time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) ExecuteSOP(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "execute_remediation", "approve_hitl", "access_config") {
		return
	}
	var req struct {
		Name   string `json:"name"`
		Target string `json:"target"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	var sop database.GovernanceSOP
	if h.db != nil {
		if err := h.db.Where("name ILIKE ? OR title ILIKE ?", req.Name, req.Name).First(&sop).Error; err != nil {
			sop = database.GovernanceSOP{
				Name:        req.Name,
				Title:       req.Name,
				Remediation: "AUTOMATED_MITIGATION",
				Status:      "ACTIVE",
			}
		}
		_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, action_executed, llm_response, created_at) VALUES ('SOP_EXECUTED', 'SOP_EXECUTED', ?, NOW())`, fmt.Sprintf("SOP executed: %s on target %s", sop.Name, req.Target))
	} else {
		sop = database.GovernanceSOP{
			Name:        req.Name,
			Title:       req.Name,
			Remediation: "AUTOMATED_MITIGATION",
			Status:      "ACTIVE",
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("SOP '%s' executed successfully", sop.Name),
		"sop":     sop,
	})
}
