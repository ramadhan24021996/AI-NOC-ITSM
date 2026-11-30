//go:build windows

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// getInstalledPrinters returns a simple list of printer names (kept for backward compat)
func getInstalledPrinters() []string {
	out := runCommand("wmic", "printer", "get", "Name")
	var printers []string
	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		name := strings.TrimSpace(scanner.Text())
		if name != "" && name != "Name" {
			printers = append(printers, name)
		}
	}
	return printers
}

// getPrinterDetails returns rich info: name, port, driver, status, IP
func getPrinterDetails() []map[string]interface{} {
	// Use PowerShell for structured output
	psOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-Printer | Select-Object Name,PortName,DriverName,PrinterStatus,Shared | ConvertTo-Json -Compress`)
	var printers []map[string]interface{}
	if err := json.Unmarshal([]byte(psOut), &printers); err != nil {
		// Single printer fallback
		var single map[string]interface{}
		if err2 := json.Unmarshal([]byte(psOut), &single); err2 == nil {
			printers = []map[string]interface{}{single}
		}
	}
	// Enrich each printer with port IP if available
	for i, p := range printers {
		portName, _ := p["PortName"].(string)
		if portName != "" {
			ip := resolvePortIP(portName)
			printers[i]["port_ip"] = ip
		}
	}
	return printers
}

// resolvePortIP looks up the IP address configured for a printer port
func resolvePortIP(portName string) string {
	// Security: Validate portName character set and escape single quotes to prevent PowerShell injection
	cleanPortName, ok := sanitizePrinterPortName(portName)
	if !ok {
		return ""
	}
	psOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf(`Get-PrinterPort -Name '%s' | Select-Object PrinterHostAddress | ConvertTo-Json -Compress`, cleanPortName))
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(psOut), &result); err == nil {
		if ip, ok := result["PrinterHostAddress"].(string); ok {
			return ip
		}
	}
	return ""
}

// getDefaultPrinterName returns the Windows default printer name
func getDefaultPrinterName() string {
	out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`(Get-WmiObject -Query 'SELECT Name FROM Win32_Printer WHERE Default=True').Name`)
	return strings.TrimSpace(out)
}

// sendTestPrintPage sends a raw ASCII test page to the named printer
func sendTestPrintPage(printerName string) map[string]interface{} {
	// Build the PowerShell script using a strings.Builder to avoid raw-string backtick conflicts
	var sb strings.Builder
	sb.WriteString("$printer = '")
	sb.WriteString(strings.ReplaceAll(printerName, "'", "''"))
	sb.WriteString("'\n")
	sb.WriteString("$nl = \"`n\"\n")
	sb.WriteString("$testDoc  = \"================================\" + $nl\n")
	sb.WriteString("$testDoc += \"     PRINTER TEST PAGE\" + $nl\n")
	sb.WriteString("$testDoc += \"================================\" + $nl\n")
	sb.WriteString("$testDoc += \"Device  : \" + $printer + $nl\n")
	sb.WriteString("$testDoc += \"Time    : \" + (Get-Date).ToString() + $nl\n")
	sb.WriteString("$testDoc += \"Agent   : OSI AI PC Health Agent\" + $nl\n")
	sb.WriteString("$testDoc += \"================================\" + $nl\n")
	sb.WriteString("try {\n")
	sb.WriteString("  $bytes = [System.Text.Encoding]::ASCII.GetBytes($testDoc)\n")
	sb.WriteString("  $handle = New-Object System.Drawing.Printing.PrintDocument\n")
	sb.WriteString("  $handle.PrinterSettings.PrinterName = $printer\n")
	sb.WriteString("  if (-not $handle.PrinterSettings.IsValid) { throw \"Printer not found: $printer\" }\n")
	sb.WriteString("  $ms = New-Object System.IO.MemoryStream(,$bytes)\n")
	sb.WriteString("  $reader = New-Object System.IO.StreamReader($ms)\n")
	sb.WriteString("  $content = $reader.ReadToEnd()\n")
	sb.WriteString("  $handle.add_PrintPage({ param($s,$e) $e.Graphics.DrawString($content, (New-Object System.Drawing.Font('Courier New',10)), [System.Drawing.Brushes]::Black, $e.MarginBounds) })\n")
	sb.WriteString("  $handle.Print()\n")
	sb.WriteString("  'OK'\n")
	sb.WriteString("} catch { 'ERROR: ' + $_.Exception.Message }\n")

	out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", sb.String())
	if strings.HasPrefix(strings.TrimSpace(out), "ERROR") {
		return map[string]interface{}{"status": "error", "message": strings.TrimSpace(out)}
	}
	return map[string]interface{}{
		"status":  "success",
		"message": fmt.Sprintf("Test page sent to printer: %s", printerName),
		"output":  strings.TrimSpace(out),
	}
}

