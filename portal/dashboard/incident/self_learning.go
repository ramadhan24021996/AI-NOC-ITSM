package incident

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"
)

// SelfLearningResult represents the outcome of Phase 3 Rule #6 verified post-mortem auto-ingestion.
type SelfLearningResult struct {
	Ingested          bool    `json:"ingested"`
	VectorID          string  `json:"vector_id,omitempty"`
	IncidentID        uint    `json:"incident_id"`
	DeviceName        string  `json:"device_name,omitempty"`
	Flag              string  `json:"flag,omitempty"`
	RootCause         string  `json:"root_cause,omitempty"`
	Resolution        string  `json:"resolution,omitempty"`
	Confidence        float64 `json:"confidence"`
	Rule6Verified     bool    `json:"rule6_verified"`
	Reason            string  `json:"reason"`
	TelemetryEvidence string  `json:"telemetry_evidence,omitempty"`
	VerifiedBy        string  `json:"verified_by,omitempty"`
}

// AutoIngestVerifiedPostMortem enforces Rule #6 (Dual-Evidence Binding) via GuardTransition
// before upserting a verified incident post-mortem into knowledge_vectors (RAG 2.0) and
// publishing a NATS self-learning event + notifying JARVIS EpisodicMemory.
func AutoIngestVerifiedPostMortem(
	db *gorm.DB,
	natsConn *nats.Conn,
	incidentID uint,
	verifiedBy string,
	telemetryEvidence string,
) SelfLearningResult {
	res := SelfLearningResult{
		IncidentID:        incidentID,
		VerifiedBy:        strings.TrimSpace(verifiedBy),
		TelemetryEvidence: strings.TrimSpace(telemetryEvidence),
	}
	if res.VerifiedBy == "" {
		res.VerifiedBy = "NOC_System"
	}
	if db == nil || incidentID == 0 {
		res.Reason = "DB unavailable or invalid incident_id"
		return res
	}

	// [Axiom Rule #6] Strict Gate: ONLY ingest when BOTH execution_evidence and
	// post_remediation_evidence exist with T_post >= T_exec and matching target_asset.
	allowed, reason := GuardTransition(db, incidentID, StatePendingVerification, StateResolved)
	if !allowed {
		res.Rule6Verified = false
		res.Reason = fmt.Sprintf("RULE_6_BLOCKED: %s", reason)
		return res
	}
	res.Rule6Verified = true

	// Gather verified context from incidents -> fleet_incidents -> incident_post_mortems
	var incRow struct {
		DeviceName string  `gorm:"column:device_name"`
		Flag       string  `gorm:"column:flag"`
		Layer      int     `gorm:"column:layer"`
		Evidence   string  `gorm:"column:evidence"`
		Analysis   string  `gorm:"column:analysis"`
		Confidence float64 `gorm:"column:confidence"`
	}
	db.Raw(`
		SELECT COALESCE(device_name, '') AS device_name,
		       COALESCE(flag, '') AS flag,
		       COALESCE(layer, 7) AS layer,
		       COALESCE(evidence, '') AS evidence,
		       COALESCE(NULLIF(raw_data->>'analysis', ''), NULLIF(raw_data->>'root_cause', ''), '') AS analysis,
		       COALESCE(confidence, 0.85) AS confidence
		FROM incidents
		WHERE incident_id = ?
		LIMIT 1
	`, incidentID).Scan(&incRow)

	if incRow.DeviceName == "" && incRow.Evidence == "" {
		var fleetRow struct {
			PCName      string `gorm:"column:pc_name"`
			Description string `gorm:"column:description"`
			Severity    string `gorm:"column:severity"`
		}
		db.Raw(`
			SELECT COALESCE(pc_name, '') AS pc_name,
			       COALESCE(description, '') AS description,
			       COALESCE(severity, 'MEDIUM') AS severity
			FROM fleet_incidents
			WHERE incident_id = ?
			LIMIT 1
		`, incidentID).Scan(&fleetRow)
		if fleetRow.PCName != "" {
			incRow.DeviceName = fleetRow.PCName
		}
		if fleetRow.Description != "" {
			incRow.Evidence = fleetRow.Description
		}
		if incRow.Flag == "" {
			incRow.Flag = "FLEET_WATCHDOG"
		}
		if incRow.Layer == 0 {
			incRow.Layer = 7
		}
		if incRow.Confidence == 0 {
			incRow.Confidence = 0.88
		}
	}

	var pmRow struct {
		RootCause  string `gorm:"column:root_cause"`
		Resolution string `gorm:"column:resolution"`
	}
	db.Raw(`
		SELECT COALESCE(root_cause, '') AS root_cause,
		       COALESCE(resolution, '') AS resolution
		FROM incident_post_mortems
		WHERE incident_id = ?
		LIMIT 1
	`, incidentID).Scan(&pmRow)

	deviceName := strings.TrimSpace(incRow.DeviceName)
	if deviceName == "" {
		deviceName = "ENTERPRISE-NODE"
	}
	flag := strings.TrimSpace(incRow.Flag)
	if flag == "" {
		flag = "GENERAL_INCIDENT"
	}
	layer := incRow.Layer
	if layer < 1 || layer > 7 {
		layer = 7
	}
	conf := incRow.Confidence
	if conf > 1.0 {
		conf = conf / 100.0
	}
	if conf <= 0 || conf > 1.0 {
		conf = 0.90
	}

	symptoms := strings.TrimSpace(incRow.Evidence)
	if symptoms == "" {
		symptoms = fmt.Sprintf("Insiden %s terdeteksi pada %s", flag, deviceName)
	}
	rootCause := strings.TrimSpace(pmRow.RootCause)
	if rootCause == "" {
		rootCause = strings.TrimSpace(incRow.Analysis)
	}
	if rootCause == "" {
		rootCause = fmt.Sprintf("Anomali %s terverifikasi pada %s", flag, deviceName)
	}
	resolution := strings.TrimSpace(pmRow.Resolution)
	if resolution == "" {
		if res.TelemetryEvidence != "" {
			resolution = fmt.Sprintf("Remediasi terverifikasi (Rule #6) oleh %s. Bukti pasca-remediasi: %s", res.VerifiedBy, res.TelemetryEvidence)
		} else {
			resolution = fmt.Sprintf("Remediasi terverifikasi (Rule #6 dual-evidence) pada %s oleh %s.", deviceName, res.VerifiedBy)
		}
	} else if res.TelemetryEvidence != "" && !strings.Contains(resolution, res.TelemetryEvidence) {
		resolution = fmt.Sprintf("%s | Post-Evidence: %s", resolution, res.TelemetryEvidence)
	}

	vectorID := fmt.Sprintf("PM-VERIFIED-%d", incidentID)
	title := fmt.Sprintf("Verified Post-Mortem #%d: %s (%s)", incidentID, flag, deviceName)
	pgTags := fmt.Sprintf("{%s,%s,VERIFIED_RULE6,SELF_LEARNING}", sanitizePgArrayTag(flag), sanitizePgArrayTag(deviceName))

	if err := db.Exec(`
		INSERT INTO knowledge_vectors
			(incident_id, title, symptoms, root_cause, resolution, confidence, tags, status,
			 last_validated, usage_count, success_count, failure_count, freshness_score,
			 source_doc, source_version, layer, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?::text[], 'GOLDEN', NOW(), 0, 1, 0, 1.0,
		        'self_learning_rule6_postmortem', 'v3.0-rule6', ?, NOW())
		ON CONFLICT (incident_id) DO UPDATE SET
			title           = EXCLUDED.title,
			symptoms        = EXCLUDED.symptoms,
			root_cause      = EXCLUDED.root_cause,
			resolution      = EXCLUDED.resolution,
			confidence      = GREATEST(COALESCE(knowledge_vectors.confidence, 0), EXCLUDED.confidence),
			tags            = EXCLUDED.tags,
			status          = 'GOLDEN',
			last_validated  = NOW(),
			success_count   = COALESCE(knowledge_vectors.success_count, 0) + 1,
			freshness_score = 1.0,
			source_doc      = EXCLUDED.source_doc,
			source_version  = EXCLUDED.source_version,
			layer           = EXCLUDED.layer
	`, vectorID, title, symptoms, rootCause, resolution, conf, pgTags, layer).Error; err != nil {
		res.Reason = fmt.Sprintf("knowledge_vectors upsert error: %v", err)
		return res
	}

	res.Ingested = true
	res.VectorID = vectorID
	res.DeviceName = deviceName
	res.Flag = flag
	res.RootCause = rootCause
	res.Resolution = resolution
	res.Confidence = conf
	res.Reason = "INGESTED_TO_KNOWLEDGE_VECTORS"

	// Record immutable audit trail
	auditBytes, _ := json.Marshal(res)
	_ = db.Exec(`
		INSERT INTO immutable_audit_log (action_type, actor, target, payload, hash_signature)
		VALUES ('SELF_LEARNING_INGESTION', ?, ?, ?::jsonb, 'RULE6_SELF_LEARN_HMAC')
	`, res.VerifiedBy, vectorID, string(auditBytes)).Error

	// Publish NATS event so downstream RAG embedder & observers can react
	if natsConn != nil {
		_ = natsConn.Publish("ai.knowledge.self_learned", auditBytes)
	}

	// Notify JARVIS EpisodicMemory asynchronously
	go notifyJarvisEpisodicMemory(res)

	log.Printf("[SELF-LEARNING] ✅ Rule #6 verified Post-Mortem #%d (%s) ingested into knowledge_vectors as %s", incidentID, deviceName, vectorID)
	return res
}

