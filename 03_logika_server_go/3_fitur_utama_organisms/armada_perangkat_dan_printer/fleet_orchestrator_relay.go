package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
	"net"
	"net/http"
	"time"
)

// SendSocketCommand sends an HMAC-SHA256 signed command to an agent via TCP port 10000.
func SendSocketCommand(ip string, command string, params map[string]interface{}) error {
	return sendSocketCommand(ip, command, params)
}

// PushDesktopNotificationToDevice sends a desktop notification (Linux notify-send / Windows BalloonTip) to a client PC via TCP socket 10000.
func (h *Handler) PushDesktopNotificationToDevice(pcName string, title string, message string) error {
	var deviceIP string
	if h.db != nil {
		h.db.Raw(`SELECT ip FROM fleet_devices WHERE (pc_name = ? OR LOWER(pc_name) = LOWER(?)) AND ip IS NOT NULL AND ip != '' LIMIT 1`, pcName, pcName).Scan(&deviceIP)
	}

	if deviceIP == "" || deviceIP == "N/A" {
		return fmt.Errorf("device IP not found for %s", pcName)
	}

	payload := map[string]interface{}{
		"title":   title,
		"message": message,
	}

	return sendSocketCommand(deviceIP, "SHOW_NOTIFICATION", payload)
}

// PushNotificationEndpoint handles POST /api/fleet/notify to send a desktop notification to a target client PC.
func (h *Handler) PushNotificationEndpoint(c *gin.Context) {
	var req struct {
		DeviceName string `json:"device_name"`
		Title      string `json:"title"`
		Message    string `json:"message"`
	}

	if err := c.ShouldBindJSON(&req); err != nil || req.DeviceName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "device_name required"})
		return
	}

	if req.Title == "" {
		req.Title = "⚠️ Peringatan Sistem OSI AI"
	}
	if req.Message == "" {
		req.Message = "Terdapat notifikasi baru dari NOC / Operator."
	}

	err := h.PushDesktopNotificationToDevice(req.DeviceName, req.Title, req.Message)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  "queued",
			"message": fmt.Sprintf("Notifikasi disiapkan untuk %s (Sinyal socket port 10000 belum direspons: %v)", req.DeviceName, err),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": fmt.Sprintf("Notifikasi dekstop berhasil terkirim ke %s!", req.DeviceName),
	})
}

// sendSocketCommand sends an HMAC-SHA256 signed command to an agent via TCP port 10000.
func sendSocketCommand(ip string, command string, params map[string]interface{}) error {
	if ip == "" {
		return fmt.Errorf("empty IP address")
	}

	var conn net.Conn
	var dialErr error
	for _, port := range []string{"10000", "10001"} {
		addr := net.JoinHostPort(ip, port)
		conn, dialErr = net.DialTimeout("tcp", addr, 3*time.Second)
		if dialErr == nil {
			break
		}
	}
	if dialErr != nil {
		return dialErr
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))

	secretKey := agentkey.AgentHMACKey()
	if len(secretKey) == 0 {
		return fmt.Errorf("agent command signing key is not configured")
	}

	if params == nil {
		params = make(map[string]interface{})
	}

	execID := uuid.NewString()
	payload, err := security.BuildSignedCommandEnvelopeV2(secretKey, "", command, "", execID, params)
	if err != nil {
		return err
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	_, err = conn.Write(append(payloadBytes, '\n'))
	return err
}

// EvaluateConfidenceTier classifies AI recommendations into 3 dynamic execution tiers:
// 1. AUTO_EXECUTE (Confidence >= 0.92, no hallucination, critic_score <= 50) -> Low-Risk Auto Remediation
// 2. HITL_APPROVAL (Confidence 0.70 - 0.91 or critic_score > 50) -> Requires Human-In-The-Loop Approval
// 3. GUIDANCE_ONLY (Confidence < 0.70 or hallucination) -> AI Guidance Only Mode
func EvaluateConfidenceTier(confidence float64, isHallucination bool, criticScore float64) (executionMode string, requiresHITL bool, autoExecute bool, tierName string, description string) {
	confVal := confidence
	if confVal > 1.0 {
		confVal = confVal / 100.0
	}

	if isHallucination || confVal < 0.70 {
		return "GUIDANCE_ONLY", true, false, "TIER_3_GUIDANCE_ONLY", "Confidence < 70% atau terdeteksi halusinasi. AI hanya memberikan masukan saran (Guidance Mode)."
	} else if confVal >= 0.92 && !isHallucination && criticScore <= 50.0 {
		return "AUTO_EXECUTE", false, true, "TIER_1_AUTO_EXECUTE", "Confidence >= 92%. Eksekusi otomatis remediasi aman (Low-Risk Action)."
	} else {
		return "HITL_APPROVAL", true, false, "TIER_2_HITL_APPROVAL", "Confidence 70% - 91%. Membutuhkan persetujuan Human-In-The-Loop (HITL) via dashboard."
	}
}
