//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"golang.org/x/sys/windows/svc"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	AgentVersion      = "2.1.1"
	CommandPort       = 10000
	IngestionPort     = 80   // Port HTTP standar agar tidak diblokir firewall
	IngestionPortAlt  = 8099 // Port alternatif (dashboard+nginx)
	TelemetryInterval = 15 * time.Second
)

// CommandPayload represents incoming Orchestrator TCP commands
type CommandPayload struct {
	Command     string                 `json:"command"`
	Params      map[string]interface{} `json:"params"`
	Timestamp   int64                  `json:"timestamp,omitempty"`
	Token       string                 `json:"token,omitempty"`
	ExecutionID string                 `json:"execution_id,omitempty"` // Phase 1: idempotency key
}

// TelemetryPayload represents the aggregated telemetry packet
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
	Data          map[string]interface{} `json:"data"`
}

// --- NATIVE CHAOS CONTROLLER ---
type ChaosState struct {
	RunID      string `json:"run_id"`
	Experiment string `json:"experiment"`
	Mode       string `json:"mode"`
	TTLSec     int    `json:"ttl"`
	ExpiresAt  string `json:"expires_at"`
	Nonce      string `json:"nonce"`
	AgentID    string `json:"agent_id"`
	ApprovedBy string `json:"approved_by"`
	Signature  string `json:"signature"`
	Status     string `json:"status"` // PREPARING, ACTIVE, RESTORING, NORMAL
	TraceID    string `json:"trace_id"`
}

var (
	chaosState     *ChaosState
	chaosStateMu   sync.RWMutex
	chaosTimer     *time.Timer
	chaosStateFile string
)

func persistChaosState() {
	chaosStateMu.RLock()
	defer chaosStateMu.RUnlock()
	if chaosStateFile != "" {
		if chaosState == nil || chaosState.Status == "NORMAL" || chaosState.Status == "" {
			_ = os.Remove(chaosStateFile)
		} else {
			bytes, _ := json.Marshal(chaosState)
			_ = os.WriteFile(chaosStateFile, bytes, 0644)
		}
	}
}

func loadChaosState() {
	if chaosStateFile != "" && fileExists(chaosStateFile) {
		bytes, err := os.ReadFile(chaosStateFile)
		if err == nil {
			var state ChaosState
			if err := json.Unmarshal(bytes, &state); err == nil {
				chaosStateMu.Lock()
				chaosState = &state
				chaosStateMu.Unlock()

				// Evaluate expiration
				expiresAt, err := time.Parse(time.RFC3339, state.ExpiresAt)
				if err != nil || time.Now().After(expiresAt) {
					fmt.Printf("[CHAOS] Found expired persisted state %s, triggering rollback\n", state.RunID)
					triggerChaosRollback()
				} else {
					fmt.Printf("[CHAOS] Restoring active chaos state %s (Expires: %s)\n", state.RunID, state.ExpiresAt)
					duration := time.Until(expiresAt)
					chaosStateMu.Lock()
					chaosTimer = time.AfterFunc(duration, triggerChaosRollback)
					chaosStateMu.Unlock()
				}
			}
		}
	}
}

func triggerChaosRollback() {
	chaosStateMu.Lock()
	if chaosState == nil {
		chaosStateMu.Unlock()
		return
	}
	runID := chaosState.RunID
	experiment := chaosState.Experiment
	traceID := chaosState.TraceID
	chaosState.Status = "RESTORING"
	chaosStateMu.Unlock()
	persistChaosState()

	emitChaosEvent("CHAOS_ROLLBACK", runID, experiment, traceID, "Time limit reached or agent restarted")

	// Revert the fault
	if experiment == "heartbeat_loss" {
		moduleStatus.Lock()
		moduleStatus.Paused = false
		moduleStatus.Unlock()
	}

	chaosStateMu.Lock()
	chaosState.Status = "NORMAL"
	chaosStateMu.Unlock()
	persistChaosState()

	emitChaosEvent("CHAOS_STOPPED", runID, experiment, traceID, "Fault reverted successfully")
}

func emitChaosEvent(eventType, runID, experiment, traceID, details string) {
	payload := map[string]interface{}{
		"pc_name":    agentName,
		"severity":   "high",
		"type":       eventType,
		"run_id":     runID,
		"experiment": experiment,
		"trace_id":   traceID,
		"details":    details,
		"timestamp":  time.Now().Unix(),
	}
	go sendHTTPEvent("/issues", payload)
}

