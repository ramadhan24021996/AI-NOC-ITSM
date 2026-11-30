//go:build windows

package main

import (
	"fmt"
	"strings"
)

func parseIpconfig(output string) map[string]interface{} {
	netInfo := map[string]interface{}{
		"gateway":     "—",
		"dns":         "—",
		"dhcp":        "No",
		"mac":         "—",
		"vpn_status":  "Disconnected",
		"wifi_signal": "N/A",
	}

	lines := strings.Split(output, "\n")
	var dnsServers []string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if strings.Contains(line, "Physical Address") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				netInfo["mac"] = strings.TrimSpace(parts[1])
			}
		} else if strings.Contains(line, "DHCP Enabled") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				netInfo["dhcp"] = strings.TrimSpace(parts[1])
			}
		} else if strings.Contains(line, "Default Gateway") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				val := strings.TrimSpace(parts[1])
				if val != "" {
					netInfo["gateway"] = val
				}
			}
		} else if strings.Contains(line, "DNS Servers") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				val := strings.TrimSpace(parts[1])
				if val != "" {
					dnsServers = append(dnsServers, val)
				}
			}
		} else if len(dnsServers) > 0 && !strings.Contains(line, ".") && !strings.Contains(line, ":") {
			// Additional DNS Servers listed on separate lines
			dnsServers = append(dnsServers, line)
		}
	}

	if len(dnsServers) > 0 {
		netInfo["dns"] = strings.Join(dnsServers, ", ")
	}

	// Detect VPN status from adapter names or output contents
	lowerOut := strings.ToLower(output)
	if strings.Contains(lowerOut, "tunnel") || strings.Contains(lowerOut, "vpn") || strings.Contains(lowerOut, "wireguard") || strings.Contains(lowerOut, "openvpn") {
		netInfo["vpn_status"] = "Connected"
	}

	// ── Real Network Telemetry Measurement (P0 Fix: No more static data) ────────
	// Use Windows ping to measure actual latency, jitter, and packet loss.
	// Target: gateway (if available) else 8.8.8.8 as fallback
	pingTarget := "8.8.8.8"
	if gw, ok := netInfo["gateway"].(string); ok && gw != "" && gw != "—" {
		pingTarget = strings.Fields(gw)[0] // Handle "192.168.1.1 (preferred)" format
	}

	var pingLatency, pingJitter, packetLoss int
	var bwDown, bwUp int

	// Run ping -n 4 to gateway/8.8.8.8 and parse real RTT
	pingOut := runCommand("ping", "-n", "4", pingTarget)
	pingLatency, pingJitter, packetLoss = parsePingOutputWindows(pingOut)

	// Bandwidth: attempt netsh wlan show interfaces for signal-based estimation
	// Real bandwidth measurement requires active download test; we use signal quality as proxy
	wlanOut := runCommand("netsh", "wlan", "show", "interfaces")
	bwDown, bwUp = estimateBandwidthFromSignal(wlanOut)

	netInfo["ping_latency_ms"] = pingLatency
	netInfo["jitter_ms"] = pingJitter
	netInfo["packet_loss_pct"] = packetLoss
	netInfo["bandwidth_download_kbps"] = bwDown
	netInfo["bandwidth_upload_kbps"] = bwUp
	netInfo["ping_target"] = pingTarget

	return netInfo
}

// parsePingOutputWindows parses Windows ping output to extract real RTT metrics.
// Example line: "Minimum = 4ms, Maximum = 12ms, Average = 7ms"
func parsePingOutputWindows(output string) (avgMs, jitterMs, lossPercent int) {
	avgMs = -1
	jitterMs = 0
	lossPercent = 100 // default: assume all lost if parse fails

	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)

		// Packet loss: "Packets: Sent = 4, Received = 3, Lost = 1 (25% loss)"
		if strings.Contains(line, "Lost") && strings.Contains(line, "%") {
			start := strings.Index(line, "(")
			end := strings.Index(line, "%")
			if start >= 0 && end > start {
				lossPart := strings.TrimSpace(line[start+1 : end])
				fmt.Sscanf(lossPart, "%d", &lossPercent)
			}
		}

		// RTT stats: "Minimum = 4ms, Maximum = 12ms, Average = 7ms"
		if strings.Contains(line, "Minimum") && strings.Contains(line, "Average") {
			var minMs, maxMs int
			// Try to extract min, max, avg
			parts := strings.Split(line, ",")
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if strings.Contains(part, "Minimum") {
					fmt.Sscanf(strings.ReplaceAll(part, "ms", ""), "Minimum = %d", &minMs)
				} else if strings.Contains(part, "Maximum") {
					fmt.Sscanf(strings.ReplaceAll(part, "ms", ""), "Maximum = %d", &maxMs)
				} else if strings.Contains(part, "Average") {
					fmt.Sscanf(strings.ReplaceAll(part, "ms", ""), "Average = %d", &avgMs)
				}
			}
			if maxMs > minMs {
				jitterMs = maxMs - minMs
			}
		}
	}

	if avgMs < 0 {
		avgMs = 0 // Host unreachable: report 0 with 100% loss
	}
	return avgMs, jitterMs, lossPercent
}

// estimateBandwidthFromSignal extracts signal quality from netsh output
// and uses a lookup table to estimate download/upload bandwidth.
// This is an approximation — true bandwidth requires an active speed test.
func estimateBandwidthFromSignal(wlanOut string) (downloadKbps, uploadKbps int) {
	downloadKbps = 0
	uploadKbps = 0

	for _, line := range strings.Split(wlanOut, "\n") {
		line = strings.TrimSpace(line)
		// "Signal           : 72%"
		if strings.Contains(line, "Signal") && strings.Contains(line, "%") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(strings.ReplaceAll(parts[1], "%", ""))
				var signal int
				fmt.Sscanf(valStr, "%d", &signal)
				// Signal quality → estimated bandwidth (802.11n typical ranges)
				switch {
				case signal >= 80:
					downloadKbps = 54000
					uploadKbps = 20000
				case signal >= 60:
					downloadKbps = 30000
					uploadKbps = 10000
				case signal >= 40:
					downloadKbps = 10000
					uploadKbps = 4000
				case signal >= 20:
					downloadKbps = 2000
					uploadKbps = 1000
				default:
					downloadKbps = 500
					uploadKbps = 256
				}
				return downloadKbps, uploadKbps
			}
		}
		// Wired connection – check "Receive rate" from netsh interface show
		if strings.Contains(strings.ToLower(line), "receive rate") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				valStr := strings.TrimSpace(parts[1])
				var rate float64
				fmt.Sscanf(valStr, "%f", &rate)
				downloadKbps = int(rate * 1000) // Mbps → Kbps
				uploadKbps = downloadKbps / 3
				return downloadKbps, uploadKbps
			}
		}
	}
	// Ethernet fallback: no wifi signal – use netsh interface ipv4 show subinterface
	ethernetOut := runCommand("netsh", "interface", "ipv4", "show", "subinterfaces")
	for _, line := range strings.Split(ethernetOut, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 {
			var speed int
			n, _ := fmt.Sscanf(fields[0], "%d", &speed)
			if n == 1 && speed > 0 {
				downloadKbps = speed * 1000
				uploadKbps = speed * 1000
				return downloadKbps, uploadKbps
			}
		}
	}

	return 0, 0
}
