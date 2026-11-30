package api

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

type TabTelemetryPayload struct {
	DeviceID   string                 `json:"device_id"`
	PCName     string                 `json:"pc_name"`
	UserName   string                 `json:"user_name"`
	Browsers   []BrowserTelemetryItem `json:"browsers"`
	ActiveTabs []TabTelemetryItem     `json:"active_tabs"`
	Timestamp  int64                  `json:"timestamp"`
}

type BrowserTelemetryItem struct {
	BrowserName string  `json:"browser_name"`
	Executable  string  `json:"executable"`
	PID         int     `json:"pid"`
	UserProfile string  `json:"user_profile"`
	TotalTabs   int     `json:"total_tabs"`
	CPUUsage    float64 `json:"cpu_usage"`
	MemoryBytes int64   `json:"memory_bytes"`
}

type TabTelemetryItem struct {
	BrowserName       string  `json:"browser_name"`
	PID               int     `json:"pid"`
	WindowID          int     `json:"window_id"`
	TabID             int     `json:"tab_id"`
	Title             string  `json:"title"`
	URL               string  `json:"url"`
	Domain            string  `json:"domain"`
	Protocol          string  `json:"protocol"`
	IsActive          bool    `json:"is_active"`
	IsFocused         bool    `json:"is_focused"`
	IsPinned          bool    `json:"is_pinned"`
	IsMuted           bool    `json:"is_muted"`
	IsIncognito       bool    `json:"is_incognito"`
	Status            string  `json:"status"`
	OpenedAt          int64   `json:"opened_at"`
	LastActivityAt    int64   `json:"last_activity_at"`
	DurationSeconds   int     `json:"duration_seconds"`
	IdleSeconds       int     `json:"idle_seconds"`
	CPUUsage          float64 `json:"cpu_usage"`
	MemoryBytes       int64   `json:"memory_bytes"`
	BandwidthUpKbps   float64 `json:"bandwidth_up_kbps"`
	BandwidthDownKbps float64 `json:"bandwidth_down_kbps"`
	Favicon           string  `json:"favicon"`
	Referrer          string  `json:"referrer"`
}

