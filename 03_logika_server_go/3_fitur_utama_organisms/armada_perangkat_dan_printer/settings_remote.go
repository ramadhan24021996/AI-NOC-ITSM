package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (h *Handler) GetSettings(c *gin.Context) {
	settings := core.GetGlobalSettings()
	if settings.Passwords != nil {
		for k := range settings.Passwords {
			settings.Passwords[k] = "********"
		}
	}
	c.JSON(http.StatusOK, settings)
}

func (h *Handler) SaveSettings(c *gin.Context) {
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Role does not have permission: access_config"})
		return
	}
	var incoming core.RemoteSettings
	if err := c.ShouldBindJSON(&incoming); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payload format"})
		return
	}

	current := core.GetGlobalSettings()
	if incoming.General != nil {
		current.General = incoming.General
	}
	if incoming.AnyDesk != nil {
		current.AnyDesk = incoming.AnyDesk
	}
	if incoming.RustDesk != nil {
		current.RustDesk = incoming.RustDesk
	}
	if incoming.VNC != nil {
		current.VNC = incoming.VNC
	}

	sm, err := security.GetSecurityManager()
	if incoming.Passwords != nil && err == nil {
		if current.Passwords == nil {
			current.Passwords = make(map[string]string)
		}
		for pkey, pval := range incoming.Passwords {
			if pval != "" {
				if strings.HasPrefix(pval, "gAAAAAB") {
					current.Passwords[pkey] = pval
				} else {
					enc, errEnc := sm.Encrypt(pval)
					if errEnc == nil {
						current.Passwords[pkey] = enc
					}
				}
			}
		}
	}

	err = core.SaveSettings(h.settingsFile, current)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	core.ReloadSettings()

	defaultTool, exists := current.General["defaultTool"].(string)
	if !exists {
		defaultTool = "rustdesk"
	}

	if h.db != nil {
		h.db.Exec("UPDATE fleet_sites SET default_remote_tool = ?", defaultTool)
	}
	_ = core.WriteAuditLog(h.db, "SETTINGS_MUTATION", "admin", "remote_settings", incoming)

	c.JSON(http.StatusOK, gin.H{"status": "SUCCESS", "ok": true})
}

func (h *Handler) DetectRemoteTool(c *gin.Context) {
	tool := c.Query("tool")
	if tool == "" {
		tool = "all"
	}

	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Post(core.GetLauncherURL("/detect"), "application/json", nil)
	if err == nil && resp.StatusCode == 200 {
		defer resp.Body.Close()
		var lResult map[string]interface{}
		if json.NewDecoder(resp.Body).Decode(&lResult) == nil {
			if tool == "all" {
				c.JSON(http.StatusOK, lResult)
				return
			}
			if toolDetails, ok := lResult[tool].(map[string]interface{}); ok {
				if installed, _ := toolDetails["installed"].(bool); installed {
					c.JSON(http.StatusOK, gin.H{
						"found": true,
						"path":  toolDetails["exe_path"],
					})
					return
				}
			} else if tool == "vnc" {
				if vncDetails, ok := lResult["vnc"].(map[string]interface{}); ok {
					for _, detailsVal := range vncDetails {
						if details, ok := detailsVal.(map[string]interface{}); ok {
							if inst, _ := details["installed"].(bool); inst {
								c.JSON(http.StatusOK, gin.H{
									"found": true,
									"path":  details["exe_path"],
								})
								return
							}
						}
					}
				}
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"found": false})
}

func (h *Handler) GetLauncherStatus(c *gin.Context) {
	url := core.GetLauncherURL("/health")
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url)
	if err == nil && resp.StatusCode == 200 {
		resp.Body.Close()
		c.JSON(http.StatusOK, gin.H{"status": "online", "running": true})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "offline", "running": false})
}

func (h *Handler) StartLauncherService(c *gin.Context) {
	roleVal, _ := c.Get("role")
	role, _ := roleVal.(string)
	if !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden", "message": "Role does not have permission: access_config"})
		return
	}
	var launcherDir string
	var launcherExe string

	if runtime.GOOS == "windows" {
		launcherDir = filepath.Clean(filepath.Join(h.baseDir, "..", "release_binaries", "windows_amd64"))
		launcherExe = filepath.Join(launcherDir, "launcher.exe")
	} else {
		launcherDir = filepath.Clean(filepath.Join(h.baseDir, "..", "release_binaries", "linux_amd64"))
		launcherExe = filepath.Join(launcherDir, "launcher")
	}

	if !core.FileExists(launcherExe) {
		c.JSON(http.StatusOK, gin.H{"status": "offline", "message": fmt.Sprintf("Launcher binary not found at %s", launcherExe)})
		return
	}

	cmd := exec.Command(launcherExe)
	cmd.Dir = launcherDir
	SetSysProcAttr(cmd)

	err := cmd.Start()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": "offline", "message": err.Error()})
		return
	}

	websocket.AddInternalLog("INFO", "LAUNCHER", "Initiated Launcher Service local auto-start")
	c.JSON(http.StatusOK, gin.H{"status": "starting", "message": "Launcher service started"})
}
