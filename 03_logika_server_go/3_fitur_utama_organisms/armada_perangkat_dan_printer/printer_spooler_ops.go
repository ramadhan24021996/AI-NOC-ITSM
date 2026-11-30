package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/agentkey"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ClearPrinterQueue clears spooler jobs on targeted printer (acknowledged in DB and executed via agent/NATS/system).
func (h *Handler) ClearPrinterQueue(c *gin.Context) {
	var rawReq struct {
		PrinterID   interface{} `json:"printer_id"`
		PCName      string      `json:"pc_name"`
		Host        string      `json:"host"`
		Target      string      `json:"target"`
		DeviceName  string      `json:"device_name"`
		PrinterName string      `json:"printer_name"`
		Printer     string      `json:"printer"`
	}

	if err := c.ShouldBindJSON(&rawReq); err != nil && err.Error() != "EOF" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "Invalid request JSON: " + err.Error()})
		return
	}

	// 1. Resolve PrinterID
	printerID := 0
	switch v := rawReq.PrinterID.(type) {
	case float64:
		printerID = int(v)
	case int:
		printerID = v
	case int64:
		printerID = int(v)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			printerID = parsed
		}
	}

	// 2. Normalize pcName and printerName
	pcName := strings.TrimSpace(rawReq.PCName)
	if pcName == "" {
		pcName = strings.TrimSpace(rawReq.Host)
	}
	if pcName == "" {
		pcName = strings.TrimSpace(rawReq.Target)
	}
	if pcName == "" {
		pcName = strings.TrimSpace(rawReq.DeviceName)
	}

	printerName := strings.TrimSpace(rawReq.PrinterName)
	if printerName == "" {
		printerName = strings.TrimSpace(rawReq.Printer)
	}

	// 3. Database lookup and validation
	type FleetPrinterRecord struct {
		PrinterID int    `gorm:"column:printer_id"`
		PCName    string `gorm:"column:pc_name"`
		Name      string `gorm:"column:name"`
		IP        string `gorm:"column:ip"`
	}

	var printerRecord FleetPrinterRecord
	foundInDB := false

	if h.db != nil {
		if printerID > 0 {
			if err := h.db.Table("fleet_printers").Where("printer_id = ?", printerID).First(&printerRecord).Error; err == nil {
				foundInDB = true
			}
		}
		if !foundInDB && printerName != "" {
			if err := h.db.Table("fleet_printers").Where("name = ?", printerName).First(&printerRecord).Error; err == nil {
				foundInDB = true
			}
		}
		if !foundInDB && pcName != "" {
			if err := h.db.Table("fleet_printers").Where("pc_name = ?", pcName).First(&printerRecord).Error; err == nil {
				foundInDB = true
			}
		}
	}

	if foundInDB {
		if printerID <= 0 {
			printerID = printerRecord.PrinterID
		}
		if pcName == "" {
			pcName = printerRecord.PCName
		}
		if printerName == "" {
			printerName = printerRecord.Name
		}
	}

	// If we still have no printer identifier and no PC target, fail fast with explicit error instead of fake success
	if printerID <= 0 && pcName == "" && printerName == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "Printer queue clear failed: missing valid printer_id, pc_name, or printer_name",
		})
		return
	}

	// 4. Update Database (fleet_printers) if database exists
	dbUpdated := false
	if h.db != nil {
		if printerID > 0 {
			res := h.db.Exec("UPDATE fleet_printers SET queue_count = 0, status = 'ONLINE', error_msg = '', updated_at = NOW() WHERE printer_id = ?", printerID)
			if res.Error == nil {
				dbUpdated = true
			}
		} else if printerName != "" {
			res := h.db.Exec("UPDATE fleet_printers SET queue_count = 0, status = 'ONLINE', error_msg = '', updated_at = NOW() WHERE name = ?", printerName)
			if res.Error == nil {
				dbUpdated = true
			}
		} else if pcName != "" {
			res := h.db.Exec("UPDATE fleet_printers SET queue_count = 0, status = 'ONLINE', error_msg = '', updated_at = NOW() WHERE pc_name = ?", pcName)
			if res.Error == nil {
				dbUpdated = true
			}
		}
	}

	// 5. Execution & Agent Dispatch
	// Attempt A: Direct TCP Agent Command Dispatch if PC IP can be found
	agentExecuted := false
	var agentMsg string

	targetIP := printerRecord.IP
	if targetIP == "" && pcName != "" && h.db != nil {
		type FleetDeviceRec struct {
			IP           string `gorm:"column:ip"`
			HardwareInfo string `gorm:"column:hardware_info"`
		}
		var fd FleetDeviceRec
		if err := h.db.Table("fleet_devices").Where("pc_name = ?", pcName).First(&fd).Error; err == nil {
			targetIP = fd.IP
			if targetIP == "" && fd.HardwareInfo != "" {
				var hwInfo map[string]interface{}
				if err := json.Unmarshal([]byte(fd.HardwareInfo), &hwInfo); err == nil {
					if ipVal, ok := hwInfo["ip"].(string); ok {
						targetIP = ipVal
					}
				}
			}
		}
	}

	if targetIP != "" {
		secretKey := agentkey.AgentHMACKey()
		if len(secretKey) > 0 {
			execID := uuid.NewString()
			cmdParams := map[string]interface{}{
				"printer_name": printerName,
				"printer_id":   printerID,
			}
			payloadStruct, signErr := security.BuildSignedCommandEnvelopeV2(secretKey, pcName, "CLEAR_SPOOLER", "", execID, cmdParams)
			if signErr == nil {
				addr := net.JoinHostPort(targetIP, "10000")
				conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
				if err == nil {
					defer conn.Close()
					payloadBytes, _ := json.Marshal(payloadStruct)
					_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
					if _, wErr := conn.Write(append(payloadBytes, '\n')); wErr == nil {
						reader := bufio.NewReader(conn)
						if respBytes, rErr := reader.ReadBytes('\n'); rErr == nil {
							var resp map[string]interface{}
							if jErr := json.Unmarshal(respBytes, &resp); jErr == nil {
								agentExecuted = true
								if msg, ok := resp["message"].(string); ok {
									agentMsg = msg
								} else {
									agentMsg = "Cleared via TCP agent daemon"
								}
							}
						}
					}
				}
			}
		}
	}

	// Attempt B: NATS Publish Broadcast to Agent
	natsDispatched := false
	if h.natsConn != nil && pcName != "" {
		payload, _ := json.Marshal(gin.H{
			"action":       "CLEAR_SPOOLER",
			"target":       pcName,
			"printer_name": printerName,
			"printer_id":   printerID,
			"timestamp":    time.Now().Format(time.RFC3339),
		})
		if err := h.natsConn.Publish("agent.command."+pcName, payload); err == nil {
			natsDispatched = true
			_ = h.natsConn.Publish("remediation.execution", payload)
		}
	}

	// Attempt C: Local System Cleanup if local host is target or fallback applies
	localExecuted := false
	if !agentExecuted && (pcName == "" || strings.EqualFold(pcName, "localhost") || strings.EqualFold(pcName, "127.0.0.1")) {
		if _, err := exec.LookPath("cancel"); err == nil {
			out, err := exec.Command("cancel", "-a").CombinedOutput()
			if err == nil {
				localExecuted = true
				agentMsg = "Local CUPS queue cancelled: " + strings.TrimSpace(string(out))
			}
		} else if _, err := exec.LookPath("lprm"); err == nil {
			out, err := exec.Command("lprm", "-").CombinedOutput()
			if err == nil {
				localExecuted = true
				agentMsg = "Local LPR queue cleared: " + strings.TrimSpace(string(out))
			}
		}
	}

	// 6. Return response reflecting actual execution outcome
	msg := agentMsg
	if msg == "" {
		if agentExecuted {
			msg = "Spooler queue cleared via Agent TCP connection"
		} else if natsDispatched {
			msg = fmt.Sprintf("Spooler clear command ('CLEAR_SPOOLER') published via NATS for %s", pcName)
		} else if localExecuted {
			msg = "Spooler queue cleared via local system print command"
		} else if dbUpdated {
			msg = fmt.Sprintf("Printer queue count reset to 0 in database for printer_id=%d", printerID)
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"error":   "Failed to clear spooler queue: agent unreachable, NATS unavailable, and DB update failed",
			})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"status":         "success",
		"message":        msg,
		"printer_id":     printerID,
		"pc_name":        pcName,
		"printer_name":   printerName,
		"agent_executed": agentExecuted,
		"nats_sent":      natsDispatched,
		"db_updated":     dbUpdated,
	})
}
