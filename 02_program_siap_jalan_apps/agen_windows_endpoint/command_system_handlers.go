//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func executeExtendedWindowsCommands(cmd string, params map[string]interface{}) map[string]interface{} {
	if res := executeSystemAndNetCommands(cmd, params); res != nil {
		return res
	}
	return executePrinterAndNotifierCommands(cmd, params)
}

func executeSystemAndNetCommands(cmd string, params map[string]interface{}) map[string]interface{} {
	switch cmd {
	case "GET_STATUS":
		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()
		statusStr := getConnectionStatus()
		if isPaused {
			statusStr = "PAUSED"
		}
		return map[string]interface{}{
			"status":      "success",
			"state":       statusStr,
			"device_name": agentName,
			"server_ip":   masterIP,
			"site_id":     "Jakarta_Head_Office",
			"version":     AgentVersion,
		}

	case "PAUSE_MONITORING":
		moduleStatus.Lock()
		moduleStatus.Paused = true
		moduleStatus.Unlock()
		return map[string]interface{}{
			"status":  "success",
			"message": "Monitoring paused",
		}

	case "RESUME_MONITORING":
		moduleStatus.Lock()
		moduleStatus.Paused = false
		moduleStatus.Unlock()
		return map[string]interface{}{
			"status":  "success",
			"message": "Monitoring resumed",
		}

	case "PING":
		return map[string]interface{}{
			"status":      "success",
			"message":     "PONG",
			"timestamp":   time.Now().Unix(),
			"version":     AgentVersion,
			"device_name": agentName,
		}

	case "STATUS_PRINTER":
		printers := getInstalledPrinters()
		return map[string]interface{}{
			"status":   "success",
			"printers": printers,
		}

	case "IPCONFIG":
		out := runCommand("ipconfig", "/all")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	case "CMD", "POWERSHELL":
		return map[string]interface{}{
			"status":  "error",
			"message": "[GUARDRAIL P0] BLOCKED: Raw terminal string execution is strictly disabled. Please use Pre-Defined Action Functions.",
		}

	case "FLUSH_DNS":
		out := runCommand("ipconfig", "/flushdns")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	case "RESTART_NATS":
		_ = runCommand("net", "stop", "nats-server")
		time.Sleep(1 * time.Second)
		out := runCommand("net", "start", "nats-server")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	case "RESTART_SPOOLER":
		// Phase 1: Pre-execution revalidation — skip if service already healthy
		preCheck := runCommand("sc", "query", "Spooler")
		if strings.Contains(preCheck, "RUNNING") {
			fmt.Println("[AGENT REVALIDATION] Spooler already RUNNING — skipping restart")
			return map[string]interface{}{
				"status":  "success",
				"message": "[REVALIDATION] Spooler service is already RUNNING and healthy. No action taken.",
				"skipped": true,
			}
		}
		_ = runCommand("net", "stop", "Spooler")
		time.Sleep(1 * time.Second)
		out := runCommand("net", "start", "Spooler")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	case "CLEAR_SPOOLER":
		// Phase 1: Pre-execution revalidation — skip if already healthy
		preCheck := runCommand("sc", "query", "Spooler")
		if strings.Contains(preCheck, "RUNNING") {
			fmt.Println("[AGENT REVALIDATION] Spooler already RUNNING — skipping clear")
			return map[string]interface{}{
				"status":  "success",
				"message": "[REVALIDATION] Spooler service is already RUNNING. Queue clear skipped.",
				"skipped": true,
			}
		}
		_ = runCommand("net", "stop", "Spooler")
		time.Sleep(1 * time.Second)
		_ = runCommand("powershell.exe", "-Command", `Remove-Item -Path "C:\Windows\System32\spool\PRINTERS\*" -Force`)
		out := runCommand("net", "start", "Spooler")
		return map[string]interface{}{
			"status":  "success",
			"message": "Spooler queue cleared and restarted: " + out,
		}

	case "RESTART":
		go func() {
			time.Sleep(2 * time.Second)
			_ = runCommand("shutdown", "/r", "/t", "0")
		}()
		return map[string]interface{}{"status": "success", "message": "System reboot scheduled"}

	case "SHUTDOWN":
		go func() {
			time.Sleep(2 * time.Second)
			_ = runCommand("shutdown", "/s", "/t", "0")
		}()
		return map[string]interface{}{"status": "success", "message": "System shutdown scheduled"}

	case "SHOW_ROUTE":
		out := runCommand("route", "print")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	case "DEEP_DIAGNOSTICS":
		return collectDeepDiagnostics()

	case "SCH_TASK":
		action, _ := params["action"].(string)
		taskName, _ := params["task_name"].(string)
		if action == "" {
			return map[string]interface{}{"status": "error", "message": "Missing action parameter"}
		}
		switch action {
		case "list":
			out := runCommand("schtasks", "/query", "/fo", "csv", "/v")
			return map[string]interface{}{"status": "success", "tasks": out}
		case "run":
			if !isAllowedScheduledTaskName(taskName) {
				return map[string]interface{}{"status": "error", "message": "ACTION_BLOCKED: task_name must match OSI-* allowlist"}
			}
			out := runCommand("schtasks", "/run", "/tn", strings.TrimSpace(taskName))
			return map[string]interface{}{"status": "success", "message": out}
		case "delete":
			if !isAllowedScheduledTaskName(taskName) {
				return map[string]interface{}{"status": "error", "message": "ACTION_BLOCKED: task_name must match OSI-* allowlist"}
			}
			out := runCommand("schtasks", "/delete", "/tn", strings.TrimSpace(taskName), "/f")
			return map[string]interface{}{"status": "success", "message": out}
		case "create":
			// Arbitrary task creation via remote SCH_TASK is disabled to prevent command persistence RCE.
			return map[string]interface{}{"status": "error", "message": "ACTION_NOT_SUPPORTED: Arbitrary scheduled task creation is disabled by security policy"}
		default:
			return map[string]interface{}{"status": "error", "message": "Invalid scheduled task action"}
		}

	case "BITLOCKER_KEY":
		out := runCommand("manage-bde", "-protectors", "-get", "C:", "-type", "RecoveryPassword")
		return map[string]interface{}{
			"status": "success",
			"raw":    out,
		}

	case "DEFENDER":
		action, _ := params["action"].(string)
		if action == "" {
			action = "status"
		}
		switch action {
		case "status":
			out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Get-MpComputerStatus | ConvertTo-Json")
			return map[string]interface{}{"status": "success", "details": out}
		case "quick_scan":
			out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Start-MpScan -ScanType QuickScan; echo 'Scan completed'")
			return map[string]interface{}{"status": "success", "message": out}
		case "update":
			out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Update-MpSignature; echo 'Updates completed'")
			return map[string]interface{}{"status": "success", "message": out}
		default:
			return map[string]interface{}{"status": "error", "message": "Invalid Defender action"}
		}

	case "EVENT_LOG":
		logName, _ := params["log_name"].(string)
		limitVal, _ := params["limit"].(float64)
		if logName == "" {
			logName = "System"
		}

		// Security: Strict allowlist for Windows Event Log names to prevent command injection
		if !isAllowedEventLogName(logName) {
			return map[string]interface{}{
				"status":  "error",
				"message": fmt.Sprintf("Unauthorized or invalid log_name '%s'. Allowed: System, Application, Security, Setup, ForwardedEvents", logName),
			}
		}

		limit := int(limitVal)
		if limit <= 0 || limit > 100 {
			limit = 10
		}
		cmdStr := fmt.Sprintf("Get-WinEvent -LogName %s -MaxEvents %d | Select-Object TimeCreated, Id, LevelDisplayName, Message | ConvertTo-Json", logName, limit)
		out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", cmdStr)
		return map[string]interface{}{
			"status": "success",
			"logs":   out,
		}

	case "PERF_COUNTER":
		out := runCommand("typeperf", `\Processor(_Total)\% Processor Time`, `\Memory\Available MBytes`, "-sc", "1")
		return map[string]interface{}{
			"status":  "success",
			"message": out,
		}

	// ── NEW: Routing commands ─────────────────────────────────────────────
	case "ADD_ROUTE":
		dest, _ := params["destination"].(string)
		mask, _ := params["mask"].(string)
		gw, _ := params["gateway"].(string)
		metric, _ := params["metric"].(string)
		if !isValidIPAddress(dest) || !isValidIPAddress(mask) || !isValidIPAddress(gw) {
			return map[string]interface{}{"status": "error", "message": "Invalid IP format for destination, mask, or gateway"}
		}
		args := []string{"add", strings.TrimSpace(dest), "mask", strings.TrimSpace(mask), strings.TrimSpace(gw)}
		if metric != "" {
			if _, convErr := strconv.Atoi(strings.TrimSpace(metric)); convErr != nil {
				return map[string]interface{}{"status": "error", "message": "Invalid metric value"}
			}
			args = append(args, "metric", strings.TrimSpace(metric))
		}
		out := runCommand("route", args...)
		return map[string]interface{}{"status": "success", "message": out}

	case "SYNC_SITE_ROUTE":
		// Sync branch static routes: reads site_routes config from params or a config file.
		// Params: routes = [{"dest":"10.x.x.0","mask":"255.255.255.0","gw":"192.168.x.1"},...]
		routesRaw, ok := params["routes"]
		if !ok {
			return map[string]interface{}{"status": "error", "message": "Missing routes parameter"}
		}
		routesBytes, _ := json.Marshal(routesRaw)
		var routes []map[string]interface{}
		if err := json.Unmarshal(routesBytes, &routes); err != nil {
			return map[string]interface{}{"status": "error", "message": "Invalid routes format: " + err.Error()}
		}
		var results []string
		for _, r := range routes {
			d, _ := r["dest"].(string)
			m, _ := r["mask"].(string)
			g, _ := r["gw"].(string)
			if !isValidIPAddress(d) || !isValidIPAddress(m) || !isValidIPAddress(g) {
				continue
			}
			out := runCommand("route", "add", strings.TrimSpace(d), "mask", strings.TrimSpace(m), strings.TrimSpace(g))
			results = append(results, fmt.Sprintf("[%s via %s] %s", d, g, strings.TrimSpace(out)))
		}
		return map[string]interface{}{"status": "success", "synced": len(routes), "results": results}

		// ── NEW: Advanced Printer commands ────────────────────────────────────
	}
	return nil
}
