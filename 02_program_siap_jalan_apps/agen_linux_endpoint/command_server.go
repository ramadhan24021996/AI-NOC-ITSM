//go:build linux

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

func startCommandServer() {
	listener, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", CommandPort))
	if err != nil {
		fmt.Printf("[AGENT ERROR] Failed to start command server: %v\n", err)
		return
	}
	defer listener.Close()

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

var commandExecutor = executeAgentCommand

func handleCommandConnection(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	limited := io.LimitReader(conn, maxCommandPayloadBytes+1)
	reader := bufio.NewReader(limited)
	data, err := reader.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return
	}
	if len(data) > maxCommandPayloadBytes {
		resp, _ := json.Marshal(map[string]interface{}{"status": "error", "message": "Payload exceeds maximum allowed size"})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}

	var payload CommandPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		resp, _ := json.Marshal(map[string]interface{}{"status": "error", "message": "Invalid JSON format"})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}

	// 1. Enforce strict canonical v2 cryptographic HMAC verification FIRST for ALL connections (no loopback bypass, no legacy fallback)
	if ok, errMsg := verifyCommandHMAC(securityKey, payload); !ok {
		resp, _ := json.Marshal(map[string]interface{}{
			"status":  "error",
			"message": errMsg,
		})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}

	// 2. Enforce agent identity binding and target consistency
	if ok, errMsg := validateCommandEnvelope(payload, agentName); !ok {
		resp, _ := json.Marshal(map[string]interface{}{
			"status":  "error",
			"message": errMsg,
		})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}

	// 3. Atomic bounded + persistent replay protection (rejects duplicate & concurrent in-flight execution_id)
	if ok, errMsg := tryAcquireExecutionSlot(payload.ExecutionID); !ok {
		resp, _ := json.Marshal(map[string]interface{}{
			"status":  "error",
			"message": errMsg,
		})
		_, _ = conn.Write(append(resp, '\n'))
		return
	}
	defer func() {
		_ = completeExecutionSlot(payload.ExecutionID)
	}()

	preHash := getStateFingerprint()
	response := commandExecutor(payload.Command, payload.Params)
	postHash := getStateFingerprint()

	if payload.ExecutionID != "" {
		nonce := fmt.Sprintf("%d", time.Now().UnixNano())
		msg := fmt.Sprintf("%s:%s:%s:%s:%s", payload.ExecutionID, payload.Command, preHash, postHash, nonce)
		mac := hmac.New(sha256.New, securityKey)
		mac.Write([]byte(msg))
		response["attestation"] = map[string]interface{}{
			"pre_state_hash":  preHash,
			"post_state_hash": postHash,
			"nonce":           nonce,
			"signature":       hex.EncodeToString(mac.Sum(nil)),
		}
		saveDurableIdempotencyEntry(payload.ExecutionID, response)
	}

	respBytes, _ := json.Marshal(response)
	_, _ = conn.Write(append(respBytes, '\n'))
}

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

	// Default Manifest for Linux Agent (includes standard AI Orchestrator & Portal Playbooks)
	defaultCaps := map[string]CapabilityDef{
		"FLUSH_DNS":                       {Cmd: "bash", Args: []string{"-c", "systemctl restart systemd-resolved || /etc/init.d/nscd restart"}},
		"RESTART_NATS":                    {Cmd: "systemctl", Args: []string{"restart", "nats-server"}},
		"CLEAR_SPOOLER":                   {Cmd: "bash", Args: []string{"-c", "cancel -a -x 2>/dev/null || true; systemctl restart cups 2>/dev/null || true"}},
		"RESTART_SPOOLER":                 {Cmd: "systemctl", Args: []string{"restart", "cups"}},
		"SERVICE_RESTART":                 {Cmd: "systemctl", Args: []string{"restart", "{target}"}},
		"RESTART_SERVICE":                 {Cmd: "systemctl", Args: []string{"restart", "{target}"}},
		"EXECUTE_PLAYBOOK_L3_ROUTE_FLUSH": {Cmd: "ip", Args: []string{"route", "flush", "cache"}},
		"RELEASE_DHCP_LEASE":              {Cmd: "bash", Args: []string{"-c", "dhclient -r && dhclient || systemctl restart NetworkManager"}},
		"COLLECT_METRICS":                 {Cmd: "bash", Args: []string{"-c", "uptime && free -m && df -h /"}},
		"IPCONFIG":                        {Cmd: "ip", Args: []string{"a"}},
		"SHOW_ROUTE":                      {Cmd: "ip", Args: []string{"route"}},
		// Sprint T Diagnostic Whitelist for AI Incident Commander
		"TRACEROUTE": {Cmd: "traceroute", Args: []string{"{target}"}},
		"PING":       {Cmd: "ping", Args: []string{"-c", "4", "-W", "2", "{target}"}},
		"ARP":        {Cmd: "arp", Args: []string{"-n"}},
		"NETSTAT":    {Cmd: "netstat", Args: []string{"-tulpn"}},
		"NSLOOKUP":   {Cmd: "nslookup", Args: []string{"{target}"}},
		"JOURNALCTL": {Cmd: "journalctl", Args: []string{"-n", "50", "--no-pager"}},
		"DMESG":      {Cmd: "dmesg", Args: []string{"|", "tail", "-n", "50"}},
	}

	if !fileExists(manifestPath) {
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
			for k, v := range defaultCaps {
				if _, exists := caps[k]; !exists {
					caps[k] = v
				}
			}
			capabilitiesMu.Lock()
			agentCapabilities = caps
			capabilitiesMu.Unlock()
			fmt.Printf("[AGENT] Loaded %d capabilities from manifest.\n", len(caps))
		}
	}
}
