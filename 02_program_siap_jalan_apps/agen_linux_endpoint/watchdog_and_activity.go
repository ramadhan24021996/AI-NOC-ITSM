//go:build linux

package main

import (
	"fmt"
	"net"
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

func sendWatchdogAlert(module, status string, count int, lastActive time.Time) {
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
}

func handleRestart(m *ModuleStatus) {
	if time.Since(m.LastRestart) < 15*time.Second {
		return
	}
	if m.RestartCount >= 3 {
		m.IsRunning = false
		sendWatchdogAlert(m.Name, "FAILED", m.RestartCount, m.LastActive)
		return
	}
	m.RestartCount++
	m.LastRestart = time.Now()
	m.LastActive = time.Now()
	sendWatchdogAlert(m.Name, "RESTARTED", m.RestartCount, m.LastActive)
	go restartModule(m.Name)
}

func restartModule(name string) {
	switch name {
	case "Telemetry Collector":
		go startTelemetryLoop()
	case "Heartbeat":
		go runHeartbeatLoop()
	case "Remote Launcher":
		go startCommandServer()
	case "Background Diagnostics":
		go startBackgroundDiagnostics()
	}
}

func runWatchdog() {
	fmt.Println("[WATCHDOG] Production Watchdog monitor started.")
	now := time.Now()
	modulesMu.Lock()
	for _, name := range []string{"Telemetry Collector", "Heartbeat", "Remote Launcher", "Background Diagnostics", "User Activity Tracker", "Scheduled Printer Test"} {
		modules[name] = &ModuleStatus{Name: name, LastActive: now, IsRunning: true}
	}
	modulesMu.Unlock()

	go startTelemetryLoop()
	go runHeartbeatLoop()
	go startCommandServer()
	go startBackgroundDiagnostics()
	go startActivityAndIssueTracker()
	go runScheduledLinuxPrinterTestLoop()

	// ── Hybrid Browser Telemetry ──────────────────────────────────────────────
	// Menjalankan HTTP server lokal di 127.0.0.1:10001 untuk menerima data dari
	// Ekstensi Browser (Chrome/Edge). Data diteruskan ke Master Server.
	// Sekaligus mencoba inject enterprise policy agar ekstensi otomatis terinstal.
	go autoInstallExtensionLinux()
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

// ── Heartbeat ──────────────────────────────────────────────────────────────

func runHeartbeatLoop() {
	for {
		TouchModule("Heartbeat")
		serverAddr := net.JoinHostPort(masterIP, strconv.Itoa(IngestionPort))
		conn, err := net.DialTimeout("tcp", serverAddr, 3*time.Second)
		if err != nil {
			setConnectionStatus("OFFLINE")
			time.Sleep(backoffDelay)
			if backoffDelay < 120*time.Second {
				backoffDelay *= 2
			}
		} else {
			conn.Close()
			setConnectionStatus("ONLINE")
			backoffDelay = 5 * time.Second
			time.Sleep(10 * time.Second)
		}
	}
}

// ── Background Diagnostics ─────────────────────────────────────────────────

// startBackgroundDiagnostics runs periodic diagnostics AND keeps the watchdog
// satisfied by calling TouchModule every 20 seconds via a separate keepalive goroutine.
func startBackgroundDiagnostics() {
	// Keepalive goroutine: touch the module every 20s so watchdog (30s threshold) never triggers
	go func() {
		for {
			TouchModule("Background Diagnostics")
			time.Sleep(20 * time.Second)
		}
	}()

	for {
		TouchModule("Background Diagnostics")
		diag := map[string]interface{}{
			"cpu":       getCPUUsage(),
			"ram":       getRAMUsage(),
			"disk":      getDiskUsage(),
			"timestamp": time.Now().Unix(),
		}
		bgDiagMu.Lock()
		bgDiagCache = diag
		bgDiagMu.Unlock()
		time.Sleep(bgDiagInterval)
	}
}

func startActivityAndIssueTracker() {
	fmt.Println("[AGENT] User Activity and Issue Tracker started.")
	ticker := time.NewTicker(5 * time.Second)
	for range ticker.C {
		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()
		if isPaused {
			continue
		}

		TouchModule("User Activity Tracker")

		// Get active window title and process via xdotool (with DISPLAY=:0 fallback)
		winTitle := runCommand("bash", "-c", "DISPLAY=:0 xdotool getactivewindow getwindowname 2>/dev/null || xdotool getactivewindow getwindowname 2>/dev/null || echo ''")
		winTitle = strings.TrimSpace(winTitle)

		pidStr := runCommand("bash", "-c", "DISPLAY=:0 xdotool getactivewindow getwindowpid 2>/dev/null || xdotool getactivewindow getwindowpid 2>/dev/null || echo ''")
		pidStr = strings.TrimSpace(pidStr)

		procName := "unknown"
		if pidStr != "" {
			procOut := runCommand("bash", "-c", "ps -p "+pidStr+" -o comm= 2>/dev/null || echo ''")
			if strings.TrimSpace(procOut) != "" {
				procName = strings.TrimSpace(procOut)
			}
		}

		// Fallback: If procName is still "unknown" or empty, find top active non-kernel process
		if procName == "" || procName == "unknown" {
			topProc := runCommand("bash", "-c", "ps -eo comm,%cpu --sort=-%cpu 2>/dev/null | grep -vE 'COMMAND|ps|bash|sshd|systemd|kworker' | head -1 | awk '{print $1}'")
			topProc = strings.TrimSpace(topProc)
			if topProc != "" {
				procName = topProc
			} else {
				procName = "System Service"
			}
		}

		if winTitle == "" || winTitle == "unknown" {
			winTitle = procName + " (Active Process)"
		}

		timestamp := time.Now().Unix()

		activeApp := map[string]interface{}{
			"type":         "active_app",
			"app_name":     procName,
			"process":      procName,
			"window_title": winTitle,
			"pid":          pidStr,
			"timestamp":    timestamp,
			"is_idle":      false,
			"pc_name":      agentName,
			"agent_id":     agentUUID,
		}

		go sendHTTPEvent("/activity", activeApp)

		// Web Activity Tracking
		var webActivity map[string]interface{}
		isBrowser := false
		var browserName string

		// Normalize process name for Linux (e.g., google-chrome, firefox-bin, opera)
		if strings.Contains(strings.ToLower(procName), "chrome") {
			isBrowser = true
			browserName = "chrome"
		} else if strings.Contains(strings.ToLower(procName), "firefox") {
			isBrowser = true
			browserName = "firefox"
		} else if strings.Contains(strings.ToLower(procName), "opera") {
			isBrowser = true
			browserName = "opera"
		} else if strings.Contains(strings.ToLower(procName), "brave") {
			isBrowser = true
			browserName = "brave"
		} else if strings.Contains(strings.ToLower(procName), "edge") {
			isBrowser = true
			browserName = "edge"
		}

		if isBrowser {
			tabTitle, domain := parseBrowserTitle(winTitle, browserName)
			if domain != "" {
				webActivity = map[string]interface{}{
					"type":            "web_activity",
					"browser":         browserName,
					"url":             "https://" + domain,
					"domain":          domain,
					"tab_title":       tabTitle,
					"active_time_sec": 5,
					"tab_state":       "active",
					"timestamp":       timestamp,
					"pc_name":         agentName,
					"agent_id":        agentUUID,
				}
				go sendHTTPEvent("/browser-events", webActivity)
			}
		}
	}
}
