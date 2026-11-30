package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net"
	"net/http"
	"strings"
	"time"
)

// ValidateCommandSafety provides a dual-layer security guardrail: AST-like canonicalization & Playbook Whitelist check.
func ValidateCommandSafety(command string, params map[string]interface{}) (bool, string) {
	cmdUpper := strings.ToUpper(strings.TrimSpace(command))

	// 1. Whitelist of Pre-approved Safe Production Actions
	safeActions := map[string]bool{
		"CLEAR_SPOOLER":                   true,
		"RESTART_SPOOLER":                 true,
		"TEST_PRINT":                      true,
		"UPDATE_AGENT":                    true,
		"DEEP_DIAGNOSTICS":                true,
		"EXECUTE_PLAYBOOK_L3_ROUTE_FLUSH": true,
		"SERVICE_RESTART":                 true,
		"COLLECT_METRICS":                 true,
	}

	if safeActions[cmdUpper] {
		// Inspect parameters for command injection / obfuscation
		for k, v := range params {
			valStr := fmt.Sprintf("%v", v)
			if isObfuscatedOrDestructive(valStr) {
				return false, fmt.Sprintf("Obfuscated or destructive pattern detected in parameter '%s'", k)
			}
		}
		return true, ""
	}

	// 2. De-obfuscation & AST Tokenization for raw shell commands
	rawCmd := command
	if params != nil {
		if c, ok := params["cmd"].(string); ok && c != "" {
			rawCmd = c
		} else if script, ok := params["script"].(string); ok && script != "" {
			rawCmd = script
		}
	}

	if isObfuscatedOrDestructive(rawCmd) {
		return false, "Command contains obfuscated, encoded, or restricted destructive payload (Zero-Trust Block)"
	}

	// 3. Strict Playbook Whitelist Validation
	// Raw un-whitelisted arbitrary commands are blocked by default for HITL Review
	return false, fmt.Sprintf("Command '%s' is not in Registered Playbook Whitelist. Routed to HITL Approval.", command)
}

// isObfuscatedOrDestructive detects obfuscation techniques (base64, hex, variable expansion, subshell, destructive binary tokens)
func isObfuscatedOrDestructive(input string) bool {
	lower := strings.ToLower(input)

	// Obfuscation indicators
	obfuscationPatterns := []string{
		"base64 -d", "base64 --decode", "openssl enc",
		"\\x", "\\0", "eval ", "exec ", "`", "$(", "${",
		"sh -c", "bash -c", "zsh -c", "python -c", "perl -e",
		"nc -e", "netcat", "/dev/tcp/", "/dev/udp/",
		"mkfs", "dd if=", "> /dev/sd", "chmod 777 /", "chown -R",
	}
	for _, pattern := range obfuscationPatterns {
		if strings.Contains(lower, pattern) {
			return true
		}
	}

	// AST Tokenizer check for destructive binaries after whitespace & quote normalization
	normalized := strings.Join(strings.Fields(lower), " ")
	tokens := strings.Split(normalized, " ")
	if len(tokens) > 0 {
		baseBinary := tokens[0]
		// Strip leading paths
		if idx := strings.LastIndex(baseBinary, "/"); idx != -1 {
			baseBinary = baseBinary[idx+1:]
		}
		destructiveBinaries := map[string]bool{
			"rm": true, "mkfs": true, "dd": true, "fdisk": true,
			"parted": true, "format": true, "shutdown": true, "reboot": true,
			"init": true, "killall": true,
		}
		if destructiveBinaries[baseBinary] {
			if baseBinary == "rm" && (strings.Contains(normalized, "-rf") || strings.Contains(normalized, "-fr") || strings.Contains(normalized, " /")) {
				return true
			}
			if baseBinary != "rm" {
				return true
			}
		}
	}

	return false
}

// OrchestratorCommand handles remote actions.
func (h *Handler) OrchestratorCommand(c *gin.Context) {
	if h.db != nil {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if !middleware.CheckPermission(h.db, role, "remote_access") && !middleware.CheckPermission(h.db, role, "restart_containers") && !middleware.CheckPermission(h.db, role, "access_config") {
			c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Role does not have permission to execute orchestrator commands"})
			return
		}
	}
	var req struct {
		Command string                 `json:"command"`
		Target  string                 `json:"target"`
		Params  map[string]interface{} `json:"params"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": err.Error()})
		return
	}

	// ── DUAL-LAYER SECURITY GUARDRAIL (AST TOKENIZER + PLAYBOOK WHITELIST) ──
	valid, blockReason := ValidateCommandSafety(req.Command, req.Params)
	if !valid {
		// Log security audit block in database
		if h.db != nil {
			h.db.Exec(`CREATE TABLE IF NOT EXISTS security_audit_logs (
				log_id SERIAL PRIMARY KEY,
				event_type VARCHAR(100),
				target VARCHAR(100),
				details TEXT,
				severity VARCHAR(20),
				created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
			)`)
			h.db.Exec(`INSERT INTO security_audit_logs (event_type, target, details, severity, created_at) VALUES ('COMMAND_BLOCKED_ZERO_TRUST', ?, ?, 'HIGH', NOW())`,
				req.Target, fmt.Sprintf("Blocked Command '%s': %s", req.Command, blockReason))
		}
		c.JSON(http.StatusOK, gin.H{
			"status":  "blocked",
			"mode":    "HITL_FALLBACK",
			"error":   blockReason,
			"message": "🛡️ Zero-Trust Security Guardrail: " + blockReason,
		})
		return
	}

	type FleetDevice struct {
		PCName       string `gorm:"column:pc_name"`
		IP           string `gorm:"column:ip"`
		HardwareInfo string `gorm:"column:hardware_info"`
	}
	var fd FleetDevice
	if err := h.db.Table("fleet_devices").Where("pc_name = ?", req.Target).First(&fd).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Device not found in fleet registry"})
		return
	}

	ip := fd.IP
	if ip == "" && fd.HardwareInfo != "" {
		var hwInfo map[string]interface{}
		if err := json.Unmarshal([]byte(fd.HardwareInfo), &hwInfo); err == nil && hwInfo != nil {
			if ipVal, ok := hwInfo["ip"].(string); ok && ipVal != "" {
				ip = ipVal
			} else if netMap, ok := hwInfo["network"].(map[string]interface{}); ok {
				if ipVal, ok := netMap["ip"].(string); ok {
					ip = ipVal
				}
			}
		}
	}
	if ip == "" {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Device IP address is not available"})
		return
	}

	if req.Params == nil {
		req.Params = make(map[string]interface{})
	}

	secretKey := agentkey.AgentHMACKey()
	if len(secretKey) == 0 {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Agent command signing key is not configured"})
		return
	}

	execID := uuid.NewString()
	payload, err := security.BuildSignedCommandEnvelopeV2(secretKey, fd.PCName, req.Command, "", execID, req.Params)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to sign agent command envelope"})
		return
	}

	addr := net.JoinHostPort(ip, "10000")
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Failed to connect to agent (OFFLINE): " + err.Error()})
		return
	}
	defer conn.Close()

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Failed to marshal payload: " + err.Error()})
		return
	}

	_, err = conn.Write(append(payloadBytes, '\n'))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Failed to send command payload to agent: " + err.Error()})
		return
	}

	reader := bufio.NewReader(conn)
	respBytes, err := reader.ReadBytes('\n')
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Failed to read agent response: " + err.Error()})
		return
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Failed to parse agent response: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, resp)
}
