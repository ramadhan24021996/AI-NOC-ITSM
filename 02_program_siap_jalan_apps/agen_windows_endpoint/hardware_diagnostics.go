//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// startBackgroundDiagnostics runs system-wide diagnostics on a periodic schedule.
// Results are cached and retrievable via the BG_DIAGNOSTICS command.
func startBackgroundDiagnostics() {
	go func() {
		for {
			TouchModule("Scheduler")
			time.Sleep(10 * time.Second)
		}
	}()

	// Run immediately on startup
	result := runBackgroundDiagnostics()
	bgDiagMu.Lock()
	bgDiagCache = result
	bgDiagMu.Unlock()
	fmt.Println("[BG DIAG] Initial background diagnostics complete.")

	ticker := time.NewTicker(bgDiagInterval)
	for range ticker.C {
		moduleStatus.RLock()
		isPaused := moduleStatus.Paused
		moduleStatus.RUnlock()

		if !isPaused {
			result = runBackgroundDiagnostics()
			bgDiagMu.Lock()
			bgDiagCache = result
			bgDiagMu.Unlock()
			fmt.Println("[BG DIAG] Background diagnostics refreshed.")
		}
	}
}

// runBackgroundDiagnostics collects: systeminfo, tracert, nslookup, ping, hw telemetry
func runBackgroundDiagnostics() map[string]interface{} {
	result := make(map[string]interface{})
	result["collected_at"] = time.Now().Format(time.RFC3339)

	// 1. System Info (lightweight summary)
	sysinfoOut := runCommand("systeminfo")
	sysinfoMap := parseSystemInfo(sysinfoOut)
	result["systeminfo"] = sysinfoMap

	// 2. Ping gateway
	defaultGW := getDefaultGateway()
	var pingGW map[string]interface{}
	if defaultGW != "" {
		pingOut := runCommand("ping", "-n", "4", defaultGW)
		pingGW = map[string]interface{}{
			"target":  defaultGW,
			"output":  pingOut,
			"success": strings.Contains(pingOut, "TTL=") || strings.Contains(pingOut, "bytes="),
		}
	}
	result["ping_gateway"] = pingGW

	// 3. Ping 8.8.8.8 (internet check)
	pingInternet := runCommand("ping", "-n", "2", "8.8.8.8")
	result["ping_internet"] = map[string]interface{}{
		"target":  "8.8.8.8",
		"success": strings.Contains(pingInternet, "TTL=") || strings.Contains(pingInternet, "bytes="),
		"output":  pingInternet,
	}

	// 4. nslookup for DNS check
	nslookOut := runCommand("nslookup", "google.com")
	result["nslookup"] = map[string]interface{}{
		"query":   "google.com",
		"success": !strings.Contains(strings.ToLower(nslookOut), "can't find") && !strings.Contains(strings.ToLower(nslookOut), "server failed"),
		"output":  nslookOut,
	}

	// 5. tracert to gateway (first 5 hops only)
	if defaultGW != "" {
		tracertOut := runCommand("tracert", "-h", "5", "-w", "300", defaultGW)
		result["tracert_gateway"] = map[string]interface{}{
			"target": defaultGW,
			"output": tracertOut,
		}
	}

	// 6. Hardware Telemetry (CPU temp, WiFi/BT/LAN)
	result["hardware"] = getHardwareTelemetry()

	return result
}

// parseSystemInfo parses key fields from systeminfo output into a structured map
func parseSystemInfo(raw string) map[string]string {
	result := map[string]string{}
	keyFields := []string{
		"OS Name", "OS Version", "System Manufacturer", "System Model",
		"Total Physical Memory", "Available Physical Memory",
		"Domain", "Logon Server", "Time Zone",
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		for _, field := range keyFields {
			if strings.HasPrefix(line, field+":") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					result[field] = strings.TrimSpace(parts[1])
				}
			}
		}
	}
	return result
}

// getDefaultGateway parses the default gateway from ipconfig /all
func getDefaultGateway() string {
	out := runCommand("ipconfig", "/all")
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(strings.ToLower(line), "default gateway") && strings.Contains(line, ":") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				gw := strings.TrimSpace(parts[1])
				if gw != "" && !strings.Contains(gw, "(") {
					return gw
				}
			}
		}
	}
	return ""
}

// ─────────────────────────────────────────────────────────────────────────────
// Hardware Telemetry: CPU temp, WiFi/LAN/BT status
// ─────────────────────────────────────────────────────────────────────────────

