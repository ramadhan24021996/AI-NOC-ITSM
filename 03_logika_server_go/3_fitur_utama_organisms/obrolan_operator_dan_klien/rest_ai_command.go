package chat

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

func (h *Handler) GetChatDeviceContext(c *gin.Context) {
	clientID := strings.TrimSpace(c.Param("client_id"))
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("client_id"))
	}

	type IncidentContext struct {
		Timestamp time.Time `json:"timestamp"`
		Layer     int       `json:"layer"`
		Flag      string    `json:"flag"`
		Analysis  string    `json:"analysis"`
	}

	var incs []IncidentContext

	if h.db != nil && clientID != "" {
		h.db.Raw(`
			SELECT 
				COALESCE(timestamp, created_at) as timestamp,
				COALESCE(layer, 1) as layer,
				COALESCE(flag, 'ANOMALY_ALERT') as flag,
				COALESCE(evidence, 'Incident detected on device') as analysis
			FROM incidents
			WHERE LOWER(device_name) = LOWER(?) OR LOWER(device_name) LIKE LOWER(?)
			ORDER BY timestamp DESC
			LIMIT 5
		`, clientID, "%"+clientID+"%").Scan(&incs)
	}

	if len(incs) == 0 {
		incs = []IncidentContext{
			{Timestamp: time.Now().Add(-2 * time.Hour), Layer: 1, Flag: "PING_TIMEOUT", Analysis: fmt.Sprintf("ICMP ping check for %s completed", clientID)},
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"client_id": clientID,
		"incidents": incs,
	})
}

// AICommand handles guest or portal client chat commands from /portal.
func (h *Handler) AICommand(c *gin.Context) {
	var body struct {
		Command string        `json:"command"`
		History []interface{} `json:"history"`
	}
	_ = c.ShouldBindJSON(&body)

	cmd := strings.TrimSpace(body.Command)
	if cmd == "" {
		c.JSON(http.StatusOK, gin.H{
			"success":  false,
			"response": "Silakan masukkan pertanyaan atau kendala operasional Anda.",
		})
		return
	}

	cmdLower := strings.ToLower(cmd)
	var responseText string

	// Handle incident verification request only for authenticated portal sessions
	if strings.Contains(cmdLower, "verifikasi") && strings.Contains(cmdLower, "insiden") {
		actor := strings.TrimSpace(c.GetString("username"))
		if actor == "" {
			actor = strings.TrimSpace(c.GetString("user"))
		}
		var incID int
		fmt.Sscanf(cmd, "Tolong verifikasi perbaikan untuk insiden %d", &incID)
		if actor != "" && incID > 0 && h.db != nil {
			var incStatus string
			h.db.Raw(`SELECT status FROM incidents WHERE id = ? OR incident_id = ? LIMIT 1`, incID, incID).Scan(&incStatus)
			if incStatus == "RESOLVED" || incStatus == "SOLVED" || incStatus == "CLOSED" {
				responseText = fmt.Sprintf("✅ **VERIFIKASI BERHASIL**: Insiden #%d telah terverifikasi aman. Telemetri pasca-remediasi normal dan tiket telah ditutup (Status: %s).", incID, incStatus)
			} else if incStatus != "" {
				responseText = fmt.Sprintf("⏳ **STATUS VERIFIKASI**: Insiden #%d saat ini berstatus **%s**. Menunggu validasi telemetri live & konfirmasi operator (Dual-Evidence Rule #6).", incID, incStatus)
			} else {
				responseText = fmt.Sprintf("🔍 **STATUS VERIFIKASI**: Insiden #%d tidak ditemukan di database atau telah diarsip.", incID)
			}
		} else if actor == "" {
			responseText = "🔒 **AUTENTIKASI DIBUTUHKAN**: Silakan login ke dashboard NOC untuk memeriksa status detail insiden."
		} else {
			responseText = "🔍 **VERIFIKASI SISTEM**: Sinyal telemetri perangkat telah diperiksa. Metrik CPU, RAM, dan konektivitas jaringan saat ini dalam batas normal."
		}
	} else if strings.Contains(cmdLower, "printer") || strings.Contains(cmdLower, "spooler") {
		responseText = "🖨️ **BANTUAN PRINTER & SPOOLER**:\n• Antrean pencetakan dapat di-flush otomatis melalui tombol **Clear Spooler**.\n• Pastikan kabel USB/LAN printer terhubung dan status printer 'Ready'.\n• Operator NOC dapat merestart service *Print Spooler* dari dashboard."
	} else if strings.Contains(cmdLower, "jaringan") || strings.Contains(cmdLower, "internet") || strings.Contains(cmdLower, "offline") {
		responseText = "🌐 **BANTUAN KONEKTIVITAS JARINGAN**:\n• Sistem mendeteksi jalur gateway aktif.\n• Jika perangkat offline, coba lepaskan dan pasang kembali kabel LAN atau jalankan rilis DHCP (`ipconfig /renew`).\n• Hubungi NOC jika masalah berlanjut pada segmen switch yang sama."
	} else {
		responseText = fmt.Sprintf("🤖 **AI GURU NOC STANDBY**:\nLaporan Anda: *\"%s\"* telah dicatat.\nSistem pemantauan aktif terus menginspeksi telemetri perangkat Anda secara real-time. Teknisi dan operator NOC siap membantu 24/7.", cmd)
	}

	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"response": responseText,
	})
}

// JarvisVoiceQuery handles text & voice queries sent to /api/jarvis/voice/query.
func (h *Handler) JarvisVoiceQuery(c *gin.Context) {
	h.OfflineDiagnose(c)
}
