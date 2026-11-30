package ingestion

import (
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"strings"
	"time"
)

// EscalateIncident routes the incident to the NOC: updates status, broadcasts to dashboard, and alerts Telegram NOC.
func (s *IncidentService) EscalateIncident(clientID string, incidentID uint) error {
	fmt.Printf("[INCIDENT WORKFLOW] Escalating incident %d for client %s\n", incidentID, clientID)

	// Update the Incident Card status text in chat messages
	updateIncidentCardStatus(clientID, incidentID, "WAITING NOC")

	// 1. Ask Python EventBus to Escalate the incident with JetStream persistence
	if natsJS != nil || natsConn != nil {
		var siteID string
		database.DB.Table("fleet_incidents").Select("site_id").Where("incident_id = ?", incidentID).Scan(&siteID)
		if siteID == "" {
			siteID = "global"
		}

		escalateReq := map[string]interface{}{
			"incident_id":   incidentID,
			"current_level": 1,
			"next_level":    2,
			"operator_note": "Escalated by user via Dashboard",
		}
		escBytes, _ := json.Marshal(escalateReq)
		subj := fmt.Sprintf("incident.site.%s.escalate.request", siteID)
		if natsJS != nil {
			pubAck, jsErr := natsJS.Publish(subj, escBytes)
			if jsErr != nil {
				fmt.Printf("[INCIDENT WORKFLOW JETSTREAM WARNING] Failed to publish escalation to JetStream: %v, falling back to standard publish\n", jsErr)
				if natsConn != nil {
					_ = natsConn.Publish(subj, escBytes)
				}
			} else {
				fmt.Printf("[INCIDENT WORKFLOW JETSTREAM] Escalation event persisted on stream %s (Seq: %d)\n", pubAck.Stream, pubAck.Sequence)
			}
		} else if natsConn != nil {
			_ = natsConn.Publish(subj, escBytes)
		}
	}

	// 2. Set chat session status to WAITING_OPERATOR
	database.DB.Exec("UPDATE chat_sessions SET status = 'WAITING_OPERATOR', updated_at = NOW() WHERE client_id = ?", clientID)

	// 3. Fetch incident details
	var incident struct {
		PCName      string
		Severity    string
		Description string
	}
	err := database.DB.Raw("SELECT pc_name, severity, description FROM fleet_incidents WHERE incident_id = ?", incidentID).Scan(&incident).Error
	if err != nil {
		return err
	}

	// 4. Check for screenshot in evidence
	var screenshotPath string
	database.DB.Raw("SELECT s3_path FROM fleet_evidence WHERE incident_id = ? AND evidence_type = 'SCREENSHOT' ORDER BY timestamp DESC LIMIT 1", incidentID).Scan(&screenshotPath)

	// 5. Query AI diagnosis details
	diagResult, _ := DefaultAIAnalysisService.Analyze(incident.Description, "")
	recomm := diagResult.Action
	if recomm == "" {
		recomm = "• Restart router or network adapter\n• Check LAN cable connection\n• Contact NOC if the issue persists"
	}

	// 6. Notify NOC via Telegram
	_, err = DefaultTelegramService.SendIncidentAlert(
		clientID, incident.PCName, incidentID,
		diagResult.PrimaryCause, incident.Severity,
		diagResult.Reason, recomm, screenshotPath,
	)

	// 7. Send Chat confirmation to user
	msgText := "⏳ <b>NOC Dihubungi</b>\nMasalah Anda telah dilaporkan ke NOC. Operator NOC akan segera menghubungi Anda di chat ini."
	msg, _ := DefaultChatService.SaveChatMessage(clientID, "SYSTEM", msgText, "", "DELIVERED")
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "SYSTEM",
		Data:     msg,
	})

	return err
}

