//go:build windows

package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// startCommandServer listens for incoming TCP commands from Orchestrator
func startCommandServer() {
	listener, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", CommandPort))
	if err != nil {
		fmt.Printf("[AGENT ERROR] Failed to start command server: %v\n", err)
		return
	}
	defer listener.Close()

	// Watchdog heartbeat ticker for Remote Launcher
	go func() {
		for {
			TouchModule("Remote Launcher")
			time.Sleep(10 * time.Second)
		}
	}()

	fmt.Printf("[AGENT] Command Server listening on TCP port %d\n", CommandPort)
	for {
		conn, err := listener.Accept()
		if err != nil {
			continue
		}
		go handleCommandConnection(conn)
	}
}

func getStateFingerprint() string {
	cpu := getCPUUsage()
	ram := getRAMUsage()
	disk := getDiskUsage()
	fingerprint := fmt.Sprintf("cpu:%d;ram:%d;disk:%d", cpu, ram, disk)
	h := sha256.Sum256([]byte(fingerprint))
	return hex.EncodeToString(h[:])
}

func signAttestation(execID, cmd, preHash, postHash, nonce string) string {
	msg := fmt.Sprintf("%s:%s:%s:%s:%s", execID, cmd, preHash, postHash, nonce)
	key := securityKey // [K-01] no literal fallback; agent exits at start without a key
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}

func handleCommandConnection(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	reader := bufio.NewReader(conn)
	data, err := reader.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return
	}

	var payload CommandPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		sendJSONResponse(conn, map[string]interface{}{"status": "error", "message": "Invalid JSON format"})
		return
	}

	// Enforce cryptographic token verification for ALL connections (no local bypass)
	if ok, errMsg := verifyCommandHMAC(securityKey, payload.Command, payload.Timestamp, payload.ExecutionID, payload.Params, payload.Token); !ok {
		sendJSONResponse(conn, map[string]interface{}{
			"status":  "error",
			"message": errMsg,
		})
		return
	}

	// Fix P0.2: Durable idempotency check — memory first, then file-backed
	if payload.ExecutionID != "" {
		// Fast path: memory cache
		idempotencyCacheMu.RLock()
		cachedResp, exists := idempotencyCache[payload.ExecutionID]
		idempotencyCacheMu.RUnlock()
		if exists {
			fmt.Printf("[AGENT IDEMPOTENCY] Duplicate execution_id=%s cmd=%s — memory hit\n",
				payload.ExecutionID, payload.Command)
			sendJSONResponse(conn, cachedResp)
			return
		}
	}

	preStateHash := getStateFingerprint()

	response := executeAgentCommand(payload.Command, payload.Params)

	postStateHash := getStateFingerprint()

	if payload.ExecutionID != "" {
		nonce := fmt.Sprintf("%d_%d", time.Now().UnixNano(), time.Now().Unix())
		signature := signAttestation(payload.ExecutionID, payload.Command, preStateHash, postStateHash, nonce)
		response["attestation"] = map[string]interface{}{
			"pre_state_hash":  preStateHash,
			"post_state_hash": postStateHash,
			"nonce":           nonce,
			"signature":       signature,
		}
	}

	// Fix P0.2: Write to durable idempotency registry (memory + file)
	if payload.ExecutionID != "" {
		saveDurableIdempotencyEntry(payload.ExecutionID, response)
	}

	sendJSONResponse(conn, response)
}

func sendJSONResponse(conn net.Conn, resp interface{}) {
	bytes, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = conn.Write(append(bytes, '\n'))
}

// Fix P0.2: Durable Idempotency Cache Helpers
func loadDurableIdempotencyCache() {
	if idempotencyFile == "" {
		return
	}
	data, err := os.ReadFile(idempotencyFile)
	if err != nil {
		if !os.IsNotExist(err) {
			fmt.Printf("[AGENT IDEMPOTENCY ERROR] Failed to read cache file: %v\n", err)
		}
		return
	}
	idempotencyCacheMu.Lock()
	defer idempotencyCacheMu.Unlock()
	if err := json.Unmarshal(data, &idempotencyCache); err != nil {
		fmt.Printf("[AGENT IDEMPOTENCY ERROR] Failed to unmarshal cache: %v\n", err)
		idempotencyCache = make(map[string]map[string]interface{})
	} else {
		fmt.Printf("[AGENT IDEMPOTENCY] Loaded %d cached executions from disk\n", len(idempotencyCache))
	}
}

