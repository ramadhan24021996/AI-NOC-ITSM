package chat

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	wsPkg "go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

type TeachAIRequest struct {
	Problem  string `json:"problem"`
	Solution string `json:"solution"`
	Category string `json:"category"`
}

// POST /api/enterprise/chat/teach_ai
func handleTeachAI(c *gin.Context, db *gorm.DB) {
	role := c.GetString("role")
	if db != nil && !middleware.CheckPermission(db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Insufficient permissions to teach AI knowledge base"})
		return
	}

	var req TeachAIRequest
	_ = c.ShouldBindJSON(&req)

	prob := strings.TrimSpace(req.Problem)
	if prob == "" {
		prob = strings.TrimSpace(c.Query("problem"))
	}
	sol := strings.TrimSpace(req.Solution)
	if sol == "" {
		sol = strings.TrimSpace(c.Query("solution"))
	}
	cat := req.Category
	if cat == "" {
		cat = strings.TrimSpace(c.Query("category"))
	}

	if prob == "" || sol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Problem and solution parameters are required"})
		return
	}

	if cat == "" {
		cat = "SUPERADMIN_TEACHER_REVISION"
	}

	var keywords []string
	for _, word := range strings.Fields(prob + " " + sol) {
		clean := strings.ToLower(strings.Trim(word, ".,!?\"'()[]{}"))
		if len(clean) >= 2 {
			keywords = append(keywords, clean)
		}
	}

	var steps []string
	for _, line := range strings.Split(sol, "\n") {
		cleanLine := strings.TrimSpace(line)
		if cleanLine != "" {
			steps = append(steps, cleanLine)
		}
	}
	if len(steps) == 0 {
		steps = []string{sol}
	}

	newItem := knowledge.KnowledgeItem{
		Category:         cat,
		Keywords:         keywords,
		Symptom:          prob,
		RootCause:        fmt.Sprintf("Superadmin Verified Ground Truth Solution: %s", sol),
		RemediationSteps: steps,
	}

	err := knowledge.GlobalEngine.AddDiscoveredKnowledge(newItem)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "SUPERADMIN_TEACHER"
	}
	if db != nil {
		_ = core.WriteAuditLog(db, "AI_KNOWLEDGE_TAUGHT", actor, newItem.ID, gin.H{
			"category": cat,
			"problem":  prob,
			"solution": sol,
		})
	}
	wsPkg.BroadcastWSEvent("feedback_updated", map[string]interface{}{
		"event":    "knowledge_taught",
		"item_id":  newItem.ID,
		"category": cat,
		"problem":  prob,
		"actor":    actor,
	})
	wsPkg.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "OK",
		"src":     "RAG-TEACHER",
		"message": fmt.Sprintf("[%s] Knowledge Base diperbarui (%s): %s", actor, cat, prob),
	})

	c.JSON(http.StatusOK, gin.H{
		"status":    "success",
		"message":   "Koreksi solusi Superadmin berhasil dipelajari & disimpan ke ai_discovered_knowledge.json!",
		"problem":   prob,
		"solution":  sol,
		"item_id":   newItem.ID,
		"persisted": true,
	})
}

// GET /api/enterprise/chat/unread_counts
func handleUnreadCounts(c *gin.Context, db *gorm.DB) {
	operatorID := c.Query("operator_id")
	type UnreadRow struct {
		ClientID    string `json:"client_id"`
		UnreadCount int    `json:"unread_count"`
	}
	var rows []UnreadRow
	query := db.Table("chat_sessions").Select("client_id, unread_count").
		Where("status IN ?", []string{"OPEN", "ACTIVE", "PENDING"})
	if operatorID != "" {
		query = query.Where("assigned_operator = ?", operatorID)
	}
	query.Scan(&rows)
	c.JSON(http.StatusOK, rows)
}

// --- ENTERPRISE CHAT HISTORY ---

