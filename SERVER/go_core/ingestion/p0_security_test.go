package ingestion

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestP01_RejectsBypassCommandsAndUnauthenticatedSyncKB(t *testing.T) {
	origKey := securityKey
	securityKey = []byte("p0-test-ingestion-key-2026")
	defer func() { securityKey = origKey }()

	for _, cmdType := range []string{"EXECUTE_COMMAND", "EXECUTE_PROBE"} {
		clientConn, serverConn := net.Pipe()
		payload := fmt.Sprintf(`{"type":%q,"agent":"PC-01","status":"OK","timestamp":"%d","metadata":{"target":"10.0.0.5","command":"SHOW_CHAT"}}`, cmdType, time.Now().Unix())
		go func() {
			processVerifyTask(serverConn, payload, "192.0.2.10")
		}()
		raw, err := io.ReadAll(clientConn)
		_ = clientConn.Close()
		if err != nil {
			t.Fatalf("failed reading response for %s: %v", cmdType, err)
		}
		var resp map[string]interface{}
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("invalid json response for %s (%q): %v", cmdType, string(raw), err)
		}
		if resp["status"] != "FORBIDDEN" {
			t.Fatalf("SECURITY REGRESSION: %s returned %v, want FORBIDDEN", cmdType, resp["status"])
		}
	}

	// Unauthenticated SYNC_KB must fail closed with UNAUTHORIZED
	clientConn, serverConn := net.Pipe()
	syncPayload := fmt.Sprintf(`{"type":"SYNC_KB","agent":"PC-01","status":"OK","timestamp":"%d","token":"invalid-token","schema_version":"2.1.0-Go"}`, time.Now().Unix())
	go func() {
		processVerifyTask(serverConn, syncPayload, "192.0.2.11")
	}()
	raw, err := io.ReadAll(clientConn)
	_ = clientConn.Close()
	if err != nil {
		t.Fatalf("failed reading SYNC_KB response: %v", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("invalid json for SYNC_KB: %v", err)
	}
	if resp["status"] != "UNAUTHORIZED" {
		t.Fatalf("SECURITY REGRESSION: unauthenticated SYNC_KB returned %v, want UNAUTHORIZED", resp["status"])
	}
}

