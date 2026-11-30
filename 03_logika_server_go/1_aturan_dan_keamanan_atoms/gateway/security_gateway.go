package gateway

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

type RiskLevel string

const (
	RiskLow      RiskLevel = "LOW"
	RiskMedium   RiskLevel = "MEDIUM"
	RiskHigh     RiskLevel = "HIGH"
	RiskCritical RiskLevel = "CRITICAL"
)

type SecurityEvaluation struct {
	Action             string    `json:"action"`
	RiskScore          int       `json:"risk_score"`
	RiskClassification RiskLevel `json:"risk_classification"`
	Allowed            bool      `json:"allowed"`
	RequiresHITL       bool      `json:"requires_hitl"`
	BlockedReason      string    `json:"blocked_reason"`
	AffectedResource   string    `json:"affected_resource"`
	PolicyRule         string    `json:"policy_rule"`
}

// SecurityPolicyRuleInput represents a row from security_policy_rules for gateway evaluation.
type SecurityPolicyRuleInput struct {
	RuleName      string  `gorm:"column:rule_name"`
	MinConfidence float64 `gorm:"column:min_confidence"`
	ActionAllowed string  `gorm:"column:action_allowed"`
}

var gatewaySevRuleMap = map[string]string{
	"INFO":     "LOW_SEVERITY",
	"LOW":      "LOW_SEVERITY",
	"WARNING":  "MEDIUM_SEVERITY",
	"MEDIUM":   "MEDIUM_SEVERITY",
	"HIGH":     "HIGH_SEVERITY",
	"CRITICAL": "CRITICAL_SEVERITY",
}

var gatewaySevRank = map[string]int{
	"INFO":     1,
	"LOW":      1,
	"WARNING":  2,
	"MEDIUM":   2,
	"HIGH":     3,
	"CRITICAL": 4,
}

