//go:build windows

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// startTelemetryLoop periodically scans system specs and posts to Ingestion Server
func startTelemetryLoop() {
	go func() {
		for {
			TouchModule("Telemetry Collector")
			time.Sleep(10 * time.Second)
		}
	}()

	currentInterval := TelemetryInterval
	ticker := time.NewTicker(currentInterval)
	for {
		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()

		if !isPaused {
			// Run a telemetry collection
			payload := collectTelemetry()

			// Adaptive Throttling Engine (Resource Protection)
			cpuPct, _ := payload.Data["cpu"].(float64)
			ramPct, _ := payload.Data["ram"].(float64)

			if cpuPct > 90.0 || ramPct > 90.0 {
				newInterval := 15 * time.Second
				if currentInterval != newInterval {
					currentInterval = newInterval
					ticker.Reset(currentInterval)
					fmt.Printf("[ADAPTIVE THROTTLING] High host utilization detected (CPU: %.1f%%, RAM: %.1f%%). Throttling sampling interval to %v to protect host resources.\n", cpuPct, ramPct, currentInterval)
				}
				payload.Data["adaptive_throttled"] = true
				payload.Data["throttle_reason"] = fmt.Sprintf("High Host Utilization (CPU: %.1f%%, RAM: %.1f%%)", cpuPct, ramPct)
			} else if cpuPct < 85.0 && ramPct < 85.0 {
				if currentInterval != TelemetryInterval {
					currentInterval = TelemetryInterval
					ticker.Reset(currentInterval)
					fmt.Printf("[ADAPTIVE THROTTLING] Host utilization normalized (CPU: %.1f%%, RAM: %.1f%%). Restoring standard sampling interval (%v).\n", cpuPct, ramPct, currentInterval)
				}
				payload.Data["adaptive_throttled"] = false
			}

			sendTelemetry(payload)
		}

		<-ticker.C
	}
}

func getLocalIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "127.0.0.1"
	}
	defer conn.Close()
	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String()
}

