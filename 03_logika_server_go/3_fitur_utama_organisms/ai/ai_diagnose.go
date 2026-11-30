package ai

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// DiagnoseIncident evaluates an incident according to Sovereign AI Core laws.
func (s *AISupervisor) DiagnoseIncident(question, evidence string) (DiagnosisResult, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db := s.db.WithContext(ctx)

	var res DiagnosisResult
	res.Issue = question
	if res.Issue == "" {
		res.Issue = "General anomaly query"
	}

	stitchedQuery := stitchActiveIncidentChatHistory(db, question)

	alerts := []string{}
	if question != "" {
		alerts = append(alerts, question)
	}
	if evidence != "" {
		alerts = append(alerts, evidence)
	}
	predCode, _ := s.CorrelateIncidents(alerts)

	applyPredictionDiagnosisFields(&res, predCode)

	ragResults, err := s.QueryRAG(ctx, stitchedQuery+" "+evidence, 3)
	s.evaluateDiagnosisConfidenceAndEscalation(ctx, db, &res, predCode, question, evidence, ragResults, err)

	return res, formatSovereignDiagnosisReport(&res)
}

func stitchActiveIncidentChatHistory(db *gorm.DB, question string) string {
	var chatHistory []string
	var activeInc struct {
		IncidentID  int
		DeviceID    string
		Description string
	}
	if err := db.Table("fleet_incidents").
		Select("incident_id, pc_name AS device_id, description").
		Where("status NOT IN ('RESOLVED', 'CLOSED', 'DLQ', 'FAILED')").
		Order("created_at DESC").
		Limit(1).
		Scan(&activeInc).Error; err == nil && activeInc.IncidentID > 0 {

		type ChatMsgRow struct {
			Sender  string
			Message string
		}
		var msgs []ChatMsgRow
		if err := db.Table("chat_messages").
			Select("sender, message").
			Where("incident_id = ?", activeInc.IncidentID).
			Order("created_at DESC").
			Limit(50).
			Scan(&msgs).Error; err == nil && len(msgs) > 0 {
			for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
				msgs[i], msgs[j] = msgs[j], msgs[i]
			}

			startIdx := 0
			for idx, m := range msgs {
				if m.Sender == "SYSTEM" && strings.HasPrefix(m.Message, "[CHAT SUMMARY CHECKPOINT]") {
					startIdx = idx
				}
			}

			for i := startIdx; i < len(msgs); i++ {
				m := msgs[i]
				chatHistory = append(chatHistory, fmt.Sprintf("%s: %s", m.Sender, m.Message))
			}
		}
	}

	if len(chatHistory) > 0 {
		return strings.Join(chatHistory, "\n") + "\nLAST MESSAGE: " + question
	}
	return question
}
