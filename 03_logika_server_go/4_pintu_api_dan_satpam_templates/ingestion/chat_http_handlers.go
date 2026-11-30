package ingestion

import (
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func handleDiagnosticsPayload(clientID, pcName string, data interface{}) {
	diagBytes, _ := json.Marshal(data)

	msg := database.ChatMessage{
		ClientID:       clientID,
		Sender:         "SYSTEM",
		Message:        "[System Diagnostic Report Collected]",
		AttachmentPath: "",
		ReadStatus:     "DELIVERED",
	}
	database.DB.Create(&msg)

	publishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "SYSTEM",
		Data:     msg,
	})

	go func() {
		var report map[string]interface{}
		_ = json.Unmarshal(diagBytes, &report)

		hypothesisText := runAIDiagnosticAnalysis(pcName, report)

		aiMsg := database.ChatMessage{
			ClientID:       clientID,
			Sender:         "AI_HYPOTHESIS",
			Message:        hypothesisText,
			AttachmentPath: "",
			ReadStatus:     "DELIVERED",
		}
		database.DB.Create(&aiMsg)

		publishChatEvent(ChatEvent{
			Type:     "message",
			ClientID: clientID,
			Sender:   "AI_HYPOTHESIS",
			Data:     aiMsg,
		})
	}()
}

func runAIDiagnosticAnalysis(pcName string, report map[string]interface{}) string {
	cpu, _ := report["cpu"].(string)
	ram, _ := report["ram"].(string)
	disk, _ := report["disk"].(string)
	smart, _ := report["smart"].(string)
	services, _ := report["services"].(string)

	issues := []string{}
	if strings.Contains(strings.ToLower(smart), "fail") || strings.Contains(strings.ToLower(smart), "bad") {
		issues = append(issues, "🚨 SMART failure detected on disk drives. Hardware maintenance required immediately.")
	}
	if strings.Contains(strings.ToLower(services), "spooler=stopped") || strings.Contains(strings.ToLower(services), "spooler=down") {
		issues = append(issues, "🖨️ Windows Print Spooler service is STOPPED. Recommend executing spooler auto-restart procedure.")
	}
	if strings.Contains(strings.ToLower(cpu), "90%") || strings.Contains(strings.ToLower(cpu), "95%") {
		issues = append(issues, "⚡ High CPU usage (>90%). Active process checks needed for process hogging.")
	}
	if strings.Contains(strings.ToLower(ram), "90%") || strings.Contains(strings.ToLower(ram), "95%") {
		issues = append(issues, "🧠 High memory consumption. Memory leaks detected on active browser nodes.")
	}
	if strings.Contains(strings.ToLower(disk), "90%") || strings.Contains(strings.ToLower(disk), "95%") {
		issues = append(issues, "💾 Disk capacity is almost full (>90%). Clean up temporary files or allocate more storage.")
	}

	if len(issues) == 0 {
		return "🤖 [AI Hypothesis]: No critical anomalies detected in standard diagnostic reports. System health is stable."
	}

	return fmt.Sprintf("🤖 [AI Diagnostics Summary for %s]:\n%s", pcName, strings.Join(issues, "\n"))
}

