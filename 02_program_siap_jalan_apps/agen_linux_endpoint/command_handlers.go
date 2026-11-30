//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

func executeLinuxStandardCommands(cmd string, params map[string]interface{}) map[string]interface{} {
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
			"os":          runtime.GOOS,
		}

	case "PAUSE_MONITORING":
		moduleStatus.Lock()
		moduleStatus.Paused = true
		moduleStatus.Unlock()
		return map[string]interface{}{"status": "success", "message": "Monitoring paused"}

	case "RESUME_MONITORING":
		moduleStatus.Lock()
		moduleStatus.Paused = false
		moduleStatus.Unlock()
		return map[string]interface{}{"status": "success", "message": "Monitoring resumed"}

	case "PING":
		return map[string]interface{}{
			"status":      "success",
			"message":     "PONG",
			"timestamp":   time.Now().Unix(),
			"version":     AgentVersion,
			"device_name": agentName,
			"os":          runtime.GOOS,
		}

	case "CMD", "BASH", "POWERSHELL":
		return map[string]interface{}{
			"status":  "error",
			"message": "[GUARDRAIL P0] BLOCKED: Raw terminal string execution is strictly disabled on Linux Agent. Please use Pre-Defined Action Functions.",
		}

	case "DEEP_DIAGNOSTICS":
		bgDiagMu.RLock()
		cached := bgDiagCache
		bgDiagMu.RUnlock()
		tel := buildTelemetryPayload()
		result := map[string]interface{}{
			"cpu":              getCPUUsage(),
			"ram":              getRAMUsage(),
			"disk":             getDiskUsage(),
			"ip_address":       getLocalIP(),
			"hostname":         agentName,
			"os":               runtime.GOOS,
			"cached":           cached,
			"network_advanced": tel.Data["network_advanced"],
			"rustdesk":         tel.Data["rustdesk"],
			"anydesk":          tel.Data["anydesk"],
		}
		return map[string]interface{}{"status": "success", "diagnostics": result}

	case "RESTART":
		go func() {
			time.Sleep(2 * time.Second)
			_ = exec.Command("reboot").Run()
		}()
		return map[string]interface{}{"status": "success", "message": "System reboot scheduled"}

	case "SHUTDOWN":
		go func() {
			time.Sleep(2 * time.Second)
			_ = exec.Command("shutdown", "-h", "now").Run()
		}()
		return map[string]interface{}{"status": "success", "message": "System shutdown scheduled"}

	// ── SHOW_NOTIFICATION: Server AI memicu notifikasi di Linux ─────────
	// Sama dengan Windows, namun menggunakan notify-send (Linux Desktop Notification)
	case "SHOW_NOTIFICATION":
		title, _ := params["title"].(string)
		message, _ := params["message"].(string)
		if title == "" {
			title = "⚠️ OSI AI - Peringatan Sistem"
		}
		if message == "" {
			message = "Terdapat masalah pada komputer Anda. Silakan hubungi NOC."
		}
		go func() {
			notifCmd := map[string]string{"command": "SHOW_NOTIFICATION", "title": title, "message": message, "server_ip": masterIP}
			notifBytes, _ := json.Marshal(notifCmd)

			// 1. Forward to User-Space Linux Tray Agent (Port 10001) for notify-send
			sent := false
			for i := 0; i < 2; i++ {
				conn, err := net.DialTimeout("tcp", "127.0.0.1:10001", 1*time.Second)
				if err == nil {
					_, _ = conn.Write(append(notifBytes, '\n'))
					conn.Close()
					fmt.Printf("[AGENT] SHOW_NOTIFICATION forwarded to linux tray\n")
					sent = true
					break
				}
				time.Sleep(200 * time.Millisecond)
			}

			// 2. Direct Linux desktop notify-send fallback for active GUI user session
			if !sent {
				fmt.Printf("[AGENT] Tray not connected on 10001, executing direct notify-send fallback\n")

				targetUser := "it-itsm"
				out, errUser := exec.Command("who").Output()
				whoStr := string(out)
				if errUser == nil && len(whoStr) > 0 {
					lines := strings.Split(whoStr, "\n")
					for _, line := range lines {
						fields := strings.Fields(line)
						if len(fields) >= 1 && fields[0] != "" {
							targetUser = fields[0]
							break
						}
					}
				}

				validUserRe := regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
				if !validUserRe.MatchString(targetUser) {
					targetUser = "root"
				}

				uidOut, errUid := exec.Command("id", "-u", targetUser).Output()
				uidStr := strings.TrimSpace(string(uidOut))
				validUidRe := regexp.MustCompile(`^[0-9]+$`)
				if errUid != nil || !validUidRe.MatchString(uidStr) {
					uidStr = "1000"
				}

				safeHostRe := regexp.MustCompile(`^[a-zA-Z0-9._:-]+$`)
				safeMasterIP := masterIP
				if !safeHostRe.MatchString(safeMasterIP) {
					safeMasterIP = "127.0.0.1"
				}

				busEnv := fmt.Sprintf("DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/%s/bus", uidStr)
				chatURL := fmt.Sprintf("http://%s/?mode=chat#live-chat", safeMasterIP)

				_ = exec.Command("sudo", "-u", targetUser, "env", "DISPLAY=:0", busEnv, "notify-send", "--urgency=critical", "-A", "chat=Buka Chat", "--", title, message).Run()

				if _, statErr := os.Stat("/opt/osi-agent/linux_chat_ui.py"); statErr == nil {
					_ = exec.Command("sudo", "-u", targetUser, "env", "DISPLAY=:0", busEnv, "python3", "/opt/osi-agent/linux_chat_ui.py", "--server", safeMasterIP, "--title", title, "--msg", message).Run()
				} else {
					_ = exec.Command("sudo", "-u", targetUser, "env", "DISPLAY=:0", busEnv, "xdg-open", chatURL).Run()
				}
			}

			fmt.Printf("[AGENT] SHOW_NOTIFICATION: %s — %s\n", title, message)
			sendHTTPEvent("/issues", map[string]interface{}{
				"pc_name":   agentName,
				"severity":  "INFO",
				"type":      "NOTIFICATION_ACK",
				"details":   fmt.Sprintf("%s: %s", title, message),
				"timestamp": time.Now().Unix(),
			})
		}()
		return map[string]interface{}{"status": "success", "message": "Notification pushed on Linux client"}

	// ── SHOW_CHAT: Buka URL chat di browser default Linux ───────────────
	case "SHOW_CHAT":
		serverIPForChat := masterIP
		if overrideIP, ok := params["server_ip"].(string); ok && overrideIP != "" {
			if !isAllowedServerHost(overrideIP) {
				return map[string]interface{}{"status": "error", "message": "Invalid server_ip parameter"}
			}
			serverIPForChat = strings.TrimSpace(overrideIP)
		}
		if !isAllowedServerHost(serverIPForChat) {
			serverIPForChat = "127.0.0.1"
		}
		go func() {
			chatURL := fmt.Sprintf("http://%s/?mode=chat#live-chat", serverIPForChat)

			// Forward to User-Space Linux Tray Agent (Port 10001)
			for i := 0; i < 3; i++ {
				conn, err := net.Dial("tcp", "127.0.0.1:10001")
				if err == nil {
					chatCmd := map[string]string{"command": "SHOW_CHAT", "url": chatURL}
					chatBytes, _ := json.Marshal(chatCmd)
					_, _ = conn.Write(append(chatBytes, '\n'))
					conn.Close()
					fmt.Printf("[AGENT] SHOW_CHAT forwarded to linux tray\n")
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			fmt.Printf("[AGENT] WARNING: linux tray not reachable on port 10001, SHOW_CHAT ignored\n")
		}()
		return map[string]interface{}{
			"status":  "success",
			"message": "Chat window triggered on Linux client via Tray App",
		}

	}
	return nil
}