// ResolveIncident records user-reported self-healing and transitions the incident to PENDING_VERIFICATION (Rule #6).
func (s *IncidentService) ResolveIncident(clientID string, incidentID uint) error {
	fmt.Printf("[INCIDENT WORKFLOW] Recording self-healing execution evidence for incident %d (client %s) -> PENDING_VERIFICATION\n", incidentID, clientID)

	// Rule #6: User/Technician claim is execution_evidence only; status must be PENDING_VERIFICATION until post_remediation_evidence passes.
	updateIncidentCardStatus(clientID, incidentID, "PENDING_VERIFICATION")
	database.DB.Exec("UPDATE fleet_incidents SET status = 'PENDING_VERIFICATION' WHERE incident_id = ? AND status NOT IN ('RESOLVED', 'CLOSED')", incidentID)

	// 1. Ask Python EventBus to run post-remediation telemetry verification (NOT direct close)
	if natsJS != nil || natsConn != nil {
		var siteID string
		database.DB.Table("fleet_incidents").Select("site_id").Where("incident_id = ?", incidentID).Scan(&siteID)
		if siteID == "" {
			siteID = "global"
		}

		verifyReq := map[string]interface{}{
			"incident_id":        incidentID,
			"client_id":          clientID,
			"actor":              "Self-Healing",
			"execution_evidence": "User ACK via Chat Interface",
			"executed_at":        time.Now().UTC().Format(time.RFC3339),
			"requested_state":    "PENDING_VERIFICATION",
		}
		verifyBytes, _ := json.Marshal(verifyReq)
		subj := fmt.Sprintf("incident.site.%s.verify.request", siteID)
		if natsJS != nil {
			pubAck, jsErr := natsJS.Publish(subj, verifyBytes)
			if jsErr != nil {
				fmt.Printf("[INCIDENT WORKFLOW JETSTREAM WARNING] Failed to publish verify event to JetStream: %v, falling back to standard publish\n", jsErr)
				if natsConn != nil {
					_ = natsConn.Publish(subj, verifyBytes)
				}
			} else {
				fmt.Printf("[INCIDENT WORKFLOW JETSTREAM] Verify request persisted on stream %s (Seq: %d)\n", pubAck.Stream, pubAck.Sequence)
			}
		} else if natsConn != nil {
			_ = natsConn.Publish(subj, verifyBytes)
		}
	}

	// 2. Fetch PC name
	var pcName string
	database.DB.Raw("SELECT pc_name FROM chat_sessions WHERE client_id = ?", clientID).Scan(&pcName)
	if pcName == "" {
		pcName = "unknown-device"
	}

	// 3. Send Telegram notification to NOC
	telMsg := fmt.Sprintf("⏳ <b>VERIFIKASI SELF-HEALING</b>\n\nUser pada komputer <b>%s</b> melaporkan kendala telah diatasi untuk Incident ID: <code>%d</code>. Status tiket kini <b>PENDING_VERIFICATION</b> menunggu bukti telemetri pasca-remediasi (Rule #6).", pcName, incidentID)
	_, _ = DefaultTelegramService.SendIncidentAlert(clientID, pcName, incidentID, "Self-Healing Pending Verification", "INFO", telMsg, "", "")

	// 4. Send Chat confirmation to user
	msgText := "⏳ <b>Laporan Diterima (Menunggu Verifikasi Telemetri)</b>\nAnda melaporkan bahwa masalah telah diatasi. Sesuai tata kelola Rule #6, status tiket diubah menjadi <b>PENDING_VERIFICATION</b> dan akan otomatis menjadi <b>RESOLVED</b> setelah sensor telemetri mengonfirmasi layanan kembali normal."
	msg, _ := DefaultChatService.SaveChatMessage(clientID, "SYSTEM", msgText, "", "DELIVERED")
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "SYSTEM",
		Data:     msg,
	})

	return nil
}

// updateIncidentCardStatus modifies the stored incident message card and broadcasts the update.
func updateIncidentCardStatus(clientID string, incidentID uint, status string) {
	var msg database.ChatMessage
	searchIDStr := fmt.Sprintf("<b>Incident ID:</b> %d", incidentID)
	err := database.DB.Where("client_id = ? AND (sender = 'SYSTEM' OR sender = 'AI_HYPOTHESIS') AND message LIKE ?", clientID, "%"+searchIDStr+"%").First(&msg).Error
	if err != nil {
		fmt.Printf("[INCIDENT SERVICE] Warning: could not find incident card message for ID %d: %v\n", incidentID, err)
		return
	}

	// Split message into lines, remove any existing Status line, and append the new one
	lines := strings.Split(msg.Message, "\n")
	var newLines []string
	for _, line := range lines {
		if !strings.HasPrefix(line, "<b>Status:</b>") {
			newLines = append(newLines, line)
		}
	}
	newLines = append(newLines, fmt.Sprintf("<b>Status:</b> %s", status))
	msg.Message = strings.Join(newLines, "\n")

	database.DB.Save(&msg)

	// Broadcast message update so the client tray receives it
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message_update",
		ClientID: clientID,
		Sender:   "SYSTEM",
		Data:     msg,
	})
}

