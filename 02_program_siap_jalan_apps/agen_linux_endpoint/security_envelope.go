//go:build linux

package main

import (
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"net"
	"strings"
)

// verifyCommandHMAC validates the canonical v2 command envelope HMAC-SHA256,
// protocol version, ±300s skew, and mandatory execution_id. Zero legacy fallback.
func verifyCommandHMAC(secret []byte, payload CommandPayload) (bool, string) {
	return security.VerifyCommandHMACV2(
		secret,
		payload.ProtocolVersion,
		payload.AgentID,
		payload.Command,
		payload.Target,
		payload.Timestamp,
		payload.ExecutionID,
		payload.Params,
		payload.Token,
	)
}

// validateCommandEnvelope checks agent identity binding, target consistency, and forbids wildcard targets.
func validateCommandEnvelope(payload CommandPayload, localAgentName string) (bool, string) {
	local := strings.TrimSpace(localAgentName)
	checkAgentID := func(candidate string) bool {
		c := strings.TrimSpace(candidate)
		if c == "" {
			return true
		}
		if strings.Contains(c, "*") {
			return false
		}
		if local == "" {
			return true
		}
		return strings.EqualFold(c, local)
	}

	if !checkAgentID(payload.AgentID) {
		return false, "Unauthorized execution: agent identity mismatch"
	}
	if payload.Params != nil {
		if aid, ok := payload.Params["agent_id"].(string); ok && !checkAgentID(aid) {
			return false, "Unauthorized execution: agent_id mismatch"
		}
		if tid, ok := payload.Params["target_agent"].(string); ok && !checkAgentID(tid) {
			return false, "Unauthorized execution: target_agent mismatch"
		}
		if envTarget := strings.TrimSpace(payload.Target); envTarget != "" {
			if strings.Contains(envTarget, "*") {
				return false, "INVALID_TARGET: wildcard target is forbidden"
			}
			if paramTarget, ok := payload.Params["target"].(string); ok && strings.TrimSpace(paramTarget) != "" {
				if strings.TrimSpace(paramTarget) != envTarget {
					return false, "INVALID_TARGET: target mismatch between envelope and signed params"
				}
			}
		}
		if paramTarget, ok := payload.Params["target"].(string); ok && strings.Contains(paramTarget, "*") {
			return false, "INVALID_TARGET: wildcard target is forbidden"
		}
	} else if strings.Contains(payload.Target, "*") {
		return false, "INVALID_TARGET: wildcard target is forbidden"
	}
	return true, ""
}

// isValidNetworkTarget ensures diagnostic targets ({target} for ping/traceroute/nslookup) are IPs or clean hostnames (no leading '-' flag injection or wildcards).
func isValidNetworkTarget(target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || len(target) > 253 || strings.HasPrefix(target, "-") || strings.Contains(target, "*") {
		return false
	}
	if net.ParseIP(target) != nil {
		return true
	}
	return validHostnameRegex.MatchString(target)
}

// isAllowedLinuxServiceName restricts systemctl restart targets to approved infrastructure/agent services.
func isAllowedLinuxServiceName(svc string) bool {
	svc = strings.TrimSpace(svc)
	return allowedLinuxServices[svc]
}

// isAllowedServerHost validates server_ip overrides in UI launch commands.
func isAllowedServerHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || strings.HasPrefix(host, "-") || strings.Contains(host, "..") || strings.Contains(host, "*") {
		return false
	}
	return safeServerHostRegex.MatchString(host)
}
