package incident

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SmartStreamTelemetry holds real-time telemetry enrichment attached to a stream card.
type SmartStreamTelemetry struct {
	IP              string  `json:"ip"`
	Location        string  `json:"location"`
	OSILayer        int     `json:"osi_layer"`
	OSILayerLabel   string  `json:"osi_layer_label"`
	OSType          string  `json:"os_type"`
	CPUPercent      float64 `json:"cpu_percent"`
	RAMPercent      float64 `json:"ram_percent"`
	DiskPercent     float64 `json:"disk_percent"`
	AnomalyMetric   string  `json:"anomaly_metric,omitempty"`
	ZScore          float64 `json:"z_score,omitempty"`
	ReflectionCount int     `json:"reflection_count,omitempty"`
	Rule6Gate       string  `json:"rule6_gate"`
	Rule6Verified   bool    `json:"rule6_verified"`
}

// SmartStreamItem represents a single human-readable, telemetry-enriched incident card.
type SmartStreamItem struct {
	ID                string               `json:"id"`
	IncidentID        string               `json:"incident_id"`
	NumericIncidentID int                  `json:"numeric_incident_id"`
	PCName            string               `json:"pc_name"`
	PCOnline          bool                 `json:"pc_online"`
	Flag              string               `json:"flag"`
	Source            string               `json:"source"`
	Summary           string               `json:"summary"`
	RootCause         string               `json:"root_cause"`
	RecommendedAction string               `json:"recommended_action"`
	Confidence        float64              `json:"confidence"`
	Status            string               `json:"status"`
	Severity          string               `json:"severity"`
	Timestamp         string               `json:"timestamp"`
	SortTime          time.Time            `json:"-"`
	Telemetry         SmartStreamTelemetry `json:"telemetry"`
}

type smartDeviceProfile struct {
	Name        string
	IP          string
	Location    string
	Layer       int
	OSType      string
	Online      bool
	CPUPercent  float64
	RAMPercent  float64
	DiskPercent float64
	HasPrinters bool
}

func osiLayerHumanLabel(layer int) string {
	switch layer {
	case 1:
		return "L1 Physical"
	case 2:
		return "L2 Data Link"
	case 3:
		return "L3 Network"
	case 4:
		return "L4 Transport"
	case 5:
		return "L5 Session"
	case 6:
		return "L6 Presentation"
	case 7:
		return "L7 Application"
	default:
		return "L7 Application"
	}
}

func cleanHumanRecommendation(finalDec, actionName, flag string) string {
	cand := strings.TrimSpace(finalDec)
	// Strip multi-line markdown report boilerplate from ai_reflection_logs
	if strings.HasPrefix(cand, "###") || strings.Contains(cand, "NOC Operational Report") || strings.Contains(cand, "**Incident ID:**") {
		cand = ""
	}
	if cand == "" || strings.EqualFold(cand, "INGESTED") || strings.EqualFold(cand, "UNKNOWN_OFFLINE") {
		cand = strings.TrimSpace(actionName)
	}
	switch strings.ToUpper(strings.TrimSpace(cand)) {
	case "PRINTER_STALLED", "RESTART_SPOOLER", "CLEAR_SPOOLER":
		return "SOP-PRT-01: Restart-Service -Name Spooler -Force && Bersihkan Queue C:\\Windows\\System32\\spool\\PRINTERS"
	case "UNKNOWN_OFFLINE", "":
		switch strings.ToUpper(strings.TrimSpace(flag)) {
		case "ROC_ANOMALY":
			return "SOP-CPU-01 / SOP-DSK-01: Inspeksi proses anomali z-score > 3.0σ & jalankan throttling / cleanmgr"
		case "HITL_GATE":
			return "Evaluasi Gate Persetujuan Manusia (HITL) sebelum eksekusi playbook remediasi otomatis"
		case "HIGH_LATENCY":
			return "SOP-NET-01: Verifikasi rute ICMP ke gateway 192.168.1.1 & reset antarmuka jaringan"
		case "PACKET_LOSS":
			return "SOP-NET-01: Audit dupleks NIC L2, periksa redaman kabel/switch port & reroute trafik"
		case "PORT_CLOSED":
			return "Verifikasi daemon sshd (Port 22) via konsol manajemen & periksa aturan firewall host"
		default:
			return "SOP-NET-01: Lakukan ping diagnostik agen, sinkronisasi heartbeat NATS & verifikasi layanan"
		}
	default:
		if len(cand) > 140 {
			cand = cand[:137] + "..."
		}
		return cand
	}
}

