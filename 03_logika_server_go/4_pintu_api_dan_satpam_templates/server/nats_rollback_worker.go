package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"gorm.io/gorm"

	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
)

func subscribeNatsRemediationRollback(dbConn *gorm.DB) {
	_, _ = dashboardNatsConn.QueueSubscribe("remediation.rollback", "dashboard-remediation-group", func(m *nats.Msg) {
		type RollbackMessage struct {
			IncidentID   interface{}            `json:"incident_id"`
			TargetAction string                 `json:"target_action"`
			RestoreState map[string]interface{} `json:"restore_state"`
		}

		var p RollbackMessage
		if err := json.Unmarshal(m.Data, &p); err != nil {
			return
		}

		incID := 0
		switch v := p.IncidentID.(type) {
		case float64:
			incID = int(v)
		case int:
			incID = v
		case int64:
			incID = int(v)
		case string:
			incID, _ = strconv.Atoi(v)
		}

		var targetPC string
		dbConn.Raw("SELECT pc_name FROM fleet_incidents WHERE incident_id = ?", incID).Scan(&targetPC)
		if targetPC == "" {
			dbConn.Raw("SELECT COALESCE(pc_name, device_name, '') FROM incidents WHERE incident_id = ? OR id = ?", incID, incID).Scan(&targetPC)
		}
		if targetPC == "" {
			return
		}

		var targetIP string
		if dashboardRedisClient != nil {
			targetIP, _ = dashboardRedisClient.Get(dashboardCtx, fmt.Sprintf("agent_registry:ip:%s", targetPC)).Result()
		}
		if targetIP == "" {
			dbConn.Raw("SELECT COALESCE(ip, '') FROM fleet_devices WHERE LOWER(pc_name) = LOWER(?) LIMIT 1", targetPC).Scan(&targetIP)
		}
		if targetIP == "" {
			dbConn.Raw("SELECT COALESCE(ip, '') FROM devices WHERE LOWER(name) = LOWER(?) LIMIT 1", targetPC).Scan(&targetIP)
		}

		secretKey := resolveAgentSigningKey()
		if len(secretKey) == 0 {
			fmt.Printf("[NATS ROLLBACK SECURITY] Aborting ROLLBACK for %s: agent signing key is not configured\n", targetPC)
			return
		}
		rollbackParams := map[string]interface{}{
			"target_action": p.TargetAction,
			"restore_state": p.RestoreState,
		}
		agentCmd, signErr := security.BuildSignedCommandEnvelopeV2(secretKey, targetPC, "ROLLBACK", "", uuid.NewString(), rollbackParams)
		if signErr != nil {
			fmt.Printf("[NATS ROLLBACK SECURITY] Failed signing ROLLBACK for %s: %v\n", targetPC, signErr)
			return
		}
		agentCmdBytes, _ := json.Marshal(agentCmd)

		if targetIP != "" {
			go func(ip string, cmdBytes []byte) {
				for _, port := range []int{10000, 10001} {
					conn, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", ip, port), 4*time.Second)
					if err == nil {
						_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
						_, _ = conn.Write(append(cmdBytes, '\n'))
						reader := bufio.NewReader(conn)
						_, _ = reader.ReadBytes('\n')
						_ = conn.Close()
						break
					}
				}
			}(targetIP, agentCmdBytes)
		}
	})
}
