package api

import (
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"math"
	"net/http"
	"strings"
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