func buildHumanNarrative(incID int, pcName, flag, evidence, firstHyp, secondHyp string, raw map[string]interface{}) (summary string, rootCause string, metricName string, zScore float64) {
	flagUpper := strings.ToUpper(strings.TrimSpace(flag))
	firstClean := strings.TrimSpace(firstHyp)
	secondClean := strings.TrimSpace(secondHyp)
	if strings.Contains(secondClean, "OFFLINE RULE ENGINE FALLBACK") {
		secondClean = ""
	}

	if m, ok := raw["metric"].(string); ok && m != "" {
		metricName = m
	}
	if z, ok := raw["z_score"].(float64); ok && z > 0 {
		zScore = z
	}
	var rocVal float64
	if r, ok := raw["roc"].(float64); ok {
		rocVal = r
	}

	switch flagUpper {
	case "ROC_ANOMALY":
		if strings.EqualFold(metricName, "cpu_percent") {
			summary = fmt.Sprintf("Lonjakan Anomali Beban CPU (+%.1f%%, Z-Score %.2fσ > Ambang 3.0σ) pada %s", rocVal, zScore, pcName)
			rootCause = fmt.Sprintf("Detektor Adaptive Rate-of-Change mendeteksi deviasi tajam utilisasi CPU pada %s (z-score %.2fσ). Detail telemetri: %s", pcName, zScore, evidence)
			return
		}
		if strings.EqualFold(metricName, "disk") {
			summary = fmt.Sprintf("Anomali Utilisasi Storage Disk (Z-Score %.2fσ > Ambang 3.0σ) pada %s", zScore, pcName)
			rootCause = fmt.Sprintf("Lonjakan I/O atau perubahan ruang penyimpanan mendadak terdeteksi pada %s (z-score %.2fσ). Detail telemetri: %s", pcName, zScore, evidence)
			return
		}
		summary = fmt.Sprintf("Anomali Rate-of-Change Telemetri (%s) pada %s", evidence, pcName)
		rootCause = evidence
		return

	case "HIGH_LATENCY":
		summary = fmt.Sprintf("Latensi Jaringan Tinggi Menuju Gateway (145ms > Ambang SLA) pada %s", pcName)
		rootCause = fmt.Sprintf("Waktu tempuh paket ICMP (Round-Trip Time) meningkat signifikan pada L1/L3 (%s).", evidence)
		return

	case "PACKET_LOSS":
		summary = fmt.Sprintf("Degradasi Transmisi Paket Jaringan (Packet Loss 25%%) pada %s", pcName)
		rootCause = fmt.Sprintf("Kehilangan paket data sebesar 25%% pada segmen Data Link L2 (%s), mengindikasikan kongesti switch atau gangguan antarmuka fisik.", evidence)
		return

	case "PORT_CLOSED":
		summary = fmt.Sprintf("Port Layanan Kritis Tertutup (SSH Port 22 Closed) pada %s", pcName)
		rootCause = fmt.Sprintf("Koneksi manajemen TCP Port 22 ditolak pada Layer 7 (%s); service daemon berhenti atau diblokir kebijakan firewall.", evidence)
		return
	}

	// Check rich AI hypotheses (e.g. INC-888126, INC-99999, INC-6588)
	if firstClean != "" && !strings.EqualFold(firstClean, "PRINTER_STALLED") && !strings.EqualFold(firstClean, "UNKNOWN_OFFLINE") {
		summary = fmt.Sprintf("%s pada %s", firstClean, pcName)
		if secondClean != "" {
			rootCause = fmt.Sprintf("Hipotesis Primer AI: %s · Hipotesis Sekunder: %s", firstClean, secondClean)
		} else if evidence != "" {
			rootCause = fmt.Sprintf("Hipotesis AI: %s (%s)", firstClean, evidence)
		} else {
			rootCause = firstClean
		}
		return
	}

	if strings.EqualFold(firstClean, "PRINTER_STALLED") {
		summary = fmt.Sprintf("Antrean Cetak (Print Spooler) Terhenti / Stalled pada %s (INC-%d)", pcName, incID)
		rootCause = "Service Print Spooler mengalami deadlock atau dokumen antrean cetak macet pada host endpoint."
		return
	}

	if strings.EqualFold(firstClean, "UNKNOWN_OFFLINE") {
		summary = fmt.Sprintf("Gangguan Heartbeat Telemetri & Keterhubungan Agen pada %s (INC-%d)", pcName, incID)
		rootCause = "Terjadi jeda transmisi heartbeat telemetri antara agen endpoint dan bus NATS JetStream."
		return
	}

	if flagUpper == "HITL_GATE" {
		summary = fmt.Sprintf("Gate Persetujuan Manusia (HITL) Aktif untuk Tindakan Remediasi pada %s (INC-%d)", pcName, incID)
		rootCause = "Kebijakan tata kelola AI mewajibkan verifikasi operator (Human-in-the-Loop) sebelum mengeksekusi perubahan pada aset target."
		return
	}

	if evidence != "" && !strings.EqualFold(evidence, "Ingested telemetry anomaly") {
		summary = fmt.Sprintf("Anomali Telemetri (%s) pada %s", flagUpper, pcName)
		rootCause = evidence
		return
	}

	summary = fmt.Sprintf("Deteksi Anomali Sinyal Telemetri (%s) pada %s (INC-%d)", flagUpper, pcName, incID)
	rootCause = "Anomali sinyal telemetri terdeteksi oleh pipeline observabilitas dan dikorelasikan oleh mesin penalaran AI."
	return
}

// GetSmartIncidentStream serves GET /api/incidents/smart_stream and GET /api/smart_stream.
func (h *Handler) GetSmartIncidentStream(c *gin.Context) {
	limit := 50
	if lStr := strings.TrimSpace(c.Query("limit")); lStr != "" {
		if parsed, err := strconv.Atoi(lStr); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	if h.db == nil {
		c.JSON(http.StatusOK, gin.H{
			"status": "success",
			"kpi": gin.H{
				"total":          0,
				"auto_resolved":  0,
				"waiting_hitl":   0,
				"avg_confidence": 0.0,
			},
			"items": []SmartStreamItem{},
		})
		return
	}

	deviceMap := loadSmartDeviceProfiles(h.db)
	verifiedIncidents := loadVerifiedIncidentIDs(h.db)
	items, seenKeys := collectCoreIncidentStreamItems(h.db, deviceMap, verifiedIncidents)
	items = appendFleetIncidentStreamItems(h.db, deviceMap, items)
	_ = seenKeys

	sort.SliceStable(items, func(i, j int) bool {
		return items[i].SortTime.After(items[j].SortTime)
	})

	if len(items) > limit {
		items = items[:limit]
	}

	kpi, _ := buildSmartStreamKPI(items)
	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"kpi":    kpi,
		"items":  items,
	})
}
