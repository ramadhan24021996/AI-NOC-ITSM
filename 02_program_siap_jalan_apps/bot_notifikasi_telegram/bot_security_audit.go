package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"io"
	"net/http"
	"strings"
)

func validateTelegramOperator(telegramUserID int64, incidentID int) (string, string, bool) {
	var opID string
	err := DB.Table("telegram_chat_mappings").
		Select("operator_id").
		Where("telegram_user_id = ? AND verified = true", telegramUserID).
		Row().Scan(&opID)

	if err != nil || opID == "" {
		for _, adminID := range AuthorizedAdmins {
			if adminID == telegramUserID {
				return "admin", "ADMIN", true
			}
		}
		return "", "", false
	}

	var siteAccessStr string
	var role string
	err = DB.Table("operator_profiles").
		Select("role, array_to_string(site_access, ',') as site_access").
		Where("operator_id = ?", opID).
		Row().Scan(&role, &siteAccessStr)
	if err != nil {
		return "", "", false
	}

	siteAccess := []string{}
	if siteAccessStr != "" {
		siteAccess = strings.Split(siteAccessStr, ",")
	}

	if incidentID > 0 && len(siteAccess) > 0 {
		var incident struct {
			SiteID string `gorm:"column:site_id"`
		}
		if err := DB.Table("fleet_incidents").Select("site_id").Where("incident_id = ?", incidentID).First(&incident).Error; err == nil {
			if incident.SiteID != "" {
				allowed := false
				for _, sa := range siteAccess {
					if sa == incident.SiteID {
						allowed = true
						break
					}
				}
				if !allowed {
					return "", "", false
				}
			}
		}
	}
	if role == "" {
		role = "L1"
	}
	return opID, role, true
}

func writeAuditLog(db *gorm.DB, actionType, actor, target string, payload interface{}) error {
	payloadBytes, _ := json.Marshal(payload)
	payloadStr := string(payloadBytes)

	var lastRow struct {
		HashSignature string `gorm:"column:hash_signature"`
	}
	prevHash := "0"
	if err := db.Raw("SELECT hash_signature FROM immutable_audit_log ORDER BY log_id DESC LIMIT 1").Scan(&lastRow).Error; err == nil && lastRow.HashSignature != "" {
		prevHash = lastRow.HashSignature
	}

	dataToHash := fmt.Sprintf("%s|%s|%s|%s|%s", prevHash, actionType, actor, target, payloadStr)
	hash := sha256.Sum256([]byte(dataToHash))
	hashSig := fmt.Sprintf("%x", hash)

	return db.Exec(`
		INSERT INTO immutable_audit_log (action_type, actor, target, payload, prev_hash, hash_signature, timestamp)
		VALUES (?, ?, ?, ?, ?, ?, NOW())
	`, actionType, actor, target, payloadStr, prevHash, hashSig).Error
}

func isAdminAuthorized(senderID int64) bool {
	if senderID == 0 {
		return false
	}
	for _, adminID := range AuthorizedAdmins {
		if adminID == senderID {
			return true
		}
	}
	return false
}

// isTelegramCallbackAuthorized requires senderID to be either an explicit AUTHORIZED_ADMINS member
// or a verified operator mapped in telegram_chat_mappings (fail-closed).
func isTelegramCallbackAuthorized(senderID int64) bool {
	if senderID == 0 {
		return false
	}
	if isAdminAuthorized(senderID) {
		return true
	}
	if DB == nil {
		return false
	}
	var opID string
	err := DB.Table("telegram_chat_mappings").
		Select("operator_id").
		Where("telegram_user_id = ? AND verified = true", senderID).
		Row().Scan(&opID)
	return err == nil && strings.TrimSpace(opID) != ""
}

func sendTelegramMessage(chatID int64, text string) int64 {
	url := fmt.Sprintf("%s/sendMessage", TelegramApiUrl)
	payload := map[string]interface{}{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	}
	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return 0
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBytes))
	if err != nil {
		return 0
	}
	defer resp.Body.Close()

	var tgResp struct {
		Ok     bool `json:"ok"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	if json.Unmarshal(bodyBytes, &tgResp) == nil && tgResp.Ok {
		return tgResp.Result.MessageID
	}
	return 0
}

func editMessageText(chatID int64, messageID int64, text string, replyMarkup interface{}) {
	url := fmt.Sprintf("%s/editMessageText", TelegramApiUrl)
	payload := map[string]interface{}{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       text,
		"parse_mode": "HTML",
	}
	if replyMarkup != nil {
		payload["reply_markup"] = replyMarkup
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBytes))
	if err == nil {
		resp.Body.Close()
	}
}

func answerCallbackQuery(callbackQueryID string, text string, showAlert bool) {
	url := fmt.Sprintf("%s/answerCallbackQuery", TelegramApiUrl)
	payload := map[string]interface{}{
		"callback_query_id": callbackQueryID,
	}
	if text != "" {
		payload["text"] = text
		payload["show_alert"] = showAlert
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBytes))
	if err == nil {
		resp.Body.Close()
	}
}
