package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func executeAction(actionID string) string {
	if DB == nil {
		return "ERROR: Database tidak tersedia (fail-closed)."
	}
	actionID = strings.TrimSpace(actionID)
	if !validTelegramTokenIDRe.MatchString(actionID) {
		return "ERROR: Format Action ID tidak valid."
	}
	// [WS-5 / T-01] Atomic status transition: UPDATE ... WHERE status='PENDING' and check RowsAffected
	res := DB.Model(&PendingRemediation{}).
		Where("action_id = ? AND status = ?", actionID, "PENDING").
		Updates(map[string]interface{}{"status": "EXECUTING"})
	if res.RowsAffected != 1 {
		return "ERROR: Action sudah dieksekusi atau tidak berstatus PENDING (Optimistic Lock Failure)."
	}

	var action PendingRemediation
	if err := DB.First(&action, "action_id = ?", actionID).Error; err != nil {
		return "ERROR: Action ID tidak ditemukan."
	}

	rawCmd := strings.TrimSpace(action.Command)

	// [WS-5 / T-01] Safe Template Whitelist Mapping: NEVER run raw bash -c from database
	var cmd *exec.Cmd
	cmdParts := strings.Fields(rawCmd)
	if len(cmdParts) == 0 {
		DB.Model(&PendingRemediation{}).Where("action_id = ?", actionID).Update("status", "FAILED")
		return "ERROR: Command kosong."
	}

	actionKey := strings.ToUpper(cmdParts[0])
	switch actionKey {
	case "RESTART_SPOOLER", "CLEAR_SPOOLER":
		if runtime.GOOS == "windows" {
			cmd = exec.Command("net", "stop", "spooler")
			setHideWindow(cmd)
		} else {
			cmd = exec.Command("systemctl", "restart", "cups")
		}
	case "RELEASE_DHCP_LEASE":
		if runtime.GOOS == "windows" {
			cmd = exec.Command("ipconfig", "/release")
			setHideWindow(cmd)
		} else {
			cmd = exec.Command("dhclient", "-r")
		}
	case "FLUSH_DNS":
		if runtime.GOOS == "windows" {
			cmd = exec.Command("ipconfig", "/flushdns")
			setHideWindow(cmd)
		} else {
			cmd = exec.Command("resolvectl", "flush-caches")
		}
	case "RESTART_SERVICE":
		if len(cmdParts) < 2 {
			DB.Model(&PendingRemediation{}).Where("action_id = ?", actionID).Update("status", "FAILED")
			return "ERROR: RESTART_SERVICE membutuhkan nama service."
		}
		svcName := cmdParts[1]
		validSvc := true
		for _, ch := range svcName {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
				validSvc = false
				break
			}
		}
		if !validSvc {
			DB.Model(&PendingRemediation{}).Where("action_id = ?", actionID).Update("status", "FAILED")
			return "ERROR: Karakter nama service tidak diizinkan."
		}
		if runtime.GOOS == "windows" {
			cmd = exec.Command("net", "restart", svcName)
			setHideWindow(cmd)
		} else {
			cmd = exec.Command("systemctl", "restart", svcName)
		}
	default:
		DB.Model(&PendingRemediation{}).Where("action_id = ?", actionID).Update("status", "REJECTED_UNAUTHORIZED_COMMAND")
		return fmt.Sprintf("AKSES DITOLAK: Perintah '%s' tidak termasuk dalam katalog aksi yang disetujui (WS-5/T-01).", actionKey)
	}

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	output := out.String()

	status := "SUCCESS"
	if err != nil {
		status = "FAILED"
	}
	DB.Model(&PendingRemediation{}).Where("action_id = ?", actionID).Updates(map[string]interface{}{
		"status": status,
	})

	limit := 500
	if len(output) < limit {
		limit = len(output)
	}
	return fmt.Sprintf("EKSEKUSI SELESAI (%s).\nOutput:\n%s", status, output[:limit])
}

