package incident

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func buildKGAdjacency(visEdges []kgVisEdge) (map[string]int, map[string][]kgVisEdge, map[string][]kgVisEdge, map[string][]string, map[string]float64, map[string]int) {
	degreeMap := make(map[string]int)
	outAdj := make(map[string][]kgVisEdge)
	inAdj := make(map[string][]kgVisEdge)
	undirAdj := make(map[string][]string)
	confSumMap := make(map[string]float64)
	confCntMap := make(map[string]int)
	for _, e := range visEdges {
		degreeMap[e.From]++
		degreeMap[e.To]++
		outAdj[e.From] = append(outAdj[e.From], e)
		inAdj[e.To] = append(inAdj[e.To], e)
		undirAdj[e.From] = append(undirAdj[e.From], e.To)
		undirAdj[e.To] = append(undirAdj[e.To], e.From)
		confSumMap[e.From] += e.Confidence
		confCntMap[e.From]++
		confSumMap[e.To] += e.Confidence
		confCntMap[e.To]++
	}
	return degreeMap, outAdj, inAdj, undirAdj, confSumMap, confCntMap
}

func computeKGCoverage(visNodes []kgVisNode, degreeMap map[string]int) (int, float64, string) {
	disconnectedCount := 0
	for _, n := range visNodes {
		if degreeMap[n.ID] == 0 {
			disconnectedCount++
		}
	}
	coverageVal := 0.0
	if len(visNodes) > 0 {
		coverageVal = float64(len(visNodes)-disconnectedCount) * 100.0 / float64(len(visNodes))
	}
	coverageStr := fmt.Sprintf("%.1f%%", coverageVal)
	if coverageVal == 100.0 || coverageVal == 0.0 {
		coverageStr = fmt.Sprintf("%.0f%%", coverageVal)
	}
	return disconnectedCount, coverageVal, coverageStr
}

func (h *Handler) fetchKGVersionHistory(nodesLen, edgesLen, disconnectedCount int, coverageVal float64) ([]kgVersionRow, int, string) {
	var versions []kgVersionRow
	h.db.Raw(`SELECT version_id, timestamp, nodes_count, edges_count, disconnected_nodes, coverage_score FROM knowledge_graph_history ORDER BY version_id DESC LIMIT 10`).Scan(&versions)
	if len(versions) == 0 && nodesLen > 0 {
		_ = h.db.Exec(`INSERT INTO knowledge_graph_history (nodes_count, edges_count, disconnected_nodes, coverage_score, change_summary, timestamp) VALUES (?, ?, ?, ?, '{"source":"initial_baseline"}'::jsonb, NOW())`,
			nodesLen, edgesLen, disconnectedCount, math.Round(coverageVal*10)/10).Error
		h.db.Raw(`SELECT version_id, timestamp, nodes_count, edges_count, disconnected_nodes, coverage_score FROM knowledge_graph_history ORDER BY version_id DESC LIMIT 10`).Scan(&versions)
	}
	verID := 1
	lastSyncStr := time.Now().UTC().Format("15:04:05 UTC")
	if len(versions) > 0 {
		verID = versions[0].VersionID
		if !versions[0].Timestamp.IsZero() {
			lastSyncStr = versions[0].Timestamp.UTC().Format("2006-01-02 15:04:05 UTC")
		}
	}
	return versions, verID, lastSyncStr
}

