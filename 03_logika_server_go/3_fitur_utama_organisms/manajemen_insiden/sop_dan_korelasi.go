package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) GetSOPDetail(c *gin.Context) {
	incIDStr := c.Query("incident_id")
	incID, _ := strconv.Atoi(incIDStr)

	var flag, evidence, actionExecuted string
	if h.db != nil && incID > 0 {
		_ = h.db.Table("incidents").Where("incident_id = ?", incID).Select("COALESCE(flag, ''), COALESCE(evidence, '')").Row().Scan(&flag, &evidence)
		if flag == "" && evidence == "" {
			_ = h.db.Table("fleet_incidents").Where("incident_id = ?", incID).Select("COALESCE(severity, ''), COALESCE(description, '')").Row().Scan(&flag, &evidence)
		}
		_ = h.db.Table("ai_audit_trail").Where("incident_id = ?", incID).Order("created_at DESC").Limit(1).Select("COALESCE(action_executed, '')").Row().Scan(&actionExecuted)
	}
	if flag == "" {
		if actionExecuted != "" {
			flag = actionExecuted
		} else {
			flag = "AIOPS_STANDARD_INCIDENT"
		}
	}
	if evidence == "" {
		evidence = "Anomalous telemetry pattern detected on fleet asset."
	}

	// Query matching SOP from governance_sops
	type sopRow struct {
		Name      string    `gorm:"column:name"`
		Title     string    `gorm:"column:title"`
		Trigger   string    `gorm:"column:trigger"`
		Desc      string    `gorm:"column:desc"`
		Status    string    `gorm:"column:status"`
		Version   string    `gorm:"column:version"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var matchedSOP sopRow
	if h.db != nil {
		var sops []sopRow
		_ = h.db.Table("governance_sops").Order("sop_id ASC").Limit(25).Scan(&sops).Error
		combined := strings.ToUpper(flag + " " + evidence + " " + actionExecuted)
		for _, sp := range sops {
			if (sp.Trigger != "" && strings.Contains(combined, strings.ToUpper(sp.Trigger))) ||
				(sp.Name != "" && strings.Contains(combined, strings.ToUpper(sp.Name))) {
				matchedSOP = sp
				break
			}
		}
		if matchedSOP.Name == "" && len(sops) > 0 {
			matchedSOP = sops[0]
		}
	}

	sopTitle := matchedSOP.Title
	if sopTitle == "" {
		sopTitle = fmt.Sprintf("SOP: Autonomous Remediation Protocol for %s", flag)
	}
	ruleName := matchedSOP.Name
	if ruleName == "" {
		ruleName = fmt.Sprintf("GOV-RULE-%s-01", flag)
	}
	version := matchedSOP.Version
	if version == "" {
		version = "v2.4.1"
	}
	lastUpdated := time.Now().Format("2006-01-02 15:04:05")
	if !matchedSOP.CreatedAt.IsZero() {
		lastUpdated = matchedSOP.CreatedAt.Format("2006-01-02 15:04:05")
	}
	decisionGuide := matchedSOP.Desc
	if decisionGuide == "" {
		decisionGuide = "Automated execution permitted if Confidence >= 85.0%. Requires HITL Operator approval for high-risk fleet nodes or multi-host cascading alerts. Resolution locked until Rule #6 Dual-Evidence (Execution + Post-Remediation Telemetry) is verified."
	}

	// Query real action audit logs from ai_approval_logs and ai_audit_trail
	type actionLogEntry struct {
		Time     string `json:"time"`
		Action   string `json:"action"`
		Executor string `json:"executor"`
		Status   string `json:"status"`
		Color    string `json:"color"`
	}
	var actionLogs []actionLogEntry
	if h.db != nil {
		type approvalRow struct {
			ActionName     string    `gorm:"column:action_name"`
			ApprovedBy     string    `gorm:"column:approved_by"`
			ApprovalStatus string    `gorm:"column:approval_status"`
			ApprovedAt     time.Time `gorm:"column:approved_at"`
		}
		var appRows []approvalRow
		qApp := h.db.Table("ai_approval_logs").Order("approved_at DESC").Limit(5)
		if incID > 0 {
			qApp = qApp.Where("incident_id = ?", incID)
		}
		_ = qApp.Scan(&appRows).Error
		for _, ar := range appRows {
			color := "#10b981"
			if strings.ToUpper(ar.ApprovalStatus) == "REJECTED" {
				color = "#ef4444"
			}
			tStr := ar.ApprovedAt.Format("2006-01-02 15:04:05")
			if ar.ApprovedAt.IsZero() {
				tStr = "—"
			}
			actionLogs = append(actionLogs, actionLogEntry{
				Time:     tStr,
				Action:   ar.ActionName,
				Executor: ar.ApprovedBy,
				Status:   ar.ApprovalStatus,
				Color:    color,
			})
		}

		type trailRow struct {
			ActionExecuted string    `gorm:"column:action_executed"`
			EventID        string    `gorm:"column:event_id"`
			CreatedAt      time.Time `gorm:"column:created_at"`
		}
		var trRows []trailRow
		qTr := h.db.Table("ai_audit_trail").Order("created_at DESC").Limit(6)
		if incID > 0 {
			qTr = qTr.Where("incident_id = ?", incID)
		}
		_ = qTr.Scan(&trRows).Error
		for _, tr := range trRows {
			if tr.ActionExecuted == "" {
				continue
			}
			status := "AUDITED"
			color := "#06b6d4"
			actUpper := strings.ToUpper(tr.ActionExecuted)
			if strings.Contains(actUpper, "PENDING") {
				status = "PENDING_HITL"
				color = "#f59e0b"
			} else if strings.Contains(actUpper, "BLOCK") || strings.Contains(actUpper, "REJECT") {
				status = "BLOCKED_PDP"
				color = "#ef4444"
			}
			tStr := tr.CreatedAt.Format("2006-01-02 15:04:05")
			if tr.CreatedAt.IsZero() {
				tStr = "—"
			}
			actionLogs = append(actionLogs, actionLogEntry{
				Time:     tStr,
				Action:   tr.ActionExecuted,
				Executor: "AI Pipeline (" + tr.EventID + ")",
				Status:   status,
				Color:    color,
			})
		}
	}

	allowedActions := []string{
		"RESTART_SPOOLER_OR_TARGET_SERVICE (Idempotent Service Recovery)",
		"COLLECT_LIVE_DIAGNOSTICS_SNAPSHOT (Read-Only Telemetry Probe)",
		"FLUSH_DNS_ARP_RESOLVER_CACHE (Non-Disruptive Network Cache Reset)",
		"DRAIN_IDLE_DB_POOL_CONNECTIONS (Graceful Connection Pool Recycle)",
	}
	prohibitedActions := []string{
		"MARK_INCIDENT_RESOLVED_WITHOUT_DUAL_EVIDENCE (Rule #6 Governance Violation)",
		"DROP_OR_TRUNCATE_PRODUCTION_TABLES (Strictly Prohibited by PDP)",
		"FORCE_REBOOT_ACTIVE_ENDPOINT_WITHOUT_HITL (Blast Radius Violation)",
		"DISABLE_IMMUTABLE_AUDIT_TRAIL_LOGGING (ISO/IEC 27001 Violation)",
	}

	c.JSON(http.StatusOK, gin.H{
		"incident_id":        incID,
		"sop_title":          sopTitle,
		"category":           "AI Infrastructure & Network Ops (" + COALESCE_STR(matchedSOP.Status, "ACTIVE") + ")",
		"rule_name":          ruleName,
		"version":            version,
		"revision":           "Rule #6 Enforced",
		"owner":              "Enterprise AIOps Governance Committee",
		"last_updated":       lastUpdated,
		"policy_reference":   "Governance Rule #6 (Dual-Evidence Binding) · ISO/IEC 27001:2022 §A.12.1.2",
		"decision_guide":     decisionGuide,
		"rag_reference":      fmt.Sprintf("Document KB-RAG-%d: Root Cause Analysis & Circuit Breaker Mitigation Guide", incID+100),
		"allowed_actions":    allowedActions,
		"prohibited_actions": prohibitedActions,
		"action_logs":        actionLogs,
		"sop_steps": []string{
			"1. Validate telemetry anomaly signature against RAG vector baseline.",
			"2. Verify zero-trust RBAC & PDP authorization for mitigation script execution.",
			"3. Confirm blast radius impact (< 5% total active fleet capacity) and dry-run sandbox verification.",
			"4. Issue idempotent remediation command via NATS secure worker relay and log execution_evidence.",
			"5. Capture post_remediation_evidence (T_post >= T_exec) before transitioning incident from IN_PROGRESS/PENDING_VERIFICATION to RESOLVED.",
		},
	})
}

func COALESCE_STR(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return val
	}
	return fallback
}

func (h *Handler) GetEventCorrelation(c *gin.Context) {
	incidentID := c.Query("incident_id")
	type AuditRow struct {
		AuditID         uint      `json:"audit_id" gorm:"column:audit_id"`
		IncidentID      int       `json:"incident_id" gorm:"column:incident_id"`
		EventID         string    `json:"event_id" gorm:"column:event_id"`
		ReasoningDag    string    `json:"reasoning_dag" gorm:"column:reasoning_dag"`
		ConfidenceScore float64   `json:"confidence_score" gorm:"column:confidence_score"`
		ActionExecuted  string    `json:"action_executed" gorm:"column:action_executed"`
		CreatedAt       time.Time `json:"created_at" gorm:"column:created_at"`
	}
	var rows []AuditRow
	var err error
	if incidentID != "" {
		err = h.db.Raw(`
			SELECT audit_id, incident_id, event_id, reasoning_dag::text, confidence_score, action_executed, created_at
			FROM ai_audit_trail
			WHERE incident_id = ?
			ORDER BY created_at DESC LIMIT 50
		`, incidentID).Scan(&rows).Error
	} else {
		err = h.db.Raw(`
			SELECT audit_id, incident_id, event_id, reasoning_dag::text, confidence_score, action_executed, created_at
			FROM ai_audit_trail
			ORDER BY created_at DESC LIMIT 50
		`).Scan(&rows).Error
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handler) GetTopStatus(c *gin.Context) {
	natsStatus := "OFFLINE"
	if h.natsConn != nil && h.natsConn.Status() == nats.CONNECTED {
		natsStatus = "ONLINE"
	}
	c.JSON(http.StatusOK, gin.H{
		"nats": natsStatus,
	})
}
