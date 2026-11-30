package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"gorm.io/gorm"

	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/core"
)

func buildLiveComponentStatus(dbConn *gorm.DB) map[string]interface{} {
	// PostgreSQL
	postgresStatus := "OK"
	postgresMsg := "Koneksi database aktif"
	if err := database.CheckDatabaseHealth(); err != nil {
		postgresStatus = "DOWN"
		postgresMsg = err.Error()
	}

	// Redis
	redisHost := os.Getenv("REDIS_HOST")
	if redisHost == "" {
		redisHost = "redis"
	}
	redisPort := os.Getenv("REDIS_PORT")
	if redisPort == "" {
		redisPort = "6379"
	}
	redisStatus := checkTCP(redisHost + ":" + redisPort)
	redisMsg := "Redis cache aktif"
	if redisStatus == "DOWN" {
		redisMsg = "Tidak dapat terhubung ke Redis " + redisHost + ":" + redisPort
	}

	// Ingestion Server
	ingestionStatus := checkTCP("ingestion-server:18800")
	ingestionMsg := "Ingestion server menerima telemetri"
	if ingestionStatus == "DOWN" {
		if checkTCP("host.docker.internal:18800") == "OK" {
			ingestionStatus = "OK"
			ingestionMsg = "Ingestion server aktif via host bridge"
		} else {
			ingestionMsg = "Ingestion server tidak responsif"
		}
	}

	// NATS Event Broker
	natsHost := os.Getenv("NATS_HOST")
	if natsHost == "" {
		natsHost = "nats"
	}
	natsPort := os.Getenv("NATS_PORT")
	if natsPort == "" {
		natsPort = "4222"
	}
	natsStatus := checkTCP(natsHost + ":" + natsPort)
	natsMsg := "NATS Event Broker aktif"
	if natsStatus == "DOWN" {
		natsMsg = "Tidak dapat terhubung ke NATS " + natsHost + ":" + natsPort
	}

	// Portainer
	portainerStatus := checkTCP("portainer:9000")
	if portainerStatus == "DOWN" {
		portainerStatus = checkTCP("localhost:9000")
	}
	portainerMsg := "Portainer CE Container Manager aktif"
	if portainerStatus == "DOWN" {
		portainerMsg = "Portainer tidak responsif pada port 9000"
	}

	// Secure Relay
	relayStatus := checkTCP("secure-relay:9998")
	if relayStatus == "DOWN" {
		relayStatus = checkTCP("localhost:9998")
	}
	relayMsg := "Secure Relay untuk HMAC Command aktif"
	if relayStatus == "DOWN" {
		relayMsg = "Secure Relay tidak responsif pada port 9998"
	}

	// Agents (Autonomous AI Sub-Agents + Windows Client Fleet Agents)
	var fleetCount int64
	var onlineFleetCount int64
	var aiSubAgentOnlineCount int64
	agentStatus := "OK"
	if dbConn != nil {
		dbConn.Table("fleet_devices").Count(&fleetCount)
		dbConn.Table("fleet_devices").Where("last_seen >= NOW() - INTERVAL '90 seconds'").Count(&onlineFleetCount)
		dbConn.Table("agent_heartbeats").Where("status = 'ONLINE' AND last_seen >= NOW() - INTERVAL '90 seconds'").Count(&aiSubAgentOnlineCount)
	}
	agentMsg := fmt.Sprintf("AI Sub-Agents: %d ONLINE | Fleet Endpoint: %d terdaftar (%d aktif)", aiSubAgentOnlineCount, fleetCount, onlineFleetCount)
	if aiSubAgentOnlineCount == 0 && onlineFleetCount == 0 {
		agentStatus = "WARNING"
		agentMsg = "Semua AI Sub-Agent dan Fleet Agent terdaftar OFFLINE"
	}

	// Telegram Bot
	telegramStatus := "OK"
	telegramMsg := "Telegram Bot Integration aktif"
	botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
	botConfigured := os.Getenv("TELEGRAM_BOT_TOKEN_CONFIGURED")
	if (botToken == "" || strings.HasPrefix(botToken, "YOUR_")) && botConfigured != "true" {
		telegramStatus = "WARNING"
		telegramMsg = "TELEGRAM_BOT_TOKEN belum dikonfigurasi"
	}

	// RAG Engine
	ragStatus := "OK"
	ragMsg := "RAG knowledge base tersedia"
	if postgresStatus == "OK" {
		var kvCount int64
		if dbConn != nil {
			dbConn.Table("knowledge_vectors").Count(&kvCount)
		}
		if kvCount == 0 {
			ragStatus = "WARNING"
			ragMsg = "knowledge_vectors kosong, tambahkan data RAG"
		} else {
			ragMsg = fmt.Sprintf("RAG aktif, %d vektor tersedia", kvCount)
		}
	} else {
		ragStatus = "DOWN"
		ragMsg = "RAG Engine tidak tersedia (PostgreSQL down)"
	}

	// AI API (Python AI Core + JARVIS Duplex Voice Server)
	aiStatus := "OK"
	aiMsg := "AI Supervisor (8088) & JARVIS Voice Server (8089) aktif"
	if postgresStatus != "OK" {
		aiStatus = "DOWN"
		aiMsg = "AI API tidak tersedia (PostgreSQL down)"
	} else {
		aiCoreTCP := checkTCP("osi-python-ai-core:8088")
		jarvisTCP := checkTCP("osi-jarvis-voice-server:8089")
		if aiCoreTCP == "DOWN" && jarvisTCP == "DOWN" {
			aiStatus = "WARNING"
			aiMsg = "Endpoint REST AI Core (8088) & JARVIS Voice (8089) tidak merespons"
		} else if jarvisTCP == "DOWN" {
			aiStatus = "WARNING"
			aiMsg = "AI Supervisor aktif, namun JARVIS Voice Server (8089) tidak merespons"
		}
	}

	// Hardware
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	hwStatus := "OK"
	hwMsg := fmt.Sprintf("Alloc: %d MB, Goroutines: %d, GOMAXPROCS: %d",
		memStats.Alloc/1024/1024, runtime.NumGoroutine(), runtime.GOMAXPROCS(0))
	if memStats.Alloc > 500*1024*1024 {
		hwStatus = "WARNING"
		hwMsg = fmt.Sprintf("Memori tinggi: %d MB", memStats.Alloc/1024/1024)
	}

	return map[string]interface{}{
		"PostgreSQL": map[string]interface{}{"status": postgresStatus, "message": postgresMsg, "detail": postgresMsg},
		"Redis":      map[string]interface{}{"status": redisStatus, "message": redisMsg, "detail": redisMsg},
		"NATS":       map[string]interface{}{"status": natsStatus, "message": natsMsg, "detail": natsMsg},
		"Portainer":  map[string]interface{}{"status": portainerStatus, "message": portainerMsg, "detail": portainerMsg},
		"Relay":      map[string]interface{}{"status": relayStatus, "message": relayMsg, "detail": relayMsg},
		"Agents":     map[string]interface{}{"status": agentStatus, "message": agentMsg, "detail": agentMsg},
		"Telegram":   map[string]interface{}{"status": telegramStatus, "message": telegramMsg, "detail": telegramMsg},
		"Dashboard":  map[string]interface{}{"status": "OK", "message": "Dashboard server berjalan", "detail": "Dashboard server berjalan"},
		"Ingestion":  map[string]interface{}{"status": ingestionStatus, "message": ingestionMsg, "detail": ingestionMsg},
		"RAG Engine": map[string]interface{}{"status": ragStatus, "message": ragMsg, "detail": ragMsg},
		"AI API":     map[string]interface{}{"status": aiStatus, "message": aiMsg, "detail": aiMsg},
		"Hardware":   map[string]interface{}{"status": hwStatus, "message": hwMsg, "detail": hwMsg},
	}
}