func TestP01_AuditorProbeBypassRemoved(t *testing.T) {
	origKey := securityKey
	securityKey = []byte("p0-test-ingestion-key-2026")
	defer func() { securityKey = origKey }()

	itemNoVer := TelemetryItem{Agent: "auditor_probe"}
	if isVersionAllowed(itemNoVer) {
		t.Fatalf("SECURITY REGRESSION: auditor_probe bypassed isVersionAllowed without version/schema")
	}

	clientConn, serverConn := net.Pipe()
	spoofPayload := fmt.Sprintf(`{"type":"telemetry","agent":"auditor_probe","status":"CRITICAL","timestamp":"%d","token":"forged","schema_version":"2.1.0-Go"}`, time.Now().Unix())
	go func() {
		processVerifyTask(serverConn, spoofPayload, "192.0.2.12")
	}()
	raw, err := io.ReadAll(clientConn)
	_ = clientConn.Close()
	if err != nil {
		t.Fatalf("failed reading auditor_probe response: %v", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("invalid json for auditor_probe: %v", err)
	}
	if resp["status"] != "UNAUTHORIZED" {
		t.Fatalf("SECURITY REGRESSION: unsigned auditor_probe packet returned %v, want UNAUTHORIZED", resp["status"])
	}
}

func TestP01_IngestionChatAndUploadsFailClosed(t *testing.T) {
	origKey := securityKey
	securityKey = []byte("p0-test-ingestion-key-2026")
	defer func() { securityKey = origKey }()

	tmpRoot := t.TempDir()
	chatDir := filepath.Join(tmpRoot, "chat")
	if err := os.MkdirAll(chatDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chatDir, "proof.txt"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	uploadHandler := handleProtectedUploads(tmpRoot)

	// Unauthenticated request -> 401
	reqUnauth := httptest.NewRequest(http.MethodGet, "/uploads/chat/proof.txt", nil)
	recUnauth := httptest.NewRecorder()
	uploadHandler(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /uploads/ returned %d, want 401", recUnauth.Code)
	}

	// Authenticated directory listing -> 403
	reqDir := httptest.NewRequest(http.MethodGet, "/uploads/chat/", nil)
	reqDir.Header.Set("Authorization", "Bearer "+string(securityKey))
	recDir := httptest.NewRecorder()
	uploadHandler(recDir, reqDir)
	if recDir.Code != http.StatusForbidden {
		t.Fatalf("directory /uploads/chat/ returned %d, want 403", recDir.Code)
	}

	// Authenticated traversal -> 403
	reqTrav := httptest.NewRequest(http.MethodGet, "/uploads/../../etc/passwd", nil)
	reqTrav.Header.Set("Authorization", "Bearer "+string(securityKey))
	recTrav := httptest.NewRecorder()
	uploadHandler(recTrav, reqTrav)
	if recTrav.Code != http.StatusForbidden {
		t.Fatalf("path traversal /uploads/ returned %d, want 403", recTrav.Code)
	}

	// Authenticated valid file -> 200 + nosniff
	reqValid := httptest.NewRequest(http.MethodGet, "/uploads/chat/proof.txt", nil)
	reqValid.Header.Set("Authorization", "Bearer "+string(securityKey))
	recValid := httptest.NewRecorder()
	uploadHandler(recValid, reqValid)
	if recValid.Code != http.StatusOK || recValid.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("valid /uploads/ returned %d (nosniff=%q), want 200+nosniff", recValid.Code, recValid.Header().Get("X-Content-Type-Options"))
	}

	// Chat WS & REST endpoints fail closed without auth
	reqChatHist := httptest.NewRequest(http.MethodGet, "/api/chat/history?client_id=PC-01", nil)
	recChatHist := httptest.NewRecorder()
	handleChatHistory(recChatHist, reqChatHist)
	if recChatHist.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/chat/history returned %d, want 401", recChatHist.Code)
	}

	reqWSNoAuth := httptest.NewRequest(http.MethodGet, "/api/chat/ws?client_id=PC-01", nil)
	recWSNoAuth := httptest.NewRecorder()
	handleClientWebSocket(recWSNoAuth, reqWSNoAuth)
	if recWSNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/chat/ws returned %d, want 401", recWSNoAuth.Code)
	}

	// Signed WS auth helper accepts valid HMAC over client_id:ts
	ts := fmt.Sprintf("%d", time.Now().Unix())
	mac := hmac.New(sha256.New, securityKey)
	mac.Write([]byte("PC-01:" + ts))
	sig := hex.EncodeToString(mac.Sum(nil))
	reqWSQueryAuth := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/chat/ws?client_id=PC-01&timestamp=%s&token=%s", ts, sig), nil)
	if !verifyIngestionWSAuth(reqWSQueryAuth) {
		t.Fatalf("expected signed WebSocket auth params to verify")
	}

	// Cross-origin WS origin denied unless explicitly allowed
	t.Setenv("AGENT_ALLOWED_ORIGIN", "http://portal.local")
	reqBadOrigin := httptest.NewRequest(http.MethodGet, "/api/chat/ws", nil)
	reqBadOrigin.Host = "ingestion.local:18800"
	reqBadOrigin.Header.Set("Origin", "https://evil.example")
	if chatUpgrader.CheckOrigin(reqBadOrigin) {
		t.Fatalf("SECURITY REGRESSION: chatUpgrader.CheckOrigin accepted untrusted Origin")
	}

	// Attachment path traversal check
	if _, ok := sanitizeChatAttachmentPath("../../.env"); ok {
		t.Fatalf("SECURITY REGRESSION: sanitizeChatAttachmentPath accepted traversal")
	}
	if _, ok := sanitizeChatAttachmentPath("uploads/chat/12345.png"); !ok {
		t.Fatalf("expected valid upload path to pass sanitizeChatAttachmentPath")
	}

	// Relay secret has no hardcoded literal fallback
	t.Setenv("HMAC_SECRET", "")
	t.Setenv("OSI_SECURITY_KEY", "")
	securityKey = nil
	if _, ok := getRelayHMACSecret(); ok {
		t.Fatalf("SECURITY REGRESSION: getRelayHMACSecret returned true when all secrets are unset")
	}
}

