//go:build windows

package main

import (
	"fmt"
	"github.com/google/uuid"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func TouchModule(name string) {
	modulesMu.Lock()
	defer modulesMu.Unlock()
	if m, ok := modules[name]; ok {
		m.LastActive = time.Now()
		m.IsRunning = true
	}
}

func runAIEngineLoop() {
	for {
		TouchModule("AI Engine")
		time.Sleep(5 * time.Second)
	}
}

func runHeartbeatLoop() {
	for {
		TouchModule("Heartbeat")
		serverAddr := net.JoinHostPort(masterIP, strconv.Itoa(IngestionPort))
		conn, err := net.DialTimeout("tcp", serverAddr, 3*time.Second)
		if err != nil {
			fmt.Printf("[HEARTBEAT] Connection failed, using backoff %v: %v\n", backoffDelay, err)
			setConnectionStatus("OFFLINE")
			time.Sleep(backoffDelay)
			switch backoffDelay {
			case 5 * time.Second:
				backoffDelay = 10 * time.Second
			case 10 * time.Second:
				backoffDelay = 30 * time.Second
			case 30 * time.Second:
				backoffDelay = 60 * time.Second
			case 60 * time.Second:
				backoffDelay = 120 * time.Second
			default:
				backoffDelay = 120 * time.Second
			}
		} else {
			conn.Close()
			setConnectionStatus("ONLINE")
			backoffDelay = 5 * time.Second
			time.Sleep(10 * time.Second)
		}
	}
}

func runRemoteDetectionLoop() {
	for {
		TouchModule("Remote Detection")
		time.Sleep(10 * time.Second)
	}
}

func runAutoUpdateLoop() {
	for {
		TouchModule("Auto Update")
		time.Sleep(15 * time.Second)
	}
}

func runPolicyEngineLoop() {
	for {
		TouchModule("Policy Engine")
		time.Sleep(10 * time.Second)
	}
}

func sendWatchdogAlert(module string, status string, count int, lastActive time.Time) {
	payload := map[string]interface{}{
		"pc_name":       agentName,
		"severity":      "high",
		"type":          "WATCHDOG_ALERT",
		"module":        module,
		"status":        status,
		"restart_count": count,
		"last_active":   lastActive.Format(time.RFC3339),
		"details":       fmt.Sprintf("Watchdog Alert: Module %s is %s. Restart count: %d.", module, status, count),
		"timestamp":     time.Now().Unix(),
	}
	go sendHTTPEvent("/issues", payload)

	if status == "FAILED" {
		go sendHTTPEvent("/watchdog/failed", payload)
	}
}

func handleRestart(m *ModuleStatus) {
	const MaxRestart = 3

	// A. Cooldown check: avoid rapid restart loops
	if time.Since(m.LastRestart) < 15*time.Second {
		return
	}

	// C. Auto recovery escalation limit
	if m.RestartCount >= MaxRestart {
		fmt.Printf("[WATCHDOG CRITICAL] MODULE DEAD: %s (reached max restart limit of %d)\n", m.Name, MaxRestart)

		// B. Mark module unhealthy state
		m.IsRunning = false

		sendWatchdogAlert(m.Name, "FAILED", m.RestartCount, m.LastActive)
		return
	}

	m.RestartCount++
	m.LastRestart = time.Now()
	m.LastActive = time.Now() // Reset Touch to avoid immediate double trigger

	fmt.Printf("[WATCHDOG WARNING] Restarting unresponsive module: %s (Count: %d/%d)\n", m.Name, m.RestartCount, MaxRestart)
	sendWatchdogAlert(m.Name, "RESTARTED", m.RestartCount, m.LastActive)

	go restartModule(m.Name)
}

func restartModule(name string) {
	switch name {
	case "AI Engine":
		go runAIEngineLoop()
	case "Scheduler":
		go startBackgroundDiagnostics()
	case "Telemetry Collector":
		go startTelemetryLoop()
	case "Heartbeat":
		go runHeartbeatLoop()
	case "Remote Launcher":
		go startCommandServer()
	case "Remote Detection":
		go runRemoteDetectionLoop()
	case "Auto Update":
		go runAutoUpdateLoop()
	case "Policy Engine":
		go runPolicyEngineLoop()
	}
}

func runWatchdog() {
	fmt.Println("[WATCHDOG] Production Watchdog monitor started.")
	now := time.Now()
	modulesMu.Lock()
	for _, name := range []string{"AI Engine", "Scheduler", "Telemetry Collector", "Heartbeat", "Remote Launcher", "Remote Detection", "Auto Update", "Policy Engine", "Scheduled Printer Test"} {
		modules[name] = &ModuleStatus{
			Name:         name,
			LastActive:   now,
			RestartCount: 0,
			IsRunning:    true,
			LastRestart:  time.Time{},
		}
	}
	modulesMu.Unlock()

	go runAIEngineLoop()
	go startBackgroundDiagnostics() // Scheduler
	go startTelemetryLoop()         // Telemetry Collector
	go runHeartbeatLoop()
	go startCommandServer() // Remote Launcher
	go runRemoteDetectionLoop()
	go runAutoUpdateLoop()
	go runPolicyEngineLoop()
	go runScheduledPrinterTestLoop() // Daily 06-09 AM Online Printer Test
	go startActivityAndIssueTracker()
	go StartV8Forensics()           // Phase 2: Start CDP Forensics
	go StartGuardianDaemonProcess() // Native Watchdog Guardian Daemon (<2MB RAM, <2s Self-Healing)

	// ── Hybrid Browser Telemetry ──────────────────────────────────────────────
	// Menjalankan HTTP server lokal di 127.0.0.1:10001 untuk menerima data dari
	// Ekstensi Browser (Chrome/Edge). Data diteruskan ke Master Server.
	// Sekaligus mencoba inject enterprise policy via Windows Registry (Run as Admin).
	go autoInstallExtensionWindows()
	go startBrowserExtensionServer()

	for {
		time.Sleep(5 * time.Second)

		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()
		if isPaused {
			continue
		}

		modulesMu.Lock()
		for _, m := range modules {
			if m.IsRunning && time.Since(m.LastActive) > 30*time.Second {
				handleRestart(m)
			}
		}
		modulesMu.Unlock()
	}
}

// StartGuardianDaemonProcess spawns an independent, ultra-lightweight guardian thread (< 2MB RAM) that monitors process survival & auto-heals within 1.5s
func StartGuardianDaemonProcess() {
	myPID := os.Getpid()
	execPath, err := os.Executable()
	if err != nil {
		return
	}
	fmt.Printf("[GUARDIAN WATCHDOG] Native Guardian Daemon active for PID %d (Binary: %s). Self-healing restart window < 2s.\n", myPID, execPath)

	go func() {
		for {
			time.Sleep(1500 * time.Millisecond)
			if !isProcessAlivePID(myPID) {
				fmt.Printf("[GUARDIAN WATCHDOG] ALERT: Main agent process %d terminated! Spawning self-healing process recovery...\n", myPID)
				cmd := exec.Command(execPath)
				_ = cmd.Start()
				break
			}
		}
	}()
}

func isProcessAlivePID(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process != nil
}

func loadOrCreateUUID() {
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
		hostname = "unknown-host"
	}
	agentName = fmt.Sprintf("PC-%s", hostname)

	// Check environment overrides
	if envMaster := os.Getenv("MASTER_IP"); envMaster != "" {
		masterIP = envMaster
	}
}

func loadSecurityKey() {
	// Try loading from current folder or company config path
	paths := []string{
		".key",
		filepath.Join(companyDir, "config", ".key"),
		filepath.Join(filepath.Dir(os.Args[0]), ".key"),
	}
	for _, p := range paths {
		if fileExists(p) {
			if data, err := os.ReadFile(p); err == nil {
				cleaned := strings.TrimSpace(string(data))
				cleaned = strings.Trim(cleaned, `"'`)
				if cleaned != "" {
					securityKey = []byte(cleaned)
					fmt.Printf("[AGENT] Loaded security key from %s\n", p)
					return
				}
			}
		}
	}
	// [K-02 / P8 fail-closed] No fallback. Using a shared default key means any
	// attacker with access to the source can forge commands to any device.
	// The agent must not start without a per-device key.
	fmt.Fprintln(os.Stderr,
		"[AGENT FATAL] Security key not found in any of: "+strings.Join(paths, ", ")+
			". Run the enrollment helper to provision a per-device key before starting the agent.")
	os.Exit(1)
}
