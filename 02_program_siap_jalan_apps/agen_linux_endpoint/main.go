//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	AgentVersion      = "2.1.1-Go"
	AgentBuild        = "05_SIAP_DISTRIBUSI"
	CommandPort       = 10000
	IngestionPort     = 80 // Port 80 (HTTP standar) agar tidak diblokir router/firewall
	TelemetryInterval = 15 * time.Second
	bgDiagInterval    = 5 * time.Minute
)

// ── Structs ────────────────────────────────────────────────────────────────

type CommandPayload struct {
	ProtocolVersion string                 `json:"protocol_version,omitempty"`
	Command         string                 `json:"command"`
	Params          map[string]interface{} `json:"params"`
	AgentID         string                 `json:"agent_id,omitempty"`
	Target          string                 `json:"target,omitempty"`
	Timestamp       int64                  `json:"timestamp,omitempty"`
	Token           string                 `json:"token,omitempty"`
	ExecutionID     string                 `json:"execution_id,omitempty"`
	CorrelationID   string                 `json:"correlation_id,omitempty"`
	KeyVersion      int                    `json:"key_version,omitempty"`
}

type TelemetryPayload struct {
	Type          string                 `json:"type"`
	EventType     string                 `json:"event_type"`
	Status        string                 `json:"status"`
	Description   string                 `json:"description"`
	Layer         int                    `json:"layer"`
	SiteID        string                 `json:"site_id"`
	Location      string                 `json:"location"`
	PCName        string                 `json:"pc_name"`
	Agent         string                 `json:"agent"`
	IPAddress     string                 `json:"ip_address"`
	Timestamp     string                 `json:"timestamp"`
	Token         string                 `json:"token"`
	SchemaVersion string                 `json:"schema_version"`
	TraceID       string                 `json:"trace_id,omitempty"`
	SpanID        string                 `json:"span_id,omitempty"`
	CorrelationID string                 `json:"correlation_id,omitempty"`
	KeyVersion    int                    `json:"key_version,omitempty"`
	Data          map[string]interface{} `json:"data"`
}

type ModuleStatus struct {
	Name         string
	LastActive   time.Time
	RestartCount int
	IsRunning    bool
	LastRestart  time.Time
}

// ── Global vars ────────────────────────────────────────────────────────────

var (
	agentUUID   string
	agentName   string
	masterIP    = "127.0.0.1"
	companyDir  = "/etc/osi-agent"
	cacheDir    = "/var/cache/osi-agent"
	securityKey = []byte(nil) // [K-02] no default; loadSecurityKey sets this or exits.

	connectionStatus   = "CONNECTING"
	connectionStatusMu sync.RWMutex

	idempotencyCache   = make(map[string]map[string]interface{})
	idempotencyCacheMu sync.RWMutex

	modules   = map[string]*ModuleStatus{}
	modulesMu sync.RWMutex

	moduleStatus = struct {
		sync.RWMutex
		Paused bool
	}{}

	bgDiagCache map[string]interface{}
	bgDiagMu    sync.RWMutex

	backoffDelay = 5 * time.Second

	sharedHTTPClient = &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 20,
			IdleConnTimeout:     90 * time.Second,
			DisableKeepAlives:   false,
		},
	}
)

// ── Connection Status ──────────────────────────────────────────────────────

func setConnectionStatus(s string) {
	connectionStatusMu.Lock()
	defer connectionStatusMu.Unlock()
	connectionStatus = s
}

func getConnectionStatus() string {
	connectionStatusMu.RLock()
	defer connectionStatusMu.RUnlock()
	return connectionStatus
}

// ── Utility ────────────────────────────────────────────────────────────────

func fileExists(f string) bool {
	info, err := os.Stat(f)
	if os.IsNotExist(err) {
		return false
	}
	return !info.IsDir()
}

func runCommand(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("Error: %v\nOutput: %s", err, string(out))
	}
	return string(out)
}

func getLocalIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "127.0.0.1"
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

// ── Metrics ────────────────────────────────────────────────────────────────

func getCPUUsage() int {
	out := runCommand("bash", "-c", "top -bn1 | grep 'Cpu(s)' | awk '{print $2 + $4}'")
	val, _ := strconv.ParseFloat(strings.TrimSpace(out), 64)
	return int(val)
}

