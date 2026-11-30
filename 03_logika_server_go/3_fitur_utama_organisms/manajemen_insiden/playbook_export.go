package incident

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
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

// PromoteCatalogPlaybook promotes an approved catalog playbook from `playbooks` into executable `ai_playbooks`.
func (h *Handler) PromoteCatalogPlaybook(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid catalog playbook id"})
		return
	}
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") && !middleware.CheckPermission(h.db, role, "access_governance") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to promote playbooks"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}

	var cat struct {
		ID          int    `gorm:"column:id"`
		Name        string `gorm:"column:name"`
		Description string `gorm:"column:description"`
		Script      string `gorm:"column:script"`
		TargetLayer int    `gorm:"column:target_layer"`
	}
	if scanErr := h.db.Raw(`SELECT id, COALESCE(name, '') AS name, COALESCE(description, '') AS description, COALESCE(script, '') AS script, COALESCE(target_layer, 4) AS target_layer FROM playbooks WHERE id = ? LIMIT 1`, id).Scan(&cat).Error; scanErr != nil || cat.ID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Catalog playbook #%d not found", id)})
		return
	}
	if cat.Script == "" {
		cat.Script = "# Automated SOP Guidance:\n# " + cat.Description
	}
	if blocked, reason := isSandboxDestructivePayload(cat.Script); blocked {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "🛡️ Zero-Trust Guardrail menolak script berbahaya: " + reason})
		return
	}
	layer := cat.TargetLayer
	if layer < 1 || layer > 7 {
		layer = 4
	}

	var dupCount int64
	h.db.Model(&Playbook{}).Where("LOWER(name) = LOWER(?)", cat.Name).Count(&dupCount)
	pbName := cat.Name
	if dupCount > 0 {
		pbName = fmt.Sprintf("%s (#%d)", cat.Name, cat.ID)
	}

	pb := Playbook{
		Name:            pbName,
		Description:     cat.Description,
		Script:          cat.Script,
		TargetLayer:     layer,
		Status:          "ACTIVE",
		ConfidenceScore: 100.0,
		LastUsedAt:      time.Now(),
	}
	if err := h.db.Create(&pb).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "NOC_Operator"
	}
	_ = core.WriteAuditLog(h.db, "PLAYBOOK_PROMOTED", actor, fmt.Sprintf("playbook:%d", pb.PlaybookID), gin.H{
		"catalog_id":  id,
		"playbook_id": pb.PlaybookID,
		"name":        pb.Name,
	})
	websocket.BroadcastWSEvent("playbook_updated", map[string]interface{}{
		"playbook_id": pb.PlaybookID,
		"name":        pb.Name,
		"status":      pb.Status,
		"actor":       actor,
	})
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": fmt.Sprintf("Catalog playbook #%d promoted to Playbook #%d", id, pb.PlaybookID), "playbook": pb})
}

func (h *Handler) DeletePlaybook(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid playbook id"})
		return
	}

	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") && !middleware.CheckPermission(h.db, role, "access_governance") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to delete playbooks"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}

	res := h.db.Where("playbook_id = ?", id).Delete(&Playbook{})
	if res.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": res.Error.Error()})
		return
	}
	if res.RowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Playbook #%d not found", id)})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "NOC_Operator"
	}
	_ = core.WriteAuditLog(h.db, "PLAYBOOK_DELETED", actor, fmt.Sprintf("playbook:%d", id), gin.H{"playbook_id": id})
	websocket.BroadcastWSEvent("playbook_updated", map[string]interface{}{
		"playbook_id": id,
		"status":      "DELETED",
		"actor":       actor,
	})
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": fmt.Sprintf("Playbook #%d deleted", id)})
}

