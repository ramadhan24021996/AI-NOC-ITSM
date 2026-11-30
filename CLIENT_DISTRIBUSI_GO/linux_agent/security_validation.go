//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"go_incident_analysis/SERVER/go_core/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/otacrypto"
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

var (
	replayStoreMu        sync.Mutex
	inFlightExecutions   = make(map[string]struct{})
	executedReplayMap    = make(map[string]int64) // execution_id -> unix timestamp
	replayStoreCorrupted = false
)

func replayStoreFilePath() string {
	if strings.TrimSpace(cacheDir) == "" {
		return ""
	}
	return filepath.Join(cacheDir, "replay_store.json")
}

func isSymlinkPath(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}

// loadDurableReplayStore loads non-expired executed execution_ids from disk to prevent cross-restart replays.
// Fails closed (marks replayStoreCorrupted = true) if the replay file is a symlink or contains corrupt JSON.
func loadDurableReplayStore() error {
	path := replayStoreFilePath()
	if path == "" {
		return fmt.Errorf("replay store path is not configured")
	}
	if isSymlinkPath(cacheDir) || isSymlinkPath(path) {
		replayStoreMu.Lock()
		replayStoreCorrupted = true
		replayStoreMu.Unlock()
		err := fmt.Errorf("replay store path or cache directory is a symlink: %s", path)
		fmt.Printf("[AGENT SECURITY FATAL] %v\n", err)
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		replayStoreMu.Lock()
		replayStoreCorrupted = true
		replayStoreMu.Unlock()
		fmt.Printf("[AGENT SECURITY FATAL] Failed reading durable replay store %s: %v\n", path, err)
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		replayStoreMu.Lock()
		replayStoreCorrupted = true
		replayStoreMu.Unlock()
		err := fmt.Errorf("durable replay store %s is empty/truncated", path)
		fmt.Printf("[AGENT SECURITY FATAL] %v\n", err)
		return err
	}
	var diskMap map[string]int64
	if err := json.Unmarshal(raw, &diskMap); err != nil {
		replayStoreMu.Lock()
		replayStoreCorrupted = true
		replayStoreMu.Unlock()
		fmt.Printf("[AGENT SECURITY FATAL] Corrupted replay store JSON at %s: %v\n", path, err)
		return err
	}

	now := time.Now().Unix()
	cutoff := now - int64(replayEntryTTL.Seconds())

	replayStoreMu.Lock()
	defer replayStoreMu.Unlock()
	replayStoreCorrupted = false
	for id, ts := range diskMap {
		if ts >= cutoff && security.ValidExecutionIDRegex.MatchString(id) {
			executedReplayMap[id] = ts
		}
	}
	pruneReplayStoreLocked(now)
	return nil
}

func persistDurableReplayStoreLocked() error {
	path := replayStoreFilePath()
	if path == "" {
		return fmt.Errorf("replay store path is not configured")
	}
	dir := filepath.Dir(path)
	if isSymlinkPath(dir) || isSymlinkPath(path) {
		return fmt.Errorf("refusing to persist replay store through symlink: %s", path)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("failed creating replay store dir: %w", err)
	}
	raw, err := json.Marshal(executedReplayMap)
	if err != nil {
		return fmt.Errorf("failed marshaling replay store: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".replay_*.tmp")
	if err != nil {
		return fmt.Errorf("failed creating replay temp file: %w", err)
	}
	tmpName := tmp.Name()
	_, wErr := tmp.Write(raw)
	cErr := tmp.Close()
	if wErr != nil || cErr != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed writing replay temp file: write=%v close=%v", wErr, cErr)
	}
	if err := os.Chmod(tmpName, 0600); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed setting replay temp permissions: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("failed committing replay store rename: %w", err)
	}
	return nil
}

// pruneReplayStoreLocked removes expired entries (>24h) and, only if above capacity,
// evicts oldest entries that are strictly outside the ±300s active HMAC clock-skew window.
// Entries younger than 300s are NEVER evicted to prevent burst-eviction replay attacks.
func pruneReplayStoreLocked(nowUnix int64) {
	cutoff := nowUnix - int64(replayEntryTTL.Seconds())
	for id, ts := range executedReplayMap {
		if ts < cutoff {
			delete(executedReplayMap, id)
		}
	}
	activeWindowCutoff := nowUnix - security.MaxCommandClockSkewSeconds
	for len(executedReplayMap) > maxReplayEntries {
		var oldestID string
		var oldestTs int64 = 1<<62 - 1
		for id, ts := range executedReplayMap {
			if ts < activeWindowCutoff && ts < oldestTs {
				oldestTs = ts
				oldestID = id
			}
		}
		if oldestID == "" {
			// All entries are still inside the active ±300s window — do not evict.
			break
		}
		delete(executedReplayMap, oldestID)
	}
}

// tryAcquireExecutionSlot atomically reserves executionID before command execution.
// Fails closed if the replay store is corrupted, saturated with unexpired entries,
// or if executionID is already in-flight / previously executed.
func tryAcquireExecutionSlot(executionID string) (bool, string) {
	execID := strings.TrimSpace(executionID)
	if execID == "" || !security.ValidExecutionIDRegex.MatchString(execID) {
		return false, "Unauthorized execution: invalid or missing execution_id"
	}
	now := time.Now().Unix()

	replayStoreMu.Lock()
	defer replayStoreMu.Unlock()

	if replayStoreCorrupted {
		return false, "Replay protection unavailable: durable replay store is corrupted or untrusted"
	}

	pruneReplayStoreLocked(now)
	if _, active := inFlightExecutions[execID]; active {
		return false, "Replay rejected: concurrent execution_id already in flight"
	}
	if _, seen := executedReplayMap[execID]; seen {
		return false, "Replay rejected: duplicate execution_id"
	}
	if len(executedReplayMap) >= maxReplayEntries {
		return false, "Replay store saturated: refusing execution to preserve active anti-replay window"
	}
	executedReplayMap[execID] = now
	inFlightExecutions[execID] = struct{}{}
	if err := persistDurableReplayStoreLocked(); err != nil {
		delete(executedReplayMap, execID)
		delete(inFlightExecutions, execID)
		fmt.Printf("[AGENT SECURITY ERROR] Failed persisting durable replay store before execution: %v\n", err)
		return false, "Replay protection unavailable: failed persisting durable replay store"
	}
	return true, ""
}

// completeExecutionSlot releases the in-flight marker for an already durably persisted executionID.
func completeExecutionSlot(executionID string) error {
	execID := strings.TrimSpace(executionID)
	if execID == "" {
		return nil
	}
	replayStoreMu.Lock()
	delete(inFlightExecutions, execID)
	replayStoreMu.Unlock()
	return nil
}

// resetReplayStoreForTests clears replay state for isolated unit tests.
func resetReplayStoreForTests() {
	replayStoreMu.Lock()
	inFlightExecutions = make(map[string]struct{})
	executedReplayMap = make(map[string]int64)
	replayStoreCorrupted = false
	replayStoreMu.Unlock()
}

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