func computeKGCentrality(visNodes []kgVisNode, undirAdj map[string][]string, degreeMap map[string]int, confSumMap map[string]float64, confCntMap map[string]int) []kgCentralityItem {
	centralityList := make([]kgCentralityItem, 0)
	nCount := len(visNodes)
	if nCount == 0 {
		return centralityList
	}

	pr := make(map[string]float64, nCount)
	initPR := 1.0 / float64(nCount)
	for _, n := range visNodes {
		pr[n.ID] = initPR
	}
	const damping = 0.85
	for iter := 0; iter < 20; iter++ {
		nextPR := make(map[string]float64, nCount)
		var danglingSum float64
		for _, n := range visNodes {
			neighbors := undirAdj[n.ID]
			if len(neighbors) == 0 {
				danglingSum += pr[n.ID]
			} else {
				share := pr[n.ID] / float64(len(neighbors))
				for _, nb := range neighbors {
					nextPR[nb] += damping * share
				}
			}
		}
		base := (1.0-damping)/float64(nCount) + damping*danglingSum/float64(nCount)
		for _, n := range visNodes {
			pr[n.ID] = nextPR[n.ID] + base
		}
	}

	bw := make(map[string]float64, nCount)
	for _, sNode := range visNodes {
		s := sNode.ID
		stack := make([]string, 0, nCount)
		pred := make(map[string][]string, nCount)
		sigma := make(map[string]float64, nCount)
		dist := make(map[string]int, nCount)
		for _, v := range visNodes {
			dist[v.ID] = -1
		}
		sigma[s] = 1.0
		dist[s] = 0
		queue := []string{s}
		for len(queue) > 0 {
			v := queue[0]
			queue = queue[1:]
			stack = append(stack, v)
			for _, w := range undirAdj[v] {
				if dist[w] < 0 {
					queue = append(queue, w)
					dist[w] = dist[v] + 1
				}
				if dist[w] == dist[v]+1 {
					sigma[w] += sigma[v]
					pred[w] = append(pred[w], v)
				}
			}
		}
		delta := make(map[string]float64, nCount)
		for i := len(stack) - 1; i >= 0; i-- {
			w := stack[i]
			for _, v := range pred[w] {
				if sigma[w] > 0 {
					delta[v] += (sigma[v] / sigma[w]) * (1.0 + delta[w])
				}
			}
			if w != s {
				bw[w] += delta[w]
			}
		}
	}
	normFactor := float64((nCount - 1) * (nCount - 2))
	if normFactor <= 0 {
		normFactor = 1.0
	}
	for k := range bw {
		bw[k] = bw[k] / normFactor
	}

	type rankedNode struct {
		node  kgVisNode
		score float64
		pr    float64
		bw    float64
	}
	ranked := make([]rankedNode, 0, nCount)
	for _, n := range visNodes {
		ranked = append(ranked, rankedNode{
			node:  n,
			score: pr[n.ID]*0.6 + bw[n.ID]*0.4 + float64(degreeMap[n.ID])*0.01,
			pr:    pr[n.ID],
			bw:    bw[n.ID],
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].node.Criticality > ranked[j].node.Criticality
	})
	limit := 6
	if len(ranked) < limit {
		limit = len(ranked)
	}
	for i := 0; i < limit; i++ {
		rn := ranked[i]
		avgConf := 0.90
		if cnt := confCntMap[rn.node.ID]; cnt > 0 {
			avgConf = confSumMap[rn.node.ID] / float64(cnt)
		}
		layer := rn.node.NodeType
		if layer == "" {
			layer = "L3 Node"
		}
		centralityList = append(centralityList, kgCentralityItem{
			NodeID: rn.node.ID, Layer: layer,
			PageRank: math.Round(rn.pr*1000) / 1000, Betweenness: math.Round(rn.bw*1000) / 1000,
			Confidence: fmt.Sprintf("%.1f%%", avgConf*100),
		})
	}
	return centralityList
}

