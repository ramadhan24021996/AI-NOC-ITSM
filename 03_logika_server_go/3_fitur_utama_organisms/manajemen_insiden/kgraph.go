package incident

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type kgVisNode struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	NodeType    string `json:"node_type"`
	Status      string `json:"status"`
	SiteID      string `json:"site_id"`
	Shape       string `json:"shape"`
	Color       string `json:"color"`
	Criticality int    `json:"criticality"`
}

type kgVisEdge struct {
	From         string  `json:"from"`
	To           string  `json:"to"`
	Relationship string  `json:"relationship"`
	Confidence   float64 `json:"confidence"`
	Label        string  `json:"label"`
	SourceEngine string  `json:"source_engine"`
}

type kgVersionRow struct {
	VersionID         int       `gorm:"column:version_id" json:"version_id"`
	Timestamp         time.Time `gorm:"column:timestamp" json:"timestamp"`
	NodesCount        int       `gorm:"column:nodes_count" json:"nodes_count"`
	EdgesCount        int       `gorm:"column:edges_count" json:"edges_count"`
	DisconnectedNodes int       `gorm:"column:disconnected_nodes" json:"disconnected_nodes"`
	CoverageScore     float64   `gorm:"column:coverage_score" json:"coverage_score"`
}

type kgCentralityItem struct {
	NodeID      string  `json:"node_id"`
	Layer       string  `json:"layer"`
	PageRank    float64 `json:"pagerank"`
	Betweenness float64 `json:"betweenness"`
	Confidence  string  `json:"confidence"`
}

func (h *Handler) GetKnowledgeGraph(c *gin.Context) {
	if h.db != nil && !requireGovernancePermission(h.db, c, "view_kgraph", "access_governance", "view_audit", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"topology": gin.H{
				"version":          "v0",
				"last_sync":        "—",
				"engine_active":    false,
				"nats_connected":   h.natsConn != nil && h.natsConn.IsConnected(),
				"graph_version_id": 0,
			},
			"metrics": gin.H{
				"nodes": 0, "relationships": 0, "devices": 0,
				"disconnected": 0, "critical": 0, "coverage": "0%",
			},
			"graph":           gin.H{"nodes": []gin.H{}, "edges": []gin.H{}},
			"stats":           gin.H{"total_nodes": 0, "total_edges": 0, "devices": 0},
			"nodes":           []gin.H{},
			"edges":           []gin.H{},
			"centrality":      []gin.H{},
			"rca_path":        []gin.H{},
			"versions":        []gin.H{},
			"state_machine":   "IDLE",
			"active_incident": "Tidak ada insiden aktif",
		})
		return
	}

	visNodes, visEdges, nodeByID, devCount, criticalCount := h.loadKnowledgeGraphNodesAndEdges()
	degreeMap, outAdj, inAdj, undirAdj, confSumMap, confCntMap := buildKGAdjacency(visEdges)
	disconnectedCount, coverageVal, coverageStr := computeKGCoverage(visNodes, degreeMap)
	versions, verID, lastSyncStr := h.fetchKGVersionHistory(len(visNodes), len(visEdges), disconnectedCount, coverageVal)

	centralityList := computeKGCentrality(visNodes, undirAdj, degreeMap, confSumMap, confCntMap)
	rcaPath, startNode := buildKGCausalRCAPath(visNodes, nodeByID, outAdj, inAdj)
	activeIncStr, stateMachineStage := h.resolveKGActiveIncident(startNode)

	natsAlive := h.natsConn != nil && h.natsConn.IsConnected()
	c.JSON(http.StatusOK, gin.H{
		"topology": gin.H{
			"version":          fmt.Sprintf("v%d", verID),
			"last_sync":        lastSyncStr,
			"engine_active":    true,
			"nats_connected":   natsAlive,
			"graph_version_id": verID,
		},
		"metrics": gin.H{
			"nodes":         len(visNodes),
			"relationships": len(visEdges),
			"devices":       devCount,
			"disconnected":  disconnectedCount,
			"critical":      criticalCount,
			"coverage":      coverageStr,
		},
		"graph": gin.H{
			"nodes": visNodes,
			"edges": visEdges,
		},
		"stats": gin.H{
			"total_nodes": len(visNodes),
			"total_edges": len(visEdges),
			"devices":     devCount,
		},
		"nodes":           visNodes,
		"edges":           visEdges,
		"centrality":      centralityList,
		"rca_path":        rcaPath,
		"versions":        versions,
		"state_machine":   stateMachineStage,
		"active_incident": activeIncStr,
	})
}

