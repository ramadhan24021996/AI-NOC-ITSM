package main

import (
	"bytes"
	"encoding/json"
	"io"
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
		resetCallbackReplayStoreForTests()
	}()
	resetCallbackReplayStoreForTests()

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

func TestHandleCallbackQuery_HTMLEscapingReplayAndInputValidation(t *testing.T) {
	origAdmins := AuthorizedAdmins
	origDB := DB
	origURL := TelegramApiUrl
	defer func() {
		AuthorizedAdmins = origAdmins
		DB = origDB
		TelegramApiUrl = origURL
		resetCallbackReplayStoreForTests()
	}()
	resetCallbackReplayStoreForTests()

	var lastEditedText string
	var editCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/editMessageText") {
			editCalls.Add(1)
			body, _ := io.ReadAll(r.Body)
			var payload map[string]interface{}
			_ = json.Unmarshal(body, &payload)
			if txt, ok := payload["text"].(string); ok {
				lastEditedText = txt
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer ts.Close()

	TelegramApiUrl = ts.URL
	AuthorizedAdmins = []int64{7794987703}
	DB = nil

	// 1. HTML injection in originalText must be escaped (P03-F03)
	cb := map[string]interface{}{
		"id":   "cb-escape-001",
		"data": "reject_PC-01",
		"from": map[string]interface{}{"id": float64(7794987703)},
		"message": map[string]interface{}{
			"chat":       map[string]interface{}{"id": float64(7794987703)},
			"message_id": float64(101),
			"text":       `<script>alert("xss")</script><a href="https://evil">click</a>`,
		},
	}
	handleCallbackQuery(cb)
	if editCalls.Load() != 1 {
		t.Fatalf("expected 1 editMessageText call, got %d", editCalls.Load())
	}
	if strings.Contains(lastEditedText, "<script>") || strings.Contains(lastEditedText, `<a href="https://evil">`) {
		t.Fatalf("SECURITY REGRESSION (P03-F03): unescaped HTML in editMessageText: %s", lastEditedText)
	}
	if !strings.Contains(lastEditedText, "&lt;script&gt;") {
		t.Fatalf("expected escaped HTML entities in editMessageText, got: %s", lastEditedText)
	}

	// 2. Replaying the exact same callback_query_id must be blocked (P03-F03)
	handleCallbackQuery(cb)
	if editCalls.Load() != 1 {
		t.Fatalf("SECURITY REGRESSION (P03-F03): replayed callback_query_id triggered editMessageText (%d calls)", editCalls.Load())
	}

	// 3. Invalid actionID format in approve_ rejected before editMessageText (P03-F03)
	handleCallbackQuery(map[string]interface{}{
		"id":   "cb-bad-action-002",
		"data": "approve_../../etc/passwd;rm -rf",
		"from": map[string]interface{}{"id": float64(7794987703)},
		"message": map[string]interface{}{
			"chat":       map[string]interface{}{"id": float64(7794987703)},
			"message_id": float64(102),
			"text":       "Alert",
		},
	})
	if editCalls.Load() != 1 {
		t.Fatalf("SECURITY REGRESSION (P03-F03): invalid actionID format triggered editMessageText")
	}

	// 4. executeAction and handleMessageUpdate must fail closed (no panic) when DB == nil (P03-F03)
	if res := executeAction("ACT-001"); !strings.Contains(res, "ERROR") {
		t.Fatalf("expected fail-closed ERROR from executeAction when DB==nil, got: %s", res)
	}
	handleMessageUpdate(map[string]interface{}{
		"chat":             map[string]interface{}{"id": float64(7794987703)},
		"from":             map[string]interface{}{"id": float64(7794987703)},
		"text":             "reply text",
		"reply_to_message": map[string]interface{}{"message_id": float64(55)},
	})
}

func TestDownloadAndUploadTelegramFile_SecurityGuards(t *testing.T) {
	origURL := TelegramApiUrl
	origFileBase := TelegramFileBaseUrl
	origToken := TelegramBotToken
	defer func() {
		TelegramApiUrl = origURL
		TelegramFileBaseUrl = origFileBase
		TelegramBotToken = origToken
	}()

	TelegramBotToken = "SUPER_SECRET_BOT_TOKEN_DO_NOT_LEAK_999"

	if _, err := downloadAndUploadTelegramFile("", "a.png"); err == nil {
		t.Fatalf("expected empty file_id to fail")
	}

	// 1. Path traversal in getFile file_path rejected
	tsTraversal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":     true,
			"result": map[string]interface{}{"file_path": "../../etc/passwd"},
		})
	}))
	defer tsTraversal.Close()
	TelegramApiUrl = tsTraversal.URL
	if _, err := downloadAndUploadTelegramFile("file123", "evil.txt"); err == nil {
		t.Fatalf("SECURITY REGRESSION: traversal file_path accepted by downloadAndUploadTelegramFile")
	}

	// 2. P03-F01: HTTP redirect (SSRF vector) must NOT be followed
	var internalHit atomic.Int32
	internalTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internalHit.Add(1)
		_, _ = w.Write([]byte("internal-metadata-secret"))
	}))
	defer internalTarget.Close()

	tsRedirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/getFile") {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":     true,
				"result": map[string]interface{}{"file_path": "photos/test.jpg"},
			})
			return
		}
		http.Redirect(w, r, internalTarget.URL, http.StatusFound)
	}))
	defer tsRedirect.Close()
	TelegramApiUrl = tsRedirect.URL
	TelegramFileBaseUrl = tsRedirect.URL

	if _, err := downloadAndUploadTelegramFile("file-redir", "photo.jpg"); err == nil {
		t.Fatalf("SECURITY REGRESSION (P03-F01): HTTP redirect was accepted by downloadAndUploadTelegramFile")
	}
	if internalHit.Load() != 0 {
		t.Fatalf("SECURITY REGRESSION (P03-F01): SSRF redirect followed to internal target (%d hits)", internalHit.Load())
	}

	// 3. P03-F01: Oversized download (> 10 MiB) rejected
	tsOversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/getFile") {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":     true,
				"result": map[string]interface{}{"file_path": "docs/huge.bin"},
			})
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("A"), (10<<20)+1024))
	}))
	defer tsOversized.Close()
	TelegramApiUrl = tsOversized.URL
	TelegramFileBaseUrl = tsOversized.URL

	if _, err := downloadAndUploadTelegramFile("file-huge", "huge.bin"); err == nil || !strings.Contains(err.Error(), "10 MiB") {
		t.Fatalf("SECURITY REGRESSION (P03-F01): >10 MiB download not rejected properly: %v", err)
	}

	// 4. P03-F01: Bot token must be scrubbed from returned error strings
	TelegramApiUrl = "http://127.0.0.1:1/bot" + TelegramBotToken
	TelegramFileBaseUrl = ""
	_, netErr := downloadAndUploadTelegramFile("file-err", "x.png")
	if netErr == nil {
		t.Fatalf("expected network error")
	}
	if strings.Contains(netErr.Error(), TelegramBotToken) {
		t.Fatalf("SECURITY REGRESSION (P03-F01): TelegramBotToken leaked in error: %s", netErr.Error())
	}

	// 5. P03-F01: Filename sanitization
	if got := sanitizeTelegramUploadFilename("../../etc/passwd;rm.txt"); strings.Contains(got, "/") || strings.Contains(got, "..") || strings.Contains(got, ";") {
		t.Fatalf("SECURITY REGRESSION (P03-F01): unsafe upload filename not sanitized: %q", got)
	}
}

func TestResolveCommand_Rule6ForceFlagDisabled(t *testing.T) {
	req, hadForce := buildTelegramResolveRequest(4201, "OP-L3-01", []string{"--force", "restarted", "cups"})
	if !hadForce {
		t.Fatalf("expected --force flag to be detected for Rule #6 guard warning")
	}
	if req["requested_state"] != "PENDING_VERIFICATION" {
		t.Fatalf("RULE #6 VIOLATION: /resolve --force produced requested_state=%v, want PENDING_VERIFICATION", req["requested_state"])
	}
	summary, _ := req["resolution_summary"].(string)
	if strings.Contains(summary, "--force") {
		t.Fatalf("expected --force to be stripped from resolution_summary, got: %q", summary)
	}
}