func sanitizePgArrayTag(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, strings.TrimSpace(raw))
	if clean == "" {
		return "GENERAL"
	}
	if len(clean) > 48 {
		clean = clean[:48]
	}
	return strings.ToUpper(clean)
}

func notifyJarvisEpisodicMemory(res SelfLearningResult) {
	baseURL := strings.TrimSpace(os.Getenv("JARVIS_VOICE_API_URL"))
	if baseURL == "" {
		baseURL = "http://osi-jarvis-voice-server:8089"
	}
	baseURL = strings.TrimRight(baseURL, "/")

	payload, err := json.Marshal(map[string]interface{}{
		"incident_id":    res.IncidentID,
		"device_id":      res.DeviceName,
		"flag":           res.Flag,
		"root_cause":     res.RootCause,
		"resolution":     res.Resolution,
		"confidence":     res.Confidence,
		"rule6_verified": res.Rule6Verified,
		"vector_id":      res.VectorID,
	})
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/jarvis/memory/self_learn", bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	for _, envKey := range []string{"JWT_SECRET_KEY", "JWT_SECRET", "OSI_SECURITY_KEY"} {
		if tok := strings.TrimSpace(os.Getenv(envKey)); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
			break
		}
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[SELF-LEARNING] JARVIS EpisodicMemory sync skipped (non-fatal): %v", err)
		return
	}
	defer resp.Body.Close()
}

