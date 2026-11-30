package chat

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SubmitFeedback handles submission of user feedback to the database and triggers RAG learning.
func (h *Handler) ChatSuggest(c *gin.Context) {
	clientID := strings.TrimSpace(c.Query("client_id"))
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("pc_name"))
	}
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("device"))
	}
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("client"))
	}

	userQuery := strings.TrimSpace(c.Query("q"))
	if userQuery == "" {
		userQuery = strings.TrimSpace(c.Query("query"))
	}

	limit := 5
	if limitStr := c.Query("limit"); limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 10 {
			limit = l
		}
	}

	var rawSuggestions []string
	contextFound := false

	if h.db != nil {
		// 1. Check recent incident context for the specific client/device
		if clientID != "" {
			type IncidentRec struct {
				Flag     string `gorm:"column:flag"`
				Evidence string `gorm:"column:evidence"`
			}
			var incidents []IncidentRec
			if err := h.db.Table("incidents").
				Where("device_name = ? OR evidence LIKE ?", clientID, "%"+clientID+"%").
				Order("timestamp DESC").Limit(5).Scan(&incidents).Error; err == nil && len(incidents) > 0 {
				contextFound = true
				for _, inc := range incidents {
					flagUpper := strings.ToUpper(inc.Flag)
					if strings.Contains(flagUpper, "PING") || strings.Contains(flagUpper, "OFFLINE") || strings.Contains(flagUpper, "TIMEOUT") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("🔍 Cek koneksi jaringan & ping status %s", clientID))
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("⚡ Kirim Wake-on-LAN magic packet ke %s", clientID))
					} else if strings.Contains(flagUpper, "PRINTER") || strings.Contains(flagUpper, "SPOOLER") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("🗑️ Clear queue print spooler %s", clientID))
						rawSuggestions = append(rawSuggestions, "🔄 Restart Windows Print Spooler service")
					} else if strings.Contains(flagUpper, "DISK") || strings.Contains(flagUpper, "STORAGE") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("🧹 Analisis & bersihkan disk full pada %s", clientID))
						rawSuggestions = append(rawSuggestions, "📊 Tampilkan penggunaan ruang penyimpanan disk")
					} else if strings.Contains(flagUpper, "CPU") || strings.Contains(flagUpper, "RAM") || strings.Contains(flagUpper, "MEMORY") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("⚡ Tampilkan pemakaian CPU & RAM tertinggi pada %s", clientID))
						rawSuggestions = append(rawSuggestions, "🔄 Restart service saturasi memori")
					}
				}
			}
		}

		// 2. Check printer fleet status
		if clientID != "" {
			type FleetPrinterRec struct {
				Name       string `gorm:"column:name"`
				QueueCount int    `gorm:"column:queue_count"`
				Status     string `gorm:"column:status"`
			}
			var printers []FleetPrinterRec
			if err := h.db.Table("fleet_printers").
				Where("pc_name = ? OR name = ?", clientID, clientID).Scan(&printers).Error; err == nil && len(printers) > 0 {
				contextFound = true
				for _, p := range printers {
					if p.QueueCount > 0 {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("🗑️ Clear %d dokumen antrean printer %s", p.QueueCount, p.Name))
					}
					rawSuggestions = append(rawSuggestions, fmt.Sprintf("🖨️ Tes cetak halaman uji (Test Print) ke %s", p.Name))
				}
			}
		}

		// 3. Check recent chat history for context keywords
		if clientID != "" {
			type ChatMsgRec struct {
				Message string `gorm:"column:message"`
			}
			var msgs []ChatMsgRec
			if err := h.db.Table("chat_messages").
				Where("client_id = ?", clientID).Order("id DESC").Limit(5).Scan(&msgs).Error; err == nil && len(msgs) > 0 {
				contextFound = true
				for _, m := range msgs {
					mText := strings.ToLower(m.Message)
					if strings.Contains(mText, "printer") || strings.Contains(mText, "cetak") {
						rawSuggestions = append(rawSuggestions, "🖨️ Cek status printer & spooler queue")
					}
					if strings.Contains(mText, "lambat") || strings.Contains(mText, "lemot") || strings.Contains(mText, "lag") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("📊 Tampilkan task manager & analisis proses %s", clientID))
					}
					if strings.Contains(mText, "jaringan") || strings.Contains(mText, "putus") || strings.Contains(mText, "rto") {
						rawSuggestions = append(rawSuggestions, fmt.Sprintf("🌐 Tampilkan tabel routing & interface %s", clientID))
					}
				}
			}
		}
	}

	// 4. Fallback & Query-matching suggestions
	qLower := strings.ToLower(userQuery)
	if strings.Contains(qLower, "print") || strings.Contains(qLower, "spooler") {
		rawSuggestions = append(rawSuggestions, "🗑️ Clear queue print spooler")
		rawSuggestions = append(rawSuggestions, "🔄 Restart Windows Print Spooler service")
		rawSuggestions = append(rawSuggestions, "🖨️ Tes cetak halaman uji (Test Print)")
	} else if strings.Contains(qLower, "disk") || strings.Contains(qLower, "memori") || strings.Contains(qLower, "ram") {
		rawSuggestions = append(rawSuggestions, "📊 Tampilkan penggunaan CPU, RAM, dan Disk")
		rawSuggestions = append(rawSuggestions, "🧹 Analisis file sampah & bersihkan ruang disk")
	} else if strings.Contains(qLower, "jaringan") || strings.Contains(qLower, "network") || strings.Contains(qLower, "ping") {
		rawSuggestions = append(rawSuggestions, "🔍 Tes latensi & ping status jaringan")
		rawSuggestions = append(rawSuggestions, "🔄 Flush DNS cache & reset network stack")
	}

	// Base defaults if suggestions are short
	if clientID != "" {
		rawSuggestions = append(rawSuggestions, fmt.Sprintf("🔍 Diagnosa status telemetri & kesehatan %s", clientID))
		rawSuggestions = append(rawSuggestions, fmt.Sprintf("📊 Tampilkan daftar proses aktif di %s", clientID))
		rawSuggestions = append(rawSuggestions, fmt.Sprintf("🛡️ Jalankan Deep Diagnostics pada %s", clientID))
	} else {
		rawSuggestions = append(rawSuggestions, "🔍 Tampilkan daftar perangkat offline")
		rawSuggestions = append(rawSuggestions, "📊 Tampilkan ringkasan status kesehatan sistem")
		rawSuggestions = append(rawSuggestions, "🖨️ Cek status printer armada cabang")
		rawSuggestions = append(rawSuggestions, "🛡️ Jalankan diagnosa keamanan & jaringan")
	}

	// Deduplicate suggestions while maintaining order
	seen := make(map[string]bool)
	var finalSuggestions []string
	for _, s := range rawSuggestions {
		sClean := strings.TrimSpace(s)
		if sClean != "" && !seen[sClean] {
			seen[sClean] = true
			finalSuggestions = append(finalSuggestions, sClean)
			if len(finalSuggestions) >= limit {
				break
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":        "success",
		"suggestions":   finalSuggestions,
		"client_id":     clientID,
		"context_found": contextFound,
	})
}