func getRAMUsage() int {
	out := runCommand("bash", "-c", "free -m | awk 'NR==2{printf \"%.0f\", $3*100/$2 }'")
	val, _ := strconv.Atoi(strings.TrimSpace(out))
	return val
}

func getDiskUsage() int {
	out := runCommand("bash", "-c", "df -h / | awk '$NF==\"/\"{printf \"%s\", $5}'")
	out = strings.TrimSuffix(strings.TrimSpace(out), "%")
	val, _ := strconv.Atoi(out)
	return val
}

func getStateFingerprint() string {
	fp := fmt.Sprintf("cpu:%d;ram:%d;disk:%d", getCPUUsage(), getRAMUsage(), getDiskUsage())
	h := sha256.Sum256([]byte(fp))
	return hex.EncodeToString(h[:])
}

// ── Setup ──────────────────────────────────────────────────────────────────

func loadServerIP() {
	configIPPath := filepath.Join(companyDir, "server_ip.txt")
	if fileExists(configIPPath) {
		if data, err := os.ReadFile(configIPPath); err == nil {
			if cleaned := strings.TrimSpace(string(data)); cleaned != "" {
				masterIP = cleaned
				fmt.Printf("[AGENT] Loaded Master Server IP from config: %s\n", masterIP)
				return
			}
		}
	}
	if envMaster := os.Getenv("MASTER_IP"); envMaster != "" {
		masterIP = envMaster
		fmt.Printf("[AGENT] Loaded Master Server IP from environment: %s\n", masterIP)
	} else {
		fmt.Printf("[AGENT] Using default Master Server IP: %s\n", masterIP)
	}
}

func loadOrCreateUUID() {
	_ = os.MkdirAll(companyDir, 0755)
	_ = os.MkdirAll(cacheDir, 0755)
	uuidPath := filepath.Join(companyDir, "client_uuid.txt")
	if data, err := os.ReadFile(uuidPath); err == nil {
		agentUUID = strings.TrimSpace(string(data))
	}
	if agentUUID == "" {
		agentUUID = uuid.New().String()
		_ = os.WriteFile(uuidPath, []byte(agentUUID), 0644)
	}
}

func resolveAgentName() {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown-linux-host"
	}
	agentName = fmt.Sprintf("LINUX-%s", hostname)
}

func loadSecurityKey() {
	keyPath := filepath.Join(companyDir, ".key")
	if fileExists(keyPath) {
		if data, err := os.ReadFile(keyPath); err == nil {
			cleaned := strings.Trim(strings.TrimSpace(string(data)), `"'`)
			if cleaned != "" {
				securityKey = []byte(cleaned)
				fmt.Printf("[AGENT] Loaded security key from %s\n", keyPath)
				return
			}
		}
	}
	// [K-02 / P8 fail-closed] No fallback. A shared default key is a critical
	// vulnerability — any attacker who reads the source can forge commands.
	// The agent must not start without a per-device key in companyDir.
	fmt.Fprintf(os.Stderr,
		"[AGENT FATAL] Security key not found at %s. "+
			"Run the enrollment helper to provision a per-device key before starting the agent.\n",
		keyPath)
	os.Exit(1)
}

// ── Idempotency ────────────────────────────────────────────────────────────

func saveDurableIdempotencyEntry(execID string, resp map[string]interface{}) {
	idempotencyCacheMu.Lock()
	if len(idempotencyCache) >= maxReplayEntries {
		for k := range idempotencyCache {
			delete(idempotencyCache, k)
			if len(idempotencyCache) < maxReplayEntries {
				break
			}
		}
	}
	idempotencyCache[execID] = resp
	idempotencyCacheMu.Unlock()
}

func main() {
	fmt.Println("================================================")
	fmt.Println("  OSI AI Linux PC Health Agent 2.0.0-Go")
	fmt.Println("  Build: 05_SIAP_DISTRIBUSI")
	fmt.Println("================================================")

	_ = os.MkdirAll(companyDir, 0700)
	_ = os.MkdirAll(cacheDir, 0700)

	loadOrCreateUUID()
	loadServerIP()
	resolveAgentName()
	loadSecurityKey()
	_ = loadDurableReplayStore()
	loadAgentCapabilities()

	fmt.Printf("[AGENT] Linux Agent %s running. UUID: %s\n", AgentVersion, agentUUID)

	go runWatchdog()

	select {} // Block forever
}
