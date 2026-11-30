package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (h *Handler) GetORRStatus(c *gin.Context) {
	if !requireGovernancePermission(h.db, c, "access_governance", "view_audit", "access_config") {
		return
	}
	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"overall_status": "UNAVAILABLE",
			"overall_score":  0.0,
			"pillars":        []gin.H{},
		})
		return
	}

	var secPolicyCount, rbacCount, activeCfgCount, agentsOnline, dlqPending, auditCount, verifyPass, verifyTotal, totalDevs, onlineDevs int64
	var latestAuditScore float64
	var recoveryMode string

	h.db.Raw(`SELECT COUNT(*) FROM security_policy_rules`).Scan(&secPolicyCount)
	h.db.Raw(`SELECT COUNT(*) FROM rbac_policies`).Scan(&rbacCount)
	h.db.Raw(`SELECT COUNT(*) FROM config_versions WHERE is_active = true`).Scan(&activeCfgCount)
	h.db.Raw(`SELECT COALESCE(config_data->>'recovery_mode', 'Unknown') FROM config_versions WHERE is_active = true ORDER BY version_number DESC LIMIT 1`).Scan(&recoveryMode)
	h.db.Raw(`SELECT COUNT(*) FROM agent_heartbeats WHERE UPPER(COALESCE(status, '')) = 'ONLINE' AND last_seen > NOW() - INTERVAL '15 seconds'`).Scan(&agentsOnline)
	h.db.Raw(`SELECT COUNT(*) FROM dlq_hybrid WHERE status = 'PENDING'`).Scan(&dlqPending)
	h.db.Raw(`SELECT COUNT(*) FROM immutable_audit_log`).Scan(&auditCount)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs`).Scan(&verifyTotal)
	h.db.Raw(`SELECT COUNT(*) FROM verification_logs WHERE UPPER(COALESCE(verification_status, '')) IN ('PASSED','SUCCESS') AND COALESCE(rollback_needed, false) = false`).Scan(&verifyPass)
	h.db.Raw(`SELECT COUNT(*), COUNT(CASE WHEN UPPER(COALESCE(status, '')) = 'ONLINE' OR online = true THEN 1 END) FROM fleet_devices`).Row().Scan(&totalDevs, &onlineDevs)
	h.db.Raw(`SELECT COALESCE(health_score, 0) FROM system_audits ORDER BY timestamp DESC LIMIT 1`).Scan(&latestAuditScore)

	govScore := 0.0
	if secPolicyCount >= 4 {
		govScore += 50.0
	} else if secPolicyCount > 0 {
		govScore += 25.0
	}
	if activeCfgCount > 0 {
		govScore += 30.0
	}
	if verifyTotal == 0 || verifyPass == verifyTotal {
		govScore += 20.0
	}
	govStatus := "PASSED"
	if govScore < 70 {
		govStatus = "FAILED"
	} else if govScore < 100 {
		govStatus = "WARNING"
	}

	relScore := 0.0
	if agentsOnline >= 4 {
		relScore += 50.0
	} else {
		relScore += (float64(agentsOnline) / 4.0) * 50.0
	}
	if totalDevs > 0 {
		relScore += (float64(onlineDevs) / float64(totalDevs)) * 30.0
	}
	if dlqPending == 0 {
		relScore += 20.0
	} else if dlqPending <= 50 {
		relScore += 10.0
	}
	relScore = math.Round(relScore*10) / 10
	relStatus := "PASSED"
	if relScore < 50 {
		relStatus = "FAILED"
	} else if relScore < 85 {
		relStatus = "WARNING"
	}

	secScore := 0.0
	if rbacCount >= 3 {
		secScore += 50.0
	}
	if auditCount > 0 {
		secScore += 50.0
	}
	secStatus := "PASSED"
	if secScore < 50 {
		secStatus = "FAILED"
	} else if secScore < 100 {
		secStatus = "WARNING"
	}

	dataScore := math.Round(latestAuditScore*10) / 10
	if dataScore > 100 {
		dataScore = 100
	}
	dataStatus := "PASSED"
	if dataScore < 50 {
		dataStatus = "FAILED"
	} else if dataScore < 80 {
		dataStatus = "WARNING"
	}

	overallScore := math.Round(((govScore+relScore+secScore+dataScore)/4.0)*10) / 10
	overallStatus := "READY"
	if govStatus == "FAILED" || relStatus == "FAILED" || secStatus == "FAILED" || dataStatus == "FAILED" {
		overallStatus = "BLOCKED"
	} else if govStatus == "WARNING" || relStatus == "WARNING" || secStatus == "WARNING" || dataStatus == "WARNING" {
		overallStatus = "DEGRADED"
	}

	pillars := []gin.H{
		{
			"name":   "Governance",
			"score":  govScore,
			"status": govStatus,
			"detail": fmt.Sprintf("%d policy rules · Recovery=%s · Verify=%d/%d", secPolicyCount, recoveryMode, verifyPass, verifyTotal),
		},
		{
			"name":   "Reliability",
			"score":  relScore,
			"status": relStatus,
			"detail": fmt.Sprintf("Agents %d/4 online · Fleet %d/%d online · DLQ pending %d", agentsOnline, onlineDevs, totalDevs, dlqPending),
		},
		{
			"name":   "Security",
			"score":  secScore,
			"status": secStatus,
			"detail": fmt.Sprintf("%d RBAC roles · %d immutable audit records", rbacCount, auditCount),
		},
		{
			"name":   "Data Integrity",
			"score":  dataScore,
			"status": dataStatus,
			"detail": fmt.Sprintf("Latest SystemAudit health score %.1f%%", latestAuditScore),
		},
	}

	c.JSON(http.StatusOK, gin.H{
		"overall_status": overallStatus,
		"overall_score":  overallScore,
		"checked_at":     time.Now().UTC().Format(time.RFC3339),
		"pillars":        pillars,
	})
}

// parseNumericIncidentID extracts a uint incident_id from strings like "1042" or "INC-1042".
func parseNumericIncidentID(raw interface{}) uint {
	switch v := raw.(type) {
	case float64:
		if v > 0 {
			return uint(v)
		}
	case int:
		if v > 0 {
			return uint(v)
		}
	case uint:
		return v
	case string:
		cleaned := strings.TrimSpace(v)
		cleaned = strings.TrimPrefix(strings.ToUpper(cleaned), "INC-")
		cleaned = strings.TrimPrefix(cleaned, "#")
		if n, err := strconv.ParseUint(cleaned, 10, 64); err == nil {
			return uint(n)
		}
	}
	return 0
}

// isSandboxDestructivePayload enforces Zero-Trust AST & Threat Gate checks on remediation commands.
func isSandboxDestructivePayload(input string) (bool, string) {
	lower := strings.ToLower(strings.TrimSpace(input))
	forbidden := []string{
		"rm -rf", "rm -fr", "mkfs", "dd if=", "> /dev/sd", "chmod 777 /",
		"base64 -d", "base64 --decode", "openssl enc", "eval ", "nc -e",
		"/dev/tcp/", "/dev/udp/", "shutdown", "reboot", "init 0", "killall",
	}
	for _, p := range forbidden {
		if strings.Contains(lower, p) {
			return true, fmt.Sprintf("Blocked destructive/obfuscated token '%s'", p)
		}
	}
	return false, ""
}
