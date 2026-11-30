package chat

import (
	"fmt"
	"strings"
)

func resolvePCHealthDetailIntent(devHealthRows []diagDevHealthRow) string {
	var devLines []string
	onlineCount, offlineCount := 0, 0
	for idx, d := range devHealthRows {
		stIcon := "ONLINE ✅"
		if strings.EqualFold(d.Status, "offline") || strings.EqualFold(d.Status, "disconnected") || strings.EqualFold(d.Status, "down") {
			stIcon = "OFFLINE ❌"
			offlineCount++
		} else {
			onlineCount++
		}
		devLines = append(devLines, fmt.Sprintf("  %d. %s (%s) | Status: %s | Site: %s", idx+1, d.PCName, d.IP, stIcon, d.SiteID))
	}
	totalDevs := len(devHealthRows)
	if totalDevs == 0 {
		return "🖥️ LAPORAN DASBOR PC HEALTH:\n├── Total Perangkat Terdaftar : 0 unit (atau seluruh peranti sedang OFFLINE ❌)\n├── Fleet Health Score       : 0%\n⚠️ Tidak ada telemetri peranti aktif terdeteksi. Silakan periksa koneksi Client Agent pada server target."
	}
	healthScore := (onlineCount * 100) / totalDevs
	return fmt.Sprintf("🖥️ LAPORAN DASBOR PC HEALTH & LIVE TELEMETRY:\n├── Total Perangkat Terdaftar : %d unit\n├── Fleet Health Score       : %d%% (%d ONLINE / %d OFFLINE)\n└── Rincian Kondisi Peranti:\n%s\nSeluruh telemetri peranti terhubung langsung ke Dasbor PC Health.", totalDevs, healthScore, onlineCount, offlineCount, strings.Join(devLines, "\n"))
}

func resolveFleetStatusIntent(devHealthRows []diagDevHealthRow) string {
	onlineCount, offlineCount := 0, 0
	for _, d := range devHealthRows {
		if strings.EqualFold(d.Status, "offline") || strings.EqualFold(d.Status, "disconnected") || strings.EqualFold(d.Status, "down") {
			offlineCount++
		} else {
			onlineCount++
		}
	}
	tot := len(devHealthRows)
	if tot == 0 {
		return "📊 HASIL INSPEKSI DASBOR PC HEALTH (Live Telemetry):\n• Total Perangkat : 0 unit aktif (Seluruh node OFFLINE / Unreachable ❌)\n• Fleet Health    : 0%\n⚠️ Tidak ada telemetri peranti aktif terdeteksi. Silakan periksa koneksi Client Agent."
	}
	if onlineCount == 0 {
		return fmt.Sprintf("⚠️ WARNING TELEMETRI DASBOR PC HEALTH:\n• Total Perangkat : %d unit\n• Status ONLINE   : 0 unit (0%% Fleet Health)\n• Status OFFLINE  : %d unit ❌\nKonektivitas terputus! Seluruh node peranti saat ini tidak merespon heartbeat.", tot, offlineCount)
	}
	healthScore := (onlineCount * 100) / tot
	return fmt.Sprintf("📊 HASIL INSPEKSI DASBOR PC HEALTH (Live Telemetry):\n• Total Perangkat : %d unit\n• Status ONLINE   : %d unit ✅ (%d%% Fleet Health)\n• Status OFFLINE  : %d unit ❌\nKonektivitas telemetri terhubung langsung ke Dasbor PC Health.", tot, onlineCount, healthScore, offlineCount)
}