func normalizeGatewayToken(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

// EvaluateSecurityPolicy evaluates an AI action against explicit rule-based guardrails (Default-Deny)
func EvaluateSecurityPolicy(actionCmd string, targetResource string) SecurityEvaluation {
	cmd := strings.ToLower(strings.TrimSpace(actionCmd))
	res := strings.ToLower(strings.TrimSpace(targetResource))

	if res == "" {
		res = "system_host"
	}

	// 1. Explicit Rule 1: No deleting system OS files (C:\Windows, /etc, /bin, /usr/bin)
	if strings.Contains(cmd, "rm -rf /") || strings.Contains(cmd, "rmdir /s /q c:\\windows") ||
		strings.Contains(cmd, "/etc/") || strings.Contains(cmd, "/bin/") || strings.Contains(cmd, "c:\\windows\\system32") {
		return SecurityEvaluation{
			Action:             actionCmd,
			RiskScore:          100,
			RiskClassification: RiskCritical,
			Allowed:            false,
			RequiresHITL:       true,
			BlockedReason:      "BLOCKED_BY_POLICY: Deleting OS System Folder is strictly prohibited",
			AffectedResource:   res,
			PolicyRule:         "RULE_1_SYSTEM_DIRECTORY_PROTECTION",
		}
	}

	// 2. Explicit Rule 2: No modifying Firewall or Antivirus without approval
	if strings.Contains(cmd, "disable firewall") || strings.Contains(cmd, "ufw disable") ||
		strings.Contains(cmd, "netsh advfirewall set allprofiles state off") || strings.Contains(cmd, "stop defender") {
		return SecurityEvaluation{
			Action:             actionCmd,
			RiskScore:          90,
			RiskClassification: RiskCritical,
			Allowed:            false,
			RequiresHITL:       true,
			BlockedReason:      "BLOCKED_BY_POLICY: Modifying Firewall/Antivirus state requires explicit Superadmin confirmation",
			AffectedResource:   res,
			PolicyRule:         "RULE_2_FIREWALL_ANTIVIRUS_PROTECTION",
		}
	}

	// 3. Explicit Rule 3: No executing unverified internet scripts
	if (strings.Contains(cmd, "curl") || strings.Contains(cmd, "wget")) && (strings.Contains(cmd, "| bash") || strings.Contains(cmd, "| sh") || strings.Contains(cmd, "powershell -c")) {
		return SecurityEvaluation{
			Action:             actionCmd,
			RiskScore:          95,
			RiskClassification: RiskCritical,
			Allowed:            false,
			RequiresHITL:       true,
			BlockedReason:      "BLOCKED_BY_POLICY: Piping unverified internet scripts to shell is prohibited",
			AffectedResource:   res,
			PolicyRule:         "RULE_3_UNVERIFIED_SCRIPT_BLOCK",
		}
	}

	// 4. Rule 4: Administrative Service Restart or Privilege Action (High/Medium Risk -> Wajib HITL Approval Dashboard)
	if strings.Contains(cmd, "systemctl restart") || strings.Contains(cmd, "net stop") || strings.Contains(cmd, "kill") || strings.Contains(cmd, "reboot") || strings.Contains(cmd, "flush") {
		return SecurityEvaluation{
			Action:             actionCmd,
			RiskScore:          65,
			RiskClassification: RiskHigh,
			Allowed:            true,
			RequiresHITL:       true,
			BlockedReason:      "REQUIRES_APPROVAL: Admin Service Action requires Approval Dashboard confirmation",
			AffectedResource:   res,
			PolicyRule:         "RULE_4_ADMINISTRATIVE_ACTION_HITL",
		}
	}

	// 5. Read-only or Safe Telemetry Operations (Low Risk -> Safe)
	return SecurityEvaluation{
		Action:             actionCmd,
		RiskScore:          10,
		RiskClassification: RiskLow,
		Allowed:            true,
		RequiresHITL:       false,
		BlockedReason:      "",
		AffectedResource:   res,
		PolicyRule:         "RULE_5_SAFE_READONLY_OPERATION",
	}
}

// EvaluateSecurityPolicyWithRules applies hardcoded Default-Deny guardrails plus dynamic
// security_policy_rules and ai_execution_constraints configured from Security Policies UI.
func EvaluateSecurityPolicyWithRules(
	actionCmd string,
	targetResource string,
	confidence float64,
	severity string,
	dbRules []SecurityPolicyRuleInput,
	constraints map[string]string,
) SecurityEvaluation {
	eval := EvaluateSecurityPolicy(actionCmd, targetResource)
	if !eval.Allowed {
		return eval
	}

	sevUpper := strings.ToUpper(strings.TrimSpace(severity))
	if sevUpper == "" {
		sevUpper = string(eval.RiskClassification)
	}
	confPct := confidence
	if confPct > 0 && confPct <= 1.0 {
		confPct *= 100.0
	}

	actionKey := normalizeGatewayToken(actionCmd)
	primaryRule := gatewaySevRuleMap[sevUpper]
	if primaryRule == "" {
		primaryRule = "LOW_SEVERITY"
	}

	var matched []SecurityPolicyRuleInput
	for _, r := range dbRules {
		rName := strings.ToUpper(strings.TrimSpace(r.RuleName))
		if rName == "" {
			continue
		}
		if rName == primaryRule || rName == "DEFAULT" || rName == "GLOBAL_DEFAULT" {
			matched = append(matched, r)
			continue
		}
		if !strings.HasSuffix(rName, "_SEVERITY") && len(rName) >= 4 && actionKey != "" {
			normRule := normalizeGatewayToken(rName)
			if normRule != "" && (normRule == actionKey || strings.Contains(actionKey, normRule)) {
				matched = append(matched, r)
			}
		}
	}

	for _, r := range matched {
		rName := strings.ToUpper(strings.TrimSpace(r.RuleName))
		act := strings.ToUpper(strings.TrimSpace(r.ActionAllowed))
		if act == "ALLOW" || act == "" {
			act = "AUTO_EXECUTE"
		}
		minConfPct := r.MinConfidence
		if minConfPct <= 1.0 {
			minConfPct *= 100.0
		}

		if act == "BLOCK" {
			eval.Allowed = false
			eval.RequiresHITL = true
			eval.PolicyRule = rName
			eval.BlockedReason = fmt.Sprintf("BLOCKED_BY_POLICY: Rule '%s' blocks execution", rName)
			return eval
		}
		if confPct < minConfPct {
			eval.RequiresHITL = true
			eval.PolicyRule = rName
			eval.BlockedReason = fmt.Sprintf("REQUIRES_APPROVAL: Confidence %.1f%% < required %.1f%% for %s", confPct, minConfPct, rName)
		} else if act == "REQUIRE_APPROVAL" {
			eval.RequiresHITL = true
			eval.PolicyRule = rName
			if eval.BlockedReason == "" {
				eval.BlockedReason = fmt.Sprintf("REQUIRES_APPROVAL: Active policy rule '%s' enforces HITL approval", rName)
			}
		}
	}

	if constraints != nil {
		if rawMinConf, ok := constraints["min_confidence"]; ok {
			if minConf, err := strconv.ParseFloat(strings.TrimSpace(rawMinConf), 64); err == nil {
				if confPct < minConf {
					eval.RequiresHITL = true
					eval.PolicyRule = "AI_CONSTRAINT_MIN_CONFIDENCE"
					eval.BlockedReason = fmt.Sprintf("REQUIRES_APPROVAL: Confidence %.1f%% < global min_confidence %.0f%%", confPct, minConf)
				}
			}
		}
		if rawMaxSev, ok := constraints["max_auto_severity"]; ok {
			maxSev := strings.ToUpper(strings.TrimSpace(rawMaxSev))
			if maxRank, okMax := gatewaySevRank[maxSev]; okMax {
				if sevRank, okSev := gatewaySevRank[sevUpper]; okSev && sevRank > maxRank {
					eval.RequiresHITL = true
					eval.PolicyRule = "AI_CONSTRAINT_MAX_AUTO_SEVERITY"
					if eval.BlockedReason == "" {
						eval.BlockedReason = fmt.Sprintf("REQUIRES_APPROVAL: Severity %s exceeds max_auto_severity (%s)", sevUpper, maxSev)
					}
				}
			}
		}
	}

	return eval
}

// EvaluateSecurityPolicyWithDB loads dynamic rules from security_policy_rules and ai_execution_constraints
// when a DB handle is available, falling back cleanly to static guardrails when db is nil.
func EvaluateSecurityPolicyWithDB(db *gorm.DB, actionCmd string, targetResource string, confidence float64, severity string) SecurityEvaluation {
	if db == nil {
		return EvaluateSecurityPolicy(actionCmd, targetResource)
	}

	var rules []SecurityPolicyRuleInput
	_ = db.Raw(`SELECT rule_name, min_confidence, action_allowed FROM security_policy_rules ORDER BY id ASC`).Scan(&rules).Error

	type cRow struct {
		Key   string `gorm:"column:constraint_key"`
		Value string `gorm:"column:constraint_value"`
	}
	var cRows []cRow
	_ = db.Raw(`SELECT constraint_key, constraint_value FROM ai_execution_constraints`).Scan(&cRows).Error
	constraints := make(map[string]string, len(cRows))
	for _, cr := range cRows {
		constraints[cr.Key] = cr.Value
	}

	return EvaluateSecurityPolicyWithRules(actionCmd, targetResource, confidence, severity, rules, constraints)
}

// FormatSecurityAuditNotice returns a formatted text notice of the 7-stage security evaluation for chat & HITL cards
func FormatSecurityAuditNotice(eval SecurityEvaluation) string {
	if !eval.Allowed {
		return fmt.Sprintf("⛔ [SECURITY GATEWAY BLOCKED]: %s (Policy: %s, Risk: %s)", eval.BlockedReason, eval.PolicyRule, eval.RiskClassification)
	}
	if eval.RequiresHITL {
		return fmt.Sprintf("🛡️ [SECURITY GATEWAY NOTICE]: Action '%s' classified as %s RISK (Score %d/100). Routed to Approval Dashboard (HITL Gate).", eval.Action, eval.RiskClassification, eval.RiskScore)
	}
	return fmt.Sprintf("✅ [SECURITY GATEWAY SAFE]: Action '%s' classified as LOW RISK. Safe to execute.", eval.Action)
}
