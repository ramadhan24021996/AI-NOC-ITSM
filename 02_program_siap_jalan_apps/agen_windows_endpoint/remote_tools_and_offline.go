//go:build windows

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func getRunningProcesses() []map[string]interface{} {
	out := runCommand("tasklist", "/NH", "/FO", "CSV")
	var list []map[string]interface{}

	scanner := bufio.NewScanner(strings.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Split(line, `","`)
		if len(parts) >= 5 {
			name := strings.Trim(parts[0], `"`)
			pidStr := strings.Trim(parts[1], `"`)
			memStr := strings.Trim(parts[4], `"`)

			memStr = strings.ReplaceAll(memStr, " K", "")
			memStr = strings.ReplaceAll(memStr, ".", "")
			memStr = strings.ReplaceAll(memStr, ",", "")

			var pid int
			var memKB int64
			_, _ = fmt.Sscanf(pidStr, "%d", &pid)
			_, _ = fmt.Sscanf(memStr, "%d", &memKB)

			list = append(list, map[string]interface{}{
				"pid":       pid,
				"name":      name,
				"memory_mb": float64(memKB) / 1024.0,
			})
		}
	}
	if len(list) > 15 {
		return list[:15]
	}
	return list
}

func getAnydeskID() string {
	paths := []string{
		filepath.Join(os.Getenv("PROGRAMDATA"), "AnyDesk", "system.conf"),
		filepath.Join(os.Getenv("APPDATA"), "AnyDesk", "system.conf"),
	}
	userMatches, _ := filepath.Glob(`C:\Users\*\AppData\Roaming\AnyDesk\system.conf`)
	paths = append(paths, userMatches...)

	for _, p := range paths {
		if fileExists(p) {
			file, err := os.Open(p)
			if err != nil {
				continue
			}
			scanner := bufio.NewScanner(file)
			for scanner.Scan() {
				line := scanner.Text()
				if strings.HasPrefix(line, "ad.anydesk.id=") {
					file.Close()
					val := strings.TrimSpace(strings.TrimPrefix(line, "ad.anydesk.id="))
					if val != "" {
						return val
					}
				}
			}
			file.Close()
		}
	}
	// Try CLI fallback query
	out := runCommand("cmd.exe", "/c", `for /f "delims=" %i in ('where anydesk 2^>nul') do @%i --get-id`)
	out = strings.TrimSpace(out)
	if out != "" && !strings.Contains(out, "not found") && !strings.Contains(out, "error") {
		return out
	}
	return ""
}

func getRustdeskID() string {
	paths := []string{
		filepath.Join(os.Getenv("APPDATA"), "RustDesk", "config", "RustDesk.toml"),
		filepath.Join(os.Getenv("APPDATA"), "RustDesk", "config", "RustDesk2.toml"),
		filepath.Join(os.Getenv("PROGRAMDATA"), "RustDesk", "config", "RustDesk.toml"),
		filepath.Join(os.Getenv("PROGRAMDATA"), "RustDesk", "config", "RustDesk2.toml"),
		`C:\Windows\ServiceProfiles\LocalService\AppData\Roaming\RustDesk\config\RustDesk.toml`,
		`C:\Windows\ServiceProfiles\LocalService\AppData\Roaming\RustDesk\config\RustDesk2.toml`,
	}
	userMatches, _ := filepath.Glob(`C:\Users\*\AppData\Roaming\RustDesk\config\RustDesk*.toml`)
	paths = append(paths, userMatches...)

	for _, p := range paths {
		if fileExists(p) {
			bytes, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			lines := strings.Split(string(bytes), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "id") || strings.HasPrefix(line, "id =") {
					parts := strings.SplitN(line, "=", 2)
					if len(parts) == 2 {
						idVal := strings.Trim(strings.TrimSpace(parts[1]), `"' `)
						if idVal != "" {
							return idVal
						}
					}
				}
			}
		}
	}
	// Try CLI fallback query
	out := runCommand("cmd.exe", "/c", `for /f "delims=" %i in ('where rustdesk 2^>nul') do @%i --get-id`)
	out = strings.TrimSpace(out)
	if out != "" && !strings.Contains(out, "not found") && !strings.Contains(out, "error") {
		return out
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// sendTelemetry posts the payload to Ingestion server or caches locally if down
func sendTelemetry(payload TelemetryPayload) {
	fmt.Println("[AGENT] Sending telemetry via HTTP...")
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		fmt.Printf("[AGENT ERROR] Marshal failed: %v\n", err)
		return
	}

	targetURL := fmt.Sprintf("http://%s:%d/telemetry", masterIP, IngestionPort)
	req, err := http.NewRequest("POST", targetURL, bytes.NewBuffer(payloadBytes))
	if err != nil {
		fmt.Printf("[AGENT ERROR] Request creation failed: %v. Saving to cache.\n", err)
		saveToOfflineCache(payloadBytes)
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := sharedHTTPClient.Do(req)

	if err != nil || resp.StatusCode >= 400 {
		statusStr := "unknown"
		if resp != nil {
			statusStr = strconv.Itoa(resp.StatusCode)
			resp.Body.Close()
		}
		fmt.Printf("[AGENT ERROR] HTTP POST failed (Status: %s): %v. Saving to cache.\n", statusStr, err)
		saveToOfflineCache(payloadBytes)
	} else {
		resp.Body.Close()
		fmt.Println("[AGENT] Telemetry sent successfully!")
		go flushOfflineCache()
	}
}

func saveToOfflineCache(data []byte) {
	queueDir := filepath.Join(cacheDir, "telemetry_queue")
	_ = os.MkdirAll(queueDir, 0755)

	filename := fmt.Sprintf("%d-%s.json", time.Now().UnixNano(), uuid.New().String()[:8])
	path := filepath.Join(queueDir, filename)
	_ = os.WriteFile(path, data, 0644)
}

func flushOfflineCache() {
	queueDir := filepath.Join(cacheDir, "telemetry_queue")
	files, err := os.ReadDir(queueDir)
	if err != nil || len(files) == 0 {
		return
	}

	targetURL := fmt.Sprintf("http://%s:%d/telemetry", masterIP, IngestionPort)

	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		path := filepath.Join(queueDir, f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		req, err := http.NewRequest("POST", targetURL, bytes.NewBuffer(data))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			resp, err := sharedHTTPClient.Do(req)
			if err == nil && resp.StatusCode < 400 {
				resp.Body.Close()
				_ = os.Remove(path)
				continue
			}
			if resp != nil {
				resp.Body.Close()
			}
		}
		break
	}
}
