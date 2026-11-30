//go:build linux

package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func initLinuxSecurityMatrixTestEnv(t *testing.T) (int64, func()) {
	t.Helper()
	origKey := securityKey
	origAgent := agentName
	origCacheDir := cacheDir
	origExec := commandExecutor
	securityKey = []byte("p02-linux-agent-secret-never-leak-2026")
	agentName = "LINUX-NODE-01"
	cacheDir = t.TempDir()
	resetReplayStoreForTests()
	return time.Now().Unix(), func() {
		securityKey = origKey
		agentName = origAgent
		cacheDir = origCacheDir
		commandExecutor = origExec
		resetReplayStoreForTests()
	}
}

func TestP02_CommandSecurityAndReplayMatrix(t *testing.T) {
	now, cleanup := initLinuxSecurityMatrixTestEnv(t)
	defer cleanup()
	testSecret := securityKey
	var execCalls atomic.Int32
	commandExecutor = func(cmd string, params map[string]interface{}) map[string]interface{} {
		execCalls.Add(1)
		if cmd == "PING" {
			return map[string]interface{}{"status": "success", "message": "PONG"}
		}
		return executeAgentCommand(cmd, params)
	}
	t.Run("SecurityFailuresNeverExecuteOrLeakSecrets", func(t *testing.T) {
		validParams := map[string]interface{}{"target": "10.0.0.1"}
		validTok := signLinuxCommandV2(t, testSecret, agentName, "PING", "10.0.0.1", now, "EXEC-FAIL-BASE", validParams)

		// Tampered payload (params changed after signing)
		tamperedPayload, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Target:          "10.0.0.1",
			Params:          map[string]interface{}{"target": "10.0.0.2"},
			Timestamp:       now,
			ExecutionID:     "EXEC-FAIL-BASE",
			Token:           validTok,
		})
		// Stripped AgentID after signing (F-01)
		strippedAgentPayload, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         "",
			Target:          "10.0.0.1",
			Params:          validParams,
			Timestamp:       now,
			ExecutionID:     "EXEC-FAIL-BASE",
			Token:           validTok,
		})
		// Tampered outer Target mismatch between envelope and signed params
		mismatchTok := signLinuxCommandV2(t, testSecret, agentName, "PING", "10.0.0.99", now, "EXEC-MISMATCH", validParams)
		targetMismatch, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Target:          "10.0.0.99",
			Params:          validParams,
			Timestamp:       now,
			ExecutionID:     "EXEC-MISMATCH",
			Token:           mismatchTok,
		})
		// Wrong agent identity
		wrongAgentTok := signLinuxCommandV2(t, testSecret, "LINUX-OTHER-99", "PING", "", now, "EXEC-WRONG-AGENT", validParams)
		wrongAgent, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         "LINUX-OTHER-99",
			Params:          validParams,
			Timestamp:       now,
			ExecutionID:     "EXEC-WRONG-AGENT",
			Token:           wrongAgentTok,
		})
		// Future timestamp outside +300s
		futureTs := now + 360
		futureTok := signLinuxCommandV2(t, testSecret, agentName, "PING", "", futureTs, "EXEC-FUTURE", validParams)
		futureReq, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          validParams,
			Timestamp:       futureTs,
			ExecutionID:     "EXEC-FUTURE",
			Token:           futureTok,
		})
		// Legacy cmd:ts signature
		macLeg := hmac.New(sha256.New, testSecret)
		macLeg.Write([]byte(fmt.Sprintf("PING:%d", now)))
		legacyReq, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          validParams,
			Timestamp:       now,
			ExecutionID:     "EXEC-LEGACY",
			Token:           hex.EncodeToString(macLeg.Sum(nil)),
		})
		// Wildcard target rejected before execution
		wildParams := map[string]interface{}{"target": "*"}
		wildTok := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, "EXEC-WILD", wildParams)
		wildReq, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          wildParams,
			Timestamp:       now,
			ExecutionID:     "EXEC-WILD",
			Token:           wildTok,
		})
		// Oversized payload (> 256 KiB)
		oversized := `{"protocol_version":"v2","command":"PING","params":{"pad":"` + strings.Repeat("X", maxCommandPayloadBytes+64) + `"}}`

		cases := []struct {
			name string
			raw  string
		}{
			{"invalid_hmac", fmt.Sprintf(`{"protocol_version":"v2","command":"PING","params":{},"timestamp":%d,"execution_id":"EXEC-BAD-HMAC","token":"deadbeef"}`, now)},
			{"tampered_payload", string(tamperedPayload)},
			{"stripped_agent_id", string(strippedAgentPayload)},
			{"target_mismatch", string(targetMismatch)},
			{"wrong_agent_identity", string(wrongAgent)},
			{"missing_execution_id", fmt.Sprintf(`{"protocol_version":"v2","command":"PING","params":{},"timestamp":%d,"token":"%s"}`, now, validTok)},
			{"expired_timestamp", fmt.Sprintf(`{"protocol_version":"v2","command":"PING","agent_id":%q,"params":{},"timestamp":%d,"execution_id":"EXEC-EXP","token":"%s"}`, agentName, now-350, signLinuxCommandV2(t, testSecret, agentName, "PING", "", now-350, "EXEC-EXP", nil))},
			{"future_timestamp", string(futureReq)},
			{"legacy_signature", string(legacyReq)},
			{"wildcard_target", string(wildReq)},
			{"oversized_payload", oversized},
		}

		for _, tc := range cases {
			resp := sendCommandOverPipe(t, tc.raw)
			if resp["status"] != "error" {
				t.Fatalf("case %s expected status=error, got %v", tc.name, resp)
			}
			rawResp, _ := json.Marshal(resp)
			if strings.Contains(string(rawResp), string(testSecret)) || strings.Contains(string(rawResp), validTok) {
				t.Fatalf("SECURITY REGRESSION (%s): response leaked secret or valid signature", tc.name)
			}
		}

		if execCalls.Load() != 0 {
			t.Fatalf("SECURITY REGRESSION: commandExecutor invoked %d times on rejected requests", execCalls.Load())
		}
	})

	// Loopback IPv6 (::1) request without valid auth rejected (when IPv6 loopback is available)
	t.Run("IPv6LoopbackNoAuthBypass", func(t *testing.T) {
		ln, err := net.Listen("tcp", "[::1]:0")
		if err != nil {
			t.Skipf("IPv6 loopback unavailable in this environment: %v", err)
		}
		defer ln.Close()
		go func() {
			if c, e := ln.Accept(); e == nil {
				handleCommandConnection(c)
			}
		}()
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatalf("dial [::1] failed: %v", err)
		}
		defer c.Close()
		_, _ = c.Write([]byte(`{"command":"GET_STATUS","params":{}}` + "\n"))
		line, _ := bufio.NewReader(c).ReadString('\n')
		if !strings.Contains(line, `"status":"error"`) {
			t.Fatalf("SECURITY REGRESSION: unauthenticated ::1 command succeeded: %s", line)
		}
	})

	// Valid authorized request succeeds once; duplicate execution_id rejected (including after restart reload)
	t.Run("ValidExecutionAndPersistentReplayProtection", func(t *testing.T) {
		execCalls.Store(0)
		execID := "EXEC-UNIQUE-001"
		params := map[string]interface{}{"agent_id": agentName}
		tok := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, execID, params)
		reqBytes, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          params,
			Timestamp:       now,
			ExecutionID:     execID,
			Token:           tok,
		})

		resp1 := sendCommandOverPipe(t, string(reqBytes))
		if resp1["status"] != "success" || resp1["attestation"] == nil {
			t.Fatalf("expected valid signed request to succeed with attestation, got: %v", resp1)
		}
		if execCalls.Load() != 1 {
			t.Fatalf("expected 1 execution, got %d", execCalls.Load())
		}

		// Immediate duplicate replay rejected
		resp2 := sendCommandOverPipe(t, string(reqBytes))
		if resp2["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION: duplicate execution_id accepted: %v", resp2)
		}
		if execCalls.Load() != 1 {
			t.Fatalf("SECURITY REGRESSION: duplicate execution_id re-executed command (%d calls)", execCalls.Load())
		}

		// Simulate agent restart: wipe memory store and reload from disk
		resetReplayStoreForTests()
		loadDurableReplayStore()
		resp3 := sendCommandOverPipe(t, string(reqBytes))
		if resp3["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION: post-restart replay of persisted execution_id succeeded: %v", resp3)
		}
		if execCalls.Load() != 1 {
			t.Fatalf("SECURITY REGRESSION: post-restart replay re-executed command")
		}
	})

}