// ExportPlaybooks exports filtered executable ai_playbooks or AI catalog playbooks as CSV or JSON with SHA-256 checksum.
func (h *Handler) ExportPlaybooks(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "view_audit") && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Insufficient permissions to export playbooks"})
		return
	}
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "csv")))
	source := strings.ToLower(strings.TrimSpace(c.DefaultQuery("source", "exec")))
	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	layerStr := strings.TrimSpace(c.Query("layer"))
	status := strings.TrimSpace(c.Query("status"))

	if source == "catalog" {
		type CatalogExportRow struct {
			ID             int    `json:"id" gorm:"column:id"`
			Name           string `json:"name" gorm:"column:name"`
			TargetLayer    int    `json:"target_layer" gorm:"column:target_layer"`
			Status         string `json:"status" gorm:"column:status"`
			Classification string `json:"classification" gorm:"column:classification"`
			Category       string `json:"category" gorm:"column:category"`
			RiskLevel      string `json:"risk_level" gorm:"column:risk_level"`
			HitlApproved   bool   `json:"hitl_approved" gorm:"column:hitl_approved"`
			Description    string `json:"description" gorm:"column:description"`
			Script         string `json:"script" gorm:"column:script"`
		}
		catRows := []CatalogExportRow{}
		if h.db != nil {
			q := h.db.Table("playbooks").
				Select("id, COALESCE(name,'') AS name, COALESCE(target_layer,1) AS target_layer, COALESCE(status,'ACTIVE') AS status, COALESCE(classification,'') AS classification, COALESCE(category,'') AS category, COALESCE(risk_level,'') AS risk_level, COALESCE(hitl_approved,false) AS hitl_approved, COALESCE(description,'') AS description, COALESCE(script,'') AS script").
				Order("hitl_approved DESC, id DESC").Limit(500)
			if lyr, err := strconv.Atoi(layerStr); err == nil && lyr >= 1 && lyr <= 7 {
				q = q.Where("COALESCE(target_layer, 0) = ?", lyr)
			}
			if status != "" {
				q = q.Where("UPPER(COALESCE(status, '')) = ?", strings.ToUpper(status))
			}
			if search != "" {
				likePattern := "%" + strings.ToLower(search) + "%"
				q = q.Where("(LOWER(COALESCE(name, '')) LIKE ? OR LOWER(COALESCE(description, '')) LIKE ? OR LOWER(COALESCE(category, '')) LIKE ?)", likePattern, likePattern, likePattern)
			}
			_ = q.Scan(&catRows).Error
			if catRows == nil {
				catRows = []CatalogExportRow{}
			}
		}
		if format == "json" {
			data, err := json.MarshalIndent(catRows, "", "  ")
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			sum := sha256.Sum256(data)
			c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=playbooks_catalog_%d.json", time.Now().Unix()))
			c.Data(http.StatusOK, "application/json", data)
			return
		}
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		_ = w.Write([]string{"ID", "Name", "Layer", "Status", "Classification", "Category", "RiskLevel", "HITLApproved", "Description", "Script"})
		for _, r := range catRows {
			_ = w.Write([]string{
				strconv.Itoa(r.ID),
				sanitizeDecisionCSVCell(r.Name),
				strconv.Itoa(r.TargetLayer),
				sanitizeDecisionCSVCell(r.Status),
				sanitizeDecisionCSVCell(r.Classification),
				sanitizeDecisionCSVCell(r.Category),
				sanitizeDecisionCSVCell(r.RiskLevel),
				strconv.FormatBool(r.HitlApproved),
				sanitizeDecisionCSVCell(r.Description),
				sanitizeDecisionCSVCell(r.Script),
			})
		}
		w.Flush()
		csvBytes := buf.Bytes()
		sum := sha256.Sum256(csvBytes)
		c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=playbooks_catalog_%d.csv", time.Now().Unix()))
		c.Data(http.StatusOK, "text/csv", csvBytes)
		return
	}

	rows := []Playbook{}
	if h.db != nil {
		q := h.db.Model(&Playbook{}).Order("playbook_id ASC")
		if lyr, err := strconv.Atoi(layerStr); err == nil && lyr >= 1 && lyr <= 7 {
			q = q.Where("target_layer = ?", lyr)
		}
		if status != "" {
			q = q.Where("UPPER(COALESCE(status, 'ACTIVE')) = ?", strings.ToUpper(status))
		}
		if search != "" {
			likePattern := "%" + strings.ToLower(search) + "%"
			q = q.Where("(LOWER(COALESCE(name, '')) LIKE ? OR LOWER(COALESCE(description, '')) LIKE ? OR LOWER(COALESCE(script, '')) LIKE ?)", likePattern, likePattern, likePattern)
		}
		_ = q.Find(&rows).Error
		if rows == nil {
			rows = []Playbook{}
		}
	}
	if format == "json" {
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		sum := sha256.Sum256(data)
		c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=playbooks_%d.json", time.Now().Unix()))
		c.Data(http.StatusOK, "application/json", data)
		return
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"PlaybookID", "Name", "TargetLayer", "Status", "SuccessCount", "FailCount", "ConfidenceScore", "Description", "Script"})
	for _, r := range rows {
		_ = w.Write([]string{
			strconv.Itoa(r.PlaybookID),
			sanitizeDecisionCSVCell(r.Name),
			strconv.Itoa(r.TargetLayer),
			sanitizeDecisionCSVCell(r.Status),
			strconv.Itoa(r.SuccessCount),
			strconv.Itoa(r.FailCount),
			fmt.Sprintf("%.2f", r.ConfidenceScore),
			sanitizeDecisionCSVCell(r.Description),
			sanitizeDecisionCSVCell(r.Script),
		})
	}
	w.Flush()
	csvBytes := buf.Bytes()
	sum := sha256.Sum256(csvBytes)
	c.Header("X-Audit-Checksum-SHA256", hex.EncodeToString(sum[:]))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=playbooks_%d.csv", time.Now().Unix()))
	c.Data(http.StatusOK, "text/csv", csvBytes)
}