func collectTelemetry() TelemetryPayload {
	fmt.Println("[AGENT] Starting telemetry collection...")
	data := make(map[string]interface{})

	// 1. Gather CPU, RAM, Disk
	cpuPct := getCPUUsage()
	ramPct := getRAMUsage()
	diskPct := getDiskUsage()
	data["cpu"] = cpuPct
	data["ram"] = ramPct
	data["disk"] = diskPct

	// 2. WMI Hardware details
	data["gpu"] = getWMIValue("Win32_VideoController", "Name")
	data["os"] = getWMIValue("Win32_OperatingSystem", "Caption")
	data["os_version"] = getWMIValue("Win32_OperatingSystem", "Version")

	// 3. Printers list (simple)
	data["printers"] = getInstalledPrinters()

	// 4. Remote Desktop tools
	data["anydesk"] = map[string]interface{}{
		"installed": fileExists(`C:\Program Files (x86)\AnyDesk\AnyDesk.exe`) || fileExists(`C:\Program Files\AnyDesk\AnyDesk.exe`),
		"id":        getAnydeskID(),
		"running":   isProcessRunning("AnyDesk.exe"),
	}

	// 5. Native Chaos Controller Capabilities
	data["chaos_capabilities"] = []string{
		"heartbeat_loss",
		"service_crash",
		"high_cpu",
		"disk_fill",
		"network_latency",
	}
	data["rustdesk"] = map[string]interface{}{
		"installed": fileExists(`C:\Program Files\RustDesk\rustdesk.exe`) || fileExists(`C:\Program Files (x86)\RustDesk\rustdesk.exe`),
		"id":        getRustdeskID(),
		"running":   isProcessRunning("rustdesk.exe"),
	}

	// 5. Firewall & Bitlocker
	data["firewall"] = strings.Contains(runCommand("netsh", "advfirewall", "show", "allprofiles"), "ON")
	data["bitlocker"] = getBitlockerStatus()

	// 6. Running processes (legacy simple top 15)
	data["processes"] = getRunningProcesses()

	// 7. SPRINT T: Deep Endpoint Observability Engine (Zero-Mock)
	// Extrapolates 300-500 rich attributes natively from OS
	deepMetrics := collectDeepTelemetry()
	data["deep_telemetry"] = deepMetrics

	// 8. Version tracking
	data["agent_version"] = AgentVersion
	data["agent_build"] = "05_SIAP_DISTRIBUSI_SPRINT_T"

	// --- Build hardware_info: stored in fleet_devices.hardware_info JSONB ---
	// Network advanced (from ipconfig /all)
	netOut := runCommand("ipconfig", "/all")
	networkInfo := parseIpconfig(netOut)
	networkInfo["ip"] = getLocalIP()

	// Critical service status
	critSvcs := []string{"Spooler", "LanmanServer", "Dnscache", "Wuauserv", "WinDefend", "EventLog", "RpcSs"}
	svcStatus := map[string]string{}
	var stoppedCritical []string
	for _, svc := range critSvcs {
		svcOut := runCommand("sc", "query", svc)
		st := "UNKNOWN"
		if strings.Contains(svcOut, "RUNNING") {
			st = "Running"
		} else if strings.Contains(svcOut, "STOPPED") {
			st = "Stopped"
			stoppedCritical = append(stoppedCritical, svc)
		}
		svcStatus[svc] = st
	}

	// Printers with full detail for Printer Status menu
	printerDetails := getPrinterDetails()
	printerInstalled := make([]map[string]interface{}, 0, len(printerDetails))
	for _, p := range printerDetails {
		pName, _ := p["Name"].(string)
		pPort, _ := p["PortName"].(string)
		pPortIP, _ := p["port_ip"].(string)
		prSt := "UNKNOWN"
		if statusCode, ok := p["PrinterStatus"].(float64); ok {
			if statusCode == 3 {
				prSt = "ONLINE"
			} else {
				prSt = "OFFLINE"
			}
		}
		printerInstalled = append(printerInstalled, map[string]interface{}{
			"name":   pName,
			"port":   pPort,
			"ip":     pPortIP,
			"status": prSt,
		})
	}

	// WiFi info
	wifiOut := runCommand("netsh", "wlan", "show", "interfaces")
	wifiInfo := parseWifiStatus(wifiOut)

	// Build complete hardware_info JSON
	hardwareInfo := map[string]interface{}{
		"cpu_usage":        cpuPct,
		"cpu_percent":      cpuPct,
		"ram_usage":        ramPct,
		"mem_percent":      ramPct,
		"disk_usage":       diskPct,
		"disk_percent":     diskPct,
		"os_version":       getWMIValue("Win32_OperatingSystem", "Caption"),
		"agent_version":    AgentVersion,
		"agent_build":      "05_SIAP_DISTRIBUSI",
		"bitlocker":        getBitlockerStatus(),
		"firewall":         strings.Contains(runCommand("netsh", "advfirewall", "show", "allprofiles"), "ON"),
		"rustdesk":         map[string]interface{}{"id": getRustdeskID(), "running": isProcessRunning("rustdesk.exe")},
		"anydesk":          map[string]interface{}{"id": getAnydeskID(), "running": isProcessRunning("AnyDesk.exe")},
		"network":          networkInfo,
		"wifi_ssid":        wifiInfo["ssid"],
		"wifi_signal":      wifiInfo["signal"],
		"wifi_bssid":       wifiInfo["bssid"],
		"wifi_channel":     wifiInfo["channel"],
		"service_status":   svcStatus,
		"stopped_critical": stoppedCritical,
		"printers":         map[string]interface{}{"installed_list": printerInstalled},
		"ip":               getLocalIP(),
	}
	data["hardware_info"] = hardwareInfo

	ts := time.Now().Unix()
	tsStr := strconv.FormatInt(ts, 10)

	// HMAC signing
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

func getCPUUsage() int {
	out := runCommand("wmic", "cpu", "get", "LoadPercentage", "/value")
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "LoadPercentage=") {
			var val int
			_, _ = fmt.Sscanf(l, "LoadPercentage=%d", &val)
			return val
		}
	}
	return 5 // fallback
}

func getRAMUsage() int {
	totalStr := getWMIValue("Win32_OperatingSystem", "TotalVisibleMemorySize")
	freeStr := getWMIValue("Win32_OperatingSystem", "FreePhysicalMemory")

	var total, free int64
	_, _ = fmt.Sscanf(totalStr, "%d", &total)
	_, _ = fmt.Sscanf(freeStr, "%d", &free)

	if total > 0 {
		return int((total - free) * 100 / total)
	}
	return 10
}

func getDiskUsage() int {
	out := runCommand("wmic", "logicaldisk", "where", "DeviceID='C:'", "get", "Size,FreeSpace", "/value")
	var free, size int64
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "FreeSpace=") {
			_, _ = fmt.Sscanf(l, "FreeSpace=%d", &free)
		}
		if strings.HasPrefix(l, "Size=") {
			_, _ = fmt.Sscanf(l, "Size=%d", &size)
		}
	}
	if size > 0 {
		return int((size - free) * 100 / size)
	}
	return 20
}

func getBitlockerStatus() string {
	out := runCommand("manage-bde", "-status", "C:")
	if strings.Contains(out, "Fully Encrypted") || strings.Contains(out, "Protection On") {
		return "Protected"
	}
	return "Unprotected"
}

func getWMIValue(class, property string) string {
	out := runCommand("wmic", class, "get", property, "/value")
	lines := strings.Split(out, "\n")
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, property+"=") {
			return strings.TrimPrefix(l, property+"=")
		}
	}
	return ""
}
