package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	// CommandProtocolVersionV2 is the mandatory canonical HMAC envelope version for agent commands.
	CommandProtocolVersionV2 = "v2"
	// MaxCommandClockSkewSeconds is the maximum allowed clock skew (±300s).
	MaxCommandClockSkewSeconds int64 = 300
)

// ValidExecutionIDRegex forbids ':' and '|' to eliminate delimiter ambiguity.
var ValidExecutionIDRegex = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,128}$`)
var validCommandNameRegex = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func containsForbiddenEnvelopeChars(s string) bool {
	return strings.ContainsAny(s, "|\r\n\x00")
}

// ComputeCommandHMACV2 computes the canonical v2 HMAC-SHA256 hex signature binding
// protocol version, agent_id, command, target, timestamp, execution_id, and params SHA-256.
func ComputeCommandHMACV2(secret []byte, protocolVersion, agentID, cmd, target string, ts int64, executionID string, params map[string]interface{}) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("agent security key unavailable")
	}
	if strings.TrimSpace(protocolVersion) != CommandProtocolVersionV2 {
		return "", errors.New("unsupported or missing protocol_version (v2 required)")
	}
	agentID = strings.TrimSpace(agentID)
	cmd = strings.TrimSpace(cmd)
	target = strings.TrimSpace(target)
	executionID = strings.TrimSpace(executionID)

	if cmd == "" || !validCommandNameRegex.MatchString(cmd) {
		return "", errors.New("invalid or missing command name")
	}
	if ts <= 0 {
		return "", errors.New("invalid or missing timestamp")
	}
	if executionID == "" || !ValidExecutionIDRegex.MatchString(executionID) {
		return "", errors.New("invalid or missing execution_id")
	}
	if containsForbiddenEnvelopeChars(agentID) || containsForbiddenEnvelopeChars(target) {
		return "", errors.New("forbidden delimiter or control character in envelope")
	}

	if params == nil {
		params = map[string]interface{}{}
	}
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return "", fmt.Errorf("failed marshaling params: %w", err)
	}
	paramsHash := sha256.Sum256(paramsBytes)
	paramsHashHex := hex.EncodeToString(paramsHash[:])

	canonical := fmt.Sprintf("%s|%s|%s|%s|%d|%s|%s",
		CommandProtocolVersionV2, agentID, cmd, target, ts, executionID, paramsHashHex)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyCommandHMACV2 verifies protocol_version == "v2", ±300s clock skew, canonical field binding,
// and constant-time HMAC-SHA256 equality. Legacy cmd:ts and unversioned signatures are rejected.
func VerifyCommandHMACV2(secret []byte, protocolVersion, agentID, cmd, target string, ts int64, executionID string, params map[string]interface{}, token string) (bool, string) {
	if len(secret) == 0 {
		return false, "Unauthorized execution: agent security key unavailable"
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return false, "Unauthorized execution: missing signature token"
	}
	if strings.TrimSpace(protocolVersion) != CommandProtocolVersionV2 {
		return false, "Unauthorized execution: unsupported protocol_version (v2 required)"
	}
	now := time.Now().Unix()
	diff := now - ts
	if ts <= 0 || diff < -MaxCommandClockSkewSeconds || diff > MaxCommandClockSkewSeconds {
		return false, "Unauthorized execution: expired or out-of-skew signature token"
	}

	expected, err := ComputeCommandHMACV2(secret, protocolVersion, agentID, cmd, target, ts, executionID, params)
	if err != nil {
		return false, "Unauthorized execution: " + err.Error()
	}
	if !hmac.Equal([]byte(expected), []byte(token)) {
		return false, "Unauthorized execution: invalid HMAC signature token"
	}
	return true, ""
}

// BuildSignedCommandEnvelopeV2 builds a complete v2 signed JSON payload ready for TCP :10000 dispatch.
func BuildSignedCommandEnvelopeV2(secret []byte, agentID, cmd, target, executionID string, params map[string]interface{}) (map[string]interface{}, error) {
	if params == nil {
		params = map[string]interface{}{}
	}
	if target == "" {
		if tVal, ok := params["target"].(string); ok {
			target = strings.TrimSpace(tVal)
		}
	}
	ts := time.Now().Unix()
	token, err := ComputeCommandHMACV2(secret, CommandProtocolVersionV2, agentID, cmd, target, ts, executionID, params)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"protocol_version": CommandProtocolVersionV2,
		"agent_id":         strings.TrimSpace(agentID),
		"command":          strings.TrimSpace(cmd),
		"target":           strings.TrimSpace(target),
		"params":           params,
		"timestamp":        ts,
		"execution_id":     strings.TrimSpace(executionID),
		"token":            token,
	}, nil
}
