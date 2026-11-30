package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Sprint M: Playbook Studio
type Playbook struct {
	PlaybookID      int       `json:"playbook_id" gorm:"column:playbook_id;primaryKey;autoIncrement"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	Script          string    `json:"script"`
	TargetLayer     int       `json:"target_layer"`
	Status          string    `json:"status"`
	SuccessCount    int       `json:"success_count" gorm:"column:success_count"`
	FailCount       int       `json:"fail_count" gorm:"column:fail_count"`
	ConfidenceScore float64   `json:"confidence_score" gorm:"column:confidence_score"`
	LastUsedAt      time.Time `json:"last_used_at" gorm:"column:last_used_at"`
	CreatedAt       time.Time `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt       time.Time `json:"updated_at" gorm:"autoUpdateTime"`
}

func (Playbook) TableName() string { return "ai_playbooks" }

func (h *Handler) GetPlaybooks(c *gin.Context) {
	playbooks := []Playbook{}
	if h.db == nil {
		c.JSON(http.StatusOK, playbooks)
		return
	}
	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	layerStr := strings.TrimSpace(c.Query("layer"))
	status := strings.TrimSpace(c.Query("status"))

	query := h.db.Model(&Playbook{}).Order("name ASC")
	if layerStr != "" {
		if lyr, err := strconv.Atoi(layerStr); err == nil && lyr >= 1 && lyr <= 7 {
			query = query.Where("target_layer = ?", lyr)
		}
	}
	if status != "" {
		query = query.Where("UPPER(COALESCE(status, 'ACTIVE')) = ?", strings.ToUpper(status))
	}
	if search != "" {
		likePattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("(LOWER(COALESCE(name, '')) LIKE ? OR LOWER(COALESCE(description, '')) LIKE ? OR LOWER(COALESCE(script, '')) LIKE ?)",
			likePattern, likePattern, likePattern)
	}

	if err := query.Find(&playbooks).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}
	if playbooks == nil {
		playbooks = []Playbook{}
	}
	c.JSON(http.StatusOK, playbooks)
}