func startSystemAuditor(ctx context.Context, dbConn *gorm.DB) {
	go func() {
		fmt.Println("[AUDITOR] System Auditor dimulai, interval 30 detik")
		time.Sleep(5 * time.Second)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				fmt.Println("[AUDITOR] System Auditor dihentikan")
				return
			case <-ticker.C:
				runSystemAudit(dbConn)
			}
		}
	}()
}

func runSystemAudit(dbConn *gorm.DB) {
	start := time.Now()
	comps := buildLiveComponentStatus(dbConn)

	ok := 0
	var failedList []string
	for name, v := range comps {
		if m, ok2 := v.(map[string]interface{}); ok2 {
			st, _ := m["status"].(string)
			if st == "OK" {
				ok++
			} else {
				failedList = append(failedList, name)
			}
		}
	}

	healthScore := ok * 100 / len(comps)
	status := "HEALTHY"
	if ok < len(comps) {
		status = "DEGRADED"
	}
	if ok == 0 {
		status = "CRITICAL"
	}

	failedStr := strings.Join(failedList, ", ")
	if failedStr == "" {
		failedStr = "none"
	}

	rawJSON, _ := json.Marshal(comps)
	durationMs := int(time.Since(start).Milliseconds())

	audit := core.SystemAudit{
		Timestamp:        time.Now(),
		HealthScore:      healthScore,
		Status:           status,
		FailedComponents: failedStr,
		RootCause:        "Live check otomatis oleh System Auditor Go",
		Confidence:       95,
		Recommendation:   "Sistem berjalan. Pantau komponen yang DEGRADED jika ada.",
		RawJSON:          string(rawJSON),
		AuditDurationMs:  durationMs,
		AuditorVersion:   "v2.3-Go-Live",
	}

	if err := dbConn.Create(&audit).Error; err != nil {
		fmt.Printf("[AUDITOR] Gagal menyimpan hasil audit: %v\n", err)
	} else {
		fmt.Printf("[AUDITOR] Audit selesai: %s | Score: %d%% | OK: %d/%d | Durasi: %dms\n",
			status, healthScore, ok, len(comps), durationMs)
	}

	dbConn.Exec(`DELETE FROM system_audits WHERE id NOT IN (
		SELECT id FROM system_audits ORDER BY timestamp DESC LIMIT 100
	)`)
}

