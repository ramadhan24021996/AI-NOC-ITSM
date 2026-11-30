package chat

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/ai"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	wsPkg "go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

// GET /api/enterprise/chat/ai_assist?client_id=xxx&query=yyy
func handleAIAssist(c *gin.Context, db *gorm.DB, sup *ai.AISupervisor) {
	clientID := c.Query("client_id")
	queryParam := strings.TrimSpace(c.Query("query"))

	if clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "client_id required"})
		return
	}

	query := queryParam
	if query == "" {
		// Get last 50 client messages as context
		var messages []database.ChatMessage
		db.Where("client_id = ? AND sender = 'CLIENT'", clientID).
			Order("id desc").Limit(50).Find(&messages)

		var combined strings.Builder
		for i := len(messages) - 1; i >= 0; i-- {
			combined.WriteString(messages[i].Message)
			combined.WriteString(" ")
		}
		query = strings.TrimSpace(combined.String())
	}

	_, pcName := resolveChatClientIdentity(db, clientID)

	// Build contextual operator reply chips from device's live incidents & telemetry
	buildContextualSuggestions := func(targetPC string) []string {
		var chips []string
		if db != nil && targetPC != "" {
			type incSnap struct {
				IncidentID int    `gorm:"column:incident_id"`
				Flag       string `gorm:"column:flag"`
				Evidence   string `gorm:"column:evidence"`
			}
			var incs []incSnap
			_ = db.Raw(`
				SELECT incident_id, COALESCE(flag, '') AS flag, COALESCE(evidence, '') AS evidence
				FROM incidents
				WHERE LOWER(device_name) = LOWER(?)
				ORDER BY incident_id DESC
				LIMIT 3
			`, targetPC).Scan(&incs).Error

			for _, inc := range incs {
				fUp := strings.ToUpper(inc.Flag)
				if fUp == "ROC_ANOMALY" {
					if strings.Contains(strings.ToLower(inc.Evidence), "cpu") {
						chips = append(chips, fmt.Sprintf("Halo, tim NOC mendeteksi lonjakan beban CPU (INC-%d) pada %s. Kami sedang memeriksa proses dengan utilisasi tertinggi.", inc.IncidentID, targetPC))
					} else if strings.Contains(strings.ToLower(inc.Evidence), "disk") {
						chips = append(chips, fmt.Sprintf("Halo, sistem telemetri mendeteksi anomali I/O Disk (INC-%d) pada %s. Mohon konfirmasi apakah aplikasi terasa lambat.", inc.IncidentID, targetPC))
					}
				}
			}

			var fleetDescs []string
			_ = db.Raw(`
				SELECT DISTINCT COALESCE(description, '')
				FROM fleet_incidents
				WHERE LOWER(pc_name) = LOWER(?)
				  AND description NOT LIKE '%curl -s%'
				  AND description NOT LIKE '%cat <<%'
				  AND description NOT LIKE '%Symlink%'
				  AND description NOT LIKE '%chmod +x%'
				ORDER BY COALESCE(description, '') ASC
				LIMIT 3
			`, targetPC).Scan(&fleetDescs).Error

			for _, d := range fleetDescs {
				if strings.Contains(d, "Printer") {
					chips = append(chips, fmt.Sprintf("Kami melihat alert Watchdog Printer pada %s. Kami akan me-restart layanan Print Spooler dan mohon diuji cetak kembali (Rule #6).", targetPC))
				} else if strings.Contains(d, "Heartbeat") {
					chips = append(chips, fmt.Sprintf("Kami mendeteksi gangguan sinyal Heartbeat agen pada %s. Mohon pastikan koneksi LAN/Wi-Fi pada PC Anda stabil.", targetPC))
				}
			}
		}

		defaults := []string{
			fmt.Sprintf("Halo, tim NOC IT sedang memantau telemetri %s. Mohon informasikan detail kendala yang Anda alami saat ini.", pcName),
			fmt.Sprintf("Kami telah menjadwalkan tindakan perbaikan pada %s. Mohon konfirmasi kembali setelah layanan normal untuk verifikasi (Rule #6).", pcName),
			"Apakah Anda dapat mengirimkan screenshot pesan error yang muncul di layar agar dapat kami analisis lebih lanjut?",
		}
		for _, def := range defaults {
			if len(chips) < 4 {
				chips = append(chips, def)
			}
		}
		return chips
	}

	if query == "" {
		chips := buildContextualSuggestions(pcName)
		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":   true,
			"ai_role":     "ASSISTANT_ONLY",
			"client_id":   clientID,
			"pc_name":     pcName,
			"suggestion":  chips[0],
			"suggestions": chips,
		})
		return
	}

	// Teacher Persona / Identity Training Detection
	lowerQ := strings.ToLower(query)
	if strings.Contains(lowerQ, "nama anda") || strings.Contains(lowerQ, "nama kamu") || strings.Contains(lowerQ, "rama") || strings.Contains(lowerQ, "identitas") {
		_ = knowledge.GlobalEngine.AddDiscoveredKnowledge(knowledge.KnowledgeItem{
			Category:         "SYSTEM_PERSONA",
			Keywords:         []string{"nama", "siapa", "identitas", "rama", "asisten"},
			Symptom:          "Siapa nama Anda / Identitas AI",
			RootCause:        "Superadmin Defined Identity Persona: RAMA ASISTEN ANDA",
			RemediationSteps: []string{"Nama saya adalah RAMA, Asisten AI NOC IT Anda.", "Saya bertugas membantu diagnostik insiden & otomasi IT."},
		})

		suggestionText := "👨‍🏫 <b>[SUPERADMIN TEACHER LEARNING CONFIRMED]</b>\n" +
			"Siap Superadmin! Saya telah mempelajari identitas saya sebagai <b>'RAMA, ASISTEN AI NOC IT ANDA'</b>.\n" +
			"Data identitas & persona ini telah disimpan secara permanen ke RAG Knowledge Store terpisah (<code>ai_discovered_knowledge.json</code>).\n" +
			"Setiap kali ada pengguna yang bertanya 'Siapa nama Anda?', saya akan menjawab sebagai <b>RAMA</b>."

		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":  true,
			"ai_role":    "ASSISTANT_ONLY",
			"client_id":  clientID,
			"query":      query,
			"suggestion": suggestionText,
			"warning":    "AI Persona learned & persisted to ai_discovered_knowledge.json",
		})
		return
	}

	// Superadmin Correction/Solution Auto-Detection (requires access_config permission)
	upperQ := strings.ToUpper(query)
	role := c.GetString("role")
	canTeachKB := db == nil || middleware.CheckPermission(db, role, "access_config")
	if canTeachKB && clientID == "SUPERADMIN_TEACHER" && (strings.HasPrefix(upperQ, "YA,") || strings.HasPrefix(upperQ, "YA ") || strings.HasPrefix(upperQ, "SOLUSI:") || strings.HasPrefix(upperQ, "REVISI:") || strings.Contains(upperQ, "CTRL + SHIFT + R") || strings.Contains(upperQ, "CTRL+SHIFT+R")) {
		solText := query
		probText := "COS pada dasbor tidak ada pilihan tiket / BLANK PUTIH"

		var keywords []string
		for _, word := range strings.Fields(probText + " " + solText) {
			clean := strings.ToLower(strings.Trim(word, ".,!?\"'()[]{}"))
			if len(clean) >= 2 {
				keywords = append(keywords, clean)
			}
		}

		newItem := knowledge.KnowledgeItem{
			Category:         "DASHBOARD_UI_TROUBLESHOOTING",
			Keywords:         keywords,
			Symptom:          probText,
			RootCause:        "Stale Browser Cache / Dashboard UI Load Anomaly (Superadmin Verified Solution)",
			RemediationSteps: []string{solText, "Clear Cache & Cookies pada browser.", "Pengajuan ulang sesi dan verifikasi hak akses RBAC."},
		}
		_ = knowledge.GlobalEngine.AddDiscoveredKnowledge(newItem)

		actor := c.GetString("username")
		if actor == "" {
			actor = "SUPERADMIN_TEACHER"
		}
		if db != nil {
			_ = core.WriteAuditLog(db, "AI_KNOWLEDGE_TAUGHT", actor, newItem.ID, gin.H{
				"category": newItem.Category,
				"problem":  probText,
				"solution": solText,
			})
		}
		wsPkg.BroadcastWSEvent("feedback_updated", map[string]interface{}{
			"event":    "knowledge_taught",
			"item_id":  newItem.ID,
			"category": newItem.Category,
			"problem":  probText,
			"actor":    actor,
		})

		confirmText := fmt.Sprintf(
			"👨‍🏫 [SUPERADMIN TEACHER CORRECTION LEARNED & PERSISTED]\n\n"+
				"Terima kasih atas bimbingan Anda! AI telah mengoreksi dan merevisi jawaban untuk masalah:\n"+
				"📌 Masalah: \"%s\"\n"+
				"✅ Solusi Benar: \"%s\"\n\n"+
				"💾 Pengetahuan ini telah disimpan secara permanen ke RAG Knowledge Base (ai_discovered_knowledge.json).",
			probText, solText,
		)

		c.JSON(http.StatusOK, gin.H{
			"hitl_mode":  true,
			"ai_role":    "ASSISTANT_ONLY",
			"client_id":  clientID,
			"query":      query,
			"suggestion": confirmText,
			"warning":    "Teacher solution learned & persisted to ai_discovered_knowledge.json",
		})
		return
	}

	res, _ := sup.DiagnoseIncident(query, "")

	var suggestion strings.Builder

	if res.ConfidenceScore < 50 || res.PrimaryCause == "Unrecognized Telemetry Signature" || res.Insufficient {
		suggestion.WriteString("Data belum cukup untuk memastikan penyebab masalah. Silakan lakukan langkah pemeriksaan berikut.\n\n")
		suggestion.WriteString("🛠 Cara Penanganan\n\n")
		suggestion.WriteString("1. Pastikan perangkat/klien terhubung ke jaringan.\n")
		suggestion.WriteString("2. Tanyakan detail kendala atau gejala spesifik kepada user.\n")
		suggestion.WriteString("3. Periksa status indikator pada perangkat (jika ada).\n")
		suggestion.WriteString("4. Lakukan pengecekan log sistem secara manual jika diperlukan.\n\n")
		suggestion.WriteString("✅ Verifikasi\n\n")
		suggestion.WriteString("□ User memberikan respons/detail tambahan.\n")
		suggestion.WriteString("□ Status perangkat dapat dipastikan (Online/Offline).\n")
	} else {
		suggestion.WriteString("🛠 Cara Penanganan\n\n")

		fmt.Fprintf(&suggestion, "1. %s\n", res.Action)

		if res.RollbackProcedure != "" {
			fmt.Fprintf(&suggestion, "2. Jika kendala berlanjut, %s\n", strings.ToLower(res.RollbackProcedure))
		} else {
			suggestion.WriteString("2. Lakukan pengujian ulang pada sistem.\n")
		}

		if res.EscalationRequired {
			suggestion.WriteString(fmt.Sprintf("3. Jika tetap gagal, eskalasikan ke %s (%s).\n", res.EscalationLevel, res.EscalationReason))
		}

		suggestion.WriteString("\n✅ Verifikasi\n\n")

		if res.ExpectedResult != "" {
			fmt.Fprintf(&suggestion, "□ %s.\n", res.ExpectedResult)
		}
		if res.RollbackValidation != "" {
			fmt.Fprintf(&suggestion, "□ %s.\n", res.RollbackValidation)
		}
		suggestion.WriteString("□ Tidak ada error baru pada log.\n")
	}

	// HITL enforcement: AI only suggests, never acts
	chips := buildContextualSuggestions(pcName)
	c.JSON(http.StatusOK, gin.H{
		"hitl_mode":   true,
		"ai_role":     "ASSISTANT_ONLY",
		"client_id":   clientID,
		"pc_name":     pcName,
		"query":       query,
		"suggestion":  suggestion.String(),
		"suggestions": chips,
		"warning":     "AI ASSIST ONLY. Human operator controls all actions.",
	})
}
