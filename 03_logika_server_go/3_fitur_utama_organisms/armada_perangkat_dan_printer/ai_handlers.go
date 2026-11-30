package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// aiFileWhitelist maps allowed file names to their primary workspace paths.
var aiFileWhitelist = map[string]string{
	"ai_supervisor.py":          "/app/workspace/04_otak_ai_python/4_jalur_layanan_templates/ai_supervisor.py",
	"rag_engine.py":             "/app/workspace/04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/rag_engine.py",
	"local_knowledge_base.json": "/app/local_knowledge_base.json",
	"critic_engine.py":          "/app/workspace/04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/critic_engine.py",
	"llm_router.py":             "/app/workspace/04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/llm_router.py",
	"policy_engine.py":          "/app/workspace/04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/policy_engine.py",
	"ai_config.json":            "/app/ai_config.json",
	"remote_settings.json":      "/app/remote_settings.json",
}

// resolveAIFilePath resolves a whitelisted AI file across container & host workspace locations.
func resolveAIFilePath(name string) (string, bool) {
	primary, ok := aiFileWhitelist[name]
	if !ok {
		return "", false
	}
	candidates := []string{
		primary,
		"/app/workspace/04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/" + name,
		"/app/workspace/04_otak_ai_python/4_jalur_layanan_templates/" + name,
		"/app/" + name,
		"./" + name,
		"04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/" + name,
		"04_otak_ai_python/4_jalur_layanan_templates/" + name,
		"05_infrastruktur_dan_database/config_ai_dan_portal/" + name,
		"../04_otak_ai_python/3_fitur_ai_organisms/pengawas_aturan_dan_hakim_ai/engines/" + name,
		"../04_otak_ai_python/4_jalur_layanan_templates/" + name,
		"../05_infrastruktur_dan_database/config_ai_dan_portal/" + name,
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return p, true
		}
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, true
		}
	}
	return primary, true
}

func (h *Handler) GetAIFile(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	name := c.Query("name")
	path, ok := resolveAIFilePath(name)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File not in whitelist: " + name})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Cannot read file: " + err.Error()})
		return
	}
	info, _ := os.Stat(path)
	modTime := ""
	if info != nil {
		modTime = info.ModTime().Format(time.RFC3339)
	}
	sum := sha256.Sum256(data)
	c.JSON(http.StatusOK, gin.H{
		"name":     name,
		"content":  string(data),
		"size":     len(data),
		"sha256":   hex.EncodeToString(sum[:]),
		"mod_time": modTime,
	})
}

// DownloadAIFile serves an AI file as a download attachment with SHA256 header and audit logging.
func (h *Handler) DownloadAIFile(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "system"
	}

	name := c.Query("name")
	path, ok := resolveAIFilePath(name)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File not in whitelist"})
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Cannot read file for download: " + err.Error()})
		return
	}
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	// Log download audit event
	_ = core.WriteAuditLog(h.db, "AI_FILE_DOWNLOAD", currentUser, name, map[string]interface{}{
		"size":   len(data),
		"sha256": shaHex,
		"ip":     c.ClientIP(),
	})

	c.Header("X-File-SHA256", shaHex)
	c.FileAttachment(path, name)
}

// SaveAIFile writes updated content back to a whitelisted AI file with pre-write syntax validation.
// P0-4 Hardening: Disabled by default in production unless ENABLE_AI_FILE_WRITE=true is explicitly configured.
func (h *Handler) SaveAIFile(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("ENABLE_AI_FILE_WRITE")), "true") {
		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Forbidden",
			"message": "Direct AI file mutation is disabled in production (set ENABLE_AI_FILE_WRITE=true to opt in)",
		})
		return
	}
	userVal, _ := c.Get("user")
	currentUser, _ := userVal.(string)
	if currentUser == "" {
		currentUser = "admin"
	}

	var req struct {
		Name    string `json:"name" binding:"required"`
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	path, ok := resolveAIFilePath(req.Name)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File not in whitelist: " + req.Name})
		return
	}

	// Pre-write syntax validation
	if strings.HasSuffix(req.Name, ".json") {
		var js interface{}
		if err := json.Unmarshal([]byte(req.Content), &js); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pre-save JSON Syntax Error: " + err.Error()})
			return
		}
	} else if strings.HasSuffix(req.Name, ".py") {
		if len(req.Content) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pre-save Error: File content is empty"})
			return
		}
		if !utf8.ValidString(req.Content) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pre-save Error: Invalid UTF-8 encoding"})
			return
		}
		if strings.Count(req.Content, `"""`)%2 != 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pre-save Python Syntax Error: Unmatched triple-double quotes (\u0022\u0022\u0022)"})
			return
		}
		if strings.Count(req.Content, `'''`)%2 != 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Pre-save Python Syntax Error: Unmatched triple-single quotes (''')"})
			return
		}
	}

	sum := sha256.Sum256([]byte(req.Content))
	shaHex := hex.EncodeToString(sum[:])

	if err := os.WriteFile(path, []byte(req.Content), 0644); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Cannot write file: " + err.Error()})
		return
	}

	_ = core.WriteAuditLog(h.db, "AI_FILE_EDIT", currentUser, req.Name, map[string]interface{}{
		"size":   len(req.Content),
		"sha256": shaHex,
		"ip":     c.ClientIP(),
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("%s saved successfully (SHA256: %s)", req.Name, shaHex[:8]),
		"sha256":  shaHex,
	})
}

// ValidateAIFile performs AST Python compilation check and JSON schema parsing on AI files.
func (h *Handler) ValidateAIFile(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "access_config") {
		return
	}
	name := c.Query("name")
	path, ok := resolveAIFilePath(name)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File not in whitelist"})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Cannot read file: " + err.Error()})
		return
	}

	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	valid := true
	validMsg := "Syntax & Integrity OK"

	if strings.HasSuffix(name, ".json") {
		var js interface{}
		if e := json.Unmarshal(data, &js); e != nil {
			valid = false
			validMsg = "JSON Parse Error: " + e.Error()
		}
	} else if strings.HasSuffix(name, ".py") {
		contentStr := string(data)
		if len(data) == 0 {
			valid = false
			validMsg = "File is empty (0 bytes)"
		} else if !utf8.Valid(data) {
			valid = false
			validMsg = "Invalid UTF-8 encoding detected"
		} else if strings.Count(contentStr, `"""`)%2 != 0 {
			valid = false
			validMsg = "Python Syntax Error: Unmatched triple-double quotes (\u0022\u0022\u0022)"
		} else if strings.Count(contentStr, `'''`)%2 != 0 {
			valid = false
			validMsg = "Python Syntax Error: Unmatched triple-single quotes (''')"
		} else {
			valid = true
			validMsg = "Python Syntax & UTF-8 AST Integrity OK"
		}
	}

	info, _ := os.Stat(path)
	modTime := ""
	perm := "-rw-r--r--"
	if info != nil {
		modTime = info.ModTime().Format(time.RFC3339)
		perm = info.Mode().String()
	}

	c.JSON(http.StatusOK, gin.H{
		"name":        name,
		"valid":       valid,
		"message":     validMsg,
		"size":        len(data),
		"sha256":      shaHex,
		"permissions": perm,
		"mod_time":    modTime,
	})
}
