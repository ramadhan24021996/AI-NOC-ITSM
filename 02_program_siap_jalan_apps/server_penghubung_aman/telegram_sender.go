package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"time"
)

func sendTelegramTextMessage(text string, replyMarkup string) (int64, error) {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", TelegramBotToken)
	payload := map[string]interface{}{
		"chat_id":    TelegramChatID,
		"text":       text,
		"parse_mode": "HTML",
	}

	if replyMarkup != "" {
		var markup map[string]interface{}
		if err := json.Unmarshal([]byte(replyMarkup), &markup); err == nil {
			payload["reply_markup"] = markup
		}
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBytes))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("telegram api error: status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}

	var tgResp struct {
		Ok     bool `json:"ok"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bodyBytes, &tgResp); err != nil {
		return 0, err
	}
	return tgResp.Result.MessageID, nil
}

func sendTelegramPhotoMessage(photoBytes []byte, caption string, replyMarkup string) (int64, error) {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendPhoto", TelegramBotToken)

	bodyBuf := &bytes.Buffer{}
	bodyWriter := multipart.NewWriter(bodyBuf)

	// chat_id field
	err := bodyWriter.WriteField("chat_id", TelegramChatID)
	if err != nil {
		return 0, err
	}

	// caption field
	err = bodyWriter.WriteField("caption", caption)
	if err != nil {
		return 0, err
	}

	// parse_mode field
	err = bodyWriter.WriteField("parse_mode", "HTML")
	if err != nil {
		return 0, err
	}

	// reply_markup field
	if replyMarkup != "" {
		err = bodyWriter.WriteField("reply_markup", replyMarkup)
		if err != nil {
			return 0, err
		}
	}

	// photo file field
	fileWriter, err := bodyWriter.CreateFormFile("photo", "screenshot.png")
	if err != nil {
		return 0, err
	}

	_, err = fileWriter.Write(photoBytes)
	if err != nil {
		return 0, err
	}

	bodyWriter.Close()

	req, err := http.NewRequest("POST", url, bodyBuf)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", bodyWriter.FormDataContentType())

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("telegram api error: status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}

	var tgResp struct {
		Ok     bool `json:"ok"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bodyBytes, &tgResp); err != nil {
		return 0, err
	}
	return tgResp.Result.MessageID, nil
}
