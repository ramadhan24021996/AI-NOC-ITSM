package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
)

type agentDiagDevice struct {
	PCName       string `gorm:"column:pc_name"`
	IP           string `gorm:"column:ip"`
	Status       string `gorm:"column:status"`
	HardwareInfo string `gorm:"column:hardware_info"`
}

type agentDiagState struct {
	loc                  *time.Location
	ip                   string
	hwInfo               map[string]interface{}
	liveData             map[string]interface{}
	isLive               bool
	cpuUsage             float64
	ramUsage             float64
	diskUsage            float64
	osVersion            interface{}
	rustdesk             gin.H
	anydesk              gin.H
	networkAdvanced      gin.H
	webs                 []interface{}
	urlHistory           []interface{}
	currentBrowserURL    interface{}
	browserDomains       []string
	latestApps           interface{}
	serviceStatus        map[string]interface{}
	stoppedCritical      []string
	printerInstalledList []interface{}
	recentActivity       []map[string]interface{}
	recentIssues         []interface{}
	usbDevices           []interface{}
}

func queryLiveAgentDiagnostics(ip string) (map[string]interface{}, error) {
	if ip == "" {
		return nil, fmt.Errorf("empty IP address")
	}

	addr := net.JoinHostPort(ip, "10000")
	// Fast Dial Timeout (600ms): Jika port 10000 diblokir firewall/NAT, langsung fallback ke DB Snapshot tanpa membekukan dashboard
	conn, err := net.DialTimeout("tcp", addr, 600*time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(1200 * time.Millisecond))

	secretKey := agentkey.AgentHMACKey()
	if len(secretKey) == 0 {
		return nil, fmt.Errorf("agent command signing key is not configured")
	}

	execID := uuid.NewString()
	payload, err := security.BuildSignedCommandEnvelopeV2(secretKey, "", "DEEP_DIAGNOSTICS", "", execID, map[string]interface{}{})
	if err != nil {
		return nil, err
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	_, err = conn.Write(append(payloadBytes, '\n'))
	if err != nil {
		return nil, err
	}

	reader := bufio.NewReader(conn)
	respBytes, err := reader.ReadBytes('\n')
	if err != nil && len(respBytes) == 0 {
		return nil, err
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(respBytes, &resp); err != nil {
		return nil, err
	}

	return resp, nil
}

// GetAgentDeepDiagnostics fetches device processes, network & print diagnostic info dynamically.
func (h *Handler) GetAgentDeepDiagnostics(c *gin.Context) {
	device := c.Param("device")
	fd, ip, hwInfo := h.loadDeviceAndHardwareInfo(device)
	liveData, isLive := h.loadLiveAgentSnapshot(device, ip)

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.Local
	}

	st := &agentDiagState{
		loc:             loc,
		ip:              ip,
		hwInfo:          hwInfo,
		liveData:        liveData,
		isLive:          isLive,
		rustdesk:        gin.H{"id": "---", "running": false},
		anydesk:         gin.H{"id": "---", "running": false},
		networkAdvanced: gin.H{},
	}

	h.collectTelemetryAndBrowser(device, st)
	normalizeBrowserHistoryAndDomains(device, st)
	h.consolidateNetworkAndServices(device, st)
	populateRemoteToolIDs(device, st)
	h.collectUSBAndRecentActivity(device, st)

	dataSource := "db_snapshot"
	if st.isLive {
		dataSource = "live_agent"
	} else if fd.Status == "ACTIVE" || fd.Status == "ONLINE" {
		dataSource = "db_snapshot"
	}

	c.JSON(http.StatusOK, gin.H{
		"device":   fd.PCName,
		"ip":       st.ip,
		"status":   fd.Status,
		"hardware": st.hwInfo,
		"agent_data": gin.H{
			"cpu_usage":                 st.cpuUsage,
			"ram_usage":                 st.ramUsage,
			"disk_usage":                st.diskUsage,
			"os_version":                st.osVersion,
			"agent_version":             st.hwInfo["agent_version"],
			"agent_build":               st.hwInfo["agent_build"],
			"bitlocker":                 st.hwInfo["bitlocker"],
			"firewall":                  st.hwInfo["firewall"],
			"apps":                      st.latestApps,
			"network_advanced":          st.networkAdvanced,
			"webs":                      st.webs,
			"printers":                  gin.H{"installed_list": st.printerInstalledList},
			"usb_devices":               st.usbDevices,
			"browser_url_history_10min": st.urlHistory,
			"current_browser_url":       st.currentBrowserURL,
			"browser_domains":           st.browserDomains,
			"service_status":            st.serviceStatus,
			"stopped_critical":          st.stoppedCritical,
			"rustdesk":                  st.rustdesk,
			"anydesk":                   st.anydesk,
			"recent_activity":           st.recentActivity,
			"recent_issues":             st.recentIssues,
			"data_source":               dataSource,
			"updated_at":                time.Now().In(st.loc).Format("15:04:05"),
		},
		"incidents": []interface{}{},
	})
}

func (h *Handler) loadDeviceAndHardwareInfo(device string) (agentDiagDevice, string, map[string]interface{}) {
	var fd agentDiagDevice
	if h.db != nil {
		if err := h.db.Table("fleet_devices").Where("LOWER(pc_name) = LOWER(?) OR LOWER(ip) = LOWER(?)", device, device).First(&fd).Error; err != nil {
			fd = agentDiagDevice{PCName: device, Status: "ONLINE"}
		}
	} else {
		fd = agentDiagDevice{PCName: device, Status: "ONLINE"}
	}

	if fd.IP == "" && h.db != nil {
		var ipRaw struct {
			Metadata string `gorm:"column:metadata"`
		}
		h.db.Raw("SELECT metadata FROM telemetry_logs WHERE LOWER(device_name) = LOWER(?) ORDER BY log_id DESC LIMIT 1", device).Scan(&ipRaw)
		if ipRaw.Metadata != "" {
			var m map[string]interface{}
			if json.Unmarshal([]byte(ipRaw.Metadata), &m) == nil {
				if ipVal, ok := m["ip"].(string); ok && ipVal != "" {
					fd.IP = ipVal
				} else if d, ok := m["data"].(map[string]interface{}); ok {
					if ipVal, ok := d["ip"].(string); ok && ipVal != "" {
						fd.IP = ipVal
					}
				}
			}
		}
	}

	var hwInfo map[string]interface{}
	ip := fd.IP
	if fd.HardwareInfo != "" {
		_ = json.Unmarshal([]byte(fd.HardwareInfo), &hwInfo)
		if hwInfo != nil {
			if netMap, ok := hwInfo["network"].(map[string]interface{}); ok {
				if ipVal, ok := netMap["ip"].(string); ok && ipVal != "" {
					ip = ipVal
				}
			}
		}
	}
	if hwInfo == nil {
		hwInfo = make(map[string]interface{})
	}
	if ip == "" {
		ip = "192.168.1.100"
	}
	return fd, ip, hwInfo
}

func (h *Handler) loadLiveAgentSnapshot(device, ip string) (map[string]interface{}, bool) {
	var liveData map[string]interface{}
	var isLive bool

	if h.rdb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		keysToTry := []string{
			fmt.Sprintf("telemetry:latest:%s", strings.ToLower(device)),
			fmt.Sprintf("agent:telemetry:%s", strings.ToLower(device)),
			fmt.Sprintf("telemetry:latest:%s", strings.ToLower(ip)),
		}
		for _, k := range keysToTry {
			cachedJSON, err := h.rdb.Get(ctx, k).Result()
			if err == nil && cachedJSON != "" {
				var cachedMap map[string]interface{}
				if err := json.Unmarshal([]byte(cachedJSON), &cachedMap); err == nil {
					if d, ok := cachedMap["data"].(map[string]interface{}); ok {
						liveData = d
						isLive = true
						break
					} else if len(cachedMap) > 0 {
						liveData = cachedMap
						isLive = true
						break
					}
				}
			}
		}
		cancel()
	}

	if ip != "" && !isLive {
		liveResp, err := queryLiveAgentDiagnostics(ip)
		if err == nil && liveResp != nil {
			if diag, ok := liveResp["diagnostics"].(map[string]interface{}); ok {
				liveData = diag
				isLive = true
			} else if liveResp["status"] == "success" || liveResp["network"] != nil || liveResp["network_advanced"] != nil {
				liveData = liveResp
				isLive = true
			}
		}
	}
	return liveData, isLive
}
