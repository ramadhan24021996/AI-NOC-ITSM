package main

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strconv"
	"strings"
	"time"
)

func handleSlashCommand(chatID int64, senderID int64, text string) {
	parts := strings.Fields(text)
	if len(parts) < 2 {
		sendTelegramMessage(chatID, "💡 <b>Petunjuk Penggunaan Command:</b>\n"+
			"- <code>/status &lt;incident_id&gt;</code>\n"+
			"- <code>/reply &lt;incident_id&gt; &lt;pesan&gt;</code>\n"+
			"- <code>/resolve &lt;incident_id&gt; &lt;summary&gt;</code> (Rule #6: masuk antrean verifikasi telemetri ganda)\n"+
			"- <code>/escalate &lt;incident_id&gt; &lt;note&gt;</code>\n"+
			"- <code>/assign &lt;incident_id&gt; &lt;operator_id&gt;</code>")
		return
	}

	cmd := parts[0]
	incidentIDStr := parts[1]
	incidentIDStr = strings.TrimPrefix(strings.ToUpper(incidentIDStr), "INC-")
	incidentID, err := strconv.Atoi(incidentIDStr)
	if err != nil {
		sendTelegramMessage(chatID, "❌ <b>ERROR:</b> ID Incident tidak valid. Format harus angka atau INC-&lt;angka&gt;.")
		return
	}

	operatorID, role, ok := validateTelegramOperator(senderID, incidentID)
	if !ok {
		sendTelegramMessage(chatID, "❌ <b>UNAUTHORIZED:</b> Akun Telegram Anda tidak terdaftar atau tidak memiliki akses ke incident ini.")
		return
	}

	var incident struct {
		IncidentID      int
		DeviceID        string `gorm:"column:pc_name"`
		OwnerID         string `gorm:"column:owner_id"`
		EscalationLevel int    `gorm:"column:escalation_level"`
		Severity        string `gorm:"column:severity"`
	}
	if err := DB.Table("fleet_incidents").
		Select("incident_id, pc_name, owner_id, escalation_level, severity").
		Where("incident_id = ?", incidentID).
		First(&incident).Error; err != nil {
		sendTelegramMessage(chatID, fmt.Sprintf("❌ <b>ERROR:</b> Incident #%d tidak ditemukan di database.", incidentID))
		return
	}

	// Calculate operator level value
	opLevelVal := 1
	switch role {
	case "L2":
		opLevelVal = 2
	case "L3":
		opLevelVal = 3
	case "ADMIN":
		opLevelVal = 4
	}

	// Ownership lock: only owner or escalated operator may reply/resolve
	if cmd == "/reply" || cmd == "/resolve" {
		if incident.OwnerID != "" && incident.OwnerID != operatorID {
			isEscalatedOperator := incident.EscalationLevel > 0 && opLevelVal >= incident.EscalationLevel
			if !isEscalatedOperator {
				sendTelegramMessage(chatID, fmt.Sprintf("❌ <b>ERROR:</b> Kepemilikan Terkunci. Incident ini dimiliki oleh operator lain (%s). Hanya Owner atau Operator Eskalasi Level L%d ke atas yang dapat membalas/menyelesaikan.", incident.OwnerID, incident.EscalationLevel))
				return
			}
		}
	}

	switch cmd {
	case "/status":
		var details struct {
			IncidentID  int       `gorm:"column:incident_id"`
			DeviceID    string    `gorm:"column:pc_name"`
			Title       string    `gorm:"column:title"`
			Severity    string    `gorm:"column:severity"`
			Status      string    `gorm:"column:status"`
			Owner       string    `gorm:"column:owner"`
			SlaDeadline time.Time `gorm:"column:sla_deadline"`
			EscLevel    int       `gorm:"column:escalation_level"`
		}
		if err := DB.Table("fleet_incidents").
			Select("incident_id, pc_name, title, severity, status, owner_id as owner, sla_deadline, escalation_level").
			Where("incident_id = ?", incidentID).
			Scan(&details).Error; err != nil {
			sendTelegramMessage(chatID, "❌ Gagal mengambil status incident.")
			return
		}

		var blast struct {
			BlastScore float64 `gorm:"column:blast_score"`
		}
		DB.Table("blast_radius_registry").Select("blast_score").Where("root_device = ?", details.DeviceID).Scan(&blast)

		slaLeft := time.Until(details.SlaDeadline).Round(time.Second)
		slaStr := slaLeft.String()
		if slaLeft < 0 {
			slaStr = fmt.Sprintf("BREACHED (%s ago)", (-slaLeft).String())
		}

		statusMsg := fmt.Sprintf("📊 <b>INCIDENT STATUS REPORT: INC-%d</b>\n\n"+
			"<b>Title:</b> %s\n"+
			"<b>Device/Host:</b> %s\n"+
			"<b>Severity:</b> %s\n"+
			"<b>Status:</b> %s\n"+
			"<b>Owner:</b> %s\n"+
			"<b>SLA Time Remaining:</b> %s\n"+
			"<b>Escalation Level:</b> L%d\n"+
			"<b>Blast Radius Score:</b> %.2f",
			details.IncidentID, details.Title, details.DeviceID, details.Severity,
			details.Status, details.Owner, slaStr, details.EscLevel, blast.BlastScore)

		sendTelegramMessage(chatID, statusMsg)
		_ = writeAuditLog(DB, "TELEGRAM_STATUS_REQUEST", operatorID, fmt.Sprintf("incident:%d", incidentID), nil)

	case "/reply":
		if len(parts) < 3 {
			sendTelegramMessage(chatID, "❌ <b>ERROR:</b> Format salah. Gunakan: <code>/reply &lt;incident_id&gt; &lt;pesan&gt;</code>")
			return
		}
		msgContent := strings.Join(parts[2:], " ")

		// Auto-assign owner if unassigned
		if incident.OwnerID == "" {
			DB.Table("fleet_incidents").
				Where("incident_id = ?", incidentID).
				Updates(map[string]interface{}{
					"owner_id":    operatorID,
					"assigned_at": time.Now(),
					"status":      "ASSIGNED",
				})

			DB.Table("incident_assignments").Create(&map[string]interface{}{
				"incident_id": incidentID,
				"operator_id": operatorID,
				"assigned_at": time.Now(),
				"is_current":  true,
			})
			sendTelegramMessage(chatID, fmt.Sprintf("📝 Incident #%d otomatis ditugaskan ke Anda (%s).", incidentID, operatorID))
		}

		newMsg := map[string]interface{}{
			"incident_id":   incidentID,
			"client_id":     incident.DeviceID,
			"sender":        "OPERATOR",
			"message":       msgContent,
			"thread_type":   "SUPPORT",
			"is_system_msg": false,
			"created_at":    time.Now(),
		}
		if err := DB.Table("chat_messages").Create(&newMsg).Error; err != nil {
			sendTelegramMessage(chatID, "❌ Gagal menyimpan pesan.")
			return
		}

		var lastMsg struct {
			ID int64
		}
		DB.Table("chat_messages").Select("id").Where("incident_id = ? AND message = ?", incidentID, msgContent).Order("id DESC").Limit(1).Scan(&lastMsg)

		liveMsg := LiveThreadMessage{
			MessageID:   uuid.New().String(),
			ID:          lastMsg.ID,
			IncidentID:  incidentID,
			ClientID:    incident.DeviceID,
			SenderType:  "OPERATOR",
			Message:     msgContent,
			Timestamp:   time.Now().Format(time.RFC3339),
			IsSystemMsg: false,
			ThreadType:  "SUPPORT",
			Metadata: map[string]interface{}{
				"source_channel": "telegram",
				"operator_id":    operatorID,
			},
		}
		liveBytes, _ := json.Marshal(liveMsg)
		if natsConn != nil {
			siteID := getIncidentSiteID(DB, int64(incidentID))
			_ = natsConn.Publish(fmt.Sprintf("chat.site.%s.thread.%d", siteID, incidentID), liveBytes)
		}

		sendTelegramMessage(chatID, fmt.Sprintf("✅ Pesan berhasil dikirim ke thread Incident #%d.", incidentID))
		_ = writeAuditLog(DB, "TELEGRAM_REPLY_SENT", operatorID, fmt.Sprintf("incident:%d", incidentID), map[string]interface{}{
			"message_id": lastMsg.ID,
			"channel":    "telegram",
		})

	case "/resolve":
		if opLevelVal < 3 {
			sendTelegramMessage(chatID, "❌ <b>FORBIDDEN:</b> Hanya Operator Level L3 atau ADMIN yang diperbolehkan untuk menyelesaikan (resolve) incident.")
			return
		}
		if len(parts) < 3 {
			sendTelegramMessage(chatID, "❌ <b>ERROR:</b> Format salah. Gunakan: <code>/resolve &lt;incident_id&gt; &lt;summary&gt;</code>")
			return
		}

		// Governance Rule #6: --force bypass disabled; resolution must pass post-remediation telemetry verification
		closeReq, hadForceFlag := buildTelegramResolveRequest(incidentID, operatorID, parts[2:])
		if hadForceFlag {
			sendTelegramMessage(chatID, "🛡️ <b>RULE #6 GUARD:</b> Opsi <code>--force</code> dinonaktifkan. Sistem memproses permintaan sebagai <code>execution_evidence</code> menuju verifikasi telemetri ganda.")
		}

		closeBytes, _ := json.Marshal(closeReq)
		if natsConn != nil {
			siteID := getIncidentSiteID(DB, int64(incidentID))
			_ = natsConn.Publish(fmt.Sprintf("incident.site.%s.close.request", siteID), closeBytes)
		}

		sendTelegramMessage(chatID, fmt.Sprintf("⏳ Permintaan resolusi untuk Incident #%d dikirim (status PENDING_VERIFICATION sesuai Rule #6).", incidentID))
		_ = writeAuditLog(DB, "TELEGRAM_RESOLVE_REQUEST", operatorID, fmt.Sprintf("incident:%d", incidentID), closeReq)

	case "/escalate":
		if opLevelVal < 2 {
			sendTelegramMessage(chatID, "❌ <b>FORBIDDEN:</b> Operator Level L1 tidak memiliki izin untuk mengeskalasi incident. (Minimal L2)")
			return
		}
		if len(parts) < 3 {
			sendTelegramMessage(chatID, "❌ <b>ERROR:</b> Format salah. Gunakan: <code>/escalate &lt;incident_id&gt; &lt;note&gt;</code>")
			return
		}
		note := strings.Join(parts[2:], " ")

		var details struct {
			EscLevel int `gorm:"column:escalation_level"`
		}
		DB.Table("fleet_incidents").Select("escalation_level").Where("incident_id = ?", incidentID).Scan(&details)

		nextLevel := details.EscLevel + 1
		if nextLevel > 3 {
			nextLevel = 3
		}

		escalateReq := map[string]interface{}{
			"incident_id":   incidentID,
			"current_level": details.EscLevel,
			"next_level":    nextLevel,
			"operator_note": note,
		}
		escBytes, _ := json.Marshal(escalateReq)
		if natsConn != nil {
			siteID := getIncidentSiteID(DB, int64(incidentID))
			_ = natsConn.Publish(fmt.Sprintf("incident.site.%s.escalate.request", siteID), escBytes)
		}

		sendTelegramMessage(chatID, fmt.Sprintf("⏳ Permintaan eskalasi ke L%d untuk Incident #%d telah dikirim.", nextLevel, incidentID))
		_ = writeAuditLog(DB, "TELEGRAM_ESCALATION_REQUEST", operatorID, fmt.Sprintf("incident:%d", incidentID), escalateReq)

	case "/assign":
		if opLevelVal < 2 {
			sendTelegramMessage(chatID, "❌ <b>FORBIDDEN:</b> Operator Level L1 tidak memiliki izin untuk menugaskan (assign) incident. (Minimal L2)")
			return
		}
		if len(parts) < 3 {
			sendTelegramMessage(chatID, "❌ <b>ERROR:</b> Format salah. Gunakan: <code>/assign &lt;incident_id&gt; &lt;operator_id&gt;</code>")
			return
		}
		targetOpID := parts[2]

		var targetOp struct {
			OperatorID string `gorm:"column:operator_id"`
		}
		if err := DB.Table("operator_profiles").Select("operator_id").Where("operator_id = ?", targetOpID).First(&targetOp).Error; err != nil {
			sendTelegramMessage(chatID, fmt.Sprintf("❌ <b>ERROR:</b> Operator '%s' tidak ditemukan.", targetOpID))
			return
		}

		DB.Table("incident_assignments").
			Where("incident_id = ? AND is_current = true", incidentID).
			Updates(map[string]interface{}{
				"released_at":    time.Now(),
				"release_reason": fmt.Sprintf("Reassigned by %s via Telegram", operatorID),
				"is_current":     false,
			})

		DB.Table("fleet_incidents").
			Where("incident_id = ?", incidentID).
			Updates(map[string]interface{}{
				"owner_id":    targetOpID,
				"assigned_at": time.Now(),
				"status":      "ASSIGNED",
			})

		DB.Table("incident_assignments").Create(&map[string]interface{}{
			"incident_id": incidentID,
			"operator_id": targetOpID,
			"assigned_at": time.Now(),
			"is_current":  true,
		})

		if natsConn != nil {
			assignEvent := map[string]interface{}{
				"incident_id": incidentID,
				"operator_id": targetOpID,
				"assigned_by": operatorID,
				"timestamp":   time.Now().Format(time.RFC3339),
			}
			b, _ := json.Marshal(assignEvent)
			siteID := getIncidentSiteID(DB, int64(incidentID))
			_ = natsConn.Publish(fmt.Sprintf("operator.assignment.site.%s.created", siteID), b)
		}

		sendTelegramMessage(chatID, fmt.Sprintf("✅ Incident #%d berhasil ditugaskan ke operator '%s'.", incidentID, targetOpID))
		_ = writeAuditLog(DB, "TELEGRAM_ASSIGNMENT_EXECUTED", operatorID, fmt.Sprintf("incident:%d", incidentID), map[string]interface{}{
			"assigned_operator": targetOpID,
		})
	}
}