func TestP01_TokenSkewNaNAndSchemaAndOversizedAndValidFlow(t *testing.T) {
	origKey := securityKey
	testSecret := "p0-test-ingestion-secret-no-leak-2026"
	securityKey = []byte(testSecret)
	defer func() { securityKey = origKey }()

	sign := func(agent, ts string) string {
		mac := hmac.New(sha256.New, securityKey)
		mac.Write([]byte(agent + ":" + ts))
		return hex.EncodeToString(mac.Sum(nil))
	}

	now := time.Now().Unix()

	// 12 & 13. Expired (>300s past), Future (>300s ahead), NaN, Inf, malformed RFC3339 rejected
	badTimestamps := []string{
		fmt.Sprintf("%d", now-350),
		fmt.Sprintf("%d", now+350),
		"NaN",
		"+Inf",
		"-Inf",
		"0",
		"-100",
		"2026-99-99T99:99:99Z",
	}
	for _, bts := range badTimestamps {
		if verifyToken("PC-01", bts, sign("PC-01", bts)) {
			t.Fatalf("SECURITY REGRESSION: verifyToken accepted invalid/out-of-skew timestamp %q", bts)
		}
	}

	// Empty securityKey fails closed
	securityKey = nil
	nowStr := fmt.Sprintf("%d", now)
	if verifyToken("PC-01", nowStr, sign("PC-01", nowStr)) {
		t.Fatalf("SECURITY REGRESSION: verifyToken succeeded with empty securityKey")
	}
	securityKey = []byte(testSecret)

	// 18. Invalid schema rejected (missing fields, wildcard agent, disallowed privileged type)
	if validateTelemetrySchema(TelemetryItem{Agent: "", Status: "OK", Timestamp: nowStr, Token: "abc"}) {
		t.Fatalf("expected empty agent to fail schema validation")
	}
	if validateTelemetrySchema(TelemetryItem{Agent: "PC-*", Status: "OK", Timestamp: nowStr, Token: "abc"}) {
		t.Fatalf("expected wildcard agent to fail schema validation")
	}
	if validateTelemetrySchema(TelemetryItem{Type: "EXECUTE_COMMAND", Agent: "PC-01", Status: "OK", Timestamp: nowStr, Token: "abc"}) {
		t.Fatalf("expected EXECUTE_COMMAND to fail schema validation")
	}

	// 19. Oversized payload (> 1 MiB) rejected without leaking secrets
	clientOver, serverOver := net.Pipe()
	oversized := `{"type":"telemetry","agent":"PC-01","status":"OK","description":"` + strings.Repeat("A", (1<<20)+128) + `"}`
	go func() {
		processVerifyTask(serverOver, oversized, "192.0.2.20")
	}()
	rawOver, _ := io.ReadAll(clientOver)
	_ = clientOver.Close()
	if !strings.Contains(string(rawOver), "BAD_REQUEST") {
		t.Fatalf("expected BAD_REQUEST for oversized payload, got: %s", string(rawOver))
	}
	if strings.Contains(string(rawOver), testSecret) {
		t.Fatalf("SECURITY REGRESSION: error response leaked securityKey")
	}

	// 23. Unauthorized response never exposes securityKey or expected HMAC
	expectedSig := sign("PC-01", nowStr)
	clientUnauth, serverUnauth := net.Pipe()
	badTokPayload := fmt.Sprintf(`{"type":"telemetry","agent":"PC-01","status":"OK","timestamp":"%s","token":"bad-token","schema_version":"2.1.0-Go"}`, nowStr)
	go func() {
		processVerifyTask(serverUnauth, badTokPayload, "192.0.2.21")
	}()
	rawUnauth, _ := io.ReadAll(clientUnauth)
	_ = clientUnauth.Close()
	if !strings.Contains(string(rawUnauth), "UNAUTHORIZED") {
		t.Fatalf("expected UNAUTHORIZED, got: %s", string(rawUnauth))
	}
	if strings.Contains(string(rawUnauth), testSecret) || strings.Contains(string(rawUnauth), expectedSig) {
		t.Fatalf("SECURITY REGRESSION: error response leaked secret or expected HMAC")
	}

	// 21. Valid authorized SYNC_KB succeeds
	clientSync, serverSync := net.Pipe()
	validSync := fmt.Sprintf(`{"type":"SYNC_KB","agent":"PC-01","status":"OK","timestamp":"%s","token":"%s","schema_version":"2.1.0-Go"}`, nowStr, expectedSig)
	go func() {
		processVerifyTask(serverSync, validSync, "192.0.2.22")
	}()
	rawSync, _ := io.ReadAll(clientSync)
	_ = clientSync.Close()
	if strings.Contains(string(rawSync), "UNAUTHORIZED") || strings.Contains(string(rawSync), "FORBIDDEN") {
		t.Fatalf("expected authorized SYNC_KB to succeed, got: %s", string(rawSync))
	}

	// 22. Valid authorized telemetry passes schema, version, and token checks
	validItem := TelemetryItem{
		Type:          "telemetry",
		Agent:         "PC-VALID-01",
		Status:        "ONLINE",
		Timestamp:     nowStr,
		Token:         sign("PC-VALID-01", nowStr),
		SchemaVersion: "2.1.0-Go",
	}
	if !isVersionAllowed(validItem) || !validateTelemetrySchema(validItem) || !verifyToken(validItem.Agent, validItem.Timestamp, validItem.Token) {
		t.Fatalf("expected valid signed telemetry item to pass all ingestion gates")
	}
}