// TranslateCauseToIndo converts technical English cause strings to clear Indonesian terms
func TranslateCauseToIndo(cause string) string {
	if cause == "" {
		return "Gangguan Sistem / Jarkan Terdeteksi"
	}
	lower := strings.ToLower(cause)
	if strings.Contains(lower, "network") || strings.Contains(lower, "gateway") || strings.Contains(lower, "ping") {
		return "Koneksi Jaringan Terputus / Gateway Router Tidak Merespons"
	}
	if strings.Contains(lower, "database") || strings.Contains(lower, "postgres") || strings.Contains(lower, "exhausted") {
		return "Koneksi Database Server Terhenti / Beban Antrean Tinggi"
	}
	if strings.Contains(lower, "agent") || strings.Contains(lower, "service") || strings.Contains(lower, "stopped") {
		return "Service Agent Pemantau Terhenti pada PC Klien"
	}
	if strings.Contains(lower, "cpu") || strings.Contains(lower, "memory") || strings.Contains(lower, "ram") {
		return "Beban Penggunaan Memori RAM / CPU Sangat Tinggi"
	}
	if strings.Contains(lower, "unrecognized") || strings.Contains(lower, "telemetry") {
		return "Anomali Sinyal Telemetri Terdeteksi pada Komputer Klien"
	}
	return cause
}

// BuildUserFriendlyRemediation creates clear, numbered step-by-step remediation instructions
func BuildUserFriendlyRemediation(cause string, reason string, rawAction string, severity string) string {
	lower := strings.ToLower(cause + " " + reason + " " + rawAction + " " + severity)

	if strings.Contains(lower, "network") || strings.Contains(lower, "gateway") || strings.Contains(lower, "ping") || strings.Contains(lower, "koneksi") || strings.Contains(lower, "unreachable") || strings.Contains(lower, "telemetry") {
		return "1️⃣ <b>Periksa Kabel LAN & Wi-Fi:</b>\n" +
			"   • Pastikan kabel LAN terpasang erat di belakang PC Klien Anda.\n" +
			"   • Periksa lampu port LAN (harus berkedip hijau/kuning).\n\n" +
			"2️⃣ <b>Restart Network Adapter / PC:</b>\n" +
			"   • Matikan Wi-Fi/LAN selama 5 detik lalu aktifkan kembali.\n" +
			"   • Jika belum pulih, lakukan Restart pada PC Klien Anda.\n\n" +
			"3️⃣ <b>Bantuan Otomatis AI & NOC:</b>\n" +
			"   • Klik <b>Selesaikan Masalah</b> di bawah jika jaringan pulih.\n" +
			"   • Klik <b>Hubungi NOC</b> untuk bantuan teknisi IT langsung."
	}

	if strings.Contains(lower, "memory") || strings.Contains(lower, "ram") || strings.Contains(lower, "cpu") || strings.Contains(lower, "resource") {
		return "1️⃣ <b>Tutup Aplikasi Berat:</b>\n" +
			"   • Tutup tab browser atau aplikasi yang tidak digunakan.\n" +
			"   • Periksa Task Manager untuk melihat penggunaan RAM.\n\n" +
			"2️⃣ <b>Restart Komputer Klien:</b>\n" +
			"   • Lakukan restart sistem untuk membersihkan alokasi RAM.\n\n" +
			"3️⃣ <b>Bantuan Teknisi IT:</b>\n" +
			"   • Klik <b>Hubungi NOC</b> jika PC masih terasa sangat lambat."
	}

	if strings.Contains(lower, "service") || strings.Contains(lower, "process") || strings.Contains(lower, "stopped") || strings.Contains(lower, "agent") {
		return "1️⃣ <b>Verifikasi Status Service OSI Agent:</b>\n" +
			"   • Pastikan icon perisai OSI di taskbar dalam kondisi aktif.\n" +
			"   • Jalankan `INSTALL_AGENT.bat` (Run as Administrator) jika terhenti.\n\n" +
			"2️⃣ <b>Bantuan Otomatis:</b>\n" +
			"   • Klik <b>Selesaikan Masalah</b> untuk merestart service otomatis."
	}

	return "1️⃣ <b>Pemeriksaan Mandiri:</b>\n" +
		"   • Periksa koneksi jaringan dan status aplikasi di komputer Anda.\n" +
		"   • Tutup dan buka kembali aplikasi jika mengalami kendala.\n\n" +
		"2️⃣ <b>Restart Komputer:</b>\n" +
		"   • Lakukan restart pada PC Klien jika kendala berlanjut.\n\n" +
		"3️⃣ <b>Eskalasi Teknisi IT:</b>\n" +
		"   • Klik <b>Hubungi NOC</b> untuk ditangani langsung oleh Teknisi."
}