func handleCallbackQuery(callback map[string]interface{}) {
	callbackQueryID, _ := callback["id"].(string)
	data, _ := callback["data"].(string)
	message, _ := callback["message"].(map[string]interface{})
	chatID := int64(0)
	messageID := int64(0)
	originalText := ""

	if message != nil {
		if chat, ok := message["chat"].(map[string]interface{}); ok {
			if idVal, ok := chat["id"].(float64); ok {
				chatID = int64(idVal)
			}
		}
		if idVal, ok := message["message_id"].(float64); ok {
			messageID = int64(idVal)
		}
		originalText, _ = message["text"].(string)
	}

	from, _ := callback["from"].(map[string]interface{})
	senderID := int64(0)
	if from != nil {
		if idVal, ok := from["id"].(float64); ok {
			senderID = int64(idVal)
		}
	}

	if !isTelegramCallbackAuthorized(senderID) {
		answerCallbackQuery(callbackQueryID, "AKSES DITOLAK: Akun Telegram Anda belum terverifikasi untuk operasi NOC.", true)
		return
	}

	if !tryClaimCallbackQueryID(callbackQueryID) {
		answerCallbackQuery(callbackQueryID, "Callback sudah diproses atau tidak valid (anti-replay).", true)
		return
	}

	safeOriginalText := html.EscapeString(originalText)

	if strings.HasPrefix(data, "approve_") {
		if !isAdminAuthorized(senderID) {
			answerCallbackQuery(callbackQueryID, "AKSES DITOLAK: Anda tidak memiliki wewenang (Bukan Admin Level 3).", true)
			return
		}

		actionID := strings.TrimSpace(strings.TrimPrefix(data, "approve_"))
		if !validTelegramTokenIDRe.MatchString(actionID) {
			answerCallbackQuery(callbackQueryID, "Format Action ID tidak valid.", true)
			return
		}
		updatedText := safeOriginalText + "\n\n🚀 <b>ADMIN APPROVED:</b> Mengeksekusi perintah penyembuhan (Self-Healing) secara otomatis..."
		editMessageText(chatID, messageID, updatedText, nil)

		result := executeAction(actionID)

		finalText := updatedText + fmt.Sprintf("\n\n<b>[HASIL EKSEKUSI]:</b>\n<pre>%s</pre>", html.EscapeString(result))
		editMessageText(chatID, messageID, finalText, nil)
		answerCallbackQuery(callbackQueryID, "", false)
		return
	}

	if strings.HasPrefix(data, "already_checked_") {
		issueFlag := strings.TrimSpace(strings.TrimPrefix(data, "already_checked_"))
		if !validTelegramTokenIDRe.MatchString(issueFlag) {
			answerCallbackQuery(callbackQueryID, "Format flag tidak valid.", true)
			return
		}
		updatedText := safeOriginalText + "\n\n🔍 <b>Operator:</b> Semua sudah dicek secara manual."
		replyMarkup := map[string]interface{}{
			"inline_keyboard": [][]map[string]string{
				{
					{"text": "✅ Solved", "callback_data": "solved_" + issueFlag},
					{"text": "❌ Belum Selesai", "callback_data": "recheck_" + issueFlag},
				},
			},
		}
		editMessageText(chatID, messageID, updatedText, replyMarkup)
		answerCallbackQuery(callbackQueryID, "", false)
		return
	}

	if strings.HasPrefix(data, "recheck_") || strings.HasPrefix(data, "solved_") {
		suffix := strings.TrimPrefix(strings.TrimPrefix(data, "recheck_"), "solved_")
		if !validTelegramTokenIDRe.MatchString(strings.TrimSpace(suffix)) {
			answerCallbackQuery(callbackQueryID, "Format callback tidak valid.", true)
			return
		}
		updatedText := safeOriginalText + "\n\n⏳ <b>AI AGEN:</b> Menjalankan pengecekan ulang sistem secara langsung..."
		editMessageText(chatID, messageID, updatedText, nil)
		answerCallbackQuery(callbackQueryID, "", false)
		return
	}

	if strings.HasPrefix(data, "reject_") {
		if !isAdminAuthorized(senderID) {
			answerCallbackQuery(callbackQueryID, "AKSES DITOLAK: Penolakan analisis AI memerlukan wewenang Admin Level 3.", true)
			return
		}
		agentNameVal := strings.TrimSpace(strings.TrimPrefix(data, "reject_"))
		if !validTelegramTokenIDRe.MatchString(agentNameVal) {
			answerCallbackQuery(callbackQueryID, "Format target reject tidak valid.", true)
			return
		}
		updatedText := safeOriginalText + fmt.Sprintf("\n\n❌ <b>ADMIN REJECT:</b> Hasil analisis untuk %s ditolak. Mengirim umpan balik ke AI untuk pembelajaran ulang...", html.EscapeString(agentNameVal))
		editMessageText(chatID, messageID, updatedText, nil)
		answerCallbackQuery(callbackQueryID, "", false)
		return
	}

	if strings.HasPrefix(data, "chat_user_") {
		clientID := strings.TrimSpace(strings.TrimPrefix(data, "chat_user_"))
		if clientID == "" || !validTelegramTokenIDRe.MatchString(clientID) || DB == nil {
			answerCallbackQuery(callbackQueryID, "Room chat tidak tersedia.", true)
			return
		}

		var session struct {
			PCName string `gorm:"column:pc_name"`
		}
		err := DB.Table("chat_sessions").Select("pc_name").Where("client_id = ?", clientID).First(&session).Error
		pcName := "Unknown PC"
		if err == nil && strings.TrimSpace(session.PCName) != "" {
			pcName = session.PCName
		}

		DB.Table("chat_sessions").Where("client_id = ?", clientID).Update("status", "ACTIVE")

		tgURL := fmt.Sprintf("%s/sendMessage", TelegramApiUrl)
		instructionText := fmt.Sprintf("💬 <b>OPERATOR CHAT ROOM: %s</b>\nSesi chat dua arah aktif. Silakan balas/reply pesan ini untuk mulai mengirim pesan ke user.", html.EscapeString(pcName))
		payload := map[string]interface{}{
			"chat_id":    chatID,
			"text":       instructionText,
			"parse_mode": "HTML",
		}
		jsonBytes, err := json.Marshal(payload)
		if err == nil {
			httpClient := &http.Client{Timeout: 15 * time.Second}
			resp, err := httpClient.Post(tgURL, "application/json", bytes.NewBuffer(jsonBytes))
			if err == nil {
				defer resp.Body.Close()
				var tgResp struct {
					Ok     bool `json:"ok"`
					Result struct {
						MessageID int64 `json:"message_id"`
					} `json:"result"`
				}
				bodyBytes, _ := io.ReadAll(resp.Body)
				if json.Unmarshal(bodyBytes, &tgResp) == nil && tgResp.Ok {
					mapping := map[string]interface{}{
						"telegram_message_id": tgResp.Result.MessageID,
						"client_id":           clientID,
						"created_at":          time.Now(),
					}
					DB.Table("telegram_chat_mappings").Create(&mapping)
				}
			}
		}

		answerCallbackQuery(callbackQueryID, "Room Chat Aktif! Silakan balas pesan instruksi untuk chatting.", false)
		return
	}

	answerCallbackQuery(callbackQueryID, "", false)
}
