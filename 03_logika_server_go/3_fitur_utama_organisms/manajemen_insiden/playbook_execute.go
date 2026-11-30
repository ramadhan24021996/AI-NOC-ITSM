package incident

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/middleware"
	"go_incident_analysis/03_logika_server_go/4_pintu_api_dan_satpam_templates/websocket"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) ExecutePlaybook(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid playbook id"})
		return
	}

	role := c.GetString("role")
	if h.db != nil && !middleware.CheckPermission(h.db, role, "access_config") && !middleware.CheckPermission(h.db, role, "access_governance") {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "message": "Forbidden: insufficient permissions to execute playbooks"})
		return
	}
	if h.db == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "Database connection unavailable"})
		return
	}

	var pb Playbook
	if err := h.db.Where("playbook_id = ?", id).First(&pb).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"status": "error", "message": fmt.Sprintf("Playbook #%d not found", id)})
		return
	}

	type ExecReq struct {
		DryRun     bool   `json:"dry_run"`
		IncidentID uint   `json:"incident_id"`
		DeviceName string `json:"device_name"`
	}
	var req ExecReq
	_ = c.ShouldBindJSON(&req)

	if strings.TrimSpace(pb.Script) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Playbook has no executable script"})
		return
	}
	if blocked, reason := isSandboxDestructivePayload(pb.Script); blocked {
		c.JSON(http.StatusForbidden, gin.H{
			"status":  "BLOCKED",
			"reason":  reason,
			"message": "🛡️ Zero-Trust Guardrail menolak eksekusi playbook berbahaya: " + reason,
		})
		return
	}
	if !req.DryRun && strings.ToUpper(pb.Status) != "ACTIVE" {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":  "error",
			"message": fmt.Sprintf("Playbook status is '%s'. Only ACTIVE playbooks may be dispatched live (use Dry-Run first).", pb.Status),
		})
		return
	}

	actor := c.GetString("username")
	if actor == "" {
		actor = "NOC_Operator"
	}
	devName := strings.TrimSpace(req.DeviceName)
	execTime := time.Now()
	var incIDPtr interface{}
	if req.IncidentID > 0 {
		incIDPtr = req.IncidentID
	}

	if req.DryRun {
		_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, incident_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, 'SANDBOX_DRY_RUN_PASSED', ?, ?, ?)`,
			fmt.Sprintf("PLAYBOOK_DRYRUN_%d_%d", pb.PlaybookID, execTime.Unix()),
			incIDPtr,
			fmt.Sprintf("Playbook: %s | Target: %s | Script: %s", pb.Name, devName, pb.Script),
			fmt.Sprintf("Pre-check & Zero-Trust AST validation passed (L%d)", pb.TargetLayer),
			execTime,
		).Error
		_ = core.WriteAuditLog(h.db, "PLAYBOOK_DRY_RUN_PASSED", actor, fmt.Sprintf("playbook:%d", pb.PlaybookID), gin.H{
			"playbook_id": pb.PlaybookID,
			"name":        pb.Name,
			"incident_id": req.IncidentID,
			"device_name": devName,
		})
		c.JSON(http.StatusOK, gin.H{
			"status":   "DRY_RUN_PASSED",
			"dry_run":  true,
			"playbook": pb,
			"message":  fmt.Sprintf("Dry-Run & Zero-Trust Threat Gate lulus untuk '%s' (tidak mengubah state sistem).", pb.Name),
		})
		return
	}

	// Pre-flight check if target incident exists BEFORE dispatching via NATS
	if req.IncidentID > 0 {
		var incExists int64
		h.db.Table("incidents").Where("incident_id = ?", req.IncidentID).Count(&incExists)
		if incExists == 0 {
			c.JSON(http.StatusNotFound, gin.H{
				"status":  "error",
				"message": fmt.Sprintf("Target Incident #%d not found in incidents table", req.IncidentID),
			})
			return
		}
	}

	// Real dispatch requires live NATS broker (Rule #6: never fabricate execution without dispatch)
	if h.natsConn == nil || !h.natsConn.IsConnected() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status":  "error",
			"message": "NATS message broker offline — live playbook dispatch dibatalkan agar tidak terjadi status eksekusi palsu (gunakan Dry-Run).",
		})
		return
	}

	if devName == "" && req.IncidentID > 0 {
		h.db.Table("incidents").Where("incident_id = ?", req.IncidentID).Pluck("device_name", &devName)
		if devName == "" {
			h.db.Table("fleet_incidents").Where("incident_id = ?", req.IncidentID).Pluck("pc_name", &devName)
		}
	}
	if devName == "" {
		devName = "FLEET-BROADCAST"
	}

	execPayload, _ := json.Marshal(map[string]interface{}{
		"event_type":   "PLAYBOOK_EXECUTION",
		"playbook_id":  pb.PlaybookID,
		"sop_name":     pb.Name,
		"script":       pb.Script,
		"target_layer": pb.TargetLayer,
		"incident_id":  req.IncidentID,
		"target":       devName,
		"device_name":  devName,
		"executed_by":  actor,
		"t_exec":       execTime.Format(time.RFC3339),
		"status":       StatePendingVerification,
	})

	if pubErr := h.natsConn.Publish("sop.execution.trigger", execPayload); pubErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"status": "error", "message": "Failed to publish playbook dispatch to NATS: " + pubErr.Error()})
		return
	}
	_ = h.natsConn.Publish("ai.execute.command", execPayload)

	_ = h.db.Exec(`INSERT INTO ai_audit_trail (event_id, incident_id, action_executed, raw_prompt, llm_response, created_at) VALUES (?, ?, 'PLAYBOOK_DISPATCHED_PENDING_VERIFICATION', ?, ?, ?)`,
		fmt.Sprintf("PLAYBOOK_EXEC_%d_%d", pb.PlaybookID, execTime.Unix()),
		incIDPtr,
		fmt.Sprintf("Playbook Name: %s | Device: %s | Script: %s", pb.Name, devName, pb.Script),
		fmt.Sprintf("Layer %d command dispatched to NATS (status: PENDING_VERIFICATION under Rule #6)", pb.TargetLayer),
		execTime,
	).Error

	if req.IncidentID > 0 {
		incKey := fmt.Sprintf("%d", req.IncidentID)
		_ = h.db.Exec(`INSERT INTO incident_events (incident_id, event_type, payload, created_at) VALUES (?, 'EXECUTION_EVIDENCE', ?, ?)`,
			incKey, string(execPayload), execTime).Error
		_ = h.db.Exec(`UPDATE incidents SET raw_data = jsonb_set(COALESCE(raw_data, '{}'::jsonb), '{status}', '"PENDING_VERIFICATION"'::jsonb) WHERE incident_id = ?`, req.IncidentID).Error
		_ = h.db.Exec(`UPDATE fleet_incidents SET status = 'PENDING_VERIFICATION' WHERE incident_id = ?`, req.IncidentID).Error

		var devFK interface{}
		if devName != "" && devName != "FLEET-BROADCAST" {
			var devExists int64
			h.db.Table("devices").Where("name = ?", devName).Count(&devExists)
			if devExists > 0 {
				devFK = devName
			}
		}
		_ = h.db.Exec(`INSERT INTO incident_states (incident_id, device_name, flag, status, last_updated) VALUES (?, ?, ?, 'PENDING_VERIFICATION', ?) ON CONFLICT (incident_id) DO UPDATE SET status = 'PENDING_VERIFICATION', last_updated = EXCLUDED.last_updated`,
			req.IncidentID, devFK, pb.Name, execTime).Error
		StartClosedLoopObserver(h.db, req.IncidentID, devName, pb.PlaybookID)
	}

	_ = core.WriteAuditLog(h.db, "PLAYBOOK_DISPATCHED", actor, fmt.Sprintf("playbook:%d", pb.PlaybookID), gin.H{
		"playbook_id": pb.PlaybookID,
		"name":        pb.Name,
		"incident_id": req.IncidentID,
		"device_name": devName,
		"status":      StatePendingVerification,
	})
	websocket.BroadcastWSEvent("playbook_updated", map[string]interface{}{
		"playbook_id": pb.PlaybookID,
		"name":        pb.Name,
		"incident_id": req.IncidentID,
		"device_name": devName,
		"status":      StatePendingVerification,
		"actor":       actor,
	})
	websocket.BroadcastWSEvent("system_log", map[string]interface{}{
		"type":    "INFO",
		"src":     "PLAYBOOK-DISPATCH",
		"message": fmt.Sprintf("[%s] Playbook #%d '%s' dikirim ke %s (Incident #%d) -> PENDING_VERIFICATION (Rule #6)", actor, pb.PlaybookID, pb.Name, devName, req.IncidentID),
	})

	c.JSON(http.StatusAccepted, gin.H{
		"status":     StatePendingVerification,
		"dry_run":    false,
		"playbook":   pb,
		"target":     devName,
		"dispatched": true,
		"message":    fmt.Sprintf("Playbook '%s' dikirim ke orchestrator untuk target %s. Sesuai Governance Rule #6, status dikunci pada PENDING_VERIFICATION hingga post_remediation_evidence tervalidasi.", pb.Name, devName),
	})
}