// -----------------------------

// Fix P0.2: Durable Idempotency Registry — dual-layer: memory (speed) + file (durability).
// Survives agent crash and restart — eliminates split-brain with server DB registry.
// File: {cacheDir}/idempotency.json (TTL: 24h, max 2000 entries)
var (
	idempotencyCache   = make(map[string]map[string]interface{})
	idempotencyCacheMu sync.RWMutex
	idempotencyFile    string // set after cacheDir is initialized
)

var (
	agentUUID   string
	agentName   string
	masterIP    = "127.0.0.1"
	companyDir  string
	cacheDir    string
	securityKey = []byte(nil) // [K-02] no default; loadSecurityKey sets this or exits.

	// bgDiagCache stores the latest background diagnostics result
	bgDiagCache map[string]interface{}
	bgDiagMu    sync.RWMutex

	// bgDiagInterval is how often background diagnostics run
	bgDiagInterval = 5 * time.Minute

	moduleStatus = struct {
		sync.RWMutex
		LastActive map[string]time.Time
		Paused     bool
	}{
		LastActive: make(map[string]time.Time),
	}
	connectionStatus   = "CONNECTING"
	connectionStatusMu sync.RWMutex
	backoffDelay       = 5 * time.Second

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

func getConnectionStatus() string {
	connectionStatusMu.RLock()
	defer connectionStatusMu.RUnlock()
	return connectionStatus
}

func setConnectionStatus(status string) {
	connectionStatusMu.Lock()
	defer connectionStatusMu.Unlock()
	connectionStatus = status
}

type agentService struct{}

func (m *agentService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (ssec bool, errno uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	go runWatchdog()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			return
		default:
			fmt.Printf("[SERVICE] Unexpected control request: %d\n", c.Cmd)
		}
	}
	return
}

func loadServerIP() {
	configIPPath := filepath.Join(companyDir, "config", "server_ip.txt")
	if fileExists(configIPPath) {
		if data, err := os.ReadFile(configIPPath); err == nil {
			cleaned := strings.TrimSpace(string(data))
			if cleaned != "" {
				masterIP = cleaned
				fmt.Printf("[AGENT] Loaded Master Server IP from config: %s\n", masterIP)
				return
			}
		}
	}
	// Environment variable fallback
	if envMaster := os.Getenv("MASTER_IP"); envMaster != "" {
		masterIP = envMaster
		fmt.Printf("[AGENT] Loaded Master Server IP from environment: %s\n", masterIP)
	} else {
		fmt.Printf("[AGENT] Using default Master Server IP: %s\n", masterIP)
	}
}

func main() {
	setupDirectories()
	loadOrCreateUUID()
	loadServerIP()
	resolveAgentName()
	loadSecurityKey()
	loadAgentCapabilities()

	isService, err := svc.IsWindowsService()
	if err != nil {
		fmt.Printf("[AGENT ERROR] Failed to check for Windows Service: %v\n", err)
		isService = false
	}

	if isService {
		err = svc.Run("OSI AI Agent", &agentService{})
		if err != nil {
			fmt.Printf("[AGENT ERROR] Service run failed: %v\n", err)
		}
	} else {
		fmt.Println("[AGENT] Running in interactive command line mode.")
		go runWatchdog()
		fmt.Printf("[AGENT] OSI AI PC Health Agent %s running. UUID: %s\n", AgentVersion, agentUUID)
		select {}
	}
}

func setupDirectories() {
	programData := os.Getenv("PROGRAMDATA")
	if programData == "" {
		programData = `C:\ProgramData`
	}
	companyDir = filepath.Join(programData, "Company", "PC Health Agent")
	cacheDir = filepath.Join(companyDir, "cache")
	_ = os.MkdirAll(cacheDir, 0755)
	idempotencyFile = filepath.Join(cacheDir, "idempotency.json")
	chaosStateFile = filepath.Join(cacheDir, "chaos_state.json")
	loadDurableIdempotencyCache()
	loadChaosState()
}

type ModuleStatus struct {
	Name         string
	LastActive   time.Time
	RestartCount int
	IsRunning    bool
	LastRestart  time.Time
}

var (
	modules   = map[string]*ModuleStatus{}
	modulesMu sync.RWMutex
)
