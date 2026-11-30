package incident

import (
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/nats-io/nats.go"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"gorm.io/gorm"
	"net/http"
	"strings"
)

type Handler struct {
	db       *gorm.DB
	rdb      *redis.Client
	natsConn *nats.Conn
	baseDir  string
}

func NewHandler(db *gorm.DB, rdb *redis.Client, natsConn *nats.Conn, baseDir string) *Handler {
	return &Handler{
		db:       db,
		rdb:      rdb,
		natsConn: natsConn,
		baseDir:  baseDir,
	}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.GET("/api/incidents", h.GetIncidents)
	r.GET("/api/incidents/smart_stream", h.GetSmartIncidentStream)
	r.GET("/api/smart_stream", h.GetSmartIncidentStream)
	r.POST("/api/incident/resolve", h.ResolveIncident)
	r.POST("/api/incident/remediate", h.RemediateIncident)
	r.POST("/api/incident/sandbox_verify", h.SandboxVerifyIncident)
	r.POST("/api/incident/verify_outcome", h.VerifyOutcome)
	r.POST("/api/incident/escalate", h.EscalateIncident)
	r.POST("/api/knowledge/self_learn/:incident_id", h.TriggerSelfLearningIngestion)
	r.GET("/api/fleet/admin/sites", h.GetSites)
	r.POST("/api/fleet/admin/sites", h.CreateSite)
	r.DELETE("/api/fleet/admin/sites/delete/:site_id", h.DeleteSite)
	r.POST("/api/fleet/admin/sites/delete/:site_id", h.DeleteSite)
	r.GET("/api/fleet/admin/devices", h.GetDevices)
	r.POST("/api/fleet/admin/devices", h.CreateDevice)
	// r.DELETE("/api/fleet/admin/devices/delete/:device", h.DeleteDevice)
	// r.POST("/api/fleet/admin/devices/delete/:device", h.DeleteDevice)

	// Missing HITL and audit-related endpoints
	r.GET("/api/execution_timeline", h.GetExecutionTimeline)
	r.POST("/api/timeline/approve", h.DirectApproveTimeline)
	r.POST("/api/timeline/reject", h.DirectRejectTimeline)
	r.GET("/api/sop/detail", h.GetSOPDetail)
	r.GET("/api/top_status", h.GetTopStatus)
	r.GET("/api/nats_subjects", h.GetNatsSubjects)
	r.GET("/api/approval_queue", h.GetApprovalQueue)
	r.GET("/api/fleet/incidents", h.GetIncidents)
	r.POST("/api/hitl/approve", h.ApproveMitigation)
	r.POST("/api/hitl/reject", h.RejectMitigation)
	r.GET("/api/verification_queue", h.GetVerificationQueue)
	r.GET("/api/rollback_history", h.GetRollbackHistory)
	r.GET("/api/rollback_history/export", h.ExportRollbackHistory)
	r.GET("/api/hitl/failed_actions", h.GetFailedActions)
	r.GET("/api/hitl/failed_actions/export", h.ExportFailedActions)
	r.POST("/api/hitl/replay/:id", h.ReplayDLQ)
	r.POST("/api/hitl/replay_all", h.ReplayAllDLQ)
	r.POST("/api/hitl/replay-all", h.ReplayAllDLQ)
	r.POST("/api/hitl/purge/:id", h.PurgeDLQ)
	r.DELETE("/api/hitl/purge/:id", h.PurgeDLQ)
	r.POST("/api/v1/enterprise/rag/reindex", h.ReindexRAG)
	r.GET("/api/ai_decision_logs", h.GetAIDecisionLogs)
	r.GET("/api/ai_decision_logs/stats", h.GetAIDecisionLogStats)
	r.GET("/api/ai_decision_logs/:id/audit", h.GetAIDecisionLogDetailAudit)
	r.GET("/api/ai_decision_logs/export", h.ExportAIDecisionLogs)
	r.GET("/api/schema_validation_logs", h.GetSchemaValidationLogs)
	r.GET("/api/schema_validation_logs/stats", h.GetSchemaValidationStats)
	r.GET("/api/schema_validation_logs/detail/:id", h.GetSchemaValidationDetail)
	r.POST("/api/schema_validation_logs/replay/:id", h.ReplaySchemaValidation)
	r.GET("/api/learning_gate_logs", h.GetLearningGateLogs)
	r.GET("/api/security/policies", h.GetSecurityPolicies)
	r.POST("/api/security/policies/save", h.SaveSecurityPolicy)
	r.DELETE("/api/security/policies/:id", h.DeleteSecurityPolicy)
	r.GET("/api/security/ai_constraints", h.GetAiConstraints)
	r.POST("/api/security/ai_constraints", h.SaveAiConstraints)
	r.GET("/api/governance/recovery_mode", h.GetRecoveryMode)
	r.POST("/api/governance/recovery_mode", h.SaveRecoveryMode)
	r.POST("/api/governance/learning_gate/save", h.SaveLearningGatePolicy)
	r.GET("/api/governance/learning_gate_policy", h.GetLearningGatePolicy)
	r.POST("/api/governance/learning_gate_policy", h.SaveLearningGatePolicy)
	r.GET("/api/governance/chaos_status", h.GetChaosStatus)
	r.POST("/api/governance/chaos/inject", h.InjectChaos)
	r.POST("/api/governance/chaos/stop", h.StopChaos)
	r.GET("/api/governance/orr_status", h.GetORRStatus)
	r.GET("/api/approval_outbox", h.GetApprovalOutbox)
	r.POST("/api/dlq/replay/:id", h.ReplayDLQ)
	r.POST("/api/dlq/purge/:id", h.PurgeDLQ)
	r.POST("/api/dlq/replay-all", h.ReplayAllDLQ)
	r.GET("/api/jetstream_streams", h.GetJetStreamStreams)
	r.GET("/api/causal_dag/:incident_id", h.GetCausalDAG)
	r.GET("/api/decision_graph/:incident_id", h.GetDecisionGraph)

	// Sprint M: Playbook Studio
	r.GET("/api/playbooks", h.GetPlaybooks)
	r.GET("/api/playbooks/catalog", h.GetPlaybookCatalog)
	r.GET("/api/playbooks/export", h.ExportPlaybooks)
	r.POST("/api/playbooks", h.SavePlaybook)
	r.POST("/api/playbooks/promote/:id", h.PromoteCatalogPlaybook)
	r.POST("/api/playbooks/:id/execute", h.ExecutePlaybook)
	r.DELETE("/api/playbooks/:id", h.DeletePlaybook)
	r.GET("/api/incidents/:incident_id/evidence_dag", h.GetEvidenceDAG)
	r.GET("/api/incidents/:incident_id/detail", h.GetIncidentDetail)
	r.GET("/api/evidence_explorer", h.GetEvidenceExplorer)
	r.GET("/api/evidence_explorer/:incident_id", h.GetEvidenceExplorerDetail)
	r.GET("/api/evidence/explorer", h.GetEvidenceExplorer)
	r.GET("/api/evidence/explorer/:incident_id", h.GetEvidenceExplorerDetail)
	r.GET("/api/knowledge_graph", h.GetKnowledgeGraph)
	r.GET("/api/cognitive_memory/graph", h.GetKnowledgeGraph)
	r.POST("/api/knowledge_graph/discovery", h.TriggerKnowledgeGraphDiscovery)
	r.POST("/api/knowledge_graph/rollback", h.RollbackKnowledgeGraph)

	// Sprint M: Fleet Config Manager
	r.GET("/api/fleet/config/global", h.GetGlobalConfig)
	r.GET("/api/fleet/config/versions", h.GetGlobalConfigVersions)
	r.GET("/api/fleet/config/:agent_name", h.GetGlobalConfig)
	r.POST("/api/fleet/config/global", h.SaveGlobalConfig)
	r.POST("/api/fleet/config/rollback", h.RollbackGlobalConfig)

	// Complete Alias Routes for All 26 Dashboard Modules
	r.GET("/api/verification/logs", h.GetVerificationQueue)
	r.GET("/api/rollback/logs", h.GetRollbackHistory)
	r.GET("/api/models/config", h.GetGlobalConfig)
	r.GET("/api/ai/models/config", h.GetGlobalConfig)
	r.GET("/api/ai/decision_logs", h.GetAIDecisionLogs)
	r.GET("/api/ai/decision_logs/stats", h.GetAIDecisionLogStats)
	r.GET("/api/ai/decision_logs/:id/audit", h.GetAIDecisionLogDetailAudit)
	r.GET("/api/ai/decision_logs/export", h.ExportAIDecisionLogs)
	r.GET("/api/learning_gate/logs", h.GetLearningGateLogs)
	r.GET("/api/learning_gate/policy", h.GetLearningGatePolicy)
	r.GET("/api/schema_validation/logs", h.GetSchemaValidationLogs)
	r.GET("/api/nats/subjects", h.GetNatsSubjects)
}

