package ai

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// IncidentFeedback tracks learning outcomes per recommendation (v3: LEARNING FEEDBACK LOOP LAW)
type IncidentFeedback struct {
	ID            uint      `gorm:"primaryKey;autoIncrement"`
	IncidentID    uint      `gorm:"column:incident_id"`
	Score         int       `gorm:"column:score"`
	AIRCA         string    `gorm:"column:ai_rca"`
	HumanRCA      string    `gorm:"column:human_rca"`
	Reviewer      string    `gorm:"column:reviewer"`
	FeedbackState string    `gorm:"column:feedback_state"` // APPROVED_SUCCESS, APPROVED_FAILED, APPROVED_PARTIAL, REJECTED, ROLLED_BACK, RECURRED
	CreatedAt     time.Time `gorm:"column:created_at"`
}

func (IncidentFeedback) TableName() string {
	return "incident_feedback"
}

// SeverityWeight maps incident type to severity multiplier (v3: SEVERITY WEIGHTING LAW)
func SeverityWeight(predCode string) float64 {
	switch predCode {
	case "SECURITY_BREACH":
		return 1.0
	case "DATA_LOSS":
		return 0.95
	case "DISK_FAILURE":
		return 0.90
	case "NETWORK_GATEWAY_DOWN":
		return 0.85
	case "DATABASE_POOL_EXHAUSTED":
		return 0.80
	case "CLIENT_SERVICE_STOPPED":
		return 0.70
	case "CPU_SPIKE":
		return 0.60
	case "RAM_SPIKE":
		return 0.55
	case "USER_APP_CRASH":
		return 0.50
	default:
		return 0.50
	}
}

// DiagnosisResult holds the structured diagnosis details matching geminiku.md v2 + v3 rules
type DiagnosisResult struct {
	Issue                string
	Severity             string
	Duration             string
	AffectedComponents   string
	PrimaryCause         string
	PrimaryProb          int
	SecondaryCause       string
	SecondaryProb        int
	TertiaryCause        string
	TertiaryProb         int
	CPU                  string
	RAM                  string
	Disk                 string
	Network              string
	Process              string
	Service              string
	Logs                 string
	UserActivity         string
	HistoricalSimilarity string
	DependencyChain      string
	FirstSeen            string
	LastSeen             string
	RecurrenceCount      int
	EscalationTrend      string
	BusinessImpact       string
	TechnicalImpact      string
	UserImpact           string
	SecurityImpact       string
	Action               string
	Reason               string
	ExpectedResult       string
	RiskLevel            string
	RollbackTrigger      string
	RollbackProcedure    string
	RollbackValidation   string
	ConfidenceScore      int
	ConfidenceBreakdown  string
	RequiredLevel        string
	SystemStatus         string
	Insufficient         bool
	// v3 additions
	VectorEngineStatus    string // VECTOR_ENGINE_AVAILABLE | VECTOR_ENGINE_UNAVAILABLE
	DependencyGraphStatus string // DEPENDENCY_GRAPH_COMPLETE | DEPENDENCY_GRAPH_INCOMPLETE
	TemporalHistoryStatus string // TEMPORAL_HISTORY_COMPLETE | TEMPORAL_HISTORY_INCOMPLETE
	SeverityWeightScore   float64
	DecisionTier          string // Tier 1-4
	EscalationRequired    bool
	EscalationReason      string
	EscalationPriority    string
	EscalationLevel       string
	RequiredHumanAuth     string
	RepeatedFailureCount  int
	// v3.1: FLEET CORRELATION LAW
	FleetPattern         string // SYSTEMIC_PATTERN_DETECTED | NO_PATTERN
	FleetAffectedDevices int
	FleetAffectedSites   int
	FleetSameSiteCount   int
	FleetCorrelation     string // human-readable correlation summary
}

// FleetCorrelationResult carries cross-device pattern analysis (FLEET CORRELATION LAW)
type FleetCorrelationResult struct {
	Pattern            string
	AffectedDevices    int
	AffectedSites      int
	SameSiteCount      int
	CorrelationSummary string
}

// CheckFleetCorrelation queries fleet_incidents and fleet_devices to detect
// systemic cross-device patterns on same site, hardware model, software version (v3.1)
func (s *AISupervisor) CheckFleetCorrelation(ctx context.Context, predCode string) FleetCorrelationResult {
	result := FleetCorrelationResult{
		Pattern: "NO_PATTERN",
	}

	// Count total distinct devices with open incidents matching same pred type
	type IncidentRow struct {
		PCName      string
		SiteID      string
		Description string
	}
	var rows []IncidentRow

	// Map predCode to keywords for description matching
	keyword := predCode
	switch predCode {
	case "CLIENT_SERVICE_STOPPED":
		keyword = "agent"
	case "DATABASE_POOL_EXHAUSTED":
		keyword = "database"
	case "NETWORK_GATEWAY_DOWN":
		keyword = "gateway"
	}

	// Query fleet_incidents within the last 24 hours matching the keyword
	s.db.WithContext(ctx).Raw(`
		SELECT fi.pc_name, fi.site_id, fi.description
		FROM fleet_incidents fi
		WHERE fi.status = 'OPEN'
		  AND fi.created_at > NOW() - INTERVAL '24 hours'
		  AND (LOWER(fi.description) LIKE ? OR fi.severity = 'HIGH')
		ORDER BY fi.created_at DESC
		LIMIT 50
	`, "%"+strings.ToLower(keyword)+"%").Scan(&rows)

	if len(rows) == 0 {
		result.CorrelationSummary = "No correlated fleet incidents found in last 24h"
		return result
	}

	// Count distinct devices and sites
	deviceSet := map[string]bool{}
	siteSet := map[string]bool{}
	siteCount := map[string]int{}
	for _, r := range rows {
		if r.PCName != "" {
			deviceSet[r.PCName] = true
		}
		if r.SiteID != "" {
			siteSet[r.SiteID] = true
			siteCount[r.SiteID]++
		}
	}

	// Find max incidents in a single site
	maxSiteCount := 0
	maxSiteID := ""
	for sid, cnt := range siteCount {
		if cnt > maxSiteCount {
			maxSiteCount = cnt
			maxSiteID = sid
		}
	}

	result.AffectedDevices = len(deviceSet)
	result.AffectedSites = len(siteSet)
	result.SameSiteCount = maxSiteCount

	// SYSTEMIC_PATTERN_DETECTED if ≥2 devices affected
	if result.AffectedDevices >= 2 {
		result.Pattern = "SYSTEMIC_PATTERN_DETECTED"
		result.CorrelationSummary = fmt.Sprintf(
			"SYSTEMIC_PATTERN_DETECTED: %d devices across %d sites show similar %s incidents. "+
				"Highest concentration: site %s (%d incidents). Recommend broader investigation.",
			result.AffectedDevices, result.AffectedSites, predCode, maxSiteID, maxSiteCount,
		)
	} else if result.AffectedDevices == 1 {
		result.CorrelationSummary = fmt.Sprintf(
			"Single device affected (%s). No systemic fleet pattern detected.",
			rows[0].PCName,
		)
	}

	return result
}