// validateRemediationExecutionToken verifies mandatory HMAC-signed execution tokens fail-closed.
func validateRemediationExecutionToken(executionToken map[string]interface{}, tokenKey []byte) (bool, string) {
	if executionToken == nil {
		return false, "Missing mandatory Execution Token"
	}
	if len(tokenKey) == 0 {
		return false, "Security key unavailable"
	}
	createdAtStr, ok1 := executionToken["created_at"].(string)
	ttlSecF, ok2 := executionToken["ttl_sec"].(float64)
	signature, ok3 := executionToken["signature"].(string)
	if !ok1 || !ok2 || !ok3 || ttlSecF <= 0 {
		return false, "Invalid Execution Token format"
	}
	createdAt, err := time.Parse(time.RFC3339, createdAtStr)
	if err != nil || time.Since(createdAt).Seconds() > ttlSecF {
		return false, "Execution Token EXPIRED"
	}
	tokenPayload := map[string]interface{}{
		"incident_id": executionToken["incident_id"],
		"version":     executionToken["version"],
		"created_at":  createdAtStr,
		"ttl_sec":     executionToken["ttl_sec"],
	}
	payloadBytes, _ := json.Marshal(tokenPayload)
	expectedJson := fmt.Sprintf(`{"created_at": "%s", "incident_id": %v, "ttl_sec": %v, "version": %v}`,
		createdAtStr, tokenPayload["incident_id"], tokenPayload["ttl_sec"], tokenPayload["version"])

	mac := hmac.New(sha256.New, tokenKey)
	mac.Write([]byte(expectedJson))
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	mac2 := hmac.New(sha256.New, tokenKey)
	mac2.Write(payloadBytes)
	expectedSig2 := hex.EncodeToString(mac2.Sum(nil))

	if !hmac.Equal([]byte(signature), []byte(expectedSig)) && !hmac.Equal([]byte(signature), []byte(expectedSig2)) {
		return false, "Execution Token signature mismatch"
	}
	return true, ""
}

func resolveAgentSigningKey() []byte {
	secretKey := agentkey.AgentHMACKey()
	if len(secretKey) == 0 {
		secretKey = []byte(strings.TrimSpace(os.Getenv("OSI_SECURITY_KEY")))
	}
	return secretKey
}
