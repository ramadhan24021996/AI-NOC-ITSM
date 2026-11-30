package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTelegramCallbackAuthFailClosed(t *testing.T) {
	origAdmins := AuthorizedAdmins
	origDB := DB
	defer func() {
		AuthorizedAdmins = origAdmins
		DB = origDB
	}()

	AuthorizedAdmins = []int64{7794987703}
	DB = nil

	for _, deniedID := range []int64{0, 123456789, 987654321, 555555} {
		if isTelegramCallbackAuthorized(deniedID) {
			t.Fatalf("SECURITY REGRESSION: unlisted/dummy senderID=%d allowed in Telegram callback", deniedID)
		}
		if isAdminAuthorized(deniedID) {
			t.Fatalf("SECURITY REGRESSION: unlisted/dummy senderID=%d accepted as admin", deniedID)
		}
	}
	if !isTelegramCallbackAuthorized(7794987703) || !isAdminAuthorized(7794987703) {
		t.Fatalf("expected listed AUTHORIZED_ADMINS ID to be authorized")
	}
}

func TestHandleCallbackQuery_RejectsUnauthorizedApproveRejectChatUser(t *testing.T) {
	origAdmins := AuthorizedAdmins
	origDB := DB
	origURL := TelegramApiUrl
	defer func() {
		AuthorizedAdmins = origAdmins
		DB = origDB
		TelegramApiUrl = origURL
	}()

	var answerCalls atomic.Int32
	var editCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/answerCallbackQuery") {
			answerCalls.Add(1)
		}
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			editCalls.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()

	TelegramApiUrl = ts.URL
	AuthorizedAdmins = []int64{7794987703}
	DB = nil

	for _, cbData := range []string{"approve_ACT-1", "reject_PC-01", "chat_user_PC-01"} {
		handleCallbackQuery(map[string]interface{}{
			"id":   "cb-unauth-1",
			"data": cbData,
			"from": map[string]interface{}{"id": float64(123456789)},
			"message": map[string]interface{}{
				"chat":       map[string]interface{}{"id": float64(123456789)},
				"message_id": float64(42),
				"text":       "Alert",
			},
		})
	}

	if answerCalls.Load() != 3 {
		t.Fatalf("expected 3 denial answerCallbackQuery calls, got %d", answerCalls.Load())
	}
	if editCalls.Load() != 0 {
		t.Fatalf("SECURITY REGRESSION: unauthorized callbacks triggered %d editMessageText/execution paths", editCalls.Load())
	}
}

func TestDownloadAndUploadTelegramFile_RejectsTraversalAndEmpty(t *testing.T) {
	origURL := TelegramApiUrl
	defer func() { TelegramApiUrl = origURL }()

	if _, err := downloadAndUploadTelegramFile("", "a.png"); err == nil {
		t.Fatalf("expected empty file_id to fail")
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":     true,
			"result": map[string]interface{}{"file_path": "../../etc/passwd"},
		})
	}))
	defer ts.Close()
	TelegramApiUrl = ts.URL

	if _, err := downloadAndUploadTelegramFile("file123", "evil.txt"); err == nil {
		t.Fatalf("SECURITY REGRESSION: traversal file_path accepted by downloadAndUploadTelegramFile")
	}
}
