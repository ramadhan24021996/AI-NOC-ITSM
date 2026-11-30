package api

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// validHostOrIP validates that a string is a safe IP address or hostname
// (no shell metacharacters, no command injection vectors).
var reValidHostname = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-\.]{0,253}[a-zA-Z0-9])?$`)

func isValidTargetHost(s string) bool {
	if s == "" {
		return false
	}
	// Accept valid IPv4/IPv6
	if ip := net.ParseIP(s); ip != nil {
		return true
	}
	// Accept valid hostname pattern (RFC 952/1123)
	return reValidHostname.MatchString(s) && !strings.Contains(s, "..")
}

// isValidRustdeskID validates rustdesk IDs (numeric or alphanumeric, no shell chars)
var reValidRustdeskID = regexp.MustCompile(`^[a-zA-Z0-9_\-]{1,64}$`)

func isValidRustdeskID(s string) bool {
	return reValidRustdeskID.MatchString(s)
}

// TestRemoteTool tests network availability of remote utility.
func (h *Handler) TestRemoteTool(c *gin.Context) {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://host.docker.internal:44600/launcher/health")
	if err == nil && resp.StatusCode == 200 {
		c.JSON(http.StatusOK, gin.H{"found": true, "version": "v1.0 (Live)"})
	} else {
		c.JSON(http.StatusServiceUnavailable, gin.H{"found": false, "version": "Unavailable"})
	}
}

// SyncRemoteRoutes synchronizes routing tables to agent nodes.
func (h *Handler) SyncRemoteRoutes(c *gin.Context) {
	if h.rdb != nil {
		h.rdb.Publish(c.Request.Context(), "fleet_commands", `{"command":"SYNC_ROUTES"}`)
		c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Routes synchronization command broadcasted"})
	} else {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Redis broker not available"})
	}
}

func dispatchRemoteLauncher(toolLower, targetIP, rustdeskID, launchURL string, launcherPayload map[string]interface{}) (string, bool) {
	launcherStatus := "relay_required"
	executedLocally := false

	launcherURLs := []string{
		"http://127.0.0.1:44600/launch",
		"http://localhost:44600/launch",
		"http://host.docker.internal:44600/launch",
	}

	httpClient := &http.Client{Timeout: 2 * time.Second}
	payloadBytes, _ := json.Marshal(launcherPayload)

	for _, lURL := range launcherURLs {
		reqObj, err := http.NewRequest("POST", lURL, bytes.NewBuffer(payloadBytes))
		if err == nil {
			reqObj.Header.Set("Content-Type", "application/json")
			resp, err := httpClient.Do(reqObj)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return "online", true
				}
			}
		}
	}

	// Channel B: Direct System Command Execution on host OS if launcher port not reachable
	// SECURITY: Validate all inputs before passing to exec.Command to prevent command injection
	if isValidTargetHost(targetIP) || toolLower == "rustdesk" {
		switch toolLower {
		case "rdp":
			if isValidTargetHost(targetIP) {
				if _, err := exec.LookPath("mstsc.exe"); err == nil {
					if exec.Command("mstsc.exe", "/v:"+targetIP).Start() == nil {
						return "launched_locally", true
					}
				} else if _, err := exec.LookPath("xfreerdp"); err == nil {
					if exec.Command("xfreerdp", "/v:"+targetIP).Start() == nil {
						return "launched_locally", true
					}
				}
			}
		case "vnc":
			if isValidTargetHost(targetIP) {
				if _, err := exec.LookPath("vncviewer"); err == nil {
					if exec.Command("vncviewer", targetIP).Start() == nil {
						return "launched_locally", true
					}
				}
			}
		case "rustdesk":
			targetID := rustdeskID
			if targetID == "" {
				targetID = targetIP
			}
			if isValidRustdeskID(targetID) {
				if _, err := exec.LookPath("rustdesk"); err == nil {
					if exec.Command("rustdesk", "--connect", targetID).Start() == nil {
						return "launched_locally", true
					}
				}
			}
		}
	}

	if !executedLocally && isValidTargetHost(targetIP) {
		if _, err := exec.LookPath("xdg-open"); err == nil {
			if strings.HasPrefix(launchURL, "rdp://") ||
				strings.HasPrefix(launchURL, "vnc://") ||
				strings.HasPrefix(launchURL, "ssh://") ||
				strings.HasPrefix(launchURL, "rustdesk://") {
				if exec.Command("xdg-open", launchURL).Start() == nil {
					return "launched_locally", true
				}
			}
		}
	}

	return launcherStatus, executedLocally
}
