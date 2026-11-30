package ingestion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/2_koneksi_layanan_molecules/database"
	"io"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func handleTCPConnection(conn net.Conn) {
	ipAddr, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
	fmt.Printf(" [INGESTOR DEBUG] Received connection from %s\n", ipAddr)

	if !checkRateLimit(ipAddr) {
		fmt.Printf(" [INGESTOR RATE_LIMIT] Blocked request from %s\n", ipAddr)
		resp, _ := json.Marshal(map[string]interface{}{"status": "RATE_LIMIT_EXCEEDED"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}

	// Peeking at the first few bytes to determine if it is an HTTP request
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	peekBuf := make([]byte, 8)
	n, err := conn.Read(peekBuf)
	if err != nil {
		conn.Close()
		return
	}

	peekStr := string(peekBuf[:n])
	isHTTP := false
	httpPrefixes := []string{"GET ", "POST", "HEAD", "OPTI", "PUT ", "DELE"}
	for _, pref := range httpPrefixes {
		if strings.HasPrefix(peekStr, pref) {
			isHTTP = true
			break
		}
	}

	if isHTTP {
		// Multiplex connection to the http dispatcher server
		bufferedConn := &BufferedConn{
			Conn: conn,
			r:    io.MultiReader(bytes.NewReader(peekBuf[:n]), conn),
		}
		select {
		case httpDispatcher.conns <- bufferedConn:
		default:
			conn.Close()
		}
		return
	}

	// Read a single JSON payload from the TCP stream in O(N) with a strict 1 MiB cap,
	// without blocking until EOF on keep-alive clients or re-parsing per 8 KiB chunk.
	const maxIngestionTCPPayloadBytes = 1 << 20
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	combinedReader := io.MultiReader(bytes.NewReader(peekBuf[:n]), conn)
	limitedReader := &io.LimitedReader{R: combinedReader, N: maxIngestionTCPPayloadBytes + 1}
	var rawMsg json.RawMessage
	decErr := json.NewDecoder(limitedReader).Decode(&rawMsg)
	if limitedReader.N == 0 || len(rawMsg) > maxIngestionTCPPayloadBytes {
		fmt.Printf(" [INGESTOR SECURITY] Rejected oversized TCP payload from %s (>%d bytes)\n", ipAddr, maxIngestionTCPPayloadBytes)
		resp, _ := json.Marshal(map[string]interface{}{"status": "BAD_REQUEST", "message": "Payload exceeds maximum allowed size"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
		return
	}
	if decErr != nil {
		if decErr != io.EOF {
			resp, _ := json.Marshal(map[string]interface{}{"status": "BAD_REQUEST", "message": "Invalid JSON payload"})
			_, _ = conn.Write(append(resp, '\n'))
		}
		conn.Close()
		return
	}

	text := strings.TrimSpace(string(rawMsg))
	if text == "" {
		conn.Close()
		return
	}

	select {
	case verifyQueue <- verifyTask{conn: conn, text: text, ipAddr: ipAddr}:
	default:
		fmt.Printf(" [INGESTOR WARNING] Verify queue full, dropping request from %s\n", ipAddr)
		resp, _ := json.Marshal(map[string]interface{}{"status": "DROPPED", "message": "Verification queue saturation"})
		_, _ = conn.Write(append(resp, '\n'))
		conn.Close()
	}
}

func startVerifyWorkerPool() {
	workers := runtime.NumCPU() * 2
	if workers < 4 {
		workers = 4
	}
	fmt.Printf(" [INGESTOR] Starting Async Verification Worker Pool with %d workers\n", workers)
	for i := 0; i < workers; i++ {
		go func() {
			for task := range verifyQueue {
				processVerifyTask(task.conn, task.text, task.ipAddr)
			}
		}()
	}
}

func handleUSBHardwareAlert(item TelemetryItem) {
	pcName, _ := item.Metadata["pc_name"].(string)
	if pcName == "" {
		pcName, _ = item.Metadata["hostname"].(string)
	}
	usbName, _ := item.Metadata["device_name"].(string)
	manufacturer, _ := item.Metadata["manufacturer"].(string)
	fingerprint, _ := item.Metadata["fingerprint"].(string)
	usbStatus, _ := item.Metadata["status"].(string)
	riskLevel, _ := item.Metadata["risk_level"].(string)

	if pcName == "" || fingerprint == "" {
		return
	}

	isAnomaly := false
	var count int64
	database.DB.Table("fleet_usbs").Where("pc_name = ?", pcName).Count(&count)
	hasBaseline := count > 0

	var usbExists int64
	database.DB.Table("fleet_usbs").Where("fingerprint = ?", fingerprint).Count(&usbExists)

	if usbExists == 0 && hasBaseline {
		isAnomaly = true
		fmt.Printf(" [INGESTOR USB] ANOMALY DETECTED! Unregistered USB %s on %s\n", fingerprint, pcName)
		item.Metadata["baseline_match"] = false
	} else {
		item.Metadata["baseline_match"] = true
	}

	// Upsert USB asset records
	var uID int
	row := database.DB.Raw("SELECT usb_id FROM fleet_usbs WHERE fingerprint = ?", fingerprint).Row()
	_ = row.Scan(&uID)
	if uID > 0 {
		database.DB.Exec("UPDATE fleet_usbs SET status = ?, risk_level = ?, last_seen = NOW() WHERE usb_id = ?", usbStatus, riskLevel, uID)
	} else {
		database.DB.Exec("INSERT INTO fleet_usbs (pc_name, name, manufacturer, fingerprint, status, risk_level) VALUES (?, ?, ?, ?, ?, ?)",
			pcName, usbName, manufacturer, fingerprint, usbStatus, riskLevel)
	}

	site := strings.TrimSpace(item.SiteID)
	if site == "" {
		site = "global"
	}
	site = strings.ToLower(site)
	site = strings.ReplaceAll(site, ".", "_")
	site = strings.ReplaceAll(site, " ", "_")

	item.Agent = pcName
	item.Layer = 1
	priority := "low"
	streamName := "telemetry_stream:low"
	if isAnomaly {
		priority = "critical"
		streamName = "telemetry_stream:critical"
	}
	item.Priority = priority

	subject := fmt.Sprintf("telemetry.site.%s.%s", site, priority)

	payload := map[string]interface{}{
		"message":    item,
		"ip_address": item.IPAddress,
		"timestamp":  strconv.FormatInt(time.Now().Unix(), 10),
		"priority":   priority,
	}

	publishToBroker(streamName, subject, payload)
}

func handlePhase1Alert(item TelemetryItem) {
	pcName, _ := item.Metadata["pc_name"].(string)
	if pcName == "" {
		pcName, _ = item.Metadata["hostname"].(string)
	}
	if pcName == "" {
		pcName = item.Agent
	}
	// siteID, _ := item.Metadata["site_id"].(string)
	severity, _ := item.Metadata["severity"].(string)
	if severity == "" {
		severity = "LOW"
	}
	description, _ := item.Metadata["description"].(string)

	switch item.EventType {
	case "service_alert":
		srvName, _ := item.Metadata["service_name"].(string)
		status, _ := item.Metadata["status"].(string)
		startType, _ := item.Metadata["start_type"].(string)
		database.DB.Exec(`
			INSERT INTO fleet_services (pc_name, service_name, status, start_type, last_updated)
			VALUES (?, ?, ?, ?, NOW())
			ON CONFLICT (pc_name, service_name) DO UPDATE SET status = EXCLUDED.status, last_updated = NOW()
		`, pcName, srvName, status, startType)

	case "process_alert":
		pidVal, _ := item.Metadata["pid"].(float64)
		procName, _ := item.Metadata["name"].(string)
		cpuVal, _ := item.Metadata["cpu_percent"].(float64)
		memVal, _ := item.Metadata["memory_mb"].(float64)
		database.DB.Exec(`
			INSERT INTO fleet_processes (pc_name, pid, name, cpu_percent, memory_mb, last_updated)
			VALUES (?, ?, ?, ?, ?, NOW())
			ON CONFLICT (pc_name, pid, name) DO UPDATE SET cpu_percent = EXCLUDED.cpu_percent, memory_mb = EXCLUDED.memory_mb, last_updated = NOW()
		`, pcName, int(pidVal), procName, cpuVal, memVal)

	case "network_alert":
		ifName, _ := item.Metadata["interface_name"].(string)
		ip, _ := item.Metadata["ip_address"].(string)
		status, _ := item.Metadata["status"].(string)
		rx, _ := item.Metadata["rx_bytes"].(float64)
		tx, _ := item.Metadata["tx_bytes"].(float64)
		database.DB.Exec(`
			INSERT INTO fleet_networks (pc_name, interface_name, ip_address, status, rx_bytes, tx_bytes, last_updated)
			VALUES (?, ?, ?, ?, ?, ?, NOW())
			ON CONFLICT (pc_name, interface_name) DO UPDATE SET ip_address = EXCLUDED.ip_address, status = EXCLUDED.status, rx_bytes = EXCLUDED.rx_bytes, tx_bytes = EXCLUDED.tx_bytes, last_updated = NOW()
		`, pcName, ifName, ip, status, int64(rx), int64(tx))

	case "incident_report":
		DefaultIncidentService.TriggerIncidentWorkflow(pcName, severity, description)

	case "evidence_upload":
		incID, _ := item.Metadata["incident_id"].(float64)
		evType, _ := item.Metadata["evidence_type"].(string)
		s3, _ := item.Metadata["s3_path"].(string)
		database.DB.Exec("INSERT INTO fleet_evidence (incident_id, evidence_type, s3_path) VALUES (?, ?, ?)",
			int(incID), evType, s3)
	}

	site := strings.TrimSpace(item.SiteID)
	if site == "" {
		site = "global"
	}
	site = strings.ToLower(site)
	site = strings.ReplaceAll(site, ".", "_")
	site = strings.ReplaceAll(site, " ", "_")

	item.Agent = pcName
	item.Priority = "low"
	payload := map[string]interface{}{
		"message":    item,
		"ip_address": item.IPAddress,
		"timestamp":  strconv.FormatInt(time.Now().Unix(), 10),
		"priority":   "low",
	}

	subject := fmt.Sprintf("telemetry.site.%s.normal", site)
	publishToBroker("telemetry_stream:low", subject, payload)
}
