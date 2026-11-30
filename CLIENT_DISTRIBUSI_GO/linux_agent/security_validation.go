//go:build linux

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"go_incident_analysis/portal/pkg/otacrypto"
)

// EmbeddedOTAPublicKeyPEM may be set at build time via -ldflags "-X main.EmbeddedOTAPublicKeyPEM=..."
var EmbeddedOTAPublicKeyPEM string

func verifyAndStageOTA(params map[string]interface{}, exePath string) (string, error) {
	return otacrypto.StageVerifiedOTADownload(params, EmbeddedOTAPublicKeyPEM, exePath)
}

var validHostnameRegex = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
var safeServerHostRegex = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`)

var allowedLinuxServices = map[string]bool{
	"cups":                     true,
	"cups.service":             true,
	"spooler":                  true,
	"nats-server":              true,
	"nats-server.service":      true,
	"osi-agent":                true,
	"osi-agent.service":        true,
	"nginx":                    true,
	"nginx.service":            true,
	"postgresql":               true,
	"postgresql.service":       true,
	"redis":                    true,
	"redis.service":            true,
	"redis-server":             true,
	"redis-server.service":     true,
	"systemd-resolved":         true,
	"systemd-resolved.service": true,
	"NetworkManager":           true,
	"NetworkManager.service":   true,
	"rsyslog":                  true,
	"rsyslog.service":          true,
	"docker":                   true,
	"docker.service":           true,
}

const (
	maxCommandPayloadBytes = 256 * 1024 // 256 KiB cap for TCP :10000 command envelopes
	maxReplayEntries       = 4096       // Bounded replay store capacity
	replayEntryTTL         = 24 * time.Hour
)

var validExecutionIDRegex = regexp.MustCompile(`^[A-Za-z0-9._:@-]{1,128}$`)

var (
	replayStoreMu      sync.Mutex
	inFlightExecutions = make(map[string]struct{})
	executedReplayMap  = make(map[string]int64) // execution_id -> unix timestamp
)

func replayStoreFilePath() string {
	if strings.TrimSpace(cacheDir) == "" {
		return ""
	}
	return filepath.Join(cacheDir, "replay_store.json")
}

// loadDurableReplayStore loads non-expired executed execution_ids from disk to prevent cross-restart replays.
func loadDurableReplayStore() {
	path := replayStoreFilePath()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return
	}
	var diskMap map[string]int64
	if err := json.Unmarshal(raw, &diskMap); err != nil {
		return
	}
	now := time.Now().Unix()
	cutoff := now - int64(replayEntryTTL.Seconds())

	replayStoreMu.Lock()
	defer replayStoreMu.Unlock()
	for id, ts := range diskMap {
		if ts >= cutoff && validExecutionIDRegex.MatchString(id) {
			executedReplayMap[id] = ts
		}
	}
	pruneReplayStoreLocked(now)
}

func persistDurableReplayStoreLocked() {
	path := replayStoreFilePath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	raw, err := json.Marshal(executedReplayMap)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".replay_*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(raw)
	cErr := tmp.Close()
	if wErr != nil || cErr != nil {
		_ = os.Remove(tmpName)
		return
	}
	_ = os.Chmod(tmpName, 0600)
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
	}
}

func pruneReplayStoreLocked(nowUnix int64) {
	cutoff := nowUnix - int64(replayEntryTTL.Seconds())
	for id, ts := range executedReplayMap {
		if ts < cutoff {
			delete(executedReplayMap, id)
		}
	}
	for len(executedReplayMap) > maxReplayEntries {
		var oldestID string
		var oldestTs int64 = 1<<62 - 1
		for id, ts := range executedReplayMap {
			if ts < oldestTs {
				oldestTs = ts
				oldestID = id
			}
		}
		if oldestID == "" {
			break
		}
		delete(executedReplayMap, oldestID)
	}
}

// tryAcquireExecutionSlot atomically reserves executionID before command execution.
// Rejects both concurrent in-flight duplicates and previously completed replays.
func tryAcquireExecutionSlot(executionID string) (bool, string) {
	execID := strings.TrimSpace(executionID)
	if execID == "" || !validExecutionIDRegex.MatchString(execID) {
		return false, "Unauthorized execution: invalid or missing execution_id"
	}
	now := time.Now().Unix()

	replayStoreMu.Lock()
	defer replayStoreMu.Unlock()

	pruneReplayStoreLocked(now)
	if _, active := inFlightExecutions[execID]; active {
		return false, "Replay rejected: concurrent execution_id already in flight"
	}
	if _, seen := executedReplayMap[execID]; seen {
		return false, "Replay rejected: duplicate execution_id"
	}
	inFlightExecutions[execID] = struct{}{}
	return true, ""
}

// completeExecutionSlot transitions executionID from in-flight to durably recorded.
func completeExecutionSlot(executionID string) {
	execID := strings.TrimSpace(executionID)
	if execID == "" {
		return
	}
	now := time.Now().Unix()

	replayStoreMu.Lock()
	delete(inFlightExecutions, execID)
	executedReplayMap[execID] = now
	pruneReplayStoreLocked(now)
	persistDurableReplayStoreLocked()
	replayStoreMu.Unlock()
}

// resetReplayStoreForTests clears replay state for isolated unit tests.
func resetReplayStoreForTests() {
	replayStoreMu.Lock()
	inFlightExecutions = make(map[string]struct{})
	executedReplayMap = make(map[string]int64)
	replayStoreMu.Unlock()
}

// verifyCommandHMAC validates the command signature, timestamp window (300s), and mandatory execution_id.
// No legacy cmd:ts fallback is permitted.
func verifyCommandHMAC(secret []byte, cmd string, ts int64, executionID string, params map[string]interface{}, token string) (bool, string) {
	if len(secret) == 0 {
		return false, "Unauthorized execution: agent security key unavailable"
	}
	cmd = strings.TrimSpace(cmd)
	token = strings.TrimSpace(token)
	executionID = strings.TrimSpace(executionID)
	if cmd == "" || token == "" || ts <= 0 || executionID == "" || !validExecutionIDRegex.MatchString(executionID) {
		return false, "Unauthorized execution: missing or malformed token, timestamp, or execution_id"
	}
	now := time.Now().Unix()
	diff := now - ts
	if diff < -300 || diff > 300 {
		return false, "Unauthorized execution: expired signature token"
	}
	if params == nil {
		params = map[string]interface{}{}
	}
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return false, "Unauthorized execution: invalid command parameters"
	}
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
	if host == "" || strings.HasPrefix(host, "-") || strings.Contains(host, "..") {
		return false
	}
	return safeServerHostRegex.MatchString(host)
}