func (h *Handler) resolvePrinterStatusIntent() (string, float64, map[string]interface{}) {
	type PrinterRow struct {
		PrinterID int    `gorm:"column:printer_id"`
		SiteID    string `gorm:"column:site_id"`
		PCName    string `gorm:"column:pc_name"`
		Name      string `gorm:"column:name"`
		IP        string `gorm:"column:ip"`
		Status    string `gorm:"column:status"`
		Jobs      int    `gorm:"column:jobs"`
	}
	var printerRows []PrinterRow
	if h.db != nil {
		h.db.Raw(`SELECT printer_id, site_id, pc_name, name, ip, status, COALESCE(jobs, 0) as jobs FROM fleet_printers ORDER BY name`).Scan(&printerRows)
	}
	onlineCount, offlineCount, queueIssueCount := 0, 0, 0
	var prtLines []string
	for idx, p := range printerRows {
		stIcon := "ONLINE ✅"
		if strings.EqualFold(p.Status, "offline") || strings.EqualFold(p.Status, "error") || p.Status == "" {
			stIcon = "OFFLINE ❌"
			offlineCount++
		} else {
			onlineCount++
		}
		if p.Jobs > 0 {
			queueIssueCount++
		}
		ipStr := p.IP
		if ipStr == "" {
			ipStr = "Local/USB"
		}
		siteStr := p.SiteID
		if siteStr == "" {
			siteStr = "HQ"
		}
		prtLines = append(prtLines, fmt.Sprintf("  %d. %s (%s) — Status: %s | Host: %s | Queue: %d jobs", idx+1, p.Name, siteStr, stIcon, ipStr, p.Jobs))
	}

	var diagnosis string
	if len(printerRows) == 0 {
		diagnosis = "🖨️ STATUS TELEMETRI PRINTER REAL-TIME:\n├── Total Perangkat Printer : 0 unit\n└── Rincian Printer          : Seluruh peranti printer offline/tidak terdeteksi di database."
	} else {
		rcaSummary := "Tidak ada isu kritis pada spooler."
		remediationSOP := "Sistem dalam kondisi normal."
		if offlineCount > 0 || queueIssueCount > 0 {
			rcaSummary = fmt.Sprintf("%d peranti offline/stalled. Akar Masalah (RCA): Port lokal/USB tidak merespon & Print Spooler service terhenti.", offlineCount)
			remediationSOP = "Eksekusi SOP-PRT-02: 'Restart Print Spooler & Clear Queue' atau gunakan perintah voice: 'Jarvis, restart spooler'."
		}
		diagnosis = fmt.Sprintf("🖨️ LAPORAN STATUS TELEMETRI PRINTER REAL-TIME:\n├── Total Printer Terdaftar : %d unit\n├── Ringkasan Status       : %d ONLINE ✅ | %d OFFLINE ❌ | %d Queue Issue ⚠️\n├── Akar Masalah (RCA)      : %s\n├── Rekomendasi Remediasi   : %s\n└── Rincian Peranti Printer:\n%s", len(printerRows), onlineCount, offlineCount, queueIssueCount, rcaSummary, remediationSOP, strings.Join(prtLines, "\n"))
	}
	return diagnosis, 1.0, map[string]interface{}{"type": "NAVIGATE", "command": "PRINTER_STATUS"}
}

func resolveActiveIssuesIntent(incRows []diagIncRow, activeIncCount int64) string {
	if len(incRows) == 0 {
		return "Saat ini tidak ada isu atau insiden aktif pada sistem NOC. Seluruh node dan peranti beroperasi normal pada Dasbor PC Health."
	}
	var incDetails []string
	for idx, inc := range incRows {
		if idx >= 3 {
			break
		}
		incDetails = append(incDetails, fmt.Sprintf("%d. Node: %s [%s] | Detail Telemetri: %s", idx+1, inc.DeviceName, inc.Flag, inc.Evidence))
	}
	countStr := fmt.Sprintf("%d", len(incRows))
	if activeIncCount > 0 {
		countStr = fmt.Sprintf("%d", activeIncCount)
	}
	return fmt.Sprintf("Laporan insiden sistem NOC: Ditemukan %s isu aktif berdasarkan telemetri real-time:\n%s", countStr, strings.Join(incDetails, "\n"))
}
