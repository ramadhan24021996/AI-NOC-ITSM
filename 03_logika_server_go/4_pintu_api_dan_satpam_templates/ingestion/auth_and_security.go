package ingestion

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func verifyToken(agent, timestamp, token string) bool {
	if len(securityKey) == 0 {
		return false
	}
	if strings.TrimSpace(agent) == "" || strings.TrimSpace(timestamp) == "" || strings.TrimSpace(token) == "" {
		return false
	}

	var msgTime float64
	var err error
	if strings.Contains(timestamp, "T") {
		var t time.Time
		t, err = time.Parse(time.RFC3339, timestamp)
		if err == nil {
			msgTime = float64(t.Unix())
		}
	} else {
		msgTime, err = strconv.ParseFloat(timestamp, 64)
	}

	if err != nil || math.IsNaN(msgTime) || math.IsInf(msgTime, 0) || msgTime <= 0 {
		return false
	}

	now := float64(time.Now().Unix())
	if math.Abs(now-msgTime) > 300 {
		fmt.Printf(" [INGESTOR AUTH] Expired token from agent: %s (server diff: %.1fs)\n", agent, math.Abs(now-msgTime))
		return false
	}

	msgToSign := fmt.Sprintf("%s:%s", agent, timestamp)

	// Validate using security key
	mac := hmac.New(sha256.New, securityKey)
	mac.Write([]byte(msgToSign))
	expectedHex := hex.EncodeToString(mac.Sum(nil))

	// [K-01] Literal fallback key removed — only the runtime securityKey is valid.
	return subtle.ConstantTimeCompare([]byte(expectedHex), []byte(token)) == 1
}

var validChatClientIDRe = regexp.MustCompile(`^[A-Za-z0-9._:@-]{1,128}$`)
var validChatUploadPathRe = regexp.MustCompile(`^uploads/chat/[A-Za-z0-9._-]+$`)

func verifyIngestionBearerAuth(r *http.Request) bool {
	if len(securityKey) == 0 {
		return false
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader == "" {
		return false
	}
	expectedToken := []byte("Bearer " + string(securityKey))
	return hmac.Equal(expectedToken, []byte(authHeader))
}

func requireIngestionBearerAuth(w http.ResponseWriter, r *http.Request) bool {
	if !verifyIngestionBearerAuth(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Unauthorized","message":"Valid Authorization Bearer token required"}`))
		return false
	}
	return true
}

func verifyIngestionWSAuth(r *http.Request) bool {
	if verifyIngestionBearerAuth(r) {
		return true
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	ts := strings.TrimSpace(r.URL.Query().Get("timestamp"))
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	return verifyToken(clientID, ts, token)
}

func isAllowedAgentOrigin(r *http.Request) (string, bool) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	allowedOrigin := strings.TrimSpace(os.Getenv("AGENT_ALLOWED_ORIGIN"))
	if origin == "" {
		// Native non-browser agent/service clients do not send an Origin header.
		return "", true
	}
	if allowedOrigin != "" && origin == allowedOrigin {
		return origin, true
	}
	if parsed, err := url.Parse(origin); err == nil && parsed.Host != "" && parsed.Host == r.Host {
		return origin, true
	}
	return "", false
}

func setAgentCORSHeaders(w http.ResponseWriter, r *http.Request, methods string) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	allowedOrigin, ok := isAllowedAgentOrigin(r)
	if origin != "" {
		if !ok {
			return false
		}
		w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
		w.Header().Set("Vary", "Origin")
	}
	w.Header().Set("Access-Control-Allow-Methods", methods)
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	return true
}

func isValidChatClientID(clientID string) bool {
	return validChatClientIDRe.MatchString(clientID)
}

func sanitizeChatAttachmentPath(rawPath string) (string, bool) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(rawPath, "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "./")
	cleaned = strings.TrimPrefix(cleaned, "/")
	cleaned = filepath.ToSlash(filepath.Clean(cleaned))
	if !validChatUploadPathRe.MatchString(cleaned) || strings.Contains(cleaned, "..") {
		return "", false
	}
	return cleaned, true
}

func resolveSafeUploadFile(uploadDirRoot, relPath string) (string, bool) {
	cleanRel := filepath.Clean(strings.TrimPrefix(relPath, "/"))
	if cleanRel == "." || cleanRel == "" || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, "..") {
		return "", false
	}
	absRoot, err := filepath.Abs(uploadDirRoot)
	if err != nil {
		return "", false
	}
	fullPath := filepath.Join(absRoot, cleanRel)
	absTarget, err := filepath.Abs(fullPath)
	if err != nil {
		return "", false
	}
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		return "", false
	}
	return absTarget, true
}

func getRelayHMACSecret() ([]byte, bool) {
	if envSecret := strings.TrimSpace(os.Getenv("HMAC_SECRET")); envSecret != "" {
		return []byte(envSecret), true
	}
	if envSecret := strings.TrimSpace(os.Getenv("OSI_SECURITY_KEY")); envSecret != "" {
		return []byte(envSecret), true
	}
	if len(securityKey) > 0 {
		return securityKey, true
	}
	return nil, false
}

func checkAndSetIdempotency(item *TelemetryItem) bool {
	if redisClient == nil {
		return false
	}

	var eventID string
	if item.Metadata != nil {
		if id, ok := item.Metadata["idempotency_key"].(string); ok && id != "" {
			eventID = id
		} else if id, ok := item.Metadata["event_id"].(string); ok && id != "" {
			eventID = id
		}
	}

	if eventID == "" {
		idempotencyStatus := item.Status
		if item.EventType != "" && item.EventType != "telemetry" {
			idempotencyStatus = item.EventType + ":" + item.Status
		}
		eventString := fmt.Sprintf("%s:%s:%s", item.Agent, idempotencyStatus, item.Timestamp)
		hash := sha256.Sum256([]byte(eventString))
		eventID = hex.EncodeToString(hash[:])
	}

	key := fmt.Sprintf("processed_event:%s", eventID)

	ok, err := redisClient.SetNX(ctx, key, "1", 5*time.Minute).Result()
	if err != nil {
		return false
	}

	if ok {
		if item.Metadata == nil {
			item.Metadata = make(map[string]interface{})
		}
		if _, exists := item.Metadata["event_id"]; !exists {
			if u, err := uuid.NewV7(); err == nil {
				item.Metadata["event_id"] = u.String()
			}
		}
	}

	return !ok
}

func validateTelemetrySchema(item TelemetryItem) bool {
	agent := strings.TrimSpace(item.Agent)
	status := strings.TrimSpace(item.Status)
	ts := strings.TrimSpace(item.Timestamp)
	tok := strings.TrimSpace(item.Token)
	if agent == "" || status == "" || ts == "" || tok == "" {
		return false
	}
	if !validChatClientIDRe.MatchString(agent) || strings.Contains(agent, "*") {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(item.Type)) {
	case "EXECUTE_COMMAND", "EXECUTE_PROBE", "BYPASS_COMMAND", "RUN_COMMAND", "EXEC_SHELL":
		return false
	}
	return true
}