// UpdateChatSessionStatus updates the open/closed status of a chat session.
func (h *Handler) UpdateChatSessionStatus(c *gin.Context) {
	clientID := strings.TrimSpace(c.Param("client_id"))

	var rawReq struct {
		ClientID string `json:"client_id"`
		PCName   string `json:"pc_name"`
		Host     string `json:"host"`
		Target   string `json:"target"`
		Status   string `json:"status"`
		State    string `json:"state"`
		Action   string `json:"action"`
	}

	if err := c.ShouldBindJSON(&rawReq); err != nil && err.Error() != "EOF" {
		// Ignore bind errors if empty body, but parse if available
	}

	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.ClientID)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("client_id"))
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.PCName)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.Host)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(rawReq.Target)
	}

	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "client_id parameter or body is required"})
		return
	}

	status := strings.TrimSpace(rawReq.Status)
	if status == "" {
		status = strings.TrimSpace(rawReq.State)
	}
	if status == "" {
		status = strings.TrimSpace(rawReq.Action)
	}
	if status == "" {
		status = strings.TrimSpace(c.Query("status"))
	}
	if status == "" {
		status = "CLOSED"
	}

	statusUpper := strings.ToUpper(status)

	dbUpdated := false
	if h.db != nil {
		// Ensure chat_sessions table schema
		h.db.Exec(`CREATE TABLE IF NOT EXISTS chat_sessions (
			id SERIAL PRIMARY KEY,
			client_id TEXT UNIQUE NOT NULL,
			pc_name TEXT,
			status TEXT DEFAULT 'OPEN',
			metadata JSONB,
			unread_count INTEGER DEFAULT 0,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`)

		var sessionCount int64
		h.db.Table("chat_sessions").Where("client_id = ?", clientID).Count(&sessionCount)

		var execErr error
		if sessionCount == 0 {
			unread := 0
			if statusUpper == "OPEN" || statusUpper == "ACTIVE" {
				unread = 1
			}
			execErr = h.db.Exec(`INSERT INTO chat_sessions (client_id, pc_name, status, unread_count, created_at, updated_at)
				VALUES (?, ?, ?, ?, NOW(), NOW())`, clientID, clientID, statusUpper, unread).Error
		} else {
			if statusUpper == "CLOSED" || statusUpper == "RESOLVED" || statusUpper == "SOLVED" {
				execErr = h.db.Exec(`UPDATE chat_sessions SET status = ?, unread_count = 0, updated_at = NOW() WHERE client_id = ?`, statusUpper, clientID).Error
			} else {
				execErr = h.db.Exec(`UPDATE chat_sessions SET status = ?, updated_at = NOW() WHERE client_id = ?`, statusUpper, clientID).Error
			}
		}

		if execErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"status":  "error",
				"message": "Failed to update chat session status in database: " + execErr.Error(),
			})
			return
		}

		dbUpdated = true
	}

	// Real-time broadcast over NATS
	natsDispatched := false
	if h.natsConn != nil {
		payload, err := json.Marshal(gin.H{
			"client_id": clientID,
			"status":    statusUpper,
			"timestamp": time.Now().Format(time.RFC3339),
		})
		if err == nil {
			_ = h.natsConn.Publish("chat.session.status", payload)
			_ = h.natsConn.Publish("chat.events", payload)
			natsDispatched = true
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":         "success",
		"message":        fmt.Sprintf("Session status updated to %s", statusUpper),
		"client_id":      clientID,
		"session_status": statusUpper,
		"db_updated":     dbUpdated,
		"nats_sent":      natsDispatched,
	})
}
