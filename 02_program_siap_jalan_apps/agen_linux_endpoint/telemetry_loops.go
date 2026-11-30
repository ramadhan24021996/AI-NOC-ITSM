//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func sendHTTPEvent(path string, payload interface{}) {
	payloadBytes, _ := json.Marshal(payload)
	targetURL := fmt.Sprintf("http://%s:%d%s", masterIP, IngestionPort, path)
	req, _ := http.NewRequest("POST", targetURL, bytes.NewBuffer(payloadBytes))
	req.Header.Set("Content-Type", "application/json")
	resp, err := sharedHTTPClient.Do(req)
	if err != nil {
		fmt.Printf("[AGENT ERROR] HTTP send failed to %s: %v\n", path, err)
	} else {
		resp.Body.Close()
	}

	// FIX-01: Direct relay to Dashboard Server /api/activity & /api/browser-events
	dashPath := path
	if !strings.HasPrefix(dashPath, "/api") {
		dashPath = "/api" + path
	}
	for _, port := range []int{80, 9999} {
		dashURL := fmt.Sprintf("http://%s:%d%s", masterIP, port, dashPath)
		reqDash, errDash := http.NewRequest("POST", dashURL, bytes.NewBuffer(payloadBytes))
		if errDash == nil {
			reqDash.Header.Set("Content-Type", "application/json")
			if respDash, errDashDo := sharedHTTPClient.Do(reqDash); errDashDo == nil {
				respDash.Body.Close()
				break
			}
		}
	}
}

func startTelemetryLoop() {
	// Keepalive: sentuh module setiap 20s agar watchdog (threshold 30s) tidak trigger
	// saat HTTP send sedang berjalan (timeout sampai 8 detik)
	go func() {
		for {
			TouchModule("Telemetry Collector")
			time.Sleep(20 * time.Second)
		}
	}()

	for {
		TouchModule("Telemetry Collector")
		fmt.Println("[AGENT] Sending telemetry...")
		payload := buildTelemetryPayload()
		payloadBytes, err := json.Marshal(payload)
		if err == nil {
			targetURL := fmt.Sprintf("http://%s:%d/ingest", masterIP, IngestionPort)
			req, _ := http.NewRequest("POST", targetURL, bytes.NewBuffer(payloadBytes))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+string(securityKey))
			resp, err := sharedHTTPClient.Do(req)
			if err != nil {
				fmt.Printf("[AGENT ERROR] Telemetry failed: %v\n", err)
				setConnectionStatus("OFFLINE")
			} else {
				resp.Body.Close()
				fmt.Println("[AGENT] Telemetry sent successfully!")
				setConnectionStatus("ONLINE")
			}
		}
		time.Sleep(TelemetryInterval)
	}
}

// parsePingOutputLinux parses Linux ping output to extract avg latency, jitter (mdev), packet loss.
// Example stat line: "rtt min/avg/max/mdev = 1.234/2.567/4.123/1.456 ms"
// Example loss line: "4 packets transmitted, 3 received, 25% packet loss"
func parsePingOutputLinux(output string) (avgMs, mdevMs, lossPercent int) {
	avgMs = 0
	mdevMs = 0
	lossPercent = 100 // default: all lost

	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)

		// Packet loss
		if strings.Contains(line, "packet loss") {
			// "25% packet loss" or "0% packet loss"
			parts := strings.Fields(line)
			for _, p := range parts {
				if strings.HasSuffix(p, "%") {
					lossStr := strings.TrimSuffix(p, "%")
					fmt.Sscanf(lossStr, "%d", &lossPercent)
					break
				}
			}
		}

		// RTT: "rtt min/avg/max/mdev = 1.234/5.678/12.345/2.123 ms"
		if strings.HasPrefix(line, "rtt") || strings.HasPrefix(line, "round-trip") {
			// Split on "=" and then "/"
			eqParts := strings.SplitN(line, "=", 2)
			if len(eqParts) == 2 {
				vals := strings.Fields(eqParts[1])
				if len(vals) > 0 {
					components := strings.Split(vals[0], "/")
					if len(components) >= 4 {
						// min/avg/max/mdev
						var avg, mdev float64
						fmt.Sscanf(components[1], "%f", &avg)
						fmt.Sscanf(components[3], "%f", &mdev)
						avgMs = int(avg)
						mdevMs = int(mdev)
					}
				}
			}
		}
	}
	return avgMs, mdevMs, lossPercent
}

// measureLinuxBandwidth attempts to estimate bandwidth.
// For WiFi: reads signal from /proc/net/wireless (Mbps approximation).
// For Ethernet: reads link speed from /sys/class/net/<iface>/speed.
func measureLinuxBandwidth() (downloadKbps, uploadKbps int) {
	// 1. Try Ethernet via /sys/class/net
	netDirOut := runCommand("bash", "-c", "ls /sys/class/net/ 2>/dev/null")
	for _, iface := range strings.Fields(netDirOut) {
		if iface == "lo" {
			continue
		}
		speedRaw := runCommand("bash", "-c", "cat /sys/class/net/"+iface+"/speed 2>/dev/null")
		speedRaw = strings.TrimSpace(speedRaw)
		if speedRaw != "" && speedRaw != "-1" {
			var speedMbps int
			n, _ := fmt.Sscanf(speedRaw, "%d", &speedMbps)
			if n == 1 && speedMbps > 0 {
				downloadKbps = speedMbps * 1000
				uploadKbps = speedMbps * 1000
				return downloadKbps, uploadKbps
			}
		}
	}

	// 2. Fallback: WiFi signal from /proc/net/wireless → estimate Mbps
	wirelessRaw := runCommand("bash", "-c", "cat /proc/net/wireless 2>/dev/null | tail -1")
	if wirelessRaw != "" {
		fields := strings.Fields(wirelessRaw)
		if len(fields) >= 4 {
			var signal float64
			sigStr := strings.TrimSuffix(fields[3], ".")
			n2, _ := fmt.Sscanf(sigStr, "%f", &signal)
			if n2 == 1 {
				// /proc/net/wireless reports signal in dBm (usually negative)
				// Convert to estimated throughput
				switch {
				case signal >= -50:
					downloadKbps = 54000
					uploadKbps = 20000
				case signal >= -60:
					downloadKbps = 30000
					uploadKbps = 10000
				case signal >= -70:
					downloadKbps = 10000
					uploadKbps = 4000
				case signal >= -80:
					downloadKbps = 2000
					uploadKbps = 1000
				default:
					downloadKbps = 500
					uploadKbps = 256
				}
				return downloadKbps, uploadKbps
			}
		}
	}

	return 0, 0
}
