package api

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// GetAIConfig reads live configuration from ai_config.json.
func (h *Handler) GetAIConfig(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: access_config permission required"})
		return
	}
	var cfg map[string]interface{}
	data, err := os.ReadFile(h.aiConfigFile)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"gemini": map[string]interface{}{
				"enabled": true,
				"name":    "Google Gemini (2.0 Flash)",
				"api_url": "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.0-flash:generateContent",
			},
		})
		return
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid ai_config.json format"})
		return
	}
	// Mask non-empty api_key for security
	for _, v := range cfg {
		if m, ok := v.(map[string]interface{}); ok {
			if keyStr, hasKey := m["api_key"].(string); hasKey && strings.TrimSpace(keyStr) != "" {
				m["api_key"] = "********"
			}
		}
	}
	c.JSON(http.StatusOK, cfg)
}

// SaveAIConfig persists configuration changes to ai_config.json and syncs .env keys.
func (h *Handler) SaveAIConfig(c *gin.Context) {
	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: access_config permission required"})
		return
	}

	var incoming map[string]map[string]interface{}
	if err := c.ShouldBindJSON(&incoming); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// Load existing to preserve encrypted api_keys
	var existing map[string]map[string]interface{}
	if data, err := os.ReadFile(h.aiConfigFile); err == nil {
		_ = json.Unmarshal(data, &existing)
	}
	if existing == nil {
		existing = make(map[string]map[string]interface{})
	}

	geminiUpdated := false
	updatedGeminiKey := ""
	aiRuntimeChanged := false
	auditSanitized := make(map[string]map[string]interface{}, len(incoming))

	for key, inCfg := range incoming {
		if existing[key] == nil {
			existing[key] = make(map[string]interface{})
		}
		auditSanitized[key] = make(map[string]interface{})
		for field, val := range inCfg {
			if field == "api_key" {
				strVal, _ := val.(string)
				strVal = strings.TrimSpace(strVal)
				if strVal == "" || strVal == "********" {
					continue
				}
				if strings.ContainsAny(strVal, "\r\n") {
					c.JSON(http.StatusBadRequest, gin.H{"error": "invalid characters in api_key"})
					return
				}
				aiRuntimeChanged = true
				if strVal == "__DELETE__" {
					val = ""
					auditSanitized[key][field] = "__DELETED__"
					if key == "gemini" {
						geminiUpdated = true
						updatedGeminiKey = ""
					}
				} else {
					auditSanitized[key][field] = "********"
					if key == "gemini" {
						geminiUpdated = true
						updatedGeminiKey = strVal
					}
					sm, err := security.GetSecurityManager()
					if err == nil {
						if enc, err := sm.Encrypt(strVal); err == nil {
							val = enc
						}
					}
				}
			} else {
				if field == "api_url" {
					if strURL, ok := val.(string); ok {
						strURL = strings.TrimSpace(strURL)
						if strURL != "" {
							if parsed, pErr := url.Parse(strURL); pErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
								c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid api_url for %s", key)})
								return
							}
							if existing[key]["api_url"] != strURL {
								aiRuntimeChanged = true
							}
							val = strURL
						} else {
							continue
						}
					}
				} else if field == "enabled" && existing[key]["enabled"] != val {
					aiRuntimeChanged = true
				}
				auditSanitized[key][field] = val
			}
			existing[key][field] = val
		}
	}

	out, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := os.WriteFile(h.aiConfigFile, out, 0600); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to write ai_config.json: " + err.Error()})
		return
	}

	// Sync Gemini key with .env when added/updated/deleted
	if geminiUpdated {
		envPath := filepath.Join(h.baseDir, ".env")
		if envBytes, err := os.ReadFile(envPath); err == nil {
			envContent := string(envBytes)
			re := regexp.MustCompile(`(?m)^GEMINI_API_KEY=.*$`)
			if re.MatchString(envContent) {
				envContent = re.ReplaceAllString(envContent, "GEMINI_API_KEY="+updatedGeminiKey)
			} else if updatedGeminiKey != "" {
				envContent += "\nGEMINI_API_KEY=" + updatedGeminiKey
			}
			_ = os.WriteFile(envPath, []byte(envContent), 0600)
		}
	}

	// Reload AI Core containers whenever keys, URLs, or model enablement changed
	if aiRuntimeChanged {
		go func() {
			// SECURITY: Fixed whitelist of container names only
			allowedContainers := []string{"osi-ai-rag", "osi-python-ai-core", "osi-ai-consensus", "osi-ai-critic", "osi-ai-policy"}
			_ = exec.Command("docker", append([]string{"restart"}, allowedContainers...)...).Run()
		}()
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "admin"
	}
	_ = core.WriteAuditLog(h.db, "AI_CONFIG_SAVE", actor, "ai_config.json", auditSanitized)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "AI config saved and synchronized successfully"})
}