func saveDurableIdempotencyEntry(execID string, response map[string]interface{}) {
	idempotencyCacheMu.Lock()
	defer idempotencyCacheMu.Unlock()

	if len(idempotencyCache) >= 2000 {
		idempotencyCache = make(map[string]map[string]interface{})
		fmt.Println("[AGENT IDEMPOTENCY] Memory cache size cap 2000 reached, flushing cache")
	}

	idempotencyCache[execID] = response

	if idempotencyFile == "" {
		return
	}

	data, err := json.Marshal(idempotencyCache)
	if err != nil {
		fmt.Printf("[AGENT IDEMPOTENCY ERROR] Failed to marshal cache: %v\n", err)
		return
	}

	err = os.WriteFile(idempotencyFile, data, 0644)
	if err != nil {
		fmt.Printf("[AGENT IDEMPOTENCY ERROR] Failed to write cache to file: %v\n", err)
	}
}

// ── CAPABILITY MANIFEST LOGIC ──

type CapabilityDef struct {
	Cmd      string   `json:"cmd"`
	Args     []string `json:"args"`
	PreCheck []string `json:"pre_check,omitempty"`
}

var (
	agentCapabilities = make(map[string]CapabilityDef)
	capabilitiesMu    sync.RWMutex
)

func loadAgentCapabilities() {
	manifestPath := filepath.Join(companyDir, "config", "capabilities.json")
	_ = os.MkdirAll(filepath.Join(companyDir, "config"), 0755)

	if !fileExists(manifestPath) {
		// Default Manifest for Windows Agent
		defaultCaps := map[string]CapabilityDef{
			"FLUSH_DNS":    {Cmd: "ipconfig", Args: []string{"/flushdns"}},
			"RESTART_NATS": {Cmd: "cmd", Args: []string{"/c", "net stop nats-server && net start nats-server"}},
			"RESTART_SPOOLER": {
				Cmd:      "cmd",
				Args:     []string{"/c", "net stop Spooler && net start Spooler"},
				PreCheck: []string{"sc", "query", "Spooler"},
			},
			"CLEAR_SPOOLER": {
				Cmd:      "cmd",
				Args:     []string{"/c", "net stop Spooler && del /Q /F /S \"%systemroot%\\System32\\Spool\\Printers\\*.*\" && net start Spooler"},
				PreCheck: []string{"sc", "query", "Spooler"},
			},
			// Sprint T Diagnostic Whitelist for AI Incident Commander
			"TRACERT":      {Cmd: "tracert", Args: []string{"-d", "-w", "500", "{target}"}}, // Replace {target} at runtime
			"PING":         {Cmd: "ping", Args: []string{"-n", "4", "-w", "500", "{target}"}},
			"ARP":          {Cmd: "arp", Args: []string{"-a"}},
			"NETSTAT":      {Cmd: "netstat", Args: []string{"-ano"}},
			"NSLOOKUP":     {Cmd: "nslookup", Args: []string{"{target}"}},
			"ROUTE_PRINT":  {Cmd: "route", Args: []string{"print"}},
			"GET_EVENTLOG": {Cmd: "powershell", Args: []string{"-Command", "Get-WinEvent -LogName System -MaxEvents 50"}},
		}
		data, _ := json.MarshalIndent(defaultCaps, "", "  ")
		_ = os.WriteFile(manifestPath, data, 0644)

		capabilitiesMu.Lock()
		agentCapabilities = defaultCaps
		capabilitiesMu.Unlock()
		fmt.Println("[AGENT] Created default capabilities.json manifest.")
		return
	}

	data, err := os.ReadFile(manifestPath)
	if err == nil {
		var caps map[string]CapabilityDef
		if err := json.Unmarshal(data, &caps); err == nil {
			capabilitiesMu.Lock()
			agentCapabilities = caps
			capabilitiesMu.Unlock()
			fmt.Printf("[AGENT] Loaded %d capabilities from manifest.\n", len(caps))
		}
	}
}
