//go:build windows

package main

import (
	"fmt"
	"strings"
	"time"
)

func startActivityAndIssueTracker() {
	fmt.Println("[AGENT] User Activity and Issue Tracker started.")

	var cpuSpikeCycles int
	ticker := time.NewTicker(5 * time.Second)

	for range ticker.C {
		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()

		if isPaused {
			continue
		}

		hwnd, _, _ := procGetForegroundWindow.Call()
		if hwnd == 0 {
			continue
		}

		pid := getWindowProcessID(hwnd)
		procName := getProcessName(pid)
		winTitle := getForegroundWindowText(hwnd)
		timestamp := time.Now().Unix()

		// 1. Idle Detection (15s for demo, typically 5 min)
		idleTimeMs := getIdleTimeMillis()
		isIdle := idleTimeMs > 15000

		// 2. Build active app payload
		activeApp := map[string]interface{}{
			"type":         "active_app",
			"app_name":     strings.TrimSuffix(procName, ".exe"),
			"process":      procName,
			"window_title": winTitle,
			"pid":          pid,
			"timestamp":    timestamp,
			"is_idle":      isIdle,
			"pc_name":      agentName,
			"agent_id":     agentUUID,
		}

		// 3. Browser Tracking Level 1
		var webActivity map[string]interface{}
		if procName == "chrome.exe" || procName == "msedge.exe" || procName == "firefox.exe" || procName == "opera.exe" || procName == "brave.exe" {
			tabTitle, domain := parseBrowserTitle(winTitle, procName)
			browserName := strings.TrimSuffix(procName, ".exe")
			if domain != "" {
				webActivity = map[string]interface{}{
					"type":            "web_activity",
					"browser":         browserName,
					"url":             "https://" + domain, // Level 1 estimation
					"domain":          domain,
					"tab_title":       tabTitle,
					"active_time_sec": 5,
					"tab_state":       "active",
					"timestamp":       timestamp,
					"pc_name":         agentName,
					"agent_id":        agentUUID,
				}
			}
		}

		// 4. Issue Detection Rules
		var issues []map[string]interface{}

		// A. Window unresponsive (APP_HANG)
		if !isWindowResponding(hwnd) {
			issues = append(issues, map[string]interface{}{
				"type":     "APP_HANG",
				"process":  procName,
				"severity": "high",
				"details":  fmt.Sprintf("Window '%s' (PID %d) is not responding.", winTitle, pid),
				"pc_name":  agentName,
				"agent_id": agentUUID,
			})
		}

		// B. App Crashes (recent logs)
		recentCrashes := detectRecentCrashes()
		for _, crash := range recentCrashes {
			issues = append(issues, map[string]interface{}{
				"type":     "CRASH_DETECTED",
				"severity": "high",
				"details":  fmt.Sprintf("Crash event detected: %v", crash["Message"]),
				"pc_name":  agentName,
				"agent_id": agentUUID,
			})
		}

		// C. CPU Spikes
		cpuUsage := getCPUUsage()
		if cpuUsage > 90 {
			cpuSpikeCycles++
			if cpuSpikeCycles >= 3 { // 15 seconds of CPU > 90%
				issues = append(issues, map[string]interface{}{
					"type":     "HIGH_CPU_LOAD",
					"severity": "medium",
					"details":  fmt.Sprintf("Global CPU usage has been at %d%% for over 15 seconds.", cpuUsage),
					"pc_name":  agentName,
					"agent_id": agentUUID,
				})
			}
		} else {
			cpuSpikeCycles = 0
		}

		// D. Memory Leak / High RAM
		ramUsage := getRAMUsage()
		if ramUsage > 95 {
			issues = append(issues, map[string]interface{}{
				"type":     "HIGH_RAM_LOAD",
				"severity": "medium",
				"details":  fmt.Sprintf("System RAM usage is critically high at %d%%.", ramUsage),
				"pc_name":  agentName,
				"agent_id": agentUUID,
			})
		}

		// E. Telemetry / Event streaming to server
		payload := map[string]interface{}{
			"agent_id":   agentUUID,
			"pc_name":    agentName,
			"active_app": activeApp,
			"timestamp":  timestamp,
		}
		if webActivity != nil {
			payload["web_activity"] = webActivity
		}
		if len(issues) > 0 {
			payload["issues"] = issues
		}

		// Send JSON events via HTTP POST to backend endpoints
		go sendHTTPEvent("/telemetry", payload)
		go sendHTTPEvent("/activity", activeApp)
		if webActivity != nil {
			go sendHTTPEvent("/browser-events", webActivity)
		}
		if len(issues) > 0 {
			for _, iss := range issues {
				go sendHTTPEvent("/issues", iss)
			}
		}
	}
}
