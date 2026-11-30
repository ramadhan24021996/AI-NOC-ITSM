//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowTextW             = user32.NewProc("GetWindowTextW")
	procGetLastInputInfo           = user32.NewProc("GetLastInputInfo")
	procSendMessageTimeoutW        = user32.NewProc("SendMessageTimeoutW")
	procGetTickCount               = kernel32.NewProc("GetTickCount")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
)

type LASTINPUTINFO struct {
	cbSize uint32
	dwTime uint32
}

func getForegroundWindowText(hwnd uintptr) string {
	buf := make([]uint16, 512)
	ret, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ret == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func getWindowProcessID(hwnd uintptr) uint32 {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func getProcessName(pid uint32) string {
	const PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
	hProcess, _, _ := procOpenProcess.Call(PROCESS_QUERY_LIMITED_INFORMATION, 0, uintptr(pid))
	if hProcess == 0 {
		return "unknown.exe"
	}
	defer procCloseHandle.Call(hProcess)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	ret, _, _ := procQueryFullProcessImageNameW.Call(hProcess, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ret == 0 {
		return "unknown.exe"
	}
	fullPath := syscall.UTF16ToString(buf[:size])
	return filepath.Base(fullPath)
}

func getIdleTimeMillis() uint32 {
	var lii LASTINPUTINFO
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	ret, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if ret == 0 {
		return 0
	}
	tickCount, _, _ := procGetTickCount.Call()
	if uint32(tickCount) < lii.dwTime {
		return 0
	}
	return uint32(tickCount) - lii.dwTime
}

func isWindowResponding(hwnd uintptr) bool {
	const (
		WM_NULL          = 0x0000
		SMTO_ABORTIFHUNG = 0x0002
	)
	var result uintptr
	ret, _, _ := procSendMessageTimeoutW.Call(
		hwnd,
		WM_NULL,
		0,
		0,
		SMTO_ABORTIFHUNG,
		2000,
		uintptr(unsafe.Pointer(&result)),
	)
	return ret != 0
}

func detectRecentCrashes() []map[string]interface{} {
	cmdStr := `Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='Application Error'; Id=1000; StartTime=(Get-Date).AddSeconds(-15)} -ErrorAction SilentlyContinue | Select-Object TimeCreated, Message | ConvertTo-Json -Compress`
	out := runCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", cmdStr)
	out = strings.TrimSpace(out)
	if out == "" || out == "null" {
		return nil
	}
	var logs []map[string]interface{}
	if err := json.Unmarshal([]byte(out), &logs); err != nil {
		var single map[string]interface{}
		if err2 := json.Unmarshal([]byte(out), &single); err2 == nil {
			logs = []map[string]interface{}{single}
		}
	}
	return logs
}

func parseBrowserTitle(title string, procName string) (string, string) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", ""
	}
	var suffix string
	switch procName {
	case "chrome.exe":
		suffix = " - Google Chrome"
	case "msedge.exe":
		suffix = " - Microsoft Edge"
		// Edge sometimes uses " - Work - Microsoft Edge" etc, but this handles the basic case
	case "firefox.exe":
		suffix = " — Mozilla Firefox"
	case "opera.exe":
		suffix = " - Opera"
	case "brave.exe":
		suffix = " - Brave"
	default:
		return title, ""
	}
	if strings.HasSuffix(title, suffix) {
		tabTitle := strings.TrimSuffix(title, suffix)
		domain := estimateDomainFromTitle(tabTitle)
		return tabTitle, domain
	}
	// Fallback if suffix is not exact (e.g. Opera often drops the suffix)
	domain := estimateDomainFromTitle(title)
	return title, domain
}

func estimateDomainFromTitle(title string) string {
	words := strings.Fields(title)
	for _, w := range words {
		if strings.Contains(w, ".") && !strings.HasSuffix(w, ".") && !strings.HasPrefix(w, ".") {
			return strings.ToLower(w)
		}
	}
	tLower := strings.ToLower(title)
	if strings.Contains(tLower, "github") {
		return "github.com"
	} else if strings.Contains(tLower, "google") {
		return "google.com"
	} else if strings.Contains(tLower, "youtube") {
		return "youtube.com"
	} else if strings.Contains(tLower, "stackoverflow") {
		return "stackoverflow.com"
	} else if strings.Contains(tLower, "azure") {
		return "portal.azure.com"
	} else if strings.Contains(tLower, "aws") || strings.Contains(tLower, "amazon web services") {
		return "aws.amazon.com"
	} else if strings.Contains(tLower, "chatgpt") || strings.Contains(tLower, "openai") {
		return "chatgpt.com"
	} else if strings.Contains(tLower, "noc") && strings.Contains(tLower, "ai") {
		return "noc.dashboard.local"
	}
	return ""
}

func sendHTTPEvent(endpoint string, payload interface{}) {
	bytesData, err := json.Marshal(payload)
	if err != nil {
		return
	}
	url := fmt.Sprintf("http://%s:%d%s", masterIP, IngestionPort, endpoint)

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(bytesData))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")

	// Phase 2 Hardening: Auth token
	keyStr := string(securityKey) // [K-01] no literal fallback
	req.Header.Set("Authorization", "Bearer "+keyStr)

	// Phase 3 Hardening: OpenTelemetry Trace Context & SLA Pipeline
	traceID := fmt.Sprintf("trace-%d-%x", time.Now().UnixNano(), time.Now().UnixNano()%10000)
	spanID := fmt.Sprintf("span-%x", time.Now().UnixNano()%1000)
	req.Header.Set("X-Trace-Id", traceID)
	req.Header.Set("X-Span-Id", spanID)
	req.Header.Set("X-Agent-Timestamp", fmt.Sprintf("%d", time.Now().UnixNano()))

	resp, err := sharedHTTPClient.Do(req)
	if err == nil {
		resp.Body.Close()
	} else {
		// Log error locally
		fmt.Printf("[AGENT ERROR] Failed to send HTTP event to %s: %v\n", url, err)
	}
}
