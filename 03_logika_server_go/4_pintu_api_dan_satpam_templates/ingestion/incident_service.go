package ingestion

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/3_fitur_utama_organisms/pengawas_dan_pengetahuan/knowledge"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// getServerIP mengembalikan IP server yang valid agar client agent dapat tersambung ke OSI Support Chat
func getServerIP() string {
	if ip := os.Getenv("SERVER_IP"); ip != "" {
		return ip
	}
	if ip := os.Getenv("MASTER_IP"); ip != "" {
		return ip
	}
	conn, err := net.DialTimeout("udp", "8.8.8.8:80", 1*time.Second)
	if err == nil {
		defer conn.Close()
		localAddr := conn.LocalAddr().(*net.UDPAddr)
		if localAddr != nil && localAddr.IP.String() != "" && localAddr.IP.String() != "127.0.0.1" {
			return localAddr.IP.String()
		}
	}
	return "10.20.0.154"
}

// sendBypassCommandToAgent mengirimkan perintah TCP langsung ke agent.exe di PC klien.
// Mencoba port 10000 lalu 10001 sebagai fallback.
func sendBypassCommandToAgent(clientIP string, payload map[string]interface{}) {
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}
	for _, port := range []int{10000, 10001} {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", clientIP, port), 3*time.Second)
		if err == nil {
			_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			_, _ = conn.Write(append(payloadBytes, '\n'))
			conn.Close()
			return
		}
	}
	fmt.Printf("[INCIDENT WORKFLOW] WARNING: Could not reach agent at %s on ports 10000/10001\n", clientIP)
}

var (
	pendingScreenshots   = make(map[string]chan string) // clientID -> channel
	pendingScreenshotsMu sync.Mutex
)

type IncidentService struct{}

var DefaultIncidentService = &IncidentService{}

// RegisterScreenshotCallback records an uploaded screenshot path for a waiting incident workflow.
func RegisterScreenshotCallback(clientID string, path string) {
	pendingScreenshotsMu.Lock()
	ch, exists := pendingScreenshots[clientID]
	pendingScreenshotsMu.Unlock()
	if exists {
		select {
		case ch <- path:
		default:
		}
	}
}