func (h *Handler) loadKnowledgeGraphNodesAndEdges() ([]kgVisNode, []kgVisEdge, map[string]kgVisNode, int64, int) {
	type KGNode struct {
		NodeID      string    `gorm:"column:node_id" json:"node_id"`
		NodeType    string    `gorm:"column:node_type" json:"node_type"`
		Properties  string    `gorm:"column:properties" json:"properties"`
		Criticality int       `gorm:"column:criticality" json:"criticality"`
		Status      string    `gorm:"column:status" json:"status"`
		SiteID      string    `gorm:"column:site_id" json:"site_id"`
		IPAddress   string    `gorm:"column:ip_address" json:"ip_address"`
		LastSeen    time.Time `gorm:"column:last_seen" json:"last_seen"`
	}
	type KGEdge struct {
		EdgeID       uint      `gorm:"column:edge_id" json:"edge_id"`
		SourceID     string    `gorm:"column:source_id" json:"source_id"`
		TargetID     string    `gorm:"column:target_id" json:"target_id"`
		Relationship string    `gorm:"column:relationship" json:"relationship"`
		Confidence   float64   `gorm:"column:confidence" json:"confidence"`
		SourceEngine string    `gorm:"column:source_engine" json:"source_engine"`
		CreatedAt    time.Time `gorm:"column:created_at" json:"created_at"`
	}

	var dbNodes []KGNode
	h.db.Raw(`SELECT node_id, COALESCE(node_type, 'Unknown') AS node_type, COALESCE(CAST(properties AS TEXT), '{}') AS properties, COALESCE(criticality, 1) AS criticality, COALESCE(status, 'HEALTHY') AS status, COALESCE(site_id, 'GLOBAL') AS site_id, COALESCE(ip_address, '') AS ip_address, last_seen FROM knowledge_graph_nodes ORDER BY criticality DESC, node_id ASC`).Scan(&dbNodes)

	var dbEdges []KGEdge
	h.db.Raw(`SELECT edge_id, source_id, target_id, COALESCE(relationship, 'DEPENDS_ON') AS relationship, COALESCE(confidence, 1.0) AS confidence, COALESCE(source_engine, 'CMDB') AS source_engine, created_at FROM knowledge_graph_edges ORDER BY edge_id ASC`).Scan(&dbEdges)

	var devCount int64
	h.db.Table("devices").Count(&devCount)

	criticalCount := 0
	var visNodes []kgVisNode
	nodeByID := make(map[string]kgVisNode)
	for _, n := range dbNodes {
		var props map[string]interface{}
		_ = json.Unmarshal([]byte(n.Properties), &props)

		stUp := strings.ToUpper(strings.TrimSpace(n.Status))
		if stUp == "" {
			stUp = "HEALTHY"
		}
		if stUp == "CRITICAL" || stUp == "DEGRADED" || n.Criticality >= 5 {
			criticalCount++
		}

		label, _ := props["label"].(string)
		if label == "" {
			label = n.NodeID
			if n.NodeType != "" && !strings.EqualFold(n.NodeType, "Unknown") {
				label = fmt.Sprintf("%s\n(%s)", n.NodeID, n.NodeType)
			}
		}
		if stUp == "CRITICAL" || stUp == "DEGRADED" {
			if !strings.Contains(strings.ToUpper(label), stUp) {
				label = fmt.Sprintf("%s\n[%s]", label, stUp)
			}
		}

		color, _ := props["color"].(string)
		switch stUp {
		case "CRITICAL":
			color = "#ef4444"
		case "DEGRADED":
			color = "#f59e0b"
		default:
			if color == "" {
				color = "#3b82f6"
			}
		}
		shape, _ := props["shape"].(string)
		if shape == "" {
			shape = "box"
		}

		vn := kgVisNode{
			ID: n.NodeID, Label: label, NodeType: n.NodeType, Status: stUp,
			SiteID: n.SiteID, Shape: shape, Color: color, Criticality: n.Criticality,
		}
		visNodes = append(visNodes, vn)
		nodeByID[vn.ID] = vn
	}

	var visEdges []kgVisEdge
	for _, e := range dbEdges {
		conf := e.Confidence
		if conf > 1.0 {
			conf = conf / 100.0
		}
		if conf <= 0 {
			conf = 0.9
		}
		visEdges = append(visEdges, kgVisEdge{
			From: e.SourceID, To: e.TargetID, Relationship: e.Relationship, Confidence: conf,
			Label: fmt.Sprintf("%s\n(%.0f%% %s)", e.Relationship, conf*100, e.SourceEngine), SourceEngine: e.SourceEngine,
		})
	}

	if len(visNodes) == 0 {
		type DevRow struct {
			Name   string `gorm:"column:name"`
			Layer  int    `gorm:"column:layer"`
			Status string `gorm:"column:status"`
		}
		var devs []DevRow
		h.db.Raw(`SELECT name, COALESCE(layer, 3) AS layer, COALESCE(status, 'ONLINE') AS status FROM devices LIMIT 50`).Scan(&devs)
		for _, d := range devs {
			col, crit, st := "#22c55e", 2, "HEALTHY"
			if strings.ToUpper(d.Status) != "ONLINE" {
				col, crit, st = "#ef4444", 4, "CRITICAL"
				criticalCount++
			}
			vn := kgVisNode{
				ID: d.Name, Label: fmt.Sprintf("%s\n(L%d · %s)", d.Name, d.Layer, d.Status),
				NodeType: fmt.Sprintf("L%d", d.Layer), Status: st, SiteID: "GLOBAL", Shape: "box", Color: col, Criticality: crit,
			}
			visNodes = append(visNodes, vn)
			nodeByID[vn.ID] = vn
		}
	}
	if len(visEdges) == 0 {
		type DepRow struct {
			Source string  `gorm:"column:source_node"`
			Target string  `gorm:"column:target_node"`
			Type   string  `gorm:"column:dependency_type"`
			Conf   float64 `gorm:"column:confidence_score"`
		}
		var deps []DepRow
		h.db.Raw(`SELECT source_node, target_node, COALESCE(dependency_type, 'depends_on') AS dependency_type, COALESCE(confidence_score, 0.95) AS confidence_score FROM dependency_map LIMIT 100`).Scan(&deps)
		for _, dep := range deps {
			visEdges = append(visEdges, kgVisEdge{
				From: dep.Source, To: dep.Target, Relationship: dep.Type, Confidence: dep.Conf,
				Label: fmt.Sprintf("%s\n(%.0f%% Topology)", dep.Type, dep.Conf*100), SourceEngine: "dependency_map",
			})
		}
	}
	return visNodes, visEdges, nodeByID, devCount, criticalCount
}
