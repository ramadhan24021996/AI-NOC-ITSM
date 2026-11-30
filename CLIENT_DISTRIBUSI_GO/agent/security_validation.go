package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/otacrypto"
)

// EmbeddedOTAPublicKeyPEM may be set at build time via -ldflags "-X main.EmbeddedOTAPublicKeyPEM=..."
var EmbeddedOTAPublicKeyPEM string

func verifyAndStageOTA(params map[string]interface{}, exePath string) (string, error) {
	return otacrypto.StageVerifiedOTADownload(params, EmbeddedOTAPublicKeyPEM, exePath)
}

var validWindowsEventLogNames = map[string]bool{
	"System":          true,
	"Application":     true,
	"Security":        true,
	"Setup":           true,
	"ForwardedEvents": true,
	"Microsoft-Windows-Diagnostics-Performance/Operational": true,
	"Microsoft-Windows-TaskScheduler/Operational":           true,
	"Microsoft-Windows-WindowsUpdateClient/Operational":     true,
	"Microsoft-Windows-DNS-Client/Operational":              true,
}

var validPortNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_\-\. :]+$`)

// isAllowedEventLogName checks whether logName is in the strict allowlist of Windows Event Log channels.
func isAllowedEventLogName(logName string) bool {
	return validWindowsEventLogNames[logName]
}

// sanitizePrinterPortName validates portName against an allowlist regex and escapes single quotes.
// Returns (sanitized, true) if valid, or ("", false) if rejected.
func sanitizePrinterPortName(portName string) (string, bool) {
	if portName == "" || !validPortNameRegex.MatchString(portName) {
		return "", false
	}
	return strings.ReplaceAll(portName, "'", "''"), true
}

// verifyCommandHMAC validates the command signature, timestamp window (300s), and mandatory executionID.
func verifyCommandHMAC(secret []byte, cmd string, ts int64, executionID string, params map[string]interface{}, token string) (bool, string) {
	if token == "" || ts == 0 || strings.TrimSpace(executionID) == "" {
		return false, "Unauthorized execution: missing required token, timestamp, or execution_id"
	}
	now := time.Now().Unix()
	diff := now - ts
	if diff < -300 || diff > 300 {
		return false, "Unauthorized execution: expired signature token"
	}
	paramsBytes, _ := json.Marshal(params)
	paramsHashArr := sha256.Sum256(paramsBytes)
	paramsHashHex := hex.EncodeToString(paramsHashArr[:])

	msgModern := fmt.Sprintf("%s:%d:%s:%s", cmd, ts, paramsHashHex, executionID)
	macM := hmac.New(sha256.New, secret)
	macM.Write([]byte(msgModern))
	if !hmac.Equal([]byte(hex.EncodeToString(macM.Sum(nil))), []byte(token)) {
		return false, "Unauthorized execution: invalid HMAC signature token"
	}
	return true, ""
}

// verifyExtensionRequestAuth enforces a dedicated shared-secret token (OSI_EXT_TOKEN) on extension telemetry requests.
// Never falls back to or accepts the master agent HMAC securityKey.
func verifyExtensionRequestAuth(r *http.Request, masterSecurityKey []byte) bool {
	expected := strings.TrimSpace(os.Getenv("OSI_EXT_TOKEN"))
	if expected == "" || (len(masterSecurityKey) > 0 && expected == strings.TrimSpace(string(masterSecurityKey))) {
		return false
	}
	provided := strings.TrimSpace(r.Header.Get("X-OSI-Token"))
	if provided == "" {
		authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
		if strings.HasPrefix(authHdr, "Bearer ") {
			provided = strings.TrimSpace(strings.TrimPrefix(authHdr, "Bearer "))
		}
	}
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

var validNetworkTargetRegex = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
var validScheduledTaskNameRegex = regexp.MustCompile(`^(\\OSI[-_A-Za-z0-9]{1,64}|OSI[-_A-Za-z0-9]{1,64})$`)

// isValidNetworkTarget validates hostnames and IP addresses, blocking flag injection (leading '-'), whitespace, and shell metacharacters.
func isValidNetworkTarget(target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || len(target) > 253 || strings.HasPrefix(target, "-") {
		return false
	}
	if net.ParseIP(target) != nil {
		return true
	}
	return validNetworkTargetRegex.MatchString(target)
}

// isValidIPAddress validates an IPv4 or IPv6 address.
func isValidIPAddress(ip string) bool {
	ip = strings.TrimSpace(ip)
	return net.ParseIP(ip) != nil
}

// isAllowedScheduledTaskName restricts scheduled task run/delete actions to explicit OSI agent tasks.
func isAllowedScheduledTaskName(taskName string) bool {
	return validScheduledTaskNameRegex.MatchString(strings.TrimSpace(taskName))
}
