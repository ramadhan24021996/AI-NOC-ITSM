package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"net/url"
	"strings"
)

// RemoteLaunch triggers RustDesk, AnyDesk, VNC, RDP, or SSH remote sessions.
func (h *Handler) RemoteLaunch(c *gin.Context) {
	if h.db != nil {
		roleVal, _ := c.Get("role")
		role, _ := roleVal.(string)
		if !middleware.CheckPermission(h.db, role, "remote_access") && !middleware.CheckPermission(h.db, role, "access_config") {
			c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Role does not have remote_access permission"})
			return
		}
	}
	var rawReq struct {
		Tool     string `json:"tool"`
		Type     string `json:"type"`
		IP       string `json:"ip"`
		Target   string `json:"target"`
		PCName   string `json:"pc_name"`
		DeviceID string `json:"device_id"`
		Name     string `json:"name"`
		Host     string `json:"host"`
	}

	if err := c.ShouldBindJSON(&rawReq); err != nil && err.Error() != "EOF" {
		// Ignore bind errors if body is empty or non-JSON
	}

	// 1. Resolve Tool Name
	tool := strings.TrimSpace(c.Param("type"))
	if tool == "" {
		tool = strings.TrimSpace(c.Param("tool"))
	}
	if tool == "" {
		tool = strings.TrimSpace(rawReq.Tool)
	}
	if tool == "" {
		tool = strings.TrimSpace(rawReq.Type)
	}
	if tool == "" {
		tool = strings.TrimSpace(c.Query("type"))
	}
	if tool == "" {
		tool = strings.TrimSpace(c.Query("tool"))
	}
	if tool == "" {
		tool = "rdp"
	}
	toolLower := strings.ToLower(tool)

	// 2. Resolve target device identifiers
	pcName := strings.TrimSpace(rawReq.PCName)
	if pcName == "" {
		pcName = strings.TrimSpace(rawReq.DeviceID)
	}
	if pcName == "" {
		pcName = strings.TrimSpace(rawReq.Name)
	}
	if pcName == "" {
		pcName = strings.TrimSpace(c.Query("pc_name"))
	}
	if pcName == "" {
		pcName = strings.TrimSpace(c.Query("device_id"))
	}
	if pcName == "" {
		pcName = strings.TrimSpace(c.Query("device"))
	}

	targetIP := strings.TrimSpace(rawReq.IP)
	if targetIP == "" {
		targetIP = strings.TrimSpace(rawReq.Target)
	}
	if targetIP == "" {
		targetIP = strings.TrimSpace(rawReq.Host)
	}
	if targetIP == "" {
		targetIP = strings.TrimSpace(c.Query("ip"))
	}
	if targetIP == "" {
		targetIP = strings.TrimSpace(c.Query("target"))
	}
	if targetIP == "" {
		targetIP = strings.TrimSpace(c.Query("host"))
	}

	// 3. Database Device Lookup
	rustdeskID := ""
	anydeskID := ""
	vncPort := 5900
	password := ""

	if h.db != nil {
		type DeviceRecord struct {
			PCName       string `gorm:"column:pc_name"`
			IP           string `gorm:"column:ip"`
			RustdeskID   string `gorm:"column:rustdesk_id"`
			HardwareInfo string `gorm:"column:hardware_info"`
		}
		var dev DeviceRecord
		found := false

		if pcName != "" {
			if err := h.db.Table("fleet_devices").Where("pc_name = ?", pcName).First(&dev).Error; err == nil {
				found = true
			}
		}
		if !found && targetIP != "" {
			if err := h.db.Table("fleet_devices").Where("ip = ?", targetIP).First(&dev).Error; err == nil {
				found = true
			}
		}

		if found {
			if pcName == "" {
				pcName = dev.PCName
			}
			if targetIP == "" {
				targetIP = dev.IP
			}
			if dev.RustdeskID != "" {
				rustdeskID = dev.RustdeskID
			}

			if dev.HardwareInfo != "" {
				var hwInfo map[string]interface{}
				if err := json.Unmarshal([]byte(dev.HardwareInfo), &hwInfo); err == nil && hwInfo != nil {
					if targetIP == "" {
						if ipVal, ok := hwInfo["ip"].(string); ok {
							targetIP = ipVal
						}
					}
					if rustdeskID == "" {
						if rID, ok := hwInfo["rustdesk_id"].(string); ok {
							rustdeskID = rID
						}
					}
					if aID, ok := hwInfo["anydesk_id"].(string); ok {
						anydeskID = aID
					}
					if remotePassMap, ok := hwInfo["remote_passwords"].(map[string]interface{}); ok {
						if p, ok := remotePassMap[toolLower].(string); ok {
							password = p
						}
					}
				}
			}
		}
	}

	if pcName == "" && targetIP == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": "Missing target device identifier (pc_name, device_id, or ip parameter required)",
		})
		return
	}

	if pcName == "" {
		pcName = targetIP
	}

	// 4. Construct URL Scheme, Commands, and Launcher Payload
	var launchURL string
	var exePath string
	launcherPayload := make(map[string]interface{})

	switch toolLower {
	case "rustdesk":
		targetID := rustdeskID
		if targetID == "" || targetID == "---" {
			targetID = targetIP
		}
		if targetID == "" || targetID == "---" {
			targetID = pcName
		}
		launchURL = fmt.Sprintf("rustdesk://%s", targetID)
		if password != "" {
			launchURL = fmt.Sprintf("rustdesk://%s?password=%s", targetID, url.QueryEscape(password))
		}
		exePath = "rustdesk"
		launcherPayload = map[string]interface{}{
			"tool":       "rustdesk",
			"id":         targetID,
			"ip":         targetIP,
			"password":   password,
			"exe_path":   exePath,
			"url_scheme": launchURL,
		}

	case "anydesk":
		targetID := anydeskID
		if targetID == "" {
			targetID = targetIP
		}
		if targetID == "" {
			targetID = pcName
		}
		launchURL = fmt.Sprintf("anydesk://%s", targetID)
		exePath = "anydesk"
		launcherPayload = map[string]interface{}{
			"tool":       "anydesk",
			"id":         targetID,
			"password":   password,
			"exe_path":   exePath,
			"url_scheme": launchURL,
		}

	case "vnc":
		if targetIP == "" {
			targetIP = "127.0.0.1"
		}
		launchURL = fmt.Sprintf("vnc://%s:%d", targetIP, vncPort)
		exePath = "vncviewer"
		launcherPayload = map[string]interface{}{
			"tool":       "vnc",
			"host":       targetIP,
			"port":       vncPort,
			"password":   password,
			"exe_path":   exePath,
			"url_scheme": launchURL,
		}

	case "ssh":
		if targetIP == "" {
			targetIP = "127.0.0.1"
		}
		launchURL = fmt.Sprintf("ssh://%s", targetIP)
		exePath = "ssh"
		launcherPayload = map[string]interface{}{
			"tool":       "ssh",
			"host":       targetIP,
			"exe_path":   exePath,
			"url_scheme": launchURL,
		}

	default: // rdp
		if targetIP == "" {
			targetIP = "127.0.0.1"
		}
		launchURL = fmt.Sprintf("rdp://full%%20address=s:%s", targetIP)
		exePath = `C:\Windows\System32\mstsc.exe`
		launcherPayload = map[string]interface{}{
			"tool":       "rdp",
			"host":       targetIP,
			"exe_path":   exePath,
			"url_scheme": launchURL,
		}
	}

	// 5. Multi-Channel Session Launch
	launcherStatus, executedLocally := dispatchRemoteLauncher(toolLower, targetIP, rustdeskID, launchURL, launcherPayload)

	c.JSON(http.StatusOK, gin.H{
		"status":           "success",
		"message":          fmt.Sprintf("%s remote session launched for %s (%s)", strings.ToUpper(toolLower), pcName, targetIP),
		"tool":             toolLower,
		"target":           targetIP,
		"pc_name":          pcName,
		"launch_url":       launchURL,
		"url_scheme":       launchURL,
		"launcher_status":  launcherStatus,
		"launcher_payload": launcherPayload,
		"executed_locally": executedLocally,
	})
}