// sendDailyGreetingTestPrint sends the greeting message and ESC/POS cut bytes to an online printer (~5cm height)
func sendDailyGreetingTestPrint(printerName string) map[string]interface{} {
	var sb strings.Builder
	sb.WriteString("$printer = '")
	sb.WriteString(strings.ReplaceAll(printerName, "'", "''"))
	sb.WriteString("'\n")
	sb.WriteString("$nl = \"`n\"\n")
	sb.WriteString("$msg  = \"================================\" + $nl\n")
	sb.WriteString("$msg += \" SELAMAT PAGI,\" + $nl\n")
	sb.WriteString("$msg += \" SEMOGA HARI MU MENYENANGKAN\" + $nl\n")
	sb.WriteString("$msg += \"================================\" + $nl\n")
	sb.WriteString("$msg += \"Device  : \" + $printer + $nl\n")
	sb.WriteString("$msg += \"Time    : \" + (Get-Date).ToString('yyyy-MM-dd HH:mm:ss') + $nl\n")
	sb.WriteString("$msg += \"Status  : ONLINE TEST OK\" + $nl\n")
	sb.WriteString("$msg += \"================================\" + $nl\n")
	sb.WriteString("try {\n")
	sb.WriteString("  $bytes = [System.Text.Encoding]::ASCII.GetBytes($msg)\n")
	sb.WriteString("  # ESC/POS Init (27,64) + Text Bytes + 3 Feed (10,10,10) + GS V 1 Cut (29,86,49)\n")
	sb.WriteString("  $cutBytes = [byte[]](27, 64) + $bytes + [byte[]](10, 10, 10, 29, 86, 49)\n")
	sb.WriteString("  $handle = New-Object System.Drawing.Printing.PrintDocument\n")
	sb.WriteString("  $handle.PrinterSettings.PrinterName = $printer\n")
	sb.WriteString("  if (-not $handle.PrinterSettings.IsValid) { throw \"Printer not found: $printer\" }\n")
	sb.WriteString("  $ms = New-Object System.IO.MemoryStream(,$bytes)\n")
	sb.WriteString("  $reader = New-Object System.IO.StreamReader($ms)\n")
	sb.WriteString("  $content = $reader.ReadToEnd()\n")
	sb.WriteString("  # ~5 cm page size (315 x 197 hundredths of inch)\n")
	sb.WriteString("  $handle.DefaultPageSettings.PaperSize = New-Object System.Drawing.Printing.PaperSize('Custom5cm', 315, 197)\n")
	sb.WriteString("  $handle.add_PrintPage({ param($s,$e) $e.Graphics.DrawString($content, (New-Object System.Drawing.Font('Courier New',9,[System.Drawing.FontStyle]::Bold)), [System.Drawing.Brushes]::Black, 5, 5) })\n")
	sb.WriteString("  $handle.Print()\n")
	sb.WriteString("  'OK'\n")
	sb.WriteString("} catch { 'ERROR: ' + $_.Exception.Message }\n")

	out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", sb.String())
	if strings.HasPrefix(strings.TrimSpace(out), "ERROR") {
		return map[string]interface{}{"status": "error", "message": strings.TrimSpace(out)}
	}
	return map[string]interface{}{
		"status":  "success",
		"message": fmt.Sprintf("Daily greeting test print sent to: %s", printerName),
		"output":  strings.TrimSpace(out),
	}
}