// GetPlaybookCatalog returns AI-synthesized / golden playbooks from the `playbooks` table plus RLOF summary stats.
func (h *Handler) GetPlaybookCatalog(c *gin.Context) {
	type CatalogPlaybookRow struct {
		ID             int       `json:"id" gorm:"column:id"`
		Name           string    `json:"name" gorm:"column:name"`
		Description    string    `json:"description" gorm:"column:description"`
		Script         string    `json:"script" gorm:"column:script"`
		TargetLayer    int       `json:"target_layer" gorm:"column:target_layer"`
		Status         string    `json:"status" gorm:"column:status"`
		Category       string    `json:"category" gorm:"column:category"`
		Classification string    `json:"classification" gorm:"column:classification"`
		RiskLevel      string    `json:"risk_level" gorm:"column:risk_level"`
		HitlApproved   bool      `json:"hitl_approved" gorm:"column:hitl_approved"`
		SourceVectorID string    `json:"source_vector_id" gorm:"column:source_vector_id"`
		Steps          string    `json:"steps" gorm:"column:steps"`
		CreatedAt      time.Time `json:"created_at" gorm:"column:created_at"`
	}

	limitStr := c.DefaultQuery("limit", "50")
	limit, _ := strconv.Atoi(limitStr)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offsetStr := c.DefaultQuery("offset", "0")
	offset, _ := strconv.Atoi(offsetStr)
	if offset < 0 {
		offset = 0
	}
	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	layerStr := strings.TrimSpace(c.Query("layer"))
	status := strings.TrimSpace(c.Query("status"))

	rows := []CatalogPlaybookRow{}
	if h.db == nil {
		c.Header("X-Total-Count", "0")
		c.JSON(http.StatusOK, gin.H{
			"data":                rows,
			"total":               int64(0),
			"golden_count":        int64(0),
			"draft_count":         int64(0),
			"ai_playbooks_total":  int64(0),
			"ai_playbooks_active": int64(0),
			"rlof_success_total":  int64(0),
			"rlof_fail_total":     int64(0),
		})
		return
	}

	var clauses []string
	var args []interface{}
	if layerStr != "" {
		if lyr, err := strconv.Atoi(layerStr); err == nil && lyr >= 1 && lyr <= 7 {
			clauses = append(clauses, "COALESCE(target_layer, 0) = ?")
			args = append(args, lyr)
		}
	}
	if status != "" {
		clauses = append(clauses, "UPPER(COALESCE(status, '')) = ?")
		args = append(args, strings.ToUpper(status))
	}
	if search != "" {
		likePattern := "%" + strings.ToLower(search) + "%"
		clauses = append(clauses, "(LOWER(COALESCE(name, '')) LIKE ? OR LOWER(COALESCE(description, '')) LIKE ? OR LOWER(COALESCE(script, '')) LIKE ? OR LOWER(COALESCE(category, '')) LIKE ?)")
		args = append(args, likePattern, likePattern, likePattern, likePattern)
	}
	whereClause := "1=1"
	if len(clauses) > 0 {
		whereClause = strings.Join(clauses, " AND ")
	}

	var totalFiltered, goldenCount, draftCount, aiTotal, aiActive, rlofSuccess, rlofFail int64
	_ = h.db.Raw("SELECT COUNT(*) FROM playbooks WHERE "+whereClause, args...).Scan(&totalFiltered).Error
	_ = h.db.Raw("SELECT COUNT(*) FROM playbooks WHERE UPPER(COALESCE(classification, '')) = 'GOLDEN'").Scan(&goldenCount).Error
	_ = h.db.Raw("SELECT COUNT(*) FROM playbooks WHERE UPPER(COALESCE(status, '')) LIKE '%DRAFT%'").Scan(&draftCount).Error
	_ = h.db.Raw("SELECT COUNT(*) FROM ai_playbooks").Scan(&aiTotal).Error
	_ = h.db.Raw("SELECT COUNT(*) FROM ai_playbooks WHERE UPPER(COALESCE(status, 'ACTIVE')) = 'ACTIVE'").Scan(&aiActive).Error
	_ = h.db.Raw("SELECT COALESCE(SUM(COALESCE(success_count, 0)), 0), COALESCE(SUM(COALESCE(fail_count, 0)), 0) FROM ai_playbooks").Row().Scan(&rlofSuccess, &rlofFail)

	c.Header("X-Total-Count", strconv.FormatInt(totalFiltered, 10))
	querySQL := `
		SELECT id,
		       COALESCE(name, '') AS name,
		       COALESCE(description, '') AS description,
		       COALESCE(script, '') AS script,
		       COALESCE(target_layer, 1) AS target_layer,
		       COALESCE(status, 'ACTIVE') AS status,
		       COALESCE(category, '') AS category,
		       COALESCE(classification, '') AS classification,
		       COALESCE(risk_level, 'MEDIUM') AS risk_level,
		       COALESCE(hitl_approved, false) AS hitl_approved,
		       COALESCE(source_vector_id, '') AS source_vector_id,
		       COALESCE(CAST(steps AS TEXT), '{}') AS steps,
		       created_at
		FROM playbooks
		WHERE ` + whereClause + `
		ORDER BY hitl_approved DESC, id DESC
		LIMIT ? OFFSET ?
	`
	qArgs := append(append([]interface{}{}, args...), limit, offset)
	if err := h.db.Raw(querySQL, qArgs...).Scan(&rows).Error; err != nil {
		fmt.Printf("[WARN] GetPlaybookCatalog query error: %v\n", err)
		rows = []CatalogPlaybookRow{}
	}
	if rows == nil {
		rows = []CatalogPlaybookRow{}
	}

	c.JSON(http.StatusOK, gin.H{
		"data":                rows,
		"total":               totalFiltered,
		"golden_count":        goldenCount,
		"draft_count":         draftCount,
		"ai_playbooks_total":  aiTotal,
		"ai_playbooks_active": aiActive,
		"rlof_success_total":  rlofSuccess,
		"rlof_fail_total":     rlofFail,
	})
}

