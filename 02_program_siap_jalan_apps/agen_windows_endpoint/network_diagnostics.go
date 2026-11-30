//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strings"
)

func collectDeepDiagnostics() map[string]interface{} {
	res := map[string]interface{}{
		"network":        "Failed to fetch IP details",
		"apps":           []interface{}{},
		"webs":           []interface{}{},
		"printers":       map[string]interface{}{"installed_list": getInstalledPrinters()},
		"window_titles":  []interface{}{},
		"hung_apps":      []interface{}{},
		"service_status": map[string]interface{}{},
		"windows_update": map[string]interface{}{},
		"health_alerts":  []interface{}{},
		"health_summary": map[string]interface{}{
			"total_open_windows":        0,
			"hung_app_count":            0,
			"stopped_critical_services": []interface{}{},
			"pending_updates":           0,
			"failed_updates":            0,
			"alert_count":               0,
		},
	}

	// 1. Network: ipconfig /all
	netOut := runCommand("ipconfig", "/all")
	if netOut != "" {
		res["network"] = netOut
		res["network_advanced"] = parseIpconfig(netOut)
	}

	// 2. Apps: Top processes dengan CPU%, Memory%, Status (Responding/Not Responding)
	// Menggunakan Get-CimInstance untuk CPU real (PercentProcessorTime) dan Get-Process untuk info lainnya
	appJson := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`$procs = Get-Process | Sort-Object CPU -Descending | Select-Object -First 15;`+
			`$result = $procs | ForEach-Object {`+
			`  $cpu = [math]::Round($_.CPU, 1);`+
			`  $memMB = [math]::Round($_.WorkingSet64 / 1MB, 1);`+
			`  $status = if ($_.Responding) { 'Running' } else { 'Not Responding' };`+
			`  $statusCode = if ($_.Responding) { 'R' } else { 'Z' };`+
			`  $title = if ($_.MainWindowTitle) { $_.MainWindowTitle } else { $_.Name };`+
			`  [PSCustomObject]@{`+
			`    Id=$_.Id; Name=$_.Name; MainWindowTitle=$title;`+
			`    CPU=$cpu; Memory=$memMB; Status=$status; StatusCode=$statusCode`+
			`  }`+
			`};`+
			`$result | ConvertTo-Json -Compress`)
	if appJson != "" {
		var apps []interface{}
		if err := json.Unmarshal([]byte(appJson), &apps); err == nil {
			res["apps"] = apps
		} else {
			// Single object fallback
			var app map[string]interface{}
			if err := json.Unmarshal([]byte(appJson), &app); err == nil {
				res["apps"] = []interface{}{app}
			}
		}
	}

	// 3. Web Connections: netstat -ano
	netstatOut := runCommand("netstat", "-ano")
	var webs []interface{}
	scanner := bufio.NewScanner(strings.NewReader(netstatOut))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "ESTABLISHED") && (strings.Contains(line, ":80 ") || strings.Contains(line, ":443 ")) {
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				pidVal := "Unknown"
				if len(parts) > 4 {
					pidVal = parts[4]
				}
				webs = append(webs, map[string]interface{}{
					"local":  parts[1],
					"remote": parts[2],
					"pid":    pidVal,
				})
			}
		}
	}
	res["webs"] = webs

	// 3b. WiFi Detection via netsh wlan show interfaces
	var wifiInfo map[string]interface{}
	netshOut := runCommand("netsh", "wlan", "show", "interfaces")
	if netshOut != "" && strings.Contains(netshOut, "SSID") {
		wifiInfo = make(map[string]interface{})
		for _, line := range strings.Split(netshOut, "\n") {
			line = strings.TrimSpace(line)
			kv := strings.SplitN(line, ":", 2)
			if len(kv) < 2 {
				continue
			}
			key := strings.TrimSpace(kv[0])
			val := strings.TrimSpace(kv[1])
			switch {
			case strings.EqualFold(key, "SSID") && !strings.Contains(key, "BSSID"):
				wifiInfo["ssid"] = val
			case strings.Contains(strings.ToLower(key), "bssid"):
				wifiInfo["bssid"] = val
			case strings.Contains(strings.ToLower(key), "signal"):
				wifiInfo["signal"] = val
			case strings.Contains(strings.ToLower(key), "channel"):
				wifiInfo["channel"] = val
			case strings.Contains(strings.ToLower(key), "authentication"):
				wifiInfo["security"] = val
			case strings.Contains(strings.ToLower(key), "state"):
				wifiInfo["state"] = val
			case strings.Contains(strings.ToLower(key), "radio type") || strings.Contains(strings.ToLower(key), "jenis radio"):
				wifiInfo["radio_type"] = val
			}
		}
	}
	if wifiInfo == nil {
		wifiInfo = map[string]interface{}{
			"ssid":   "",
			"signal": "N/A",
			"state":  "Disconnected",
		}
	}
	res["wifi_info"] = wifiInfo
	// Update network_advanced wifi fields for UI compatibility
	if netAdv, ok := res["network_advanced"].(map[string]interface{}); ok {
		netAdv["wifi_ssid"] = wifiInfo["ssid"]
		netAdv["wifi_bssid"] = wifiInfo["bssid"]
		netAdv["wifi_channel"] = wifiInfo["channel"]
		netAdv["wifi_signal"] = wifiInfo["signal"]
		netAdv["wifi_security"] = wifiInfo["security"]
	}

	// 3c. USB Devices via Get-PnpDevice (PowerShell)
	usbJson := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-PnpDevice | Where-Object {$_.Class -in @('USB','HIDClass','DiskDrive','Image','Biometric','AudioEndpoint','Printer','Camera','Bluetooth','Scanner','WIA','POS','POSBarcodeScanner','BarcodeScanner') -or $_.FriendlyName -like '*Scanner*' -or $_.FriendlyName -like '*Barcode*'} | `+
			`Select-Object @{N='description';E={$_.FriendlyName}},@{N='type';E={$_.Class}},@{N='status';E={$_.Status}},@{N='vendor_id';E={$_.InstanceId}} | `+
			`ConvertTo-Json -Compress`)
	var usbDevices []interface{}
	if usbJson != "" {
		if err := json.Unmarshal([]byte(usbJson), &usbDevices); err != nil {
			var singleDev map[string]interface{}
			if err2 := json.Unmarshal([]byte(usbJson), &singleDev); err2 == nil {
				usbDevices = []interface{}{singleDev}
			}
		}
	}
	if usbDevices == nil {
		usbDevices = []interface{}{}
	}
	res["usb_devices"] = usbDevices

	criticalServices := []string{"Spooler", "LanmanServer", "Dnscache", "Wuauserv"}
	serviceStatus := make(map[string]string)
	var stoppedCritical []string
	var healthAlerts []map[string]interface{}
	for _, svc := range criticalServices {
		out := runCommand("sc", "query", svc)
		status := "UNKNOWN"
		if strings.Contains(out, "RUNNING") {
			status = "RUNNING"
		} else if strings.Contains(out, "STOPPED") {
			status = "STOPPED"
			stoppedCritical = append(stoppedCritical, svc)
			healthAlerts = append(healthAlerts, map[string]interface{}{
				"type": "service",
				"msg":  fmt.Sprintf("Critical service %s is STOPPED", svc),
			})
		}
		serviceStatus[svc] = status
	}
	res["service_status"] = serviceStatus
	res["stopped_critical"] = stoppedCritical

	// 5. Windows Update
	wuStatus := map[string]interface{}{
		"service_status": "RUNNING",
		"total_pending":  0,
		"failed_updates": []interface{}{},
	}
	wuSvcOut := runCommand("sc", "query", "wuauserv")
	if !strings.Contains(wuSvcOut, "RUNNING") {
		wuStatus["service_status"] = "STOPPED"
	}
	res["windows_update"] = wuStatus

	// 6. Summary counts
	var totalOpenWindows int
	if appsList, ok := res["apps"].([]interface{}); ok {
		totalOpenWindows = len(appsList)
	}
	res["health_alerts"] = healthAlerts
	res["health_summary"] = map[string]interface{}{
		"total_open_windows":        totalOpenWindows,
		"hung_app_count":            0,
		"stopped_critical_services": stoppedCritical,
		"pending_updates":           0,
		"failed_updates":            0,
		"alert_count":               len(healthAlerts),
	}

	return res
}