func (h *Handler) SubmitBrowserTelemetry(c *gin.Context) {
	var payload TabTelemetryPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid telemetry JSON: " + err.Error()})
		return
	}

	if payload.PCName == "" && payload.DeviceID != "" {
		payload.PCName = payload.DeviceID
	}
	if payload.DeviceID == "" && payload.PCName != "" {
		payload.DeviceID = payload.PCName
	}

	now := time.Now()

	if h.db != nil {
		// Auto Migrate tables if needed
		_ = AutoMigrateBrowserTables(h.db)

		// 1. Process Browser Sessions
		for _, b := range payload.Browsers {
			var sess BrowserSession
			err := h.db.Where("device_id = ? AND pid = ? AND status = 'active'", payload.DeviceID, b.PID).First(&sess).Error
			if err != nil {
				// Create new session
				sess = BrowserSession{
					DeviceID:          payload.DeviceID,
					PCName:            payload.PCName,
					UserName:          payload.UserName,
					BrowserName:       b.BrowserName,
					BrowserExecutable: b.Executable,
					PID:               b.PID,
					UserProfile:       b.UserProfile,
					StartedAt:         now,
					Status:            "active",
					TotalTabs:         b.TotalTabs,
					CPUUsage:          b.CPUUsage,
					MemoryBytes:       b.MemoryBytes,
				}
				h.db.Create(&sess)
			} else {
				// Update existing session metrics
				h.db.Model(&sess).Updates(map[string]interface{}{
					"total_tabs":   b.TotalTabs,
					"cpu_usage":    b.CPUUsage,
					"memory_bytes": b.MemoryBytes,
					"updated_at":   now,
				})
			}
		}

		// 2. Process Tabs
		for _, t := range payload.ActiveTabs {
			domain := strings.TrimSpace(t.Domain)
			if domain == "" && t.URL != "" {
				// Extract domain from URL
				parts := strings.Split(t.URL, "/")
				if len(parts) >= 3 {
					domain = parts[2]
				}
			}
			category := ClassifyURLDomain(domain)
			proto := strings.ToLower(t.Protocol)
			if proto == "" && strings.HasPrefix(t.URL, "https://") {
				proto = "https"
			} else if proto == "" && strings.HasPrefix(t.URL, "http://") {
				proto = "http"
			}

			openedTime := time.Unix(t.OpenedAt, 0)
			if t.OpenedAt == 0 {
				openedTime = now
			}
			lastActTime := time.Unix(t.LastActivityAt, 0)
			if t.LastActivityAt == 0 {
				lastActTime = now
			}

			var existingTab BrowserTab
			err := h.db.Where("device_id = ? AND browser_name = ? AND window_id = ? AND tab_id = ?",
				payload.DeviceID, t.BrowserName, t.WindowID, t.TabID).First(&existingTab).Error

			if err != nil {
				// Create new tab record
				newTab := BrowserTab{
					DeviceID:          payload.DeviceID,
					PCName:            payload.PCName,
					BrowserName:       t.BrowserName,
					PID:               t.PID,
					WindowID:          t.WindowID,
					TabID:             t.TabID,
					Title:             t.Title,
					URL:               t.URL,
					Domain:            domain,
					Protocol:          proto,
					Category:          category,
					IsActive:          t.IsActive,
					IsFocused:         t.IsFocused,
					IsPinned:          t.IsPinned,
					IsMuted:           t.IsMuted,
					IsIncognito:       t.IsIncognito,
					Status:            t.Status,
					OpenedAt:          openedTime,
					LastActivityAt:    lastActTime,
					DurationSeconds:   t.DurationSeconds,
					IdleSeconds:       t.IdleSeconds,
					CPUUsage:          t.CPUUsage,
					MemoryBytes:       t.MemoryBytes,
					BandwidthUpKbps:   t.BandwidthUpKbps,
					BandwidthDownKbps: t.BandwidthDownKbps,
					Favicon:           t.Favicon,
					Referrer:          t.Referrer,
				}
				h.db.Create(&newTab)

				// Record Tab Opened Event
				h.db.Create(&BrowserEvent{
					DeviceID:    payload.DeviceID,
					PCName:      payload.PCName,
					EventType:   "tab_opened",
					BrowserName: t.BrowserName,
					TabUUID:     newTab.TabUUID,
					URL:         t.URL,
					Title:       t.Title,
					Timestamp:   now,
				})
			} else {
				// Detect URL change
				if existingTab.URL != t.URL {
					h.db.Create(&BrowserEvent{
						DeviceID:    payload.DeviceID,
						PCName:      payload.PCName,
						EventType:   "url_changed",
						BrowserName: t.BrowserName,
						TabUUID:     existingTab.TabUUID,
						URL:         t.URL,
						Title:       t.Title,
						Timestamp:   now,
					})
					h.db.Create(&BrowserNavigation{
						TabUUID:        existingTab.TabUUID,
						FromURL:        existingTab.URL,
						ToURL:          t.URL,
						TransitionType: "link",
						Timestamp:      now,
					})
				}

				// Update Tab Record
				h.db.Model(&existingTab).Updates(map[string]interface{}{
					"title":               t.Title,
					"url":                 t.URL,
					"domain":              domain,
					"protocol":            proto,
					"category":            category,
					"is_active":           t.IsActive,
					"is_focused":          t.IsFocused,
					"is_pinned":           t.IsPinned,
					"is_muted":            t.IsMuted,
					"is_incognito":        t.IsIncognito,
					"status":              t.Status,
					"last_activity_at":    lastActTime,
					"duration_seconds":    t.DurationSeconds,
					"idle_seconds":        t.IdleSeconds,
					"cpu_usage":           t.CPUUsage,
					"memory_bytes":        t.MemoryBytes,
					"bandwidth_up_kbps":   t.BandwidthUpKbps,
					"bandwidth_down_kbps": t.BandwidthDownKbps,
					"updated_at":          now,
				})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": "Browser telemetry ingested successfully",
		"count":   len(payload.ActiveTabs),
	})
}