// getHardwareTelemetry returns CPU temperature, WiFi SSID/signal, LAN speed, Bluetooth state
func getHardwareTelemetry() map[string]interface{} {
	result := make(map[string]interface{})

	// 1. CPU Temperature via WMI MSAcpi_ThermalZoneTemperature
	// Temperature in tenths of Kelvin; convert to Celsius
	tempOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`$t = Get-WmiObject MSAcpi_ThermalZoneTemperature -Namespace 'root/wmi' 2>$null; `+
			`if ($t) { ($t.CurrentTemperature - 2732) / 10 } else { 'N/A' }`)
	tempOut = strings.TrimSpace(tempOut)
	if tempOut == "N/A" || tempOut == "" {
		result["cpu_temp_celsius"] = nil
		result["cpu_temp_note"] = "MSAcpi thermal zone not available on this hardware"
	} else {
		var temp float64
		if _, err := fmt.Sscanf(tempOut, "%f", &temp); err == nil {
			result["cpu_temp_celsius"] = temp
		} else {
			result["cpu_temp_celsius"] = tempOut
		}
	}

	// 2. WiFi status: SSID, signal, BSSID via netsh
	wifiOut := runCommand("netsh", "wlan", "show", "interfaces")
	wifi := parseWifiStatus(wifiOut)
	result["wifi"] = wifi

	// 3. LAN adapters: name, speed, connection state via PowerShell
	lanOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-NetAdapter | Where-Object {$_.PhysicalMediaType -eq '802.3' -or $_.PhysicalMediaType -eq 'Ethernet'} | `+
			`Select-Object Name,Status,LinkSpeed,MacAddress | ConvertTo-Json -Compress`)
	var lanAdapters interface{}
	if err := json.Unmarshal([]byte(lanOut), &lanAdapters); err != nil {
		lanAdapters = lanOut
	}
	result["lan"] = lanAdapters

	// 4. Bluetooth: check if Bluetooth service is running
	btSvcOut := runCommand("sc", "query", "bthserv")
	btStatus := "NOT_INSTALLED"
	if strings.Contains(btSvcOut, "RUNNING") {
		btStatus = "RUNNING"
	} else if strings.Contains(btSvcOut, "STOPPED") {
		btStatus = "STOPPED"
	}
	// Also list BT devices if running
	var btDevices interface{}
	if btStatus == "RUNNING" {
		btOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			`Get-PnpDevice -Class Bluetooth | Select-Object Status,FriendlyName | ConvertTo-Json -Compress`)
		if err := json.Unmarshal([]byte(btOut), &btDevices); err != nil {
			btDevices = btOut
		}
	}
	result["bluetooth"] = map[string]interface{}{
		"service_status": btStatus,
		"devices":        btDevices,
	}

	// 5. Network adapter telemetry enrichment (bytes sent/received)
	netStatsOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-NetAdapterStatistics | Select-Object Name,ReceivedBytes,SentBytes | ConvertTo-Json -Compress`)
	var netStats interface{}
	if err := json.Unmarshal([]byte(netStatsOut), &netStats); err != nil {
		netStats = netStatsOut
	}
	result["net_adapter_stats"] = netStats

	// TASK 7: Application L7 Observability (Crashes, .NET, Service Failures)
	appCrashOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-EventLog -LogName Application -EntryType Error -Source "Application Error", ".NET Runtime" -Newest 5 -ErrorAction SilentlyContinue | Select-Object TimeGenerated, Message | ConvertTo-Json -Compress`)
	var appCrashes interface{}
	if err := json.Unmarshal([]byte(appCrashOut), &appCrashes); err != nil {
		appCrashes = []interface{}{}
	}
	result["application_crashes"] = appCrashes

	// TASK 8: Printer Observability (Paper Jam, Toner, Offline, Error State)
	printerOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-WmiObject -Class Win32_Printer | Select-Object Name, PrinterStatus, DetectedErrorState, ExtendedPrinterStatus | ConvertTo-Json -Compress`)
	var printerStates interface{}
	if err := json.Unmarshal([]byte(printerOut), &printerStates); err != nil {
		printerStates = []interface{}{}
	}
	result["advanced_printer_state"] = printerStates

	// TASK 9: USB Observability (Connected, Removed, Driver Failure, Scanner/POS)
	usbOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-EventLog -LogName System -Source "BTHUSB", "USBSTOR", "usbccgp", "PnP" -Newest 10 -ErrorAction SilentlyContinue | Select-Object TimeGenerated, EntryType, Message | ConvertTo-Json -Compress`)
	var usbEvents interface{}
	if err := json.Unmarshal([]byte(usbOut), &usbEvents); err != nil {
		usbEvents = []interface{}{}
	}
	result["usb_events"] = usbEvents

	// TASK 10: Web Troubleshooting (HTTP 400-504, TLS, DNS, Proxy)
	webOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-EventLog -LogName System -EntryType Error,Warning -Source "Schannel", "DNS Client Events", "HttpEvent" -Newest 5 -ErrorAction SilentlyContinue | Select-Object TimeGenerated, Message | ConvertTo-Json -Compress`)
	var webEvents interface{}
	if err := json.Unmarshal([]byte(webOut), &webEvents); err != nil {
		webEvents = []interface{}{}
	}
	result["web_errors"] = webEvents

	return result
}

// parseWifiStatus parses 'netsh wlan show interfaces' output into a structured map
func parseWifiStatus(raw string) map[string]string {
	wifi := map[string]string{"status": "disconnected"}
	fields := map[string]string{
		"SSID":                 "ssid",
		"BSSID":                "bssid",
		"Signal":               "signal",
		"Radio type":           "radio_type",
		"State":                "state",
		"Receive rate (Mbps)":  "rx_mbps",
		"Transmit rate (Mbps)": "tx_mbps",
		"Channel":              "channel",
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		for label, key := range fields {
			if strings.HasPrefix(line, label) && strings.Contains(line, ":") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					wifi[key] = strings.TrimSpace(parts[1])
				}
			}
		}
	}
	if state, ok := wifi["state"]; ok && strings.ToLower(state) == "connected" {
		wifi["status"] = "connected"
	}
	return wifi
}
