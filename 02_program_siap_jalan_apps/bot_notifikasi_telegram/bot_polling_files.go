package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func buildTelegramResolveRequest(incidentID int, operatorID string, rawArgs []string) (map[string]interface{}, bool) {
	hadForce := false
	summaryParts := make([]string, 0, len(rawArgs))
	for _, p := range rawArgs {
		if strings.EqualFold(strings.TrimSpace(p), "--force") {
			hadForce = true
			continue
		}
		summaryParts = append(summaryParts, p)
	}
	summary := strings.TrimSpace(strings.Join(summaryParts, " "))
	if summary == "" {
		summary = "Resolved via Telegram L3 operator ACK"
	}
	return map[string]interface{}{
		"incident_id":        incidentID,
		"actor":              operatorID,
		"resolution_summary": summary,
		"resolution_proof":   "Operator execution ACK via Telegram (awaiting post_remediation_evidence)",
		"requested_state":    "PENDING_VERIFICATION",
	}, hadForce
}

func downloadAndUploadTelegramFile(fileID string, originalFileName string) (string, error) {
	if strings.TrimSpace(fileID) == "" {
		return "", fmt.Errorf("empty telegram file_id")
	}
	httpClient := newNoRedirectHTTPClient(20 * time.Second)
	getFileURL := fmt.Sprintf("%s/getFile?file_id=%s", TelegramApiUrl, url.QueryEscape(fileID))
	resp, err := httpClient.Get(getFileURL)
	if err != nil {
		return "", fmt.Errorf("telegram getFile request failed: %s", scrubTelegramToken(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("telegram getFile rejected with HTTP status %d", resp.StatusCode)
	}

	var getFileResp struct {
		Ok     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&getFileResp); err != nil || !getFileResp.Ok {
		return "", fmt.Errorf("failed to parse getFile response")
	}

	filePath := strings.TrimSpace(getFileResp.Result.FilePath)
	if filePath == "" || strings.Contains(filePath, "..") || strings.HasPrefix(filePath, "/") || strings.Contains(filePath, "\\") {
		return "", fmt.Errorf("invalid telegram file path")
	}

	var downloadURL string
	if strings.TrimSpace(TelegramFileBaseUrl) != "" {
		downloadURL = fmt.Sprintf("%s/%s", strings.TrimRight(TelegramFileBaseUrl, "/"), filePath)
	} else {
		downloadURL = fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", TelegramBotToken, filePath)
	}
	fileResp, err := httpClient.Get(downloadURL)
	if err != nil {
		return "", fmt.Errorf("telegram file download failed: %s", scrubTelegramToken(err))
	}
	defer fileResp.Body.Close()
	if fileResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("telegram file download rejected with HTTP status %d", fileResp.StatusCode)
	}

	const maxTelegramUploadBytes = 10 << 20 // 10 MiB cap
	bodyBuf := &bytes.Buffer{}
	bodyWriter := multipart.NewWriter(bodyBuf)

	safeName := sanitizeTelegramUploadFilename(originalFileName)
	filePart, err := bodyWriter.CreateFormFile("file", safeName)
	if err != nil {
		return "", err
	}
	written, err := io.Copy(filePart, io.LimitReader(fileResp.Body, maxTelegramUploadBytes+1))
	if err != nil {
		return "", err
	}
	if written > maxTelegramUploadBytes {
		return "", fmt.Errorf("telegram attachment exceeds 10 MiB limit")
	}
	bodyWriter.Close()

	uploadURL := "http://localhost:18800/api/chat/upload"
	if getEnv("DB_HOST", "") == "postgres" {
		uploadURL = "http://osi-ingestion-server:18800/api/chat/upload"
	}

	sm, smErr := security.GetSecurityManager()
	if smErr != nil || sm == nil || len(sm.GetKey()) == 0 {
		return "", fmt.Errorf("failed to acquire ingestion upload security key: %v", smErr)
	}

	req, err := http.NewRequest("POST", uploadURL, bodyBuf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", bodyWriter.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+string(sm.GetKey()))

	client := newNoRedirectHTTPClient(30 * time.Second)
	uploadResp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("chat attachment upload failed: %s", scrubTelegramToken(err))
	}
	defer uploadResp.Body.Close()

	if uploadResp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(uploadResp.Body)
		return "", fmt.Errorf("failed to upload file, status: %d, body: %s", uploadResp.StatusCode, string(bodyBytes))
	}

	var uploadResult struct {
		Status         string `json:"status"`
		AttachmentPath string `json:"attachment_path"`
	}
	if err := json.NewDecoder(uploadResp.Body).Decode(&uploadResult); err != nil {
		return "", err
	}

	return uploadResult.AttachmentPath, nil
}

func startPolling() {
	fmt.Println("[BOT] Telegram Bot Listener ACTIVE (Waiting for commands)...")
	lastUpdateID := int64(0)

	// Use a 30-second client timeout
	client := &http.Client{Timeout: 30 * time.Second}

	for {
		// Use a 15-second polling timeout to leave a comfortable 15-second margin before the client timeout
		url := fmt.Sprintf("%s/getUpdates?offset=%d&timeout=15", TelegramApiUrl, lastUpdateID+1)
		resp, err := client.Get(url)
		if err != nil {
			errMsg := err.Error()
			isTimeout := strings.Contains(errMsg, "timeout") || strings.Contains(errMsg, "deadline") || strings.Contains(errMsg, "Client.Timeout")

			if isTimeout {
				// Quietly ignore expected connection idle/timeout events without spamming stdout with errors
				time.Sleep(1 * time.Second)
			} else {
				fmt.Printf("Error polling: %v\n", err)
				time.Sleep(5 * time.Second)
			}
			continue
		}

		bodyBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}

		var updateResp map[string]interface{}
		if err := json.Unmarshal(bodyBytes, &updateResp); err != nil {
			time.Sleep(5 * time.Second)
			continue
		}

		results, ok := updateResp["result"].([]interface{})
		if !ok {
			time.Sleep(5 * time.Second)
			continue
		}

		for _, item := range results {
			update, ok := item.(map[string]interface{})
			if !ok {
				continue
			}

			if upID, ok := update["update_id"].(float64); ok {
				lastUpdateID = int64(upID)
			}

			if callback, ok := update["callback_query"].(map[string]interface{}); ok {
				handleCallbackQuery(callback)
			}
			if msg, ok := update["message"].(map[string]interface{}); ok {
				handleMessageUpdate(msg)
			}
		}
	}
}