func buildKGCausalRCAPath(visNodes []kgVisNode, nodeByID map[string]kgVisNode, outAdj, inAdj map[string][]kgVisEdge) ([]gin.H, string) {
	rcaPath := []gin.H{}
	startNode := ""
	for _, n := range visNodes {
		if n.Status == "DEGRADED" && len(outAdj[n.ID]) > 0 {
			startNode = n.ID
			break
		}
	}
	if startNode == "" {
		for _, n := range visNodes {
			if n.Status == "CRITICAL" && (len(outAdj[n.ID]) > 0 || len(inAdj[n.ID]) > 0) {
				startNode = n.ID
				break
			}
		}
	}
	if startNode == "" {
		for _, n := range visNodes {
			if len(outAdj[n.ID]) > 0 {
				startNode = n.ID
				break
			}
		}
	}
	if startNode == "" {
		return rcaPath, startNode
	}

	visited := map[string]bool{}
	curr := startNode
	for step := 1; step <= 6 && curr != "" && !visited[curr]; step++ {
		visited[curr] = true
		cn := nodeByID[curr]
		nextEdges := outAdj[curr]
		rel := "ROOT_CAUSE_CANDIDATE"
		nextID := ""
		if len(nextEdges) > 0 {
			bestEdge := nextEdges[0]
			for _, cand := range nextEdges[1:] {
				tn := nodeByID[cand.To]
				bn := nodeByID[bestEdge.To]
				if (tn.Status == "CRITICAL" && bn.Status != "CRITICAL") || tn.Criticality > bn.Criticality {
					bestEdge = cand
				}
			}
			rel = fmt.Sprintf("%s (%.0f%% · %s)", bestEdge.Relationship, bestEdge.Confidence*100, bestEdge.SourceEngine)
			if !visited[bestEdge.To] {
				nextID = bestEdge.To
			}
		}
		st := cn.Status
		if nextID == "" && (st == "CRITICAL" || step > 1) {
			st = "CRITICAL"
		}
		rcaPath = append(rcaPath, gin.H{
			"step": step, "node": fmt.Sprintf("%s [%s · L-Crit %d]", cn.ID, cn.NodeType, cn.Criticality),
			"relationship": rel, "status": st,
		})
		curr = nextID
	}
	return rcaPath, startNode
}

func (h *Handler) resolveKGActiveIncident(startNode string) (string, string) {
	type RecentInc struct {
		IncidentID  int    `gorm:"column:incident_id"`
		DeviceName  string `gorm:"column:device_name"`
		Flag        string `gorm:"column:flag"`
		Layer       int    `gorm:"column:layer"`
		StateStatus string `gorm:"column:state_status"`
	}
	var latestInc RecentInc
	h.db.Raw(`
		SELECT i.incident_id,
		       COALESCE(NULLIF(TRIM(i.device_name), ''), '') AS device_name,
		       COALESCE(NULLIF(TRIM(i.flag), ''), 'ANOMALY') AS flag,
		       COALESCE(i.layer, 3) AS layer,
		       COALESCE(s.status, '') AS state_status
		FROM incidents i
		LEFT JOIN incident_states s ON s.incident_id = i.incident_id
		ORDER BY CASE WHEN TRIM(COALESCE(i.device_name, '')) <> '' THEN 0 ELSE 1 END, i.timestamp DESC
		LIMIT 1
	`).Scan(&latestInc)

	activeIncStr := "Tidak ada insiden aktif"
	stateMachineStage := "GRAPH_BUILT"
	if latestInc.IncidentID <= 0 {
		return activeIncStr, stateMachineStage
	}
	hostPart := latestInc.DeviceName
	if hostPart == "" && startNode != "" {
		hostPart = startNode
	}
	if hostPart != "" {
		activeIncStr = fmt.Sprintf("INC-%d (%s · %s)", latestInc.IncidentID, hostPart, latestInc.Flag)
	} else {
		activeIncStr = fmt.Sprintf("INC-%d (%s · L%d)", latestInc.IncidentID, latestInc.Flag, latestInc.Layer)
	}
	switch strings.ToUpper(strings.TrimSpace(latestInc.StateStatus)) {
	case "RESOLVED", "CLOSED":
		stateMachineStage = "CLOSED"
	case "APPROVED", "EXECUTING":
		stateMachineStage = "APPROVED"
	case "PENDING_VERIFICATION", "WAITING_VERIFICATION", "VERIFYING", "WAITING_APPROVAL":
		stateMachineStage = "EVIDENCE_CHECK"
	default:
		stateMachineStage = "RANKING"
	}
	return activeIncStr, stateMachineStage
}