// GET /api/enterprise/chat/history/:client_id
// Returns full chat history for a session, including attachment_url field
func handleEnterpriseChatHistory(c *gin.Context, db *gorm.DB) {
	rawParam := strings.TrimSpace(c.Param("client_id"))
	resolvedClientID, pcName := resolveChatClientIdentity(db, rawParam)
	limit := 200

	type MsgRow struct {
		ID             uint       `json:"id"`
		ClientID       string     `json:"client_id"`
		Sender         string     `json:"sender"`
		Message        string     `json:"message"`
		AttachmentPath string     `json:"attachment_path"`
		AttachmentURL  string     `json:"attachment_url"`
		ReadStatus     string     `json:"read_status"`
		IncidentID     int        `json:"incident_id"`
		ThreadType     string     `json:"thread_type"`
		IsSystemMsg    bool       `json:"is_system_msg"`
		CreatedAt      time.Time  `json:"created_at"`
		DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
		ReadAt         *time.Time `json:"read_at,omitempty"`
	}

	var rows []MsgRow
	if db != nil {
		db.Raw(`
			SELECT id, client_id, UPPER(COALESCE(sender, 'SYSTEM')) AS sender, message,
			       COALESCE(attachment_url, attachment_path, '') AS attachment_url,
			       COALESCE(attachment_path, '') AS attachment_path,
			       UPPER(COALESCE(read_status, 'DELIVERED')) AS read_status,
			       COALESCE(incident_id, 0) AS incident_id,
			       COALESCE(thread_type, 'SUPPORT') AS thread_type,
			       COALESCE(is_system_msg, false) AS is_system_msg,
			       created_at, delivered_at, read_at
			FROM chat_messages
			WHERE LOWER(client_id) IN (LOWER(?), LOWER(?), LOWER(?))
			ORDER BY created_at ASC
			LIMIT ?
		`, rawParam, resolvedClientID, pcName, limit).Scan(&rows)
	}

	// If session has no chat messages yet, synthesize initial telemetry greeting from real DB incidents
	if len(rows) == 0 && db != nil && pcName != "" {
		var inc struct {
			IncidentID int       `gorm:"column:incident_id"`
			Flag       string    `gorm:"column:flag"`
			Evidence   string    `gorm:"column:evidence"`
			Timestamp  time.Time `gorm:"column:timestamp"`
		}
		_ = db.Raw(`
			SELECT incident_id, COALESCE(flag, 'ROC_ANOMALY') AS flag,
			       COALESCE(evidence, '') AS evidence, timestamp
			FROM incidents
			WHERE LOWER(device_name) = LOWER(?)
			ORDER BY incident_id DESC
			LIMIT 1
		`, pcName).Scan(&inc).Error

		if inc.IncidentID == 0 {
			_ = db.Raw(`
				SELECT incident_id, COALESCE(severity, 'CRITICAL') AS flag,
				       COALESCE(description, '') AS evidence, created_at AS timestamp
				FROM fleet_incidents
				WHERE LOWER(pc_name) = LOWER(?)
				  AND description NOT LIKE '%curl -s%'
				  AND description NOT LIKE '%cat <<%'
				  AND description NOT LIKE '%Symlink%'
				  AND description NOT LIKE '%chmod +x%'
				ORDER BY incident_id DESC
				LIMIT 1
			`, pcName).Scan(&inc).Error
		}

		if inc.IncidentID > 0 {
			rows = append(rows, MsgRow{
				ID:         1,
				ClientID:   rawParam,
				Sender:     "AI_HYPOTHESIS",
				Message:    fmt.Sprintf("🤖 **Sesi Support Telemetri %s Aktif**\nTerdeteksi insiden terbaru **#INC-%d (%s)**: %s.\nSilakan gunakan saran balasan AI di bawah atau kirim instruksi langsung ke klien.", pcName, inc.IncidentID, inc.Flag, inc.Evidence),
				ReadStatus: "DELIVERED",
				IncidentID: inc.IncidentID,
				ThreadType: "SUPPORT",
				CreatedAt:  time.Now().Add(-2 * time.Minute),
			})
		} else {
			rows = append(rows, MsgRow{
				ID:         1,
				ClientID:   rawParam,
				Sender:     "AI_HYPOTHESIS",
				Message:    fmt.Sprintf("🤖 **Sesi Support %s Terhubung**\nKanal komunikasi real-time siap digunakan. Pilih salah satu chip **Saran Jawaban AI** atau ketik pesan balasan.", pcName),
				ReadStatus: "DELIVERED",
				ThreadType: "SUPPORT",
				CreatedAt:  time.Now().Add(-1 * time.Minute),
			})
		}
	}

	if rows == nil {
		rows = []MsgRow{}
	}
	c.JSON(http.StatusOK, rows)
}