func (h *Handler) SavePlaybook(c *gin.Context) {
	var req Playbook
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") && !middleware.CheckPermission(h.db, role, "access_governance") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to save playbooks"})
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.Script = strings.TrimSpace(req.Script)
	if req.Name == "" || req.Script == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Playbook name and script are required"})
		return
	}
	if req.TargetLayer < 1 || req.TargetLayer > 7 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Target OSI layer must be between 1 and 7"})
		return
	}
	if blocked, reason := isSandboxDestructivePayload(req.Script); blocked {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "🛡️ Zero-Trust Guardrail menolak script berbahaya: " + reason})
		return
	}

	upperStatus := strings.ToUpper(strings.TrimSpace(req.Status))
	if upperStatus == "" {
		upperStatus = "ACTIVE"
	}
	if upperStatus != "ACTIVE" && upperStatus != "DRAFT" && upperStatus != "DISABLED" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid playbook status (allowed: ACTIVE, DRAFT, DISABLED)"})
		return
	}
	req.Status = upperStatus

	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "NOC_Operator"
	}

	if req.PlaybookID > 0 {
		res := h.db.Model(&Playbook{}).
			Where("playbook_id = ?", req.PlaybookID).
			Select("name", "description", "script", "target_layer", "status", "updated_at").
			Updates(Playbook{
				Name:        req.Name,
				Description: req.Description,
				Script:      req.Script,
				TargetLayer: req.TargetLayer,
				Status:      req.Status,
				UpdatedAt:   time.Now(),
			})
		if res.Error != nil {
			statusCode := http.StatusInternalServerError
			msg := res.Error.Error()
			if strings.Contains(msg, "duplicate key") || strings.Contains(strings.ToUpper(msg), "UNIQUE") {
				statusCode = http.StatusConflict
				msg = fmt.Sprintf("Playbook name '%s' already exists", req.Name)
			}
			c.JSON(statusCode, gin.H{"status": "error", "message": msg})
			return
		}
		if res.RowsAffected == 0 {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Playbook #%d not found", req.PlaybookID)})
			return
		}
		_ = core.WriteAuditLog(h.db, "PLAYBOOK_UPDATED", actor, fmt.Sprintf("playbook:%d", req.PlaybookID), gin.H{
			"playbook_id":  req.PlaybookID,
			"name":         req.Name,
			"target_layer": req.TargetLayer,
			"status":       req.Status,
		})
	} else {
		req.LastUsedAt = time.Now()
		req.ConfidenceScore = 100.0
		if err := h.db.Create(&req).Error; err != nil {
			statusCode := http.StatusInternalServerError
			msg := err.Error()
			if strings.Contains(msg, "duplicate key") || strings.Contains(strings.ToUpper(msg), "UNIQUE") {
				statusCode = http.StatusConflict
				msg = fmt.Sprintf("Playbook name '%s' already exists", req.Name)
			}
			c.JSON(statusCode, gin.H{"status": "error", "message": msg})
			return
		}
		_ = core.WriteAuditLog(h.db, "PLAYBOOK_CREATED", actor, fmt.Sprintf("playbook:%d", req.PlaybookID), gin.H{
			"playbook_id":  req.PlaybookID,
			"name":         req.Name,
			"target_layer": req.TargetLayer,
			"status":       req.Status,
		})
	}

	websocket.BroadcastWSEvent("playbook_updated", map[string]interface{}{
		"playbook_id": req.PlaybookID,
		"name":        req.Name,
		"status":      req.Status,
		"actor":       actor,
	})
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Playbook saved successfully", "playbook": req})
}