func TestP01_HandleTCPConnectionOversizedAndNonBlockingFraming(t *testing.T) {
	// F-05: Oversized TCP payload (> 1 MiB) is rejected in O(N) without hanging
	clientOver, serverOver := net.Pipe()
	doneOver := make(chan struct{})
	go func() {
		defer close(doneOver)
		handleTCPConnection(serverOver)
	}()
	go func() {
		oversized := `{"type":"telemetry","agent":"PC-01","pad":"` + strings.Repeat("A", (1<<20)+128) + `"}`
		_, _ = clientOver.Write([]byte(oversized))
	}()
	rawOver, _ := io.ReadAll(clientOver)
	_ = clientOver.Close()
	<-doneOver
	if !strings.Contains(string(rawOver), "BAD_REQUEST") {
		t.Fatalf("expected BAD_REQUEST for oversized TCP stream, got: %s", string(rawOver))
	}

	// F-05: Malformed non-JSON TCP stream fails fast with BAD_REQUEST without waiting for 10s read deadline
	clientBad, serverBad := net.Pipe()
	doneBad := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(doneBad)
		handleTCPConnection(serverBad)
	}()
	go func() {
		_, _ = clientBad.Write([]byte(`{broken-json`))
	}()
	rawBad, _ := io.ReadAll(clientBad)
	_ = clientBad.Close()
	<-doneBad
	if !strings.Contains(string(rawBad), "BAD_REQUEST") {
		t.Fatalf("expected BAD_REQUEST for malformed TCP JSON, got: %s", string(rawBad))
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("handleTCPConnection stalled on malformed JSON (%v)", time.Since(start))
	}
}