func requireIncidentPermission(db *gorm.DB, c *gin.Context, perms ...string) bool {
	role := strings.TrimSpace(c.GetString("role"))
	actor := strings.TrimSpace(c.GetString("username"))
	if actor == "" {
		actor = strings.TrimSpace(c.GetString("user"))
	}
	if db == nil {
		if role == "" {
			return true
		}
		for _, p := range perms {
			if middleware.CheckPermission(nil, role, p) {
				return true
			}
		}
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Forbidden", "message": "Role does not have required incident permission"})
		return false
	}
	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"status": "error", "error": "Unauthorized", "message": "Authenticated operator identity required"})
		return false
	}
	for _, p := range perms {
		if middleware.CheckPermission(db, role, p) {
			return true
		}
	}
	c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "Forbidden", "message": "Role does not have required incident permission"})
	return false
}

// requireGovernancePermission enforces RBAC permissions when DB is available, or when a role is explicitly set in tests.
func requireGovernancePermission(db *gorm.DB, c *gin.Context, perms ...string) bool {
	role := strings.TrimSpace(c.GetString("role"))
	if db == nil {
		if role == "" {
			return true
		}
		for _, p := range perms {
			if middleware.CheckPermission(nil, role, p) {
				return true
			}
		}
		c.JSON(http.StatusForbidden, gin.H{
			"status":  "error",
			"error":   "Forbidden",
			"message": "Role does not have required governance permission",
		})
		return false
	}
	actor := strings.TrimSpace(c.GetString("username"))
	if actor == "" {
		actor = strings.TrimSpace(c.GetString("user"))
	}
	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"error":   "Unauthorized",
			"message": "Authenticated operator identity required",
		})
		return false
	}
	for _, p := range perms {
		if middleware.CheckPermission(db, role, p) {
			return true
		}
	}
	c.JSON(http.StatusForbidden, gin.H{
		"status":  "error",
		"error":   "Forbidden",
		"message": "Role does not have required governance permission",
	})
	return false
}