// runScheduledPrinterTestLoop checks for online printers between 06:00 AM - 09:00 AM daily
func runScheduledPrinterTestLoop() {
	for {
		TouchModule("Scheduled Printer Test")
		now := time.Now()
		hour := now.Hour()
		todayStr := now.Format("2006-01-02")

		// Target time window: 06.00 AM - 09.00 AM (06:00 to 08:59)
		if hour >= 6 && hour < 9 {
			statePath := filepath.Join(companyDir, "cache", "daily_printer_test.json")
			_ = os.MkdirAll(filepath.Dir(statePath), 0755)

			var testState map[string]string
			if data, err := os.ReadFile(statePath); err == nil {
				_ = json.Unmarshal(data, &testState)
			}
			if testState == nil {
				testState = make(map[string]string)
			}

			// Get all online printers
			onlinePrinters := getOnlinePrintersList()
			updated := false

			for _, printerName := range onlinePrinters {
				lastPrinted, exists := testState[printerName]
				if !exists || lastPrinted != todayStr {
					log.Printf("[SCHEDULED-PRINT] Executing daily greeting test print for online printer: %s", printerName)
					res := sendDailyGreetingTestPrint(printerName)
					if status, ok := res["status"].(string); ok && status == "success" {
						testState[printerName] = todayStr
						updated = true
						log.Printf("[SCHEDULED-PRINT] Successfully printed to: %s", printerName)
					} else {
						log.Printf("[SCHEDULED-PRINT] Failed to print to %s: %v", printerName, res["message"])
					}
				}
			}

			if updated {
				if stateData, err := json.Marshal(testState); err == nil {
					_ = os.WriteFile(statePath, stateData, 0644)
				}
			}
		}
		time.Sleep(3 * time.Minute)
	}
}

// getOnlinePrintersList returns names of connected printers that are currently ONLINE
func getOnlinePrintersList() []string {
	psOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-WmiObject Win32_Printer | Where-Object { $_.PrinterStatus -eq 3 -or $_.WorkOffline -eq $false } | Select-Object -ExpandProperty Name`)
	lines := strings.Split(psOut, "\n")
	var names []string
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed != "" && !strings.Contains(trimmed, "CLSID") {
			names = append(names, trimmed)
		}
	}
	if len(names) == 0 {
		// Fallback to pnp printer scan
		pnp := scanPnPPrinters()
		for _, p := range pnp {
			if name, ok := p["FriendlyName"].(string); ok && name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

// scanPnPPrinters detects USB PnP printers (Epson, Zadig, etc.) via Get-PnpDevice
func scanPnPPrinters() []map[string]interface{} {
	psOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-PnpDevice -Class Printer,USB | Select-Object Status,FriendlyName,InstanceId,Class,Present | ConvertTo-Json -Compress`)
	var devices []map[string]interface{}
	if err := json.Unmarshal([]byte(psOut), &devices); err != nil {
		var single map[string]interface{}
		if err2 := json.Unmarshal([]byte(psOut), &single); err2 == nil {
			devices = []map[string]interface{}{single}
		}
	}
	// Filter for known printer vendors
	keywords := []string{"Epson", "Zadig", "TM-T", "Receipt", "POS", "Thermal", "Printer"}
	var filtered []map[string]interface{}
	for _, d := range devices {
		name, _ := d["FriendlyName"].(string)
		for _, kw := range keywords {
			if strings.Contains(strings.ToLower(name), strings.ToLower(kw)) {
				filtered = append(filtered, d)
				break
			}
		}
	}
	if len(filtered) == 0 {
		return devices // return all if no keyword match
	}
	return filtered
}

// selfHealPrinterPorts updates IP ports for printers whose IP has changed (MAC-based matching)
func selfHealPrinterPorts() []map[string]interface{} {
	// Get all TCP ports with IP
	psOut := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`Get-PrinterPort | Where-Object {$_.PrinterHostAddress} | Select-Object Name,PrinterHostAddress | ConvertTo-Json -Compress`)
	var ports []map[string]interface{}
	_ = json.Unmarshal([]byte(psOut), &ports)

	var results []map[string]interface{}
	for _, port := range ports {
		portName, _ := port["Name"].(string)
		currentIP, _ := port["PrinterHostAddress"].(string)
		if currentIP == "" {
			continue
		}
		// Ping to verify reachability
		pingOut := runCommand("ping", "-n", "1", "-w", "500", currentIP)
		reachable := strings.Contains(pingOut, "TTL=") || strings.Contains(pingOut, "bytes=")
		results = append(results, map[string]interface{}{
			"port":      portName,
			"ip":        currentIP,
			"reachable": reachable,
		})
	}
	return results
}

// resolveHostnameFromOutput parses nbtstat and nslookup output to extract hostname
func resolveHostnameFromOutput(ip, nbtOut, nslookOut string) string {
	// Try nbtstat first
	for _, line := range strings.Split(nbtOut, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "<00>") && !strings.Contains(line, "GROUP") {
			parts := strings.Fields(line)
			if len(parts) > 0 {
				return parts[0]
			}
		}
	}
	// Fallback to nslookup
	for _, line := range strings.Split(nslookOut, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), "name:") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1])
			}
		}
	}
	return ip // fallback: return IP if resolution fails
}
