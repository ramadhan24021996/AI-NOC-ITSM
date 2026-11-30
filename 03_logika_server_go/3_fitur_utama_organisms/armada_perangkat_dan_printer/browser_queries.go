package api

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
)

func (h *Handler) GetLiveBrowserTabs(c *gin.Context) {
	deviceName := strings.TrimSpace(c.Query("device"))
	search := strings.TrimSpace(c.Query("search"))
	category := strings.TrimSpace(c.Query("category"))
	browser := strings.TrimSpace(c.Query("browser"))

	var tabs []BrowserTab

	if h.db != nil {
		_ = AutoMigrateBrowserTables(h.db)
		q := h.db.Order("is_focused DESC, last_activity_at DESC")
		if deviceName != "" {
			q = q.Where("pc_name = ? OR device_id = ?", deviceName, deviceName)
		}
		if category != "" {
			q = q.Where("category = ?", category)
		}
		if browser != "" {
			q = q.Where("LOWER(browser_name) LIKE ?", "%"+strings.ToLower(browser)+"%")
		}
		if search != "" {
			s := "%" + strings.ToLower(search) + "%"
			q = q.Where("LOWER(title) LIKE ? OR LOWER(url) LIKE ? OR LOWER(domain) LIKE ?", s, s, s)
		}
		q.Limit(200).Find(&tabs)
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"count":  len(tabs),
		"data":   tabs,
	})
}

// ── 6. Get Browser Summary Endpoint (GET /api/browser_monitoring/summary) ──

func (h *Handler) GetBrowserSummary(c *gin.Context) {
	deviceName := strings.TrimSpace(c.Query("device"))

	summary := gin.H{
		"total_tabs":      0,
		"focused_tabs":    0,
		"background_tabs": 0,
		"incognito_tabs":  0,
		"browsers": gin.H{
			"chrome":  0,
			"firefox": 0,
			"edge":    0,
			"opera":   0,
			"brave":   0,
			"vivaldi": 0,
			"other":   0,
		},
	}

	if h.db != nil {
		_ = AutoMigrateBrowserTables(h.db)
		var tabs []BrowserTab
		q := h.db.Model(&BrowserTab{})
		if deviceName != "" {
			q = q.Where("pc_name = ? OR device_id = ?", deviceName, deviceName)
		}
		q.Find(&tabs)

		total := len(tabs)
		focused := 0
		background := 0
		incognito := 0
		bCounts := map[string]int{"chrome": 0, "firefox": 0, "edge": 0, "opera": 0, "brave": 0, "vivaldi": 0, "other": 0}

		for _, t := range tabs {
			if t.IsFocused {
				focused++
			} else {
				background++
			}
			if t.IsIncognito {
				incognito++
			}
			bn := strings.ToLower(t.BrowserName)
			if strings.Contains(bn, "chrome") {
				bCounts["chrome"]++
			} else if strings.Contains(bn, "firefox") {
				bCounts["firefox"]++
			} else if strings.Contains(bn, "edge") {
				bCounts["edge"]++
			} else if strings.Contains(bn, "opera") {
				bCounts["opera"]++
			} else if strings.Contains(bn, "brave") {
				bCounts["brave"]++
			} else if strings.Contains(bn, "vivaldi") {
				bCounts["vivaldi"]++
			} else {
				bCounts["other"]++
			}
		}

		summary["total_tabs"] = total
		summary["focused_tabs"] = focused
		summary["background_tabs"] = background
		summary["incognito_tabs"] = incognito
		summary["browsers"] = bCounts
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   summary,
	})
}

// ── 7. Get Browser Timeline Endpoint (GET /api/browser_monitoring/timeline) ─

func (h *Handler) GetBrowserTimeline(c *gin.Context) {
	deviceName := strings.TrimSpace(c.Query("device"))
	var events []BrowserEvent

	if h.db != nil {
		_ = AutoMigrateBrowserTables(h.db)
		q := h.db.Order("timestamp DESC").Limit(50)
		if deviceName != "" {
			q = q.Where("pc_name = ? OR device_id = ?", deviceName, deviceName)
		}
		q.Find(&events)
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"count":  len(events),
		"data":   events,
	})
}

// ── 8. Get Browser Analytics Endpoint (GET /api/browser_monitoring/analytics) ─

func (h *Handler) GetBrowserAnalytics(c *gin.Context) {
	deviceName := strings.TrimSpace(c.Query("device"))

	type DomainGroup struct {
		Domain     string `json:"domain"`
		Category   string `json:"category"`
		TotalCount int    `json:"total_count"`
	}

	var topDomains []DomainGroup

	if h.db != nil {
		_ = AutoMigrateBrowserTables(h.db)
		q := h.db.Model(&BrowserTab{}).
			Select("domain, category, count(*) as total_count").
			Group("domain, category").
			Order("total_count DESC").
			Limit(10)
		if deviceName != "" {
			q = q.Where("pc_name = ? OR device_id = ?", deviceName, deviceName)
		}
		q.Scan(&topDomains)
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data": gin.H{
			"top_domains": topDomains,
		},
	})
}

// ── 9. Get Tab Detail Endpoint (GET /api/browser_monitoring/tab_detail/:uuid) ─

func (h *Handler) GetBrowserTabDetail(c *gin.Context) {
	tabUUID := strings.TrimSpace(c.Param("uuid"))
	var tab BrowserTab
	var navs []BrowserNavigation

	if h.db != nil {
		_ = AutoMigrateBrowserTables(h.db)
		if err := h.db.Where("tab_uuid = ?", tabUUID).First(&tab).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": "Tab not found"})
			return
		}
		h.db.Where("tab_uuid = ?", tabUUID).Order("timestamp DESC").Limit(20).Find(&navs)
	}

	c.JSON(http.StatusOK, gin.H{
		"status":     "success",
		"tab":        tab,
		"navigation": navs,
	})
}