// TriggerIncidentWorkflow starts the whole modular workflow when a new anomaly/issue is detected.
func (s *IncidentService) TriggerIncidentWorkflow(pcName string, severity string, description string) {
	// 1. Cooldown / deduplication per-host: Abaikan jika ada insiden serupa untuk PC ini dalam 2 menit terakhir
	var recentCount int64
	database.DB.Table("fleet_incidents").
		Where("pc_name = ? AND created_at > ?", pcName, time.Now().Add(-2*time.Minute)).
		Count(&recentCount)
	if recentCount > 0 {
		fmt.Printf("[INCIDENT WORKFLOW] Cooldown active for PC %s, skipping duplicate workflow creation\n", pcName)
		return
	}

	// 2. Topological Upstream & Common-Parent Storm Suppression Gate (L1-L7 Cross-Layer):
	// Jika switch/gateway hulu (depends_on di device_dependencies) sedang mengalami insiden aktif,
	// atau saudara satu switch (sibling PC) sudah membuka tiket aktif dalam 10 menit terakhir,
	// tahan pembuatan tiket hilir baru dan ikat sebagai child symptom pada tiket induk.
	type upstreamMatch struct {
		ParentDevice   string
		RootIncidentID uint
		SourceTable    string
	}
	var upMatch upstreamMatch
	database.DB.Raw(`
		SELECT parent_device, root_incident_id, source_table FROM (
			-- Direct upstream parent outage in incidents
			SELECT dd.depends_on AS parent_device,
			       i.incident_id AS root_incident_id,
			       'incidents' AS source_table,
			       1 AS prio
			FROM device_dependencies dd
			JOIN incidents i ON i.device_name = dd.depends_on
			WHERE dd.pc_name = ?
			  AND COALESCE(dd.status, 'ACTIVE') != 'ARCHIVED'
			  AND COALESCE(i.flag, 'OPEN') NOT IN ('RESOLVED', 'CLOSED')
			  AND i."timestamp" >= NOW() - INTERVAL '15 minutes'
			UNION ALL
			-- Direct upstream parent outage in fleet_incidents
			SELECT dd.depends_on AS parent_device,
			       fi.incident_id AS root_incident_id,
			       'fleet_incidents' AS source_table,
			       2 AS prio
			FROM device_dependencies dd
			JOIN fleet_incidents fi ON fi.pc_name = dd.depends_on
			WHERE dd.pc_name = ?
			  AND COALESCE(dd.status, 'ACTIVE') != 'ARCHIVED'
			  AND COALESCE(fi.status, 'OPEN') NOT IN ('RESOLVED', 'CLOSED')
			  AND fi.created_at >= NOW() - INTERVAL '15 minutes'
			UNION ALL
			-- Sibling storm sharing the same upstream parent in fleet_incidents
			SELECT dd_self.depends_on AS parent_device,
			       fi_sib.incident_id AS root_incident_id,
			       'fleet_incidents' AS source_table,
			       3 AS prio
			FROM device_dependencies dd_self
			JOIN device_dependencies dd_sib
			  ON dd_sib.depends_on = dd_self.depends_on
			 AND dd_sib.pc_name != dd_self.pc_name
			JOIN fleet_incidents fi_sib ON fi_sib.pc_name = dd_sib.pc_name
			WHERE dd_self.pc_name = ?
			  AND COALESCE(dd_self.status, 'ACTIVE') != 'ARCHIVED'
			  AND COALESCE(dd_sib.status, 'ACTIVE') != 'ARCHIVED'
			  AND COALESCE(fi_sib.status, 'OPEN') NOT IN ('RESOLVED', 'CLOSED')
			  AND fi_sib.created_at >= NOW() - INTERVAL '10 minutes'
		) storm_check
		ORDER BY prio ASC, root_incident_id ASC
		LIMIT 1
	`, pcName, pcName, pcName).Scan(&upMatch)

	if upMatch.RootIncidentID > 0 {
		childTag := fmt.Sprintf("[STORM_CHILD:%s@via:%s]", pcName, upMatch.ParentDevice)
		if upMatch.SourceTable == "incidents" {
			database.DB.Exec(`
				UPDATE incidents
				SET evidence = LEFT(COALESCE(evidence, '') || ' | ' || ?, 1000)
				WHERE incident_id = ? AND COALESCE(evidence, '') NOT LIKE ?
			`, childTag, upMatch.RootIncidentID, "%"+childTag+"%")
		} else {
			database.DB.Exec(`
				UPDATE fleet_incidents
				SET description = LEFT(COALESCE(description, '') || ' | ' || ?, 1000)
				WHERE incident_id = ? AND COALESCE(description, '') NOT LIKE ?
			`, childTag, upMatch.RootIncidentID, "%"+childTag+"%")
		}
		fmt.Printf("[TOPOLOGICAL STORM GATE] Suppressed child ticket for PC %s -> bound to Root Incident #%d via upstream '%s'\n",
			pcName, upMatch.RootIncidentID, upMatch.ParentDevice)
		return
	}

	fmt.Printf("[INCIDENT WORKFLOW] Starting for PC %s, severity %s, desc: %s\n", pcName, severity, description)

	// 1. Get or create chat session
	var session database.ChatSession
	err := database.DB.Where("pc_name = ?", pcName).First(&session).Error
	if err != nil {
		clientID := uuid.New().String()
		session = database.ChatSession{
			ClientID:  clientID,
			PCName:    pcName,
			Status:    "OPEN",
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		database.DB.Create(&session)
	}

	clientID := session.ClientID

	// 2. Create the ticket/incident in fleet_incidents
	var dbSiteID interface{} = nil
	database.DB.Exec("INSERT INTO fleet_incidents (site_id, pc_name, severity, status, description, created_at) VALUES (?, ?, ?, 'OPEN', ?, NOW())",
		dbSiteID, pcName, severity, description)

	// Get the last inserted incident_id
	var incidentID uint
	database.DB.Raw("SELECT LASTVAL()").Scan(&incidentID)
	if incidentID == 0 {
		// Fallback query if lastval fails
		database.DB.Raw("SELECT incident_id FROM fleet_incidents WHERE pc_name = ? ORDER BY created_at DESC LIMIT 1", pcName).Scan(&incidentID)
	}

	database.DB.Exec("INSERT INTO incident_events (incident_id, event_type, payload) VALUES (?, 'CREATED', ?)",
		fmt.Sprintf("%d", incidentID), fmt.Sprintf(`{"pc_name": "%s", "severity": "%s", "description": "%s"}`, pcName, severity, description))

	// 3. Send Message 1: "Saya mendeteksi gangguan..."
	msg1Text := "🤖 <b>OSI AI</b>\nSaya mendeteksi gangguan pada komputer Anda.\nSedang melakukan analisa...\nMohon tunggu beberapa saat."
	msg1, _ := DefaultChatService.SaveChatMessage(clientID, "AI_HYPOTHESIS", msg1Text, "", "DELIVERED")
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "AI_HYPOTHESIS",
		Data:     msg1,
	})

	// 4. Perform AI Analysis
	diagResult, reportText := DefaultAIAnalysisService.Analyze(description, "")

	// 5. Send Message 2: "🧠 Analisa Selesai"
	msg2Text := fmt.Sprintf("🧠 <b>Analisa Selesai</b>\n\n%s", reportText)
	msg2, _ := DefaultChatService.SaveChatMessage(clientID, "AI_HYPOTHESIS", msg2Text, "", "DELIVERED")
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "AI_HYPOTHESIS",
		Data:     msg2,
	})

	// 6. Send Message 3: "🚨 INCIDENT TERDETEKSI" (RAG AI Assist Standardized Format)
	causeIndo := TranslateCauseToIndo(diagResult.PrimaryCause)
	var msg3Text string
	if kbMatch := knowledge.GlobalEngine.Match(description + " " + diagResult.PrimaryCause); kbMatch != nil {
		var stepsBuilder strings.Builder
		for idx, st := range kbMatch.RemediationSteps {
			stepsBuilder.WriteString(fmt.Sprintf("   %d. %s\n", idx+1, st))
		}
		msg3Text = fmt.Sprintf(
			"🤖 <b>AI ASSIST (NOC Operator Bot)</b>\n\n"+
				"Saya menemukan panduan penanganan resmi untuk kendala <b>%s</b>:\n\n"+
				"💡 <b>Langkah Penanganan (Remediation):</b>\n%s\n"+
				"---------------------------------------------------\n"+
				"<i>Bila kendala belum terselesaikan, silakan klik <b>Hubungi NOC</b> untuk tersambung ke Teknisi IT.</i>\n\n"+
				"<b>Incident ID:</b> %d",
			kbMatch.Symptom, stepsBuilder.String(), incidentID,
		)
	} else {
		remediationGuide := BuildUserFriendlyRemediation(diagResult.PrimaryCause, diagResult.Reason, diagResult.Action, severity)

		msg3Text = fmt.Sprintf(
			"🤖 <b>AI ASSIST (NOC Operator Bot)</b>\n\n"+
				"Saya menemukan panduan penanganan untuk kendala <b>%s</b>:\n\n"+
				"💡 <b>Langkah Penanganan (Remediation):</b>\n%s\n"+
				"---------------------------------------------------\n"+
				"<i>Bila kendala belum terselesaikan, silakan klik <b>Hubungi NOC</b> untuk tersambung ke Teknisi IT.</i>\n\n"+
				"<b>Incident ID:</b> %d",
			causeIndo, remediationGuide, incidentID,
		)
	}
	msg3, _ := DefaultChatService.SaveChatMessage(clientID, "AI_HYPOTHESIS", msg3Text, "", "DELIVERED")
	DefaultChatService.PublishChatEvent(ChatEvent{
		Type:     "message",
		ClientID: clientID,
		Sender:   "AI_HYPOTHESIS",
		Data:     msg3,
	})

	// 6b. Push SHOW_NOTIFICATION ke PC klien (agar kasir/user mendapat notifikasi jelas)
	go func() {
		var clientIP string
		_ = database.DB.Raw("SELECT ip FROM devices WHERE name = ?", pcName).Row().Scan(&clientIP)
		if clientIP == "" {
			fmt.Printf("[INCIDENT WORKFLOW] Client IP not found for %s, skipping SHOW_NOTIFICATION push\n", pcName)
			return
		}

		// Pesan notifikasi desktop yang sangat jelas & mudah dipahami
		notifTitle := "⚠️ Perhatian - Insiden Sistem Terdeteksi"
		notifMsg := fmt.Sprintf("Masalah: %s\n\nPanduan: Cek kabel LAN / restart adapter jaringan.\nSilakan buka OSI Support Chat untuk panduan lengkap.", causeIndo)

		if len(securityKey) == 0 {
			fmt.Printf("[INCIDENT WORKFLOW] SECURITY FATAL: securityKey unavailable, skipping agent dispatch for %s\n", pcName)
			return
		}

		// Generate canonical v2 HMAC envelope bound to protocol_version|agent_id|cmd|target|ts|execution_id|paramsHash
		notifParams := map[string]interface{}{"title": notifTitle, "message": notifMsg, "severity": severity, "server_ip": getServerIP()}
		notifPayload, err1 := security.BuildSignedCommandEnvelopeV2(securityKey, pcName, "SHOW_NOTIFICATION", "", uuid.NewString(), notifParams)
		if err1 == nil {
			sendBypassCommandToAgent(clientIP, notifPayload)
		}
		time.Sleep(1 * time.Second)

		chatParams := map[string]interface{}{"server_ip": getServerIP()}
		chatPayload, err2 := security.BuildSignedCommandEnvelopeV2(securityKey, pcName, "SHOW_CHAT", "", uuid.NewString(), chatParams)
		if err2 == nil {
			sendBypassCommandToAgent(clientIP, chatPayload)
		}
		fmt.Printf("[INCIDENT WORKFLOW] SHOW_NOTIFICATION + SHOW_CHAT pushed to %s (%s)\n", pcName, clientIP)
	}()

	// 7. Request automatic screenshot from C# client agent via WebSocket
	screenshotChan := make(chan string, 1)
	pendingScreenshotsMu.Lock()
	pendingScreenshots[clientID] = screenshotChan
	pendingScreenshotsMu.Unlock()

	// Send screenshot request command over WebSocket
	_ = DefaultChatService.SendWSCommand(clientID, "capture_screenshot", map[string]interface{}{
		"incident_id": incidentID,
	})

	// 8. Wait for screenshot callback asynchronously (timeout after 4 seconds)
	go func(incID uint, cID string, pName string) {
		var screenshotPath string
		select {
		case path := <-screenshotChan:
			screenshotPath = path
		case <-time.After(4 * time.Second):
			// Timeout
		}

		pendingScreenshotsMu.Lock()
		delete(pendingScreenshots, cID)
		pendingScreenshotsMu.Unlock()

		// Save screenshot to fleet_evidence if received
		if screenshotPath != "" {
			database.DB.Exec("INSERT INTO fleet_evidence (incident_id, evidence_type, s3_path, timestamp) VALUES (?, 'SCREENSHOT', ?, NOW())",
				incID, screenshotPath)
			fmt.Printf("[INCIDENT WORKFLOW] Screenshot received & saved to evidence: %s\n", screenshotPath)
		} else {
			fmt.Println("[INCIDENT WORKFLOW] Screenshot timeout or not received.")
		}
	}(incidentID, clientID, pcName)
}
