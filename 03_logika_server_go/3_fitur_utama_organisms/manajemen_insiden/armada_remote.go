package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (h *Handler) LaunchRemoteTool(c *gin.Context) {
	tool := c.Param("tool")
	if tool == "" {
		tool = c.Param("type")
	}
	var req struct {
		DeviceID string `json:"device_id"`
		Target   string `json:"target"`
		Tool     string `json:"tool"`
	}
	_ = c.ShouldBindJSON(&req)

	deviceID := req.DeviceID
	if deviceID == "" {
		deviceID = req.Target
	}
	if deviceID == "" {
		deviceID = c.Query("device_id")
	}

	if tool == "settings" {
		c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Settings panel requested", "launcher_status": "online"})
		return
	}
	if tool == "detect" {
		go func() {
			client := &http.Client{Timeout: 1 * time.Second}
			_, _ = client.Post(core.GetLauncherURL("/detect"), "application/json", nil)
		}()
		c.JSON(http.StatusOK, gin.H{"status": "success", "message": "Auto-detection triggered", "launcher_status": "online"})
		return
	}

	if tool == "explorer" {
		sharedPath := filepath.Join(h.baseDir, "..", "ftp_share")
		_ = os.MkdirAll(sharedPath, 0755)

		payload := map[string]interface{}{
			"tool": "explorer",
			"path": sharedPath,
		}

		cmd := exec.Command("explorer.exe", sharedPath)
		if cmd.Run() == nil {
			c.JSON(http.StatusOK, gin.H{
				"status":           "success",
				"message":          "Opened shared folder locally",
				"launcher_status":  "online",
				"launcher_payload": payload,
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":           "success",
			"message":          "Explorer payload prepared",
			"launcher_status":  "relay_required",
			"launcher_payload": payload,
		})
		return
	}

	if tool == "logs" {
		debugLog := filepath.Join(h.baseDir, "debug.log")
		if !core.FileExists(debugLog) {
			_ = os.WriteFile(debugLog, []byte("=== NOC IT AI Log Viewer ===\n"), 0644)
		}

		payload := map[string]interface{}{
			"tool": "logs",
			"path": debugLog,
		}

		cmd := exec.Command("notepad.exe", debugLog)
		if cmd.Start() == nil {
			c.JSON(http.StatusOK, gin.H{
				"status":           "success",
				"message":          "Opened logs locally",
				"launcher_status":  "online",
				"launcher_payload": payload,
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"status":           "success",
			"message":          "Logs payload prepared",
			"launcher_status":  "relay_required",
			"launcher_payload": payload,
		})
		return
	}

	if deviceID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Missing device_id parameter"})
		return
	}

	var dev database.FleetDevice
	res := h.db.Where("pc_name = ?", deviceID).First(&dev)
	if res.Error != nil {
		altName := strings.Replace(deviceID, "PC-", "", 1)
		res = h.db.Where("pc_name = ? OR pc_name = ?", altName, "PC-"+altName).First(&dev)
		if res.Error != nil {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Device %s not found in DB", deviceID)})
			return
		}
	}

	var hwInfo map[string]interface{}
	_ = json.Unmarshal([]byte(dev.HardwareInfo), &hwInfo)
	if hwInfo == nil {
		hwInfo = make(map[string]interface{})
	}

	settings := core.GetGlobalSettings()
	launcherPayload := map[string]interface{}{}

	sm, smErr := security.GetSecurityManager()

	parseIDVal := func(val interface{}) string {
		if val == nil {
			return ""
		}
		switch v := val.(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return fmt.Sprintf("%.0f", v)
		case float32:
			return fmt.Sprintf("%.0f", v)
		case int64:
			return fmt.Sprintf("%d", v)
		case int:
			return fmt.Sprintf("%d", v)
		default:
			return fmt.Sprintf("%v", v)
		}
	}

	switch tool {
	case "rustdesk":
		targetID := parseIDVal(hwInfo["rustdesk_id"])
		if targetID == "" {
			targetID = dev.RustdeskID
		}
		if targetID == "" {
			targetID = parseIDVal(hwInfo["ip"])
		}
		if targetID == "" {
			var coreDev database.Device
			if h.db.Where("name = ?", dev.PCName).First(&coreDev).Error == nil {
				targetID = coreDev.IP
			}
		}
		if targetID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": fmt.Sprintf("RustDesk ID atau IP tidak ditemukan untuk perangkat %s.", deviceID)})
			return
		}

		exePath, _ := settings.RustDesk["path"].(string)
		var encPass string
		if remotePasswords, ok := hwInfo["remote_passwords"].(map[string]interface{}); ok {
			encPass, _ = remotePasswords["rustdesk"].(string)
		}
		if encPass == "" {
			encPass = settings.Passwords["rustdesk_key"]
		}

		password := ""
		if encPass != "" && smErr == nil {
			password, _ = sm.Decrypt(encPass)
		}

		urlScheme := fmt.Sprintf("rustdesk://%s", targetID)
		if password != "" {
			urlScheme = fmt.Sprintf("rustdesk://%s?password=%s", targetID, url.QueryEscape(password))
		}

		launcherPayload = map[string]interface{}{
			"tool":       "rustdesk",
			"id":         targetID,
			"exe_path":   exePath,
			"password":   password,
			"url_scheme": urlScheme,
		}

	case "anydesk":
		targetID := parseIDVal(hwInfo["anydesk_id"])
		if targetID == "" {
			targetID = parseIDVal(hwInfo["ip"])
		}
		if targetID == "" {
			var coreDev database.Device
			if h.db.Where("name = ?", dev.PCName).First(&coreDev).Error == nil {
				targetID = coreDev.IP
			}
		}
		if targetID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": fmt.Sprintf("AnyDesk ID atau IP tidak ditemukan untuk perangkat %s.", deviceID)})
			return
		}

		exePath, _ := settings.AnyDesk["path"].(string)
		var encPass string
		if remotePasswords, ok := hwInfo["remote_passwords"].(map[string]interface{}); ok {
			encPass, _ = remotePasswords["anydesk"].(string)
		}
		if encPass == "" {
			encPass = settings.Passwords["anydesk"]
		}

		password := ""
		if encPass != "" && smErr == nil {
			password, _ = sm.Decrypt(encPass)
		}

		urlScheme := fmt.Sprintf("anydesk://%s", targetID)

		launcherPayload = map[string]interface{}{
			"tool":       "anydesk",
			"id":         targetID,
			"exe_path":   exePath,
			"password":   password,
			"url_scheme": urlScheme,
		}

	case "vnc":
		var host string
		var port float64 = 5900

		if vncInfo, ok := hwInfo["vnc_info"].(map[string]interface{}); ok {
			host = parseIDVal(vncInfo["host"])
			if pVal, exists := vncInfo["port"]; exists {
				if pNum, ok := pVal.(float64); ok {
					port = pNum
				}
			}
		}

		if host == "" {
			host = parseIDVal(hwInfo["ip"])
		}
		if host == "" {
			var coreDev database.Device
			if h.db.Where("name = ?", dev.PCName).First(&coreDev).Error == nil {
				host = coreDev.IP
			}
		}
		if host == "" {
			host = "127.0.0.1"
		}

		exePath, _ := settings.VNC["path"].(string)
		viewer, _ := settings.VNC["viewer"].(string)
		if viewer == "" {
			viewer = "UltraVNC"
		}

		var encPass string
		if remotePasswords, ok := hwInfo["remote_passwords"].(map[string]interface{}); ok {
			encPass, _ = remotePasswords["vnc"].(string)
		}
		if encPass == "" {
			encPass = settings.Passwords["vnc"]
		}

		password := ""
		if encPass != "" && smErr == nil {
			password, _ = sm.Decrypt(encPass)
		}

		urlScheme := fmt.Sprintf("vnc://%s:%d", host, int(port))

		launcherPayload = map[string]interface{}{
			"tool":       "vnc",
			"host":       host,
			"port":       int(port),
			"exe_path":   exePath,
			"password":   password,
			"viewer":     viewer,
			"url_scheme": urlScheme,
		}

	case "rdp":
		var host string
		host = parseIDVal(hwInfo["ip"])
		if host == "" {
			var coreDev database.Device
			if h.db.Where("name = ?", dev.PCName).First(&coreDev).Error == nil {
				host = coreDev.IP
			}
		}
		if host == "" {
			host = "127.0.0.1"
		}

		urlScheme := fmt.Sprintf("rdp://full%%20address=s:%s", host)

		launcherPayload = map[string]interface{}{
			"tool":       "rdp",
			"host":       host,
			"exe_path":   `C:\Windows\System32\mstsc.exe`,
			"url_scheme": urlScheme,
		}
	default:
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": fmt.Sprintf("Unsupported tool: %s", tool)})
		return
	}

	websocket.AddInternalLog("INFO", "REMOTE", fmt.Sprintf("Requesting launch of %s connection to %s", tool, deviceID))
	dispatchLauncherPayload(c, tool, launcherPayload)
}
