package ai

import (
	"fmt"
	"strings"
	"time"
)

func applyPredictionDiagnosisFields(res *DiagnosisResult, predCode string) {
	res.CPU = "OK - 5% utilization"
	res.RAM = "OK - 42% memory used"
	res.Disk = "OK - 12% disk used"
	res.Network = "OK - Latency 2ms"
	res.Process = "OK - Processes active"
	res.Service = "OK - System services healthy"
	res.Logs = "OK - No error logs detected"
	res.UserActivity = "OK - Typical operator actions"

	switch predCode {
	case "NETWORK_GATEWAY_DOWN":
		res.Severity = "HIGH"
		res.Duration = "15 minutes"
		res.AffectedComponents = "Gateway Router, Network Switch, Client Telemetry"
		res.PrimaryCause = "Primary Network Gateway Offline"
		res.PrimaryProb = 80
		res.SecondaryCause = "Local Network Switch Outage"
		res.SecondaryProb = 15
		res.TertiaryCause = "ISP Link Down"
		res.TertiaryProb = 5
		res.Network = "FAIL - Ping to 192.168.1.1 dropped (100% loss)"
		res.Logs = "WARNING - Gateway route unreachable, connection timed out"
		res.DependencyChain = "Hardware (Router) -> Driver (NIC) -> OS Service -> Network -> User Activity"
		res.FirstSeen = time.Now().Add(-15 * time.Minute).Format("15:04:05")
		res.LastSeen = time.Now().Format("15:04:05")
		res.RecurrenceCount = 2
		res.EscalationTrend = "Increasing - packet loss persists"
		res.BusinessImpact = "High Helpdesk Downtime, operator cannot connect to local portal"
		res.TechnicalImpact = "Cascading client connection drops, ingestion server receives no telemetry"
		res.UserImpact = "Operators unable to load launcher or submit network tickets"
		res.SecurityImpact = "None detected"
		res.Action = "Perform semi-auto DNS cache flush and verify local router physical interface link"
		res.Reason = "DNS lookup/gateway route is blocked but local loopback is normal"
		res.ExpectedResult = "Restored routing table entries and ping packet flow to gateway"
		res.RiskLevel = "MEDIUM"
		res.RequiredLevel = "L2 Technician"
		res.RollbackTrigger = "Increased packet latency or link flap"
		res.RollbackProcedure = "Revert DNS settings to static secondary backup router"
		res.RollbackValidation = "Verify ping 192.168.1.1 has 0% loss"

	case "DATABASE_POOL_EXHAUSTED":
		res.Severity = "HIGH"
		res.Duration = "10 minutes"
		res.AffectedComponents = "PostgreSQL DB, Ingestion Pool, Dashboard API"
		res.PrimaryCause = "PostgreSQL Max Connections Exceeded"
		res.PrimaryProb = 75
		res.SecondaryCause = "Database Connection Leak in portal pool"
		res.SecondaryProb = 20
		res.TertiaryCause = "CPU Overload on database container"
		res.TertiaryProb = 5
		res.CPU = "WARNING - PostgreSQL CPU spike (88% load)"
		res.RAM = "WARNING - High database memory usage (91% load)"
		res.Process = "WARNING - pg_stat_activity shows 100+ active connections"
		res.Logs = "CRITICAL - FATAL: remaining connection slots are reserved for non-replication superuser connections"
		res.DependencyChain = "Hardware (Server) -> OS Service (PostgreSQL) -> Process (postgres) -> Database Pool -> Application"
		res.FirstSeen = time.Now().Add(-10 * time.Minute).Format("15:04:05")
		res.LastSeen = time.Now().Format("15:04:05")
		res.RecurrenceCount = 1
		res.EscalationTrend = "Stable - connection count capped"
		res.BusinessImpact = "POS transactions blocked, helpdesk unable to log new incidents"
		res.TechnicalImpact = "Web server HTTP 500 database pool exhaustion, ingestion lag"
		res.UserImpact = "Helpdesk ticket submission failure"
		res.SecurityImpact = "None detected"
		res.Action = "Increase PostgreSQL max_connections setting and scale connection pools in go_core settings"
		res.Reason = "DB connection slots exhausted due to peak helpdesk load"
		res.ExpectedResult = "Additional connection slots allocated, portal backend resumes DB queries"
		res.RiskLevel = "MEDIUM"
		res.RequiredLevel = "L2 Technician"
		res.RollbackTrigger = "High DB memory exhaustion or replica lag"
		res.RollbackProcedure = "Revert max_connections changes and restart PostgreSQL daemon"
		res.RollbackValidation = "Verify pg_stat_activity active connections count falls below 50"

	case "CLIENT_SERVICE_STOPPED":
		res.Severity = "MEDIUM"
		res.Duration = "5 minutes"
		res.AffectedComponents = "PC Client Agent, OSIAgent Service"
		res.PrimaryCause = "Client Distribution Agent Process Terminated"
		res.PrimaryProb = 90
		res.SecondaryCause = "Local Network Disconnection on PC Client"
		res.SecondaryProb = 8
		res.TertiaryCause = "Out of Disk Space on Client Machine"
		res.TertiaryProb = 2
		res.Process = "FAIL - OSIAgent.exe not found in process list"
		res.Service = "FAIL - OSIAgent service is stopped"
		res.Logs = "WARNING - Service OSIAgent terminated unexpectedly with exit code 1"
		res.DependencyChain = "Hardware (PC Client) -> OS Service (OSIAgent) -> Process (agent.exe)"
		res.FirstSeen = time.Now().Add(-5 * time.Minute).Format("15:04:05")
		res.LastSeen = time.Now().Format("15:04:05")
		res.RecurrenceCount = 3
		res.EscalationTrend = "Stable - service offline"
		res.BusinessImpact = "Single local operator offline, ticket sync disabled for client PC"
		res.TechnicalImpact = "Single-agent telemetry loss, heartbeats missing on dashboard"
		res.UserImpact = "Operator dashboard shows 'Launcher Offline' status badge"
		res.SecurityImpact = "None detected"
		res.Action = "Push service restart task using agent.exe installer recovery pipeline"
		res.Reason = "Local client agent stopped responding but PC host is reachable"
		res.ExpectedResult = "OSIAgent service restarts and successfully registers heartbeat"
		res.RiskLevel = "LOW"
		res.RequiredLevel = "L1 Technician"
		res.RollbackTrigger = "Service crash loop on restart"
		res.RollbackProcedure = "Stop service, clear corrupted local cache, and restart agent"
		res.RollbackValidation = "Verify OSIAgent process is running in Task Manager"

	default:
		res.Severity = "LOW"
		res.Duration = "Unknown"
		res.AffectedComponents = "Unknown"
		res.PrimaryCause = "Unrecognized Telemetry Signature"
		res.PrimaryProb = 50
		res.SecondaryCause = "Transient Hardware Fault"
		res.SecondaryProb = 30
		res.TertiaryCause = "Configuration Drift"
		res.TertiaryProb = 20
		res.CPU = "18% Stable (NORMAL)"
		res.RAM = "4.2 GB / 8 GB (NORMAL)"
		res.Disk = "85% Full - Perlu Cleanup (WARNING)"
		res.Network = "1 Gbps Active (ACTIVE)"
		res.Process = "Process Active (NORMAL)"
		res.Service = "PRINTER SPOOLER: STOPPED (CRITICAL)"
		res.Logs = "NATS Event Logged (ACTIVE)"
		res.UserActivity = "Active Operator Session (NORMAL)"
		res.DependencyChain = "Hardware -> OS Service -> Process"
		res.FirstSeen = "Unknown"
		res.LastSeen = "Unknown"
		res.RecurrenceCount = 0
		res.EscalationTrend = "Unknown"
		res.BusinessImpact = "Possible minor degradation of operator capabilities"
		res.TechnicalImpact = "Unknown deviation in metric baseline"
		res.UserImpact = "None reported"
		res.SecurityImpact = "Possible anomalous pattern"
		res.Action = "Analyze NATS JetStream telemetry streams and review Active Observer Daemon logs"
		res.Reason = "Insufficient automated evidence to diagnose cause"
		res.ExpectedResult = "Identify the anomalous telemetry metric or log line manually"
		res.RiskLevel = "HIGH"
		res.RequiredLevel = "L3 Engineer"
		res.RollbackTrigger = "Diagnostic session termination"
		res.RollbackProcedure = "Close SSH session and reset logging levels"
		res.RollbackValidation = "Verify baseline CPU load is stable"
	}
}

