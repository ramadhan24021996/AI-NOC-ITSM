package metrics

import (
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"gorm.io/gorm"
)

type Handler struct {
	db  *gorm.DB
	rdb *redis.Client
}

func NewHandler(db *gorm.DB, rdb *redis.Client) *Handler {
	return &Handler{db: db, rdb: rdb}
}

func (h *Handler) RegisterRoutes(r *gin.Engine) {
	r.GET("/api/governance_metrics", h.GetGovernanceMetrics)
	r.GET("/api/agent_health", h.GetAgentHealth)
	r.GET("/api/kpi_metrics", h.GetKPIMetrics)
}

func (h *Handler) GetKPIMetrics(c *gin.Context) {
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":                  "DB_UNAVAILABLE",
			"fcr_rate":                0.0,
			"avg_resolution_time_min": 0.0,
			"mttd_min":                0.0,
			"mtbf_hours":              0.0,
			"customer_satisfaction":   0.0,
			"sla_compliance_rate":     0.0,
			"active_learning_queries": 0,
			"total_incidents":         0,
			"total_resolved":          0,
		})
		return
	}

	// Query average resolution time (MTTR in minutes: incidents + fleet_incidents with resolved_at)
	var avgResMin float64
	h.db.Raw(`
		SELECT COALESCE(AVG(res_time_min), 0) FROM (
			SELECT EXTRACT(EPOCH FROM (s.resolved_at - i.timestamp))/60 as res_time_min
			FROM incidents i JOIN incident_states s ON i.incident_id = s.incident_id
			WHERE s.status = 'RESOLVED' AND s.resolved_at IS NOT NULL
			  AND EXTRACT(EPOCH FROM (s.resolved_at - i.timestamp)) > 0
			UNION ALL
			SELECT EXTRACT(EPOCH FROM (resolved_at - created_at))/60 as res_time_min
			FROM fleet_incidents
			WHERE resolved_at IS NOT NULL AND EXTRACT(EPOCH FROM (resolved_at - created_at)) > 0
		) sub
	`).Scan(&avgResMin)

	// MTTD (Mean Time To Detect in minutes) from incidents detection metrics or AI reflection logs
	var mttdMin float64
	h.db.Raw(`
		SELECT COALESCE(AVG(CASE WHEN detection_duration_sec > 0 THEN detection_duration_sec / 60.0 ELSE NULL END), 0)
		FROM incidents
	`).Scan(&mttdMin)
	if mttdMin == 0 {
		var avgDecMs float64
		h.db.Raw(`SELECT COALESCE(AVG(decision_time_ms), 0) FROM ai_reflection_logs WHERE decision_time_ms > 0`).Scan(&avgDecMs)
		if avgDecMs > 0 {
			mttdMin = (avgDecMs / 1000.0) / 60.0
		}
	}

	// FCR Rate — resolved without escalation
	var totalResMain, totalResFleet int64
	h.db.Raw("SELECT COUNT(*) FROM incident_states WHERE status = 'RESOLVED'").Scan(&totalResMain)
	h.db.Raw("SELECT COUNT(*) FROM fleet_incidents WHERE resolved_at IS NOT NULL").Scan(&totalResFleet)
	totalResolved := totalResMain + totalResFleet

	var fcrCount int64
	h.db.Raw(`SELECT COUNT(DISTINCT i.incident_id) FROM incidents i
	          LEFT JOIN incident_events e ON i.incident_id::text = e.incident_id AND e.event_type = 'ESCALATED'
	          JOIN incident_states s ON i.incident_id = s.incident_id
	          WHERE s.status = 'RESOLVED' AND e.event_id IS NULL`).Scan(&fcrCount)

	fcrRate := 0.0
	if totalResolved > 0 {
		fcrRate = float64(fcrCount+totalResFleet) / float64(totalResolved) * 100.0
	}

	// SLA compliance — % incidents resolved within 60 minutes
	var slaCompliantMain, slaCompliantFleet int64
	h.db.Raw(`
		SELECT COUNT(*) FROM incidents i
		JOIN incident_states s ON i.incident_id = s.incident_id
		WHERE s.status = 'RESOLVED'
		  AND s.resolved_at IS NOT NULL
		  AND EXTRACT(EPOCH FROM (s.resolved_at - i.timestamp))/60 <= 60
	`).Scan(&slaCompliantMain)

	h.db.Raw(`
		SELECT COUNT(*) FROM fleet_incidents
		WHERE resolved_at IS NOT NULL
		  AND EXTRACT(EPOCH FROM (resolved_at - created_at))/60 <= 60
	`).Scan(&slaCompliantFleet)

	slaCompliant := slaCompliantMain + slaCompliantFleet
	slaRate := 0.0
	if totalResolved > 0 {
		slaRate = float64(slaCompliant) / float64(totalResolved) * 100.0
	}

	// Customer satisfaction from feedback score (scale 1-5 → 0-100%)
	var avgFeedback float64
	h.db.Raw("SELECT COALESCE(AVG(score) / 5.0 * 100.0, 0) FROM incident_feedback WHERE score > 0").Scan(&avgFeedback)

	// Active learning queries from RAG usage count (last 24h policy audit)
	var activeLearning int64
	h.db.Raw("SELECT COUNT(*) FROM policy_audit_trail WHERE evaluated_at > NOW() - INTERVAL '24 hours'").Scan(&activeLearning)

	// Total incidents processed & MTBF (Mean Time Between Failures over 30-day window = 720h)
	var totalIncidentsMain, totalIncidentsFleet int64
	h.db.Raw("SELECT COUNT(*) FROM incidents").Scan(&totalIncidentsMain)
	h.db.Raw("SELECT COUNT(*) FROM fleet_incidents").Scan(&totalIncidentsFleet)
	totalIncidents := totalIncidentsMain + totalIncidentsFleet

	var incidents30d int64
	h.db.Raw(`
		SELECT (
			(SELECT COUNT(*) FROM incidents WHERE timestamp > NOW() - INTERVAL '30 days') +
			(SELECT COUNT(*) FROM fleet_incidents WHERE created_at > NOW() - INTERVAL '30 days')
		)
	`).Scan(&incidents30d)
	mtbfHours := 0.0
	if incidents30d > 0 {
		mtbfHours = 720.0 / float64(incidents30d)
	} else if totalIncidents > 0 {
		mtbfHours = 720.0 / float64(totalIncidents)
	}

	c.JSON(http.StatusOK, gin.H{
		"fcr_rate":                fcrRate,
		"avg_resolution_time_min": avgResMin,
		"mttd_min":                mttdMin,
		"mtbf_hours":              mtbfHours,
		"customer_satisfaction":   avgFeedback,
		"sla_compliance_rate":     slaRate,
		"active_learning_queries": activeLearning,
		"total_incidents":         totalIncidents,
		"total_resolved":          totalResolved,
	})
}