// TriggerSelfLearningIngestion handles POST /api/knowledge/self_learn/:incident_id
// allowing explicit Rule #6 verified ingestion into knowledge_vectors + JARVIS EpisodicMemory.
func (h *Handler) TriggerSelfLearningIngestion(c *gin.Context) {
	rawID := strings.TrimSpace(c.Param("incident_id"))
	rawID = strings.TrimPrefix(strings.ToUpper(rawID), "INC-")
	idNum, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || idNum == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Invalid incident_id"})
		return
	}

	var body struct {
		TelemetryEvidence string `json:"telemetry_evidence"`
	}
	_ = c.ShouldBindJSON(&body)

	actor := c.GetString("username")
	if actor == "" {
		actor = "NOC_Operator"
	}

	result := AutoIngestVerifiedPostMortem(h.db, h.natsConn, uint(idNum), actor, body.TelemetryEvidence)
	if !result.Rule6Verified {
		c.JSON(http.StatusConflict, gin.H{
			"status":  "blocked",
			"message": "Ingestion ditolak: insiden belum memenuhi Rule #6 Dual-Evidence Binding.",
			"result":  result,
		})
		return
	}
	if !result.Ingested {
		c.JSON(http.StatusInternalServerError, gin.H{
			"status":  "error",
			"message": result.Reason,
			"result":  result,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  "success",
		"message": fmt.Sprintf("Post-Mortem terverifikasi #%d berhasil di-ingest ke RAG knowledge_vectors & JARVIS EpisodicMemory.", idNum),
		"result":  result,
	})
}