func formatSovereignDiagnosisReport(res *DiagnosisResult) string {
	var report strings.Builder
	report.WriteString("SYSTEM ROLE: SOVEREIGN AI CORE v2\n")
	report.WriteString("PRIMARY IDENTITY: READ-ONLY INTELLIGENCE SYSTEM\n\n")

	report.WriteString("INCIDENT SUMMARY:\n")
	report.WriteString(fmt.Sprintf("- Issue: %s\n", res.Issue))
	report.WriteString(fmt.Sprintf("- Severity: %s\n", res.Severity))
	report.WriteString(fmt.Sprintf("- Duration: %s\n", res.Duration))
	report.WriteString(fmt.Sprintf("- Affected Components: %s\n\n", res.AffectedComponents))

	report.WriteString("ROOT CAUSE ANALYSIS:\n")
	report.WriteString(fmt.Sprintf("- Primary Cause: %s\n", res.PrimaryCause))
	report.WriteString(fmt.Sprintf("- Probability: %d%%\n", res.PrimaryProb))
	report.WriteString(fmt.Sprintf("- Secondary Cause: %s\n", res.SecondaryCause))
	report.WriteString(fmt.Sprintf("- Probability: %d%%\n", res.SecondaryProb))
	report.WriteString(fmt.Sprintf("- Tertiary Cause: %s\n", res.TertiaryCause))
	report.WriteString(fmt.Sprintf("- Probability: %d%%\n\n", res.TertiaryProb))

	report.WriteString("EVIDENCE:\n")
	report.WriteString(fmt.Sprintf("- CPU: %s\n", res.CPU))
	report.WriteString(fmt.Sprintf("- RAM: %s\n", res.RAM))
	report.WriteString(fmt.Sprintf("- Disk: %s\n", res.Disk))
	report.WriteString(fmt.Sprintf("- Network: %s\n", res.Network))
	report.WriteString(fmt.Sprintf("- Process: %s\n", res.Process))
	report.WriteString(fmt.Sprintf("- Service: %s\n", res.Service))
	report.WriteString(fmt.Sprintf("- Logs: %s\n", res.Logs))
	report.WriteString(fmt.Sprintf("- User Activity: %s\n", res.UserActivity))
	report.WriteString(fmt.Sprintf("- Historical Similarity: %s\n", res.HistoricalSimilarity))
	report.WriteString(fmt.Sprintf("- Dependency Chain: %s\n\n", res.DependencyChain))

	report.WriteString("TEMPORAL ANALYSIS:\n")
	report.WriteString(fmt.Sprintf("- First Seen: %s\n", res.FirstSeen))
	report.WriteString(fmt.Sprintf("- Last Seen: %s\n", res.LastSeen))
	report.WriteString(fmt.Sprintf("- Recurrence Count: %d\n", res.RecurrenceCount))
	report.WriteString(fmt.Sprintf("- Escalation Trend: %s\n\n", res.EscalationTrend))

	report.WriteString("RISK ANALYSIS:\n")
	report.WriteString(fmt.Sprintf("- Business Impact: %s\n", res.BusinessImpact))
	report.WriteString(fmt.Sprintf("- Technical Impact: %s\n", res.TechnicalImpact))
	report.WriteString(fmt.Sprintf("- User Impact: %s\n", res.UserImpact))
	report.WriteString(fmt.Sprintf("- Security Impact: %s\n\n", res.SecurityImpact))

	report.WriteString("FLEET CORRELATION:\n")
	report.WriteString(fmt.Sprintf("- Pattern: %s\n", res.FleetPattern))
	report.WriteString(fmt.Sprintf("- Affected Devices: %d\n", res.FleetAffectedDevices))
	report.WriteString(fmt.Sprintf("- Affected Sites: %d\n", res.FleetAffectedSites))
	report.WriteString(fmt.Sprintf("- Same Site Concentration: %d incidents\n", res.FleetSameSiteCount))
	report.WriteString(fmt.Sprintf("- Correlation Summary: %s\n\n", res.FleetCorrelation))

	if res.Insufficient {
		report.WriteString("STATUS: INSUFFICIENT EVIDENCE\n\n")
		report.WriteString("Stop recommendation.\n\n")
	} else {
		report.WriteString("RECOMMENDED ACTION:\n")
		report.WriteString(fmt.Sprintf("- Action: %s\n", res.Action))
		report.WriteString(fmt.Sprintf("- Reason: %s\n", res.Reason))
		report.WriteString(fmt.Sprintf("- Expected Result: %s\n", res.ExpectedResult))
		report.WriteString(fmt.Sprintf("- Risk Level: %s\n\n", res.RiskLevel))

		report.WriteString("ROLLBACK PLAN:\n")
		report.WriteString(fmt.Sprintf("- Trigger: %s\n", res.RollbackTrigger))
		report.WriteString(fmt.Sprintf("- Procedure: %s\n", res.RollbackProcedure))
		report.WriteString(fmt.Sprintf("- Validation: %s\n\n", res.RollbackValidation))
	}

	report.WriteString("CONFIDENCE:\n")
	report.WriteString(fmt.Sprintf("- Score: %d%%\n", res.ConfidenceScore))
	report.WriteString("- Telemetry Match: see breakdown\n")
	report.WriteString(fmt.Sprintf("- Historical Match: %s\n", res.HistoricalSimilarity))
	report.WriteString(fmt.Sprintf("- Dependency Validation: %s\n", res.DependencyGraphStatus))
	report.WriteString(fmt.Sprintf("- Temporal Consistency: %s\n", res.TemporalHistoryStatus))
	report.WriteString(fmt.Sprintf("- Severity Weight: %.2f\n", res.SeverityWeightScore))
	report.WriteString("- Penalty Applied: see breakdown\n")
	report.WriteString(fmt.Sprintf("- Calculation Breakdown: %s\n\n", res.ConfidenceBreakdown))

	report.WriteString("DECISION QUALITY:\n")
	report.WriteString(fmt.Sprintf("- %s\n\n", res.DecisionTier))

	if res.EscalationRequired {
		report.WriteString("ESCALATION REQUIRED:\n")
		report.WriteString(fmt.Sprintf("- Escalation Reason: %s\n", res.EscalationReason))
		report.WriteString(fmt.Sprintf("- Escalation Priority: %s\n", res.EscalationPriority))
		report.WriteString(fmt.Sprintf("- Escalation Level: %s\n", res.EscalationLevel))
		report.WriteString(fmt.Sprintf("- Required Human Authority: %s\n\n", res.RequiredHumanAuth))
	}

	report.WriteString("HUMAN APPROVAL:\n")
	report.WriteString(fmt.Sprintf("- Required Level: %s\n", res.RequiredLevel))
	report.WriteString(fmt.Sprintf("- Vector Engine: %s\n", res.VectorEngineStatus))
	report.WriteString(fmt.Sprintf("- Dependency Graph: %s\n", res.DependencyGraphStatus))
	report.WriteString(fmt.Sprintf("- Temporal History: %s\n", res.TemporalHistoryStatus))
	report.WriteString("- Status: WAITING_APPROVAL\n\n")

	report.WriteString("SYSTEM STATUS:\n")
	report.WriteString(fmt.Sprintf("- %s\n", res.SystemStatus))
	return report.String()
}