func (h *Handler) GetGovernanceMetrics(c *gin.Context) {
	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:governance_metrics").Result(); err == nil && cachedVal != "" {
			var cachedResp map[string]interface{}
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedResp); errJson == nil {
				c.JSON(http.StatusOK, cachedResp)
				return
			}
		}
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"pending_approvals":         0,
			"pending_verification":      0,
			"rollback_count":            0,
			"dlq_count":                 0,
			"dlq_resolved_count":        0,
			"learning_block_count":      0,
			"schema_validation_fails":   0,
			"autonomous_decisions":      0,
			"resolved_decisions":        0,
			"verified_passed":           0,
			"autonomous_success_rate":   0.0,
			"verification_success_rate": 0.0,
			"verification_logs_passed":  0,
			"verification_logs_total":   0,
			"verification_logs_rate":    0.0,
			"average_confidence":        0.0,
			"abort_count":               0,
			"escalation_rate":           0.0,
			"policy_override_count":     0,
			"hitl_count":                0,
			"hitl_approved_count":       0,
			"hitl_rejected_count":       0,
			"hitl_approval_rate":        0.0,
		})
		return
	}

	var pendingApprovals, pendingVerification, rollbackCount, dlqCount, dlqResolved, learningBlocked, schemaFail int64
	h.db.Raw(`SELECT COUNT(*) FROM approval_queue WHERE status = 'PENDING'`).Scan(&pendingApprovals)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE verification_status IN ('PARTIAL','PENDING','FAILED')`).Scan(&pendingVerification)
	h.db.Raw(`SELECT COUNT(*) FROM rollback_logs`).Scan(&rollbackCount)
	h.db.Raw(`SELECT COUNT(*) FROM ai_audit_trail WHERE action_executed = 'LEARNING_BLOCKED'`).Scan(&learningBlocked)
	h.db.Raw(`SELECT COUNT(*) FROM ai_audit_trail WHERE action_executed LIKE 'SCHEMA_INVALID%'`).Scan(&schemaFail)
	h.db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'PENDING'`).Scan(&dlqCount)
	h.db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'RESOLVED'`).Scan(&dlqResolved)

	// --- RULE #6 STRICT GOVERNANCE METRICS (Zero Assumption of Success) ---
	var autonomousDecisions, resolvedDecisions, verifiedPass, escalateCount, hitlQueueCount, overrideCount int64
	var avgConfidence float64
	var abortCount int64

	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records`).Scan(&autonomousDecisions)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE final_outcome = 'RESOLVED'`).Scan(&resolvedDecisions)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE verification_result IN ('PASSED', 'SUCCESS')`).Scan(&verifiedPass)
	h.db.Raw(`SELECT COALESCE(AVG(CASE WHEN average_confidence <= 1 THEN average_confidence * 100.0 ELSE average_confidence END), 0) FROM autonomous_decision_records WHERE average_confidence > 0`).Scan(&avgConfidence)

	if avgConfidence == 0 {
		h.db.Raw(`SELECT COALESCE(AVG(CASE WHEN confidence_score <= 1 THEN confidence_score * 100.0 ELSE confidence_score END), 0) FROM ai_reflection_logs WHERE confidence_score > 0`).Scan(&avgConfidence)
	}
	if avgConfidence > 100.0 {
		avgConfidence = 100.0
	}

	var verifyLogsTotal, verifyLogsPassed int64
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs`).Scan(&verifyLogsTotal)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE UPPER(COALESCE(verification_status, '')) IN ('PASSED', 'SUCCESS') AND COALESCE(rollback_needed, false) = false`).Scan(&verifyLogsPassed)
	verifyLogsRate := 0.0
	if verifyLogsTotal > 0 {
		verifyLogsRate = math.Round((float64(verifyLogsPassed)/float64(verifyLogsTotal))*1000) / 10
	}

	// Abort conditions & escalation
	h.db.Raw(`SELECT COUNT(*) FROM incident_events WHERE event_type LIKE '%ABORT%'`).Scan(&abortCount)
	h.db.Raw(`SELECT COUNT(*) FROM autonomous_decision_records WHERE final_outcome = 'ESCALATED'`).Scan(&escalateCount)
	h.db.Raw(`SELECT COUNT(*) FROM hitl_audit_logs`).Scan(&overrideCount)
	h.db.Raw(`SELECT COUNT(*) FROM approval_queue`).Scan(&hitlQueueCount)

	// Genuine HITL approval decision rate from ai_approval_logs (APPROVED vs REJECTED)
	var hitlApproved, hitlRejected int64
	h.db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE UPPER(COALESCE(approval_status, '')) = 'APPROVED'`).Scan(&hitlApproved)
	h.db.Raw(`SELECT COUNT(*) FROM ai_approval_logs WHERE UPPER(COALESCE(approval_status, '')) = 'REJECTED'`).Scan(&hitlRejected)
	hitlDecided := hitlApproved + hitlRejected
	hitlApprovalRate := 0.0
	if hitlDecided > 0 {
		hitlApprovalRate = math.Round((float64(hitlApproved)/float64(hitlDecided))*1000) / 10
	}

	autoSuccessRate := 0.0
	verifySuccessRate := 0.0
	escalationRate := 0.0
	if autonomousDecisions > 0 {
		autoSuccessRate = math.Round((float64(resolvedDecisions)/float64(autonomousDecisions))*1000) / 10
		verifySuccessRate = math.Round((float64(verifiedPass)/float64(autonomousDecisions))*1000) / 10
		escalationRate = math.Round((float64(escalateCount)/float64(autonomousDecisions))*1000) / 10
	}

	respPayload := gin.H{
		"pending_approvals":         pendingApprovals,
		"pending_verification":      pendingVerification,
		"rollback_count":            rollbackCount,
		"dlq_count":                 dlqCount,
		"dlq_resolved_count":        dlqResolved,
		"learning_block_count":      learningBlocked,
		"schema_validation_fails":   schemaFail,
		"autonomous_decisions":      autonomousDecisions,
		"resolved_decisions":        resolvedDecisions,
		"verified_passed":           verifiedPass,
		"autonomous_success_rate":   autoSuccessRate,
		"verification_success_rate": verifySuccessRate,
		"verification_logs_passed":  verifyLogsPassed,
		"verification_logs_total":   verifyLogsTotal,
		"verification_logs_rate":    verifyLogsRate,
		"average_confidence":        math.Round(avgConfidence*10) / 10,
		"abort_count":               abortCount,
		"escalation_rate":           escalationRate,
		"policy_override_count":     overrideCount,
		"hitl_count":                hitlQueueCount,
		"hitl_approved_count":       hitlApproved,
		"hitl_rejected_count":       hitlRejected,
		"hitl_approval_rate":        hitlApprovalRate,
	}

	if h.rdb != nil {
		if bytesVal, errJson := json.Marshal(respPayload); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:governance_metrics", string(bytesVal), 10*time.Second)
		}
	}

	c.JSON(http.StatusOK, respPayload)
}

func (h *Handler) GetAgentHealth(c *gin.Context) {
	type UIResponse struct {
		Subject        string  `json:"subject"`
		Status         string  `json:"status"`
		Uptime         int64   `json:"uptime"`
		QueueDepth     int     `json:"queue_depth"`
		CPU            float64 `json:"cpu"`
		LastSeen       string  `json:"last_seen"`
		RTTMs          int     `json:"rtt_ms"`
		HeartbeatAgeMs int64   `json:"heartbeat_age_ms"`
	}

	if h.rdb != nil {
		if cachedVal, err := h.rdb.Get(c.Request.Context(), "cache:agent_health").Result(); err == nil && cachedVal != "" {
			var cachedResp []UIResponse
			if errJson := json.Unmarshal([]byte(cachedVal), &cachedResp); errJson == nil {
				c.JSON(http.StatusOK, cachedResp)
				return
			}
		}
	}

	agents := []string{"incident", "security", "verify", "recovery"}
	if h.db == nil {
		results := make([]UIResponse, 0, len(agents))
		for _, name := range agents {
			results = append(results, UIResponse{
				Subject: "agent." + name,
				Status:  "OFFLINE",
				RTTMs:   0,
			})
		}
		c.JSON(http.StatusOK, results)
		return
	}

	type AgentInfo struct {
		Agent      string    `json:"agent" gorm:"column:agent"`
		Status     string    `json:"status" gorm:"column:status"`
		Uptime     int64     `json:"uptime" gorm:"column:uptime"`
		QueueDepth int       `json:"queue_depth" gorm:"column:queue_depth"`
		CPU        float64   `json:"cpu" gorm:"column:cpu"`
		LastSeen   time.Time `json:"last_seen" gorm:"column:last_seen"`
	}
	queryStart := time.Now()
	var heartbeats []AgentInfo
	h.db.Raw("SELECT agent, status, uptime, queue_depth, cpu::float, last_seen FROM agent_heartbeats").Scan(&heartbeats)
	queryElapsedMs := int(time.Since(queryStart).Milliseconds())
	if queryElapsedMs < 1 {
		queryElapsedMs = 1
	}

	results := make([]UIResponse, 0, len(agents))
	for _, name := range agents {
		var match *AgentInfo
		for i := range heartbeats {
			if heartbeats[i].Agent == name {
				match = &heartbeats[i]
				break
			}
		}

		if match == nil {
			results = append(results, UIResponse{
				Subject: "agent." + name,
				Status:  "OFFLINE",
				RTTMs:   0,
			})
		} else {
			status := match.Status
			sinceLastSeen := time.Since(match.LastSeen)
			ageMs := sinceLastSeen.Milliseconds()
			if ageMs < 0 {
				ageMs = 0
			}
			rtt := 0
			if sinceLastSeen > 15*time.Second {
				status = "OFFLINE"
			} else {
				rtt = queryElapsedMs
			}
			results = append(results, UIResponse{
				Subject:        "agent." + name,
				Status:         status,
				Uptime:         match.Uptime,
				QueueDepth:     match.QueueDepth,
				CPU:            match.CPU,
				LastSeen:       match.LastSeen.Format(time.RFC3339),
				RTTMs:          rtt,
				HeartbeatAgeMs: ageMs,
			})
		}
	}

	if h.rdb != nil {
		if bytesVal, errJson := json.Marshal(results); errJson == nil {
			h.rdb.Set(c.Request.Context(), "cache:agent_health", string(bytesVal), 5*time.Second)
		}
	}

	c.JSON(http.StatusOK, results)
}