func handleChatSend(w http.ResponseWriter, r *http.Request) {
	if !setAgentCORSHeaders(w, r, "POST, OPTIONS") {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !requireIngestionBearerAuth(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		ClientID       string `json:"client_id"`
		Sender         string `json:"sender"`
		Message        string `json:"message"`
		AttachmentPath string `json:"attachment_path"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	req.ClientID = strings.TrimSpace(req.ClientID)
	req.Sender = strings.ToUpper(strings.TrimSpace(req.Sender))
	if !isValidChatClientID(req.ClientID) || req.Sender == "" {
		http.Error(w, "valid client_id and sender are required", http.StatusBadRequest)
		return
	}
	if req.Sender != "CLIENT" && req.Sender != "OPERATOR" && req.Sender != "SYSTEM" {
		http.Error(w, "invalid sender role", http.StatusBadRequest)
		return
	}
	if req.AttachmentPath != "" {
		safeAttach, ok := sanitizeChatAttachmentPath(req.AttachmentPath)
		if !ok {
			http.Error(w, "invalid attachment_path", http.StatusBadRequest)
			return
		}
		req.AttachmentPath = safeAttach
	}

	msg := database.ChatMessage{
		ClientID:       req.ClientID,
		Sender:         req.Sender,
		Message:        req.Message,
		AttachmentPath: req.AttachmentPath,
		ReadStatus:     "SENT",
	}
	database.DB.Create(&msg)

	status := "WAITING_OPERATOR"
	if req.Sender == "OPERATOR" {
		status = "ACTIVE"
		if redisClient != nil {
			_ = redisClient.Set(ctx, "presence:operator", "1", 15*time.Second).Err()
			publishChatEvent(ChatEvent{
				Type:     "operator_status",
				ClientID: req.ClientID,
				Sender:   "SYSTEM",
				Data: map[string]interface{}{
					"status":    "ONLINE",
					"last_seen": time.Now().Unix(),
				},
			})
		}
	}

	// Create chat session if it doesn't exist
	var session database.ChatSession
	if err := database.DB.Where("client_id = ?", req.ClientID).First(&session).Error; err != nil {
		session = database.ChatSession{
			ClientID: req.ClientID,
			PCName:   req.ClientID, // fallback if PCName isn't provided separately
			Status:   status,
		}
		database.DB.Create(&session)
	} else {
		database.DB.Model(&session).Updates(map[string]interface{}{
			"status":     status,
			"updated_at": time.Now(),
		})
	}

	publishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: req.ClientID,
		Sender:   req.Sender,
		Data:     msg,
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(msg)
}

func handleChatHistory(w http.ResponseWriter, r *http.Request) {
	if !requireIngestionBearerAuth(w, r) {
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	if !isValidChatClientID(clientID) {
		http.Error(w, "valid client_id is required", http.StatusBadRequest)
		return
	}

	var messages []database.ChatMessage
	database.DB.Where("client_id = ?", clientID).Order("id asc").Find(&messages)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(messages)
}

func handleChatSearch(w http.ResponseWriter, r *http.Request) {
	if !requireIngestionBearerAuth(w, r) {
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	query := r.URL.Query().Get("query")
	if !isValidChatClientID(clientID) || query == "" || len(query) > 256 {
		http.Error(w, "valid client_id and query are required", http.StatusBadRequest)
		return
	}

	var messages []database.ChatMessage
	database.DB.Where("client_id = ? AND message ILIKE ?", clientID, "%"+query+"%").Order("id asc").Find(&messages)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(messages)
}

func handleChatPoll(w http.ResponseWriter, r *http.Request) {
	if !requireIngestionBearerAuth(w, r) {
		return
	}
	clientID := strings.TrimSpace(r.URL.Query().Get("client_id"))
	lastIDStr := r.URL.Query().Get("last_id")
	if !isValidChatClientID(clientID) {
		http.Error(w, "valid client_id is required", http.StatusBadRequest)
		return
	}

	lastID := 0
	if lastIDStr != "" {
		lastID, _ = strconv.Atoi(lastIDStr)
	}

	var messages []database.ChatMessage
	database.DB.Where("client_id = ? AND id > ?", clientID, lastID).Order("id asc").Find(&messages)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(messages)
}

func handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !requireIngestionBearerAuth(w, r) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		ClientID string                 `json:"client_id"`
		PCName   string                 `json:"pc_name"`
		Data     map[string]interface{} `json:"data"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	req.ClientID = strings.TrimSpace(req.ClientID)
	if !isValidChatClientID(req.ClientID) {
		http.Error(w, "valid client_id is required", http.StatusBadRequest)
		return
	}

	handleDiagnosticsPayload(req.ClientID, req.PCName, req.Data)

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"SUCCESS"}`))
}
