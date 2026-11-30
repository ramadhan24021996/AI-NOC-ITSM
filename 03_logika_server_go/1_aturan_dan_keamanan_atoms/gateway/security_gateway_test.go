package gateway

import "testing"

func TestEvaluateSecurityPolicyWithRules_BaselineAndDynamic(t *testing.T) {
	// Hardcoded rule 1-3 must remain blocked regardless of permissive DB rules
	permissiveRules := []SecurityPolicyRuleInput{
		{RuleName: "DEFAULT", MinConfidence: 0.1, ActionAllowed: "AUTO_EXECUTE"},
	}
	evalOS := EvaluateSecurityPolicyWithRules("rm -rf /etc/passwd", "host-1", 0.99, "LOW", permissiveRules, map[string]string{"max_auto_severity": "CRITICAL"})
	if evalOS.Allowed || !evalOS.RequiresHITL || evalOS.PolicyRule != "RULE_1_SYSTEM_DIRECTORY_PROTECTION" {
		t.Fatalf("expected OS delete blocked by Rule 1, got %+v", evalOS)
	}

	// Custom rule blocking action token
	rules := []SecurityPolicyRuleInput{
		{RuleName: "LOW_SEVERITY", MinConfidence: 0.4, ActionAllowed: "AUTO_EXECUTE"},
		{RuleName: "RESTART_SPOOLER", MinConfidence: 0.8, ActionAllowed: "BLOCK"},
	}
	evalBlock := EvaluateSecurityPolicyWithRules("restart_spooler_service", "pc-01", 0.95, "LOW", rules, map[string]string{"min_confidence": "50", "max_auto_severity": "HIGH"})
	if evalBlock.Allowed || evalBlock.PolicyRule != "RESTART_SPOOLER" {
		t.Fatalf("expected RESTART_SPOOLER blocked by custom rule, got %+v", evalBlock)
	}

	// Global ai_execution_constraints: min_confidence = 85 escalates 75% to HITL even if LOW_SEVERITY allows 40%
	evalConf := EvaluateSecurityPolicyWithRules("check status disk", "pc-01", 0.75, "LOW", rules, map[string]string{"min_confidence": "85", "max_auto_severity": "WARNING"})
	if !evalConf.RequiresHITL || evalConf.PolicyRule != "AI_CONSTRAINT_MIN_CONFIDENCE" {
		t.Fatalf("expected HITL due to global min_confidence=85, got %+v", evalConf)
	}

	// Global ai_execution_constraints: max_auto_severity = WARNING escalates HIGH severity to HITL
	evalSev := EvaluateSecurityPolicyWithRules("check status disk", "pc-01", 0.95, "HIGH", rules, map[string]string{"min_confidence": "50", "max_auto_severity": "WARNING"})
	if !evalSev.RequiresHITL || evalSev.PolicyRule != "AI_CONSTRAINT_MAX_AUTO_SEVERITY" {
		t.Fatalf("expected HITL due to max_auto_severity=WARNING, got %+v", evalSev)
	}

	// Safe read-only check passes when all thresholds satisfied
	evalOK := EvaluateSecurityPolicyWithRules("check disk status", "pc-01", 0.95, "LOW", rules, map[string]string{"min_confidence": "85", "max_auto_severity": "WARNING"})
	if !evalOK.Allowed || evalOK.RequiresHITL {
		t.Fatalf("expected low-risk read-only operation allowed without HITL, got %+v", evalOK)
	}

	// Nil-DB fallback remains safe and non-panicking
	evalNil := EvaluateSecurityPolicyWithDB(nil, "disable firewall", "pc-01", 0.99, "LOW")
	if evalNil.Allowed {
		t.Fatalf("expected nil-DB gateway to still block firewall disable")
	}
}
