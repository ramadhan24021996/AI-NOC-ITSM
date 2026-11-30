//go:build linux

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func buildTelemetryPayload() TelemetryPayload {
	data := make(map[string]interface{})
	ramUsage := getRAMUsage()
	data["cpu_percent"] = getCPUUsage()
	data["memory_percent"] = ramUsage
	data["disk_percent"] = getDiskUsage()
	data["agent_version"] = AgentVersion
	data["agent_build"] = AgentBuild
	data["os"] = runtime.GOOS

	// Agent Auto-Remediation: Jika RAM > 88%, bersihkan pagecache Linux secara otomatis
	if ramUsage >= 88 {
		fmt.Printf("[AGENT WARN] High RAM usage detected (%d%%). Executing cache drop remediation...\n", ramUsage)
		_ = exec.Command("bash", "-c", "sync; echo 3 > /proc/sys/vm/drop_caches 2>/dev/null").Run()
	}

	// Collect Remote Access Status
	rustdeskRunning := strings.TrimSpace(runCommand("bash", "-c", "pgrep -x rustdesk")) != ""
	anydeskRunning := strings.TrimSpace(runCommand("bash", "-c", "pgrep -x anydesk")) != ""
	data["rustdesk"] = map[string]interface{}{"running": rustdeskRunning, "id": "---"}
	data["anydesk"] = map[string]interface{}{"running": anydeskRunning, "id": "---"}

	// Collect Network Info
	gateway := strings.TrimSpace(runCommand("bash", "-c", "ip route | awk '/default/ {print $3}' | head -1"))
	mac := strings.TrimSpace(runCommand("bash", "-c", "ip link | awk '/ether/ {print $2}' | head -1"))
	if mac == "" {
		mac = "---"
	}
	dns := strings.TrimSpace(runCommand("bash", "-c", "grep '^nameserver' /etc/resolv.conf | awk '{print $2}' | paste -sd, -"))
	if dns == "" {
		dns = "8.8.8.8"
	}

	vpnStatus := "Disconnected"
	if strings.Contains(strings.ToLower(runCommand("ip", "a")), "tun") || strings.Contains(strings.ToLower(runCommand("ip", "a")), "wg") {
		vpnStatus = "Connected"
	}

	// ── WiFi Detection via nmcli (primary) + /proc/net/wireless fallback ──────
	wifiSSID := ""
	wifiBSSID := ""
	wifiChannel := ""
	wifiSignal := "N/A"
	wifiSecurity := ""

	// nmcli: paling akurat, mendapatkan SSID, BSSID, Channel, Signal, Security
	nmcliOut := runCommand("bash", "-c",
		"nmcli -t -f ACTIVE,SSID,BSSID,SIGNAL,CHAN,SECURITY dev wifi 2>/dev/null | grep '^yes'")
	if nmcliOut != "" {
		parts := strings.SplitN(strings.TrimSpace(nmcliOut), ":", 6)
		if len(parts) >= 2 {
			wifiSSID = strings.ReplaceAll(parts[1], `\:`, ":")
		}
		if len(parts) >= 3 {
			wifiBSSID = strings.ReplaceAll(parts[2], `\:`, ":")
		}
		if len(parts) >= 4 && parts[3] != "" {
			wifiSignal = parts[3] + "%"
		}
		if len(parts) >= 5 {
			wifiChannel = parts[4]
		}
		if len(parts) >= 6 {
			wifiSecurity = parts[5]
		}
	} else {
		// Fallback: iwgetid
		wifiSSID = strings.TrimSpace(runCommand("bash", "-c", "iwgetid -r 2>/dev/null || echo ''"))
	}

	// Signal dari /proc/net/wireless jika nmcli tidak dapat signal
	if wifiSignal == "N/A" {
		wlRaw := runCommand("bash", "-c", "cat /proc/net/wireless 2>/dev/null | tail -1")
		if wlRaw != "" {
			wlFields := strings.Fields(wlRaw)
			if len(wlFields) >= 3 {
				sigStr := strings.TrimSuffix(wlFields[2], ".")
				wifiSignal = sigStr + " dBm"
			}
		} else {
			// Fallback: iwconfig
			iwOut := runCommand("bash", "-c", "iwconfig 2>/dev/null | grep -i 'signal level'")
			for _, line := range strings.Split(iwOut, "\n") {
				if strings.Contains(line, "Signal level") {
					sigParts := strings.Split(line, "Signal level=")
					if len(sigParts) >= 2 {
						sig := strings.Fields(sigParts[1])
						if len(sig) > 0 {
							wifiSignal = sig[0]
						}
					}
					break
				}
			}
		}
	}

	// ── Real Network Telemetry (P0 Fix: No more static data) ───────────────────
	// Measure real latency, jitter (mdev), packet loss via ping
	pingTarget := "8.8.8.8"
	if gateway != "" && gateway != "---" {
		pingTarget = gateway
	}

	// ping -c 4 -W 2 <target>
	pingRaw := runCommand("bash", "-c", "ping -c 4 -W 2 "+pingTarget+" 2>&1")
	pingLatency, pingJitter, packetLoss := parsePingOutputLinux(pingRaw)

	// Bandwidth: read from /proc/net/dev or wireless iwconfig signal
	bwDown, bwUp := measureLinuxBandwidth()

	data["network_advanced"] = map[string]interface{}{
		"gateway":                 gateway,
		"mac":                     mac,
		"dns":                     dns,
		"dhcp":                    "Yes",
		"vpn_status":              vpnStatus,
		"wifi_ssid":               wifiSSID,
		"wifi_bssid":              wifiBSSID,
		"wifi_channel":            wifiChannel,
		"wifi_signal":             wifiSignal,
		"wifi_security":           wifiSecurity,
		"bandwidth_download_kbps": bwDown,
		"bandwidth_upload_kbps":   bwUp,
		"packet_loss_pct":         packetLoss,
		"jitter_ms":               pingJitter,
		"ping_latency_ms":         pingLatency,
		"ping_target":             pingTarget,
	}

	// ── USB Device Collection ────────────────────────────────────────────────────
	// Primary: lsusb CLI. Fallback: /sys/bus/usb/devices sysfs (selalu tersedia).
	var usbDevices []map[string]interface{}
	lsusbOut := runCommand("bash", "-c", "lsusb 2>/dev/null")
	if lsusbOut != "" {
		for _, line := range strings.Split(strings.TrimSpace(lsusbOut), "\n") {
			if line == "" {
				continue
			}
			// Format: Bus 001 Device 002: ID 046d:c534 Logitech, Inc. Nano Receiver
			lineParts := strings.SplitN(line, ": ID ", 2)
			busDev := ""
			if len(lineParts) >= 1 {
				busDev = strings.TrimSpace(lineParts[0])
			}
			vendorID := ""
			vendorDesc := ""
			if len(lineParts) >= 2 {
				idDesc := strings.SplitN(lineParts[1], " ", 2)
				if len(idDesc) >= 1 {
					vendorID = idDesc[0]
				}
				if len(idDesc) >= 2 {
					vendorDesc = strings.TrimSpace(idDesc[1])
				}
			}
			descLower := strings.ToLower(vendorDesc)
			devType := "USB Device"
			switch {
			case strings.Contains(descLower, "hub") || strings.Contains(descLower, "root hub"):
				devType = "USB Hub"
			case strings.Contains(descLower, "keyboard"):
				devType = "Keyboard"
			case strings.Contains(descLower, "mouse") || strings.Contains(descLower, "receiver"):
				devType = "Mouse/Input"
			case strings.Contains(descLower, "storage") || strings.Contains(descLower, "disk") || strings.Contains(descLower, "flash") || strings.Contains(descLower, "memory"):
				devType = "Storage"
			case strings.Contains(descLower, "webcam") || strings.Contains(descLower, "camera"):
				devType = "Camera"
			case strings.Contains(descLower, "bluetooth"):
				devType = "Bluetooth"
			case strings.Contains(descLower, "fingerprint") || strings.Contains(descLower, "validity"):
				devType = "Biometric"
			case strings.Contains(descLower, "printer"):
				devType = "Printer"
			case strings.Contains(descLower, "audio") || strings.Contains(descLower, "headset") || strings.Contains(descLower, "sound"):
				devType = "Audio"
			}
			usbDevices = append(usbDevices, map[string]interface{}{
				"bus":         busDev,
				"vendor_id":   vendorID,
				"description": vendorDesc,
				"type":        devType,
				"status":      "Connected",
			})
		}
	} else {
		// Fallback: /sys/bus/usb/devices — tanpa tool external
		sysUsbDirs, _ := filepath.Glob("/sys/bus/usb/devices/[0-9]*")
		for _, d := range sysUsbDirs {
			base := filepath.Base(d)
			if strings.Contains(base, ":") {
				continue
			}
			productB, _ := os.ReadFile(d + "/product")
			manufB, _ := os.ReadFile(d + "/manufacturer")
			idVendorB, _ := os.ReadFile(d + "/idVendor")
			idProductB, _ := os.ReadFile(d + "/idProduct")
			desc := strings.TrimSpace(string(manufB)) + " " + strings.TrimSpace(string(productB))
			if strings.TrimSpace(desc) == "" {
				continue
			}
			usbDevices = append(usbDevices, map[string]interface{}{
				"bus":         base,
				"vendor_id":   strings.TrimSpace(string(idVendorB)) + ":" + strings.TrimSpace(string(idProductB)),
				"description": strings.TrimSpace(desc),
				"type":        "USB Device",
				"status":      "Connected",
			})
		}
	}
	if usbDevices == nil {
		usbDevices = []map[string]interface{}{}
	}
	data["usb_devices"] = usbDevices

	// Active Apps — top CPU consumers dengan CPU%, Memory%, Status real dari kernel
	// Format: pid,comm,pcpu,pmem,stat  (stat: R=Running, S=Sleeping, D=DiskWait, Z=Zombie, T=Stopped)
	appsOut := runCommand("bash", "-c", "ps -eo pid,comm,pcpu,pmem,stat --sort=-%cpu --no-headers | head -15")
	var apps []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(appsOut), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		pid := parts[0]
		name := parts[1]
		cpu := "0.0"
		mem := "0.0"
		stat := "?"
		if len(parts) >= 3 {
			cpu = parts[2]
		}
		if len(parts) >= 4 {
			mem = parts[3]
		}
		if len(parts) >= 5 {
			stat = parts[4]
		}

		statusLabel := "Sleeping"
		statusCode := "S"
		if len(stat) > 0 {
			statusCode = string(stat[0])
			switch stat[0] {
			case 'R':
				statusLabel = "Running"
			case 'S':
				statusLabel = "Sleeping"
			case 'D':
				statusLabel = "Disk Wait"
			case 'Z':
				statusLabel = "Zombie"
			case 'T':
				statusLabel = "Stopped"
			case 'I':
				statusLabel = "Idle"
			default:
				statusLabel = "Sleeping"
			}
		}

		apps = append(apps, map[string]interface{}{
			"Id":              pid,
			"PID":             pid,
			"Name":            name,
			"MainWindowTitle": name,
			"CPU":             cpu,
			"Memory":          mem,
			"Status":          statusLabel,
			"StatusCode":      statusCode,
		})
	}
	data["apps"] = apps

	// Web Connections
	websOut := runCommand("bash", "-c", "ss -tnp | awk '/:(80|443)/ {print $4, $5, $6}' | head -10")
	var webs []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(websOut), "\n") {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			pidRaw := "-"
			if len(parts) >= 3 {
				pidRaw = parts[2]
			}
			webs = append(webs, map[string]interface{}{
				"local":  parts[0],
				"remote": parts[1],
				"pid":    pidRaw,
			})
		}
	}
	data["webs"] = webs

	// Browser URL History — native SQLite scraping (tanpa browser extension)
	nativeBrowserHistory := getNativeBrowserHistory(30)
	data["browser_url_history_10min"] = nativeBrowserHistory

	// Multi-Browser Process & Tab Real-Time Telemetry
	bSummaries, bTabs := enumerateRunningBrowsersAndTabs()
	data["browser_summary"] = bSummaries
	data["active_tabs"] = bTabs

	// SPRINT T: Deep Endpoint Observability Engine (Linux)
	deepMetrics := collectDeepTelemetry()
	data["deep_telemetry"] = deepMetrics

	ts := time.Now().Unix()
	tsStr := strconv.FormatInt(ts, 10)
	msgToSign := fmt.Sprintf("%s:%s", agentName, tsStr)
	h := hmac.New(sha256.New, securityKey)
	h.Write([]byte(msgToSign))
	token := hex.EncodeToString(h.Sum(nil))

	return TelemetryPayload{
		Type:          "telemetry",
		EventType:     "telemetry",
		Status:        "ONLINE",
		Description:   "Periodic Telemetry Check",
		Layer:         7,
		SiteID:        "Jakarta_Head_Office",
		Location:      "Jakarta_Head_Office",
		PCName:        agentName,
		Agent:         agentName,
		IPAddress:     getLocalIP(),
		Timestamp:     tsStr,
		Token:         token,
		SchemaVersion: AgentVersion,
		Data:          data,
	}
}
