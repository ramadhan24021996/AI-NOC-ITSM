//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func executePrinterAndNotifierCommands(cmd string, params map[string]interface{}) map[string]interface{} {
	switch cmd {
	case "TEST_PRINT":
		// Send a raw test page to the named printer via Windows Spooler
		printerName, _ := params["printer_name"].(string)
		if printerName == "" {
			// Try default printer
			printerName = getDefaultPrinterName()
		}
		if printerName == "" {
			return map[string]interface{}{"status": "error", "message": "No printer specified and no default printer found"}
		}
		res := sendTestPrintPage(printerName)
		return res

	case "RECONNECT_PRINTER":
		// Re-scan PnP bus for printers and refresh port connectivity
		pnpOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`Get-PnpDevice -Class Printer | Where-Object {$_.Status -ne 'OK'} | Enable-PnpDevice -Confirm:$false 2>&1; `+
				`Restart-Service Spooler -Force; `+
				`Get-PnpDevice -Class Printer | Select-Object Status,FriendlyName,InstanceId | ConvertTo-Json -Compress`)
		var devices interface{}
		if err := json.Unmarshal([]byte(pnpOut), &devices); err != nil {
			devices = pnpOut
		}
		// Also run self-heal port update
		healResults := selfHealPrinterPorts()
		return map[string]interface{}{
			"status":      "success",
			"pnp_devices": devices,
			"port_heal":   healResults,
		}

	case "DEVICE_NAME_BY_IP":
		ip, _ := params["ip"].(string)
		ip = strings.TrimSpace(ip)
		if !isValidIPAddress(ip) {
			return map[string]interface{}{"status": "error", "message": "Invalid ip parameter"}
		}
		// Use nbtstat + nslookup for hostname resolution
		nbtOut := runCommand("nbtstat", "-A", ip)
		nslookOut := runCommand("nslookup", ip)
		hostname := resolveHostnameFromOutput(ip, nbtOut, nslookOut)
		return map[string]interface{}{
			"status":   "success",
			"ip":       ip,
			"hostname": hostname,
			"nbtstat":  nbtOut,
			"nslookup": nslookOut,
		}

	case "DEVICE_NAME_PRINT":
		// Return all printers with their port, driver, IP, status
		details := getPrinterDetails()
		return map[string]interface{}{
			"status":   "success",
			"printers": details,
		}

	// ── NEW: Background Diagnostics snapshot ──────────────────────────────
	case "BG_DIAGNOSTICS":
		bgDiagMu.RLock()
		cached := bgDiagCache
		bgDiagMu.RUnlock()
		if cached == nil {
			// Run on demand if not yet available
			cached = runBackgroundDiagnostics()
		}
		cached["status"] = "success"
		return cached

	// ── NEW: Hardware telemetry (CPU temp, WiFi/LAN/BT) ──────────────────
	case "HW_TELEMETRY":
		return getHardwareTelemetry()

	// ── NEW: PnP Printer Scanner ─────────────────────────────────────────
	case "SCAN_PNP_PRINTERS":
		result := scanPnPPrinters()
		return map[string]interface{}{"status": "success", "pnp_printers": result}

	// ── SHOW_NOTIFICATION: Server AI memicu pop-up notifikasi di PC klien ──
	// Digunakan saat server mendeteksi issue dan ingin memberitahu kasir secara otomatis.
	case "SHOW_NOTIFICATION":
		title, _ := params["title"].(string)
		message, _ := params["message"].(string)
		severity, _ := params["severity"].(string)
		if title == "" {
			title = "🚨 OSI AI - Peringatan Sistem"
		}
		if message == "" {
			message = "Terdapat masalah pada komputer Anda. Silakan buka chat untuk informasi lebih lanjut."
		}
		// Forward notifikasi ke agent_tray.exe via TCP lokal port 10001
		go func() {
			notifPayload := map[string]interface{}{
				"command": "SHOW_NOTIFICATION",
				"params": map[string]interface{}{
					"title":    title,
					"message":  message,
					"severity": severity,
				},
				"timestamp": time.Now().Unix(),
			}
			notifBytes, _ := json.Marshal(notifPayload)
			// Coba hubungi tray app di port 10001
			for attempt := 0; attempt < 3; attempt++ {
				conn, err := net.DialTimeout("tcp", "127.0.0.1:10001", 2*time.Second)
				if err == nil {
					_, _ = conn.Write(append(notifBytes, '\n'))
					conn.Close()
					fmt.Printf("[AGENT] SHOW_NOTIFICATION forwarded to tray: %s\n", title)
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			// Fallback: jika tray tidak jalan, gunakan msg.exe & WinForms PowerShell via environment vars (zero script interpolation)
			popMsg := fmt.Sprintf("%s\n\n%s", title, message)
			_ = runCommand("msg.exe", "*", "/TIME:15", popMsg)

			const staticNotifyScript = `
Add-Type -AssemblyName System.Windows.Forms
$notify = New-Object System.Windows.Forms.NotifyIcon
$notify.Icon = [System.Drawing.SystemIcons]::Warning
$notify.Visible = $true
$notify.BalloonTipTitle = [string]$env:OSI_NOTIF_TITLE
$notify.BalloonTipText = [string]$env:OSI_NOTIF_MSG
$notify.BalloonTipIcon = 'Warning'
$notify.ShowBalloonTip(8000)
Start-Sleep -Milliseconds 8500
$notify.Dispose()
`
			psCmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", staticNotifyScript)
			psCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			psCmd.Env = append(os.Environ(), "OSI_NOTIF_TITLE="+title, "OSI_NOTIF_MSG="+message)
			_ = psCmd.Run()
			fmt.Printf("[AGENT] SHOW_NOTIFICATION displayed via msg.exe & PowerShell fallback\n")
		}()
		return map[string]interface{}{
			"status":  "success",
			"message": "Notification triggered on client PC",
		}

	// ── SHOW_CHAT: Server AI membuka jendela chat di PC klien secara otomatis ──
	// Dipanggil setelah SHOW_NOTIFICATION agar kasir langsung melihat detail issue.
	case "SHOW_CHAT":
		serverIPForChat := masterIP
		if overrideIP, ok := params["server_ip"].(string); ok && overrideIP != "" {
			serverIPForChat = overrideIP
		}
		// Forward perintah ke tray app (port 10001)
		go func() {
			showChatPayload := map[string]interface{}{
				"command": "SHOW_CHAT",
				"params": map[string]interface{}{
					"server_ip": serverIPForChat,
				},
				"timestamp": time.Now().Unix(),
			}
			chatBytes, _ := json.Marshal(showChatPayload)
			for attempt := 0; attempt < 3; attempt++ {
				conn, err := net.DialTimeout("tcp", "127.0.0.1:10001", 2*time.Second)
				if err == nil {
					_, _ = conn.Write(append(chatBytes, '\n'))
					conn.Close()
					fmt.Printf("[AGENT] SHOW_CHAT forwarded to tray\n")
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			fmt.Printf("[AGENT] WARNING: tray not reachable on port 10001, SHOW_CHAT ignored\n")
		}()
		return map[string]interface{}{
			"status":  "success",
			"message": "Chat window triggered on client PC",
		}

	}
	return nil
}
