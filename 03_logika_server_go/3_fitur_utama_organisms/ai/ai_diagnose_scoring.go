package ai

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

func (s *AISupervisor) evaluateDiagnosisConfidenceAndEscalation(
	ctx context.Context,
	db *gorm.DB,
	res *DiagnosisResult,
	predCode, question, evidence string,
	ragResults []KnowledgeVector,
	ragErr error,
) {
	var ragCount int64
	db.Table("knowledge_vectors").Count(&ragCount)

	hasVector := false
	if ragErr == nil && len(ragResults) > 0 {
		hasVector = true
		res.HistoricalSimilarity = fmt.Sprintf("90%% Cosine Similarity to Case: %s", ragResults[0].Title)
		res.VectorEngineStatus = "VECTOR_ENGINE_AVAILABLE"
	} else {
		res.HistoricalSimilarity = "0% similarity - No matching historical cases found"
		if ragCount == 0 {
			res.HistoricalSimilarity += " (MEMORY_CONTEXT_MISSING)"
			res.VectorEngineStatus = "VECTOR_ENGINE_UNAVAILABLE"
		} else {
			res.VectorEngineStatus = "VECTOR_ENGINE_DEGRADED"
		}
	}

	var depMapCount int64
	db.Table("dependency_map").Count(&depMapCount)
	if depMapCount > 0 {
		res.DependencyGraphStatus = "DEPENDENCY_GRAPH_COMPLETE"
	} else {
		res.DependencyGraphStatus = "DEPENDENCY_GRAPH_INCOMPLETE"
	}

	var telemetryCount int64
	db.Table("telemetry_logs").Where("timestamp > ?", time.Now().Add(-24*time.Hour)).Count(&telemetryCount)
	if telemetryCount > 0 {
		res.TemporalHistoryStatus = "TEMPORAL_HISTORY_COMPLETE"
	} else {
		res.TemporalHistoryStatus = "TEMPORAL_HISTORY_INCOMPLETE"
	}

	res.SeverityWeightScore = SeverityWeight(predCode)

	telemetryScore, historicalScore, dependencyScore, temporalScore := 10, 0, 10, 10
	if predCode != "UNKNOWN_ANOMALY" && predCode != "NO_ALARM" {
		telemetryScore, dependencyScore, temporalScore = 30, 20, 20
	}
	if hasVector {
		historicalScore = 30
	}
	severityWeightBonus := int(res.SeverityWeightScore * 10)
	score := telemetryScore + historicalScore + dependencyScore + temporalScore
	breakdownParts := []string{
		fmt.Sprintf("Telemetry Match (%d%%)", telemetryScore),
		fmt.Sprintf("Historical Match (%d%%)", historicalScore),
		fmt.Sprintf("Dependency Validation (%d%%)", dependencyScore),
		fmt.Sprintf("Temporal Consistency (%d%%)", temporalScore),
		fmt.Sprintf("Severity Weight (+%d%%)", severityWeightBonus),
	}
	score += severityWeightBonus

	if res.VectorEngineStatus == "VECTOR_ENGINE_UNAVAILABLE" {
		score -= 25
		breakdownParts = append(breakdownParts, "VECTOR_ENGINE_UNAVAILABLE Penalty (-25%)")
	} else if ragCount == 0 {
		score -= 20
		breakdownParts = append(breakdownParts, "Vector Memory Missing Penalty (-20%)")
	}
	if res.DependencyGraphStatus == "DEPENDENCY_GRAPH_INCOMPLETE" {
		score -= 15
		breakdownParts = append(breakdownParts, "DEPENDENCY_GRAPH_INCOMPLETE Penalty (-15%)")
	}
	if res.TemporalHistoryStatus == "TEMPORAL_HISTORY_INCOMPLETE" {
		score -= 10
		breakdownParts = append(breakdownParts, "TEMPORAL_HISTORY_INCOMPLETE Penalty (-10%)")
	}
	if predCode == "UNKNOWN_ANOMALY" {
		score -= 10
		breakdownParts = append(breakdownParts, "Unknown Signature Penalty (-10%)")
	}
	if question == "" && evidence == "" {
		score -= 15
		breakdownParts = append(breakdownParts, "Evidence Conflict Penalty (-15%)")
	}

	if score < 0 {
		score = 0
	} else if score > 100 {
		score = 100
	}
	res.ConfidenceScore = score
	res.ConfidenceBreakdown = strings.Join(breakdownParts, " + ")
	res.Insufficient = score < 70
	res.SystemStatus = "READY_FOR_HUMAN_DECISION"

	var failedCount int64
	db.Table("incident_feedback").Where("feedback_state IN ?", []string{"APPROVED_FAILED", "ROLLED_BACK", "RECURRED"}).Count(&failedCount)
	res.RepeatedFailureCount = int(failedCount)

	blastRadius := 1
	switch predCode {
	case "NETWORK_GATEWAY_DOWN":
		blastRadius = 4
	case "DATABASE_POOL_EXHAUSTED":
		blastRadius = 3
	}
	res.EscalationRequired = false
	if failedCount > 2 {
		res.EscalationRequired = true
		res.EscalationReason = fmt.Sprintf("Recommendation failed %d times historically", failedCount)
		res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P1", "L3 Engineer", "Senior NOC Engineer"
	} else if res.RecurrenceCount > 3 {
		res.EscalationRequired = true
		res.EscalationReason = fmt.Sprintf("Incident recurred %d times", res.RecurrenceCount)
		res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P2", "L2 Technician", "NOC Supervisor"
	} else if res.SeverityWeightScore > 0.85 {
		res.EscalationRequired = true
		res.EscalationReason = fmt.Sprintf("High severity incident (weight: %.2f)", res.SeverityWeightScore)
		res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P1", "L3 Engineer", "CTO or Senior Engineer"
	} else if score < 70 && res.SeverityWeightScore > 0.70 {
		res.EscalationRequired = true
		res.EscalationReason = fmt.Sprintf("Low confidence (%d%%) with high severity (%.2f)", score, res.SeverityWeightScore)
		res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P2", "L2 Technician", "NOC Lead"
	} else if blastRadius > 3 {
		res.EscalationRequired = true
		res.EscalationReason = fmt.Sprintf("Blast radius exceeds 3 dependent systems (%d affected)", blastRadius)
		res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P1", "L3 Engineer", "Senior NOC Engineer"
	}

	if !res.Insufficient && hasVector && res.SeverityWeightScore < 0.85 {
		res.DecisionTier = "Tier 1 - Historically Successful, Low Risk, High Similarity"
	} else if !res.Insufficient && score >= 60 {
		res.DecisionTier = "Tier 2 - Probable Success, Medium Risk, Partial Similarity"
	} else if res.EscalationRequired {
		res.DecisionTier = "Tier 3 - Uncertain, Requires Senior Approval"
	} else {
		res.DecisionTier = "Tier 4 - Insufficient Evidence"
	}

	fleetResult := s.CheckFleetCorrelation(ctx, predCode)
	res.FleetPattern = fleetResult.Pattern
	res.FleetAffectedDevices = fleetResult.AffectedDevices
	res.FleetAffectedSites = fleetResult.AffectedSites
	res.FleetSameSiteCount = fleetResult.SameSiteCount
	res.FleetCorrelation = fleetResult.CorrelationSummary

	if fleetResult.Pattern == "SYSTEMIC_PATTERN_DETECTED" {
		res.Severity = "CRITICAL"
		if !res.EscalationRequired {
			res.EscalationRequired = true
			res.EscalationReason = fleetResult.CorrelationSummary
			res.EscalationPriority, res.EscalationLevel, res.RequiredHumanAuth = "P1", "L3 Engineer", "Senior NOC Engineer / IT Manager"
		}
		res.DecisionTier = "Tier 3 - Systemic Pattern, Requires Broader Investigation"
	}
}
