package api

import (
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"
	"net/http"
	"path/filepath"
	"time"
)

type Handler struct {
	db           *gorm.DB
	rdb          *redis.Client
	natsConn     *nats.Conn
	baseDir      string
	settingsFile string
	aiConfigFile string
	// ProactiveAlertFn is injected from main package (jarvis_api.go TriggerJarvisProactiveAnnounce).
	// Called as a goroutine when new HIGH/CRITICAL incidents are created.
	ProactiveAlertFn func(eventType, severity, title, details, device, incidentID, siteID string, extra map[string]interface{})
}

func NewHandler(db *gorm.DB, rdb *redis.Client, natsConn *nats.Conn, baseDir string, settingsFile string) *Handler {
	aiConfigFile := settingsFile
	// Locate ai_config.json next to remote_settings.json
	if dir := filepath.Dir(settingsFile); dir != "" {
		candidate := filepath.Join(dir, "ai_config.json")
		aiConfigFile = candidate
	}
	h := &Handler{
		db:           db,
		rdb:          rdb,
		natsConn:     natsConn,
		baseDir:      baseDir,
		settingsFile: settingsFile,
		aiConfigFile: aiConfigFile,
	}

	// Start automatic 1-day telemetry data retention & cache cleanup worker
	go h.StartTelemetryRetentionJob()

	return h
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	// Serve static files for agent distribution downloads
	r.Static("/05_SIAP_DISTRIBUSI", "./02_program_siap_jalan_apps/paket_siap_sebar_dist")
	r.Static("/02_program_siap_jalan_apps/paket_siap_sebar_dist", "./02_program_siap_jalan_apps/paket_siap_sebar_dist")

	r.GET("/health", h.Health)
	r.GET("/api/health", h.Health)
	r.GET("/api/health/services", h.GetSystemHealth)
	r.GET("/api/printers", h.GetPrintersLive)
	r.POST("/api/admin/cleanup_telemetry", h.CleanupTelemetryData)
	r.POST("/api/telemetry", h.Telemetry)
	r.POST("/api/activity", h.Activity)
	r.POST("/api/issues", h.Issues)
	r.POST("/api/browser-events", h.BrowserEvents)
	r.GET("/api/activity-log", h.ActivityLog)
	r.GET("/api/remote/settings", h.GetSettings)
	r.POST("/api/remote/settings/save", h.SaveSettings)
	r.GET("/api/remote/detect", h.DetectRemoteTool)
	r.GET("/api/launcher/status", h.GetLauncherStatus)
	r.POST("/api/launcher/start", h.StartLauncherService)
	r.GET("/api/system/health", h.GetSystemHealth)
	r.GET("/api/system/runtime_monitor", h.GetRuntimeMonitor)

	// ── NEW: Missing endpoints from frontend audit ──
	r.GET("/api/storage/stats", h.GetStorageStats)
	r.GET("/api/system/queues", h.GetSystemQueues)
	r.GET("/api/system/agent_health", h.GetAgentHealth)
	r.GET("/api/ai/stats", h.GetAIStats)
	r.GET("/api/ai_status", h.GetAIStatus)
	r.GET("/api/ai_config", h.GetAIConfig)
	r.POST("/api/ai_config", h.SaveAIConfig)
	r.GET("/api/feedback", h.GetFeedback)
	r.POST("/api/feedback", h.SubmitFeedback)
	r.GET("/api/feedback/stats", h.GetFeedbackStats)
	r.POST("/api/feedback/approve", h.ApproveFeedback)
	r.POST("/api/feedback/reject", h.RejectFeedback)
	r.GET("/api/feedback/export", h.ExportFeedbackHistory)
	r.GET("/api/system/audits", h.GetSystemAudits)
	r.POST("/api/system/audit/run", h.RunSystemAudit)
	r.GET("/api/governance/sops", h.GetSOPs)
	r.POST("/api/governance/sops/create", h.CreateSOP)
	r.POST("/api/governance/sops/promote", h.PromoteSOP)
	r.POST("/api/governance/sops/delete", h.DeleteSOP)
	r.POST("/api/governance/sops/execute", h.ExecuteSOP)
	r.GET("/api/host_metrics", h.GetHostMetrics)
	r.GET("/api/ping_sites", h.PingSites)
	r.POST("/api/orchestrator/command", h.OrchestratorCommand)
	r.POST("/api/remote/test/:tool", h.TestRemoteTool) // Fix: Frontend uses POST, not GET
	r.POST("/api/remote/routes/sync", h.SyncRemoteRoutes)
	r.POST("/api/remote/launch", h.RemoteLaunch)
	r.GET("/api/remote/launch", h.RemoteLaunch)
	r.POST("/api/remote/launch/:type", h.RemoteLaunch)
	r.GET("/api/remote/launch/:type", h.RemoteLaunch)
	r.POST("/api/fleet/notify", h.PushNotificationEndpoint)
	r.POST("/api/fleet/push_notification", h.PushNotificationEndpoint)
	r.GET("/api/agent_deep_diagnostics/:device", h.GetAgentDeepDiagnostics)

	// Enterprise Browser Monitoring Endpoints
	r.POST("/api/telemetry/browser_tabs", h.SubmitBrowserTelemetry)
	r.GET("/api/browser_monitoring/live", h.GetLiveBrowserTabs)
	r.GET("/api/browser_monitoring/summary", h.GetBrowserSummary)
	r.GET("/api/browser_monitoring/timeline", h.GetBrowserTimeline)
	r.GET("/api/browser_monitoring/analytics", h.GetBrowserAnalytics)
	r.GET("/api/browser_monitoring/tab_detail/:uuid", h.GetBrowserTabDetail)
	r.GET("/api/kb_stats", h.GetKBStats)
	r.GET("/api/governance/top_resolutions", h.GetTopResolutions)
	r.GET("/api/governance/sla_compliance", h.GetSLACompliance)
	r.GET("/api/fleet/admin/printers", h.GetPrinters)
	r.POST("/api/fleet/admin/printers", h.CreatePrinter)
	r.DELETE("/api/fleet/admin/printers/:name", h.DeletePrinter)
	r.PUT("/api/printers/:id", h.UpdatePrinter)
	r.DELETE("/api/printers/:id", h.DeletePrinterByID)
	r.GET("/api/printers/live", h.GetPrintersLive)
	r.GET("/api/printers/hardware_discovery", h.GetPrinterHardwareDiscovery)
	r.POST("/api/printers/hardware_diagnostic_test", h.RunPrinterHardwareDiagnosticTest)
	r.GET("/api/fleet/admin/printers/hardware_discovery", h.GetPrinterHardwareDiscovery)
	r.POST("/api/fleet/admin/printers/hardware_diagnostic_test", h.RunPrinterHardwareDiagnosticTest)
	r.POST("/api/printers/ping/:ip", h.PingPrinter)
	r.POST("/api/printers/ping_all", h.PingAllPrinters)
	r.POST("/api/printers/clear_queue", h.ClearPrinterQueue)
	r.POST("/api/printers/update_metrics", h.UpdatePrinterMetrics)
	r.GET("/api/rca/trace/:id", h.GetDecisionTrace)
	r.GET("/api/rca/analyze/:id", h.AnalyzeRCA)
	r.GET("/api/event_correlation", h.GetEventCorrelation)
	r.POST("/api/rca/reanalyze/:id", h.ReanalyzeRCA)
	r.GET("/api/incidents/:incident_id/counterfactual", h.GetCounterfactualSimulation)
	r.GET("/api/incidents/:incident_id/post_mortem", h.GetPostMortemReport)
	// Missing Fleet & Chat Endpoints
	r.POST("/api/fleet/admin/devices/save", h.SaveDevice)
	r.DELETE("/api/fleet/admin/devices/delete/:device", h.DeleteDevice)
	r.POST("/api/fleet/admin/devices/delete/:device", h.DeleteDevice)
	r.DELETE("/api/fleet/admin/devices/:device", h.DeleteDevice)
	r.GET("/api/fleet/update/manifest", h.GetUpdateManifest)
	r.GET("/api/server/time", h.GetServerTime)
	r.GET("/api/fleet/ota/download", h.DownloadOTABinary)
	r.POST("/api/fleet/ota/trigger", h.TriggerOTAUpdate)
	r.GET("/api/learning_gate_policy", h.GetLearningGatePolicy)
	r.POST("/api/learning_gate_policy/update", h.UpdateLearningGatePolicy)
	r.POST("/api/learning_gate_policy/rollback", h.RollbackLearningGatePolicy)
	r.GET("/api/learning_gate_policy/history", h.GetLearningGateHistory)
	r.POST("/api/fleet/sites/save", h.SaveFleetSite)
	r.DELETE("/api/fleet/sites/delete/:id", h.DeleteSite)
	r.POST("/api/fleet/sites/delete/:id", h.DeleteSite)
	r.DELETE("/api/fleet/admin/sites/:id", h.DeleteSite)
	r.POST("/api/fleet/admin/sites/delete", h.DeleteSite)

	// ── Dedicated Isolated RAG Knowledge Base Pipeline ──────────────────────────
	r.GET("/api/ai/knowledge/list", h.ListKnowledgeBase)
	r.POST("/api/ai/knowledge/search", h.SearchKnowledgeBase)
	r.POST("/api/ai/knowledge/import", h.ImportKnowledgeBase)
	r.GET("/api/knowledge/rag/status", h.GetKnowledgeRAGStatus)
	r.GET("/api/knowledge/rag/search", h.SearchKnowledgeRAG)
	r.POST("/api/knowledge/rag/search", h.SearchKnowledgeRAG)
	r.POST("/api/knowledge/obsidian/sync", h.SyncMultiSourceKnowledge)

	// ── Dedicated n8n Workflow Integration Endpoints ─────────────────────────
	r.POST("/api/n8n/trigger", h.TriggerN8NWorkflow)
	r.POST("/api/n8n/vault_sync", h.TriggerN8NVaultSyncV41)
	r.POST("/api/n8n/publish_postmortem", h.PublishPostMortemV42)
	r.GET("/api/n8n/health", h.GetN8NHealth)

	// ── RBAC & Dashboard Layout routes are canonically registered in auth.Handler ──
	// Legacy duplicate/unauthenticated RBAC routes previously registered here were
	// removed to enforce fail-closed authentication, role authorization, and schema safety.

	// ── AI File System (Storage Panel) ──
	r.GET("/api/ai_file/read", h.GetAIFile)
	r.GET("/api/ai_file/download", h.DownloadAIFile)
	r.POST("/api/ai_file/save", h.SaveAIFile)
	r.GET("/api/ai_file/validate", h.ValidateAIFile)

	// Missing Enterprise UI & Audit Endpoints
}

func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "UP",
		"timestamp": time.Now().Format(time.RFC3339),
		"service":   "OSI AI Go Dashboard",
	})
}

func (h *Handler) GetServerTime(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "SUCCESS",
		"timestamp": time.Now().UnixMilli(),
		"rfc3339":   time.Now().Format(time.RFC3339),
	})
}
