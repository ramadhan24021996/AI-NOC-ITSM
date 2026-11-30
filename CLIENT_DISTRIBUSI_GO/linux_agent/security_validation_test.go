//go:build linux

package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLinuxAgentCommandHMACAndNoLegacyFallback(t *testing.T) {
	testKey := []byte("linux-agent-test-security-key-2026")
	now := time.Now().Unix()

	cmd := "PING"
	execID := "EXEC-LINUX-1001"
	params := map[string]interface{}{"target": "127.0.0.1"}
	paramsBytes, _ := json.Marshal(params)
	paramsHash := sha256.Sum256(paramsBytes)
	paramsHashHex := hex.EncodeToString(paramsHash[:])

	mac := hmac.New(sha256.New, testKey)
	mac.Write([]byte(fmt.Sprintf("%s:%d:%s:%s", cmd, now, paramsHashHex, execID)))
	validToken := hex.EncodeToString(mac.Sum(nil))

	if ok, msg := verifyCommandHMAC(testKey, cmd, now, execID, params, validToken); !ok {
		t.Fatalf("valid modern signature rejected: %s", msg)
	}

	// Legacy signature cmd:ts must be rejected
	macLegacy := hmac.New(sha256.New, testKey)
	macLegacy.Write([]byte(fmt.Sprintf("%s:%d", cmd, now)))
	legacyToken := hex.EncodeToString(macLegacy.Sum(nil))
	if ok, _ := verifyCommandHMAC(testKey, cmd, now, execID, params, legacyToken); ok {
		t.Fatalf("SECURITY REGRESSION: legacy cmd:ts token accepted by Linux agent")
	}

	// Missing execution_id must be rejected
	if ok, _ := verifyCommandHMAC(testKey, cmd, now, "", params, validToken); ok {
		t.Fatalf("SECURITY REGRESSION: missing execution_id accepted by Linux agent")
	}

	// Expired timestamp > 300s must be rejected
	if ok, _ := verifyCommandHMAC(testKey, cmd, now-350, execID, params, validToken); ok {
		t.Fatalf("SECURITY REGRESSION: expired timestamp accepted by Linux agent")
	}
}

func TestLinuxAgentNoLocalhostAuthBypass(t *testing.T) {
	origKey := securityKey
	securityKey = []byte("linux-agent-test-security-key-2026")
	defer func() { securityKey = origKey }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on loopback: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			handleCommandConnection(conn)
		}
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("failed dialing loopback listener: %v", err)
	}
	defer conn.Close()

	// Unauthenticated command from 127.0.0.1 must now be REJECTED
	_, _ = conn.Write([]byte(`{"command":"GET_STATUS","params":{}}` + "\n"))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("failed reading response: %v", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("invalid json response %q: %v", line, err)
	}
	if resp["status"] != "error" {
		t.Fatalf("SECURITY REGRESSION: unauthenticated 127.0.0.1 command succeeded: %v", resp)
	}
}

func TestLinuxAgentTargetAndServiceValidation(t *testing.T) {
	for _, valid := range []string{"8.8.8.8", "10.20.0.1", "gateway.corp.local", "::1"} {
		if !isValidNetworkTarget(valid) {
			t.Fatalf("expected valid target %q to be accepted", valid)
		}
	}
	for _, bad := range []string{"", "-c 1 127.0.0.1", "--option", "8.8.8.8;id", "$(whoami)", "host name"} {
		if isValidNetworkTarget(bad) {
			t.Fatalf("SECURITY REGRESSION: malicious target %q accepted", bad)
		}
	}
	if !isAllowedLinuxServiceName("cups") || !isAllowedLinuxServiceName("nats-server") {
		t.Fatalf("expected managed services to be allowed")
	}
	if isAllowedLinuxServiceName("evil.service") || isAllowedLinuxServiceName("--help") {
		t.Fatalf("SECURITY REGRESSION: unauthorized service name accepted")
	}
}

func TestLinuxVerifyAndStageOTA_RejectsUnsignedOrHTTP(t *testing.T) {
	if _, err := verifyAndStageOTA(map[string]interface{}{
		"download_url": "https://10.20.0.1/api/fleet/ota/download?platform=linux",
		"sha256":       "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"version":      "v2.1.1-Go",
	}, "/tmp/osi_linux_agent"); err == nil {
		t.Fatalf("SECURITY REGRESSION: unsigned Linux OTA update without ECDSA signature succeeded")
	}
	if _, err := verifyAndStageOTA(map[string]interface{}{
		"download_url": "http://10.20.0.1/api/fleet/ota/download?platform=linux",
		"sha256":       "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"signature":    "ZmFrZQ==",
		"version":      "v2.1.1-Go",
	}, "/tmp/osi_linux_agent"); err == nil {
		t.Fatalf("SECURITY REGRESSION: plaintext HTTP Linux OTA succeeded")
	}
}

func signLinuxCommand(secret []byte, cmd string, ts int64, execID string, params map[string]interface{}) string {
	if params == nil {
		params = map[string]interface{}{}
	}
	paramsBytes, _ := json.Marshal(params)
	paramsHash := sha256.Sum256(paramsBytes)
	paramsHashHex := hex.EncodeToString(paramsHash[:])
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(fmt.Sprintf("%s:%d:%s:%s", cmd, ts, paramsHashHex, execID)))
	return hex.EncodeToString(mac.Sum(nil))
}

func sendCommandOverPipe(t *testing.T, rawLine string) map[string]interface{} {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		handleCommandConnection(serverConn)
	}()
	go func() {
		_, _ = clientConn.Write([]byte(rawLine + "\n"))
	}()
	line, err := bufio.NewReader(clientConn).ReadString('\n')
	_ = clientConn.Close()
	<-done
	if err != nil {
		t.Fatalf("failed reading response: %v", err)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("invalid json response %q: %v", line, err)
	}
	return resp
}

func TestP02_ComprehensiveCommandSecurityMatrix(t *testing.T) {
	origKey := securityKey
	origAgent := agentName
	origCacheDir := cacheDir
	origExec := commandExecutor
	defer func() {
		securityKey = origKey
		agentName = origAgent
		cacheDir = origCacheDir
		commandExecutor = origExec
		resetReplayStoreForTests()
	}()

	testSecret := []byte("p02-linux-agent-secret-never-leak-2026")
	securityKey = testSecret
	agentName = "LINUX-NODE-01"
	cacheDir = t.TempDir()
	resetReplayStoreForTests()

	var execCalls atomic.Int32
	commandExecutor = func(cmd string, params map[string]interface{}) map[string]interface{} {
		execCalls.Add(1)
		if cmd == "PING" {
			return map[string]interface{}{"status": "success", "message": "PONG"}
		}
		return executeAgentCommand(cmd, params)
	}

	now := time.Now().Unix()

	// 5, 6, 7, 8, 9, 12, 13, 14, 19, 20, 23: Security failures must NEVER invoke commandExecutor or leak secrets
	t.Run("SecurityFailuresNeverExecuteOrLeakSecrets", func(t *testing.T) {
		validParams := map[string]interface{}{"target": "10.0.0.1"}
		validTok := signLinuxCommand(testSecret, "PING", now, "EXEC-FAIL-BASE", validParams)

		// 6. Tampered payload (params changed after signing)
		tamperedPayload, _ := json.Marshal(CommandPayload{
			Command: "PING", Params: map[string]interface{}{"target": "10.0.0.2"},
			Timestamp: now, ExecutionID: "EXEC-FAIL-BASE", Token: validTok,
		})
		// 7. Tampered target mismatch between envelope and signed params
		mismatchTok := signLinuxCommand(testSecret, "PING", now, "EXEC-MISMATCH", validParams)
		targetMismatch, _ := json.Marshal(CommandPayload{
			Command: "PING", Target: "10.0.0.99", Params: validParams,
			Timestamp: now, ExecutionID: "EXEC-MISMATCH", Token: mismatchTok,
		})
		// 8. Wrong agent identity
		wrongAgentTok := signLinuxCommand(testSecret, "PING", now, "EXEC-WRONG-AGENT", validParams)
		wrongAgent, _ := json.Marshal(CommandPayload{
			Command: "PING", AgentID: "LINUX-OTHER-99", Params: validParams,
			Timestamp: now, ExecutionID: "EXEC-WRONG-AGENT", Token: wrongAgentTok,
		})
		// 13. Future timestamp outside +300s
		futureTs := now + 360
		futureTok := signLinuxCommand(testSecret, "PING", futureTs, "EXEC-FUTURE", validParams)
		futureReq, _ := json.Marshal(CommandPayload{
			Command: "PING", Params: validParams, Timestamp: futureTs, ExecutionID: "EXEC-FUTURE", Token: futureTok,
		})
		// 14. Legacy cmd:ts signature
		macLeg := hmac.New(sha256.New, testSecret)
		macLeg.Write([]byte(fmt.Sprintf("PING:%d", now)))
		legacyReq, _ := json.Marshal(CommandPayload{
			Command: "PING", Params: validParams, Timestamp: now, ExecutionID: "EXEC-LEGACY", Token: hex.EncodeToString(macLeg.Sum(nil)),
		})
		// 17. Wildcard target rejected before execution
		wildParams := map[string]interface{}{"target": "*"}
		wildTok := signLinuxCommand(testSecret, "PING", now, "EXEC-WILD", wildParams)
		wildReq, _ := json.Marshal(CommandPayload{
			Command: "PING", Params: wildParams, Timestamp: now, ExecutionID: "EXEC-WILD", Token: wildTok,
		})
		// 19. Oversized payload (> 256 KiB)
		oversized := `{"command":"PING","params":{"pad":"` + strings.Repeat("X", maxCommandPayloadBytes+64) + `"}}`

		cases := []struct {
			name string
			raw  string
		}{
			{"invalid_hmac", fmt.Sprintf(`{"command":"PING","params":{},"timestamp":%d,"execution_id":"EXEC-BAD-HMAC","token":"deadbeef"}`, now)},
			{"tampered_payload", string(tamperedPayload)},
			{"target_mismatch", string(targetMismatch)},
			{"wrong_agent_identity", string(wrongAgent)},
			{"missing_execution_id", fmt.Sprintf(`{"command":"PING","params":{},"timestamp":%d,"token":"%s"}`, now, validTok)},
			{"expired_timestamp", fmt.Sprintf(`{"command":"PING","params":{},"timestamp":%d,"execution_id":"EXEC-EXP","token":"%s"}`, now-350, signLinuxCommand(testSecret, "PING", now-350, "EXEC-EXP", nil))},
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

	// 15. Loopback IPv6 (::1) request without valid auth rejected (when IPv6 loopback is available)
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

	// 10 & 21. Valid authorized request succeeds once; duplicate execution_id rejected (including after restart reload)
	t.Run("ValidExecutionAndPersistentReplayProtection", func(t *testing.T) {
		execCalls.Store(0)
		execID := "EXEC-UNIQUE-001"
		params := map[string]interface{}{"agent_id": agentName}
		tok := signLinuxCommand(testSecret, "PING", now, execID, params)
		reqBytes, _ := json.Marshal(CommandPayload{
			Command: "PING", AgentID: agentName, Params: params, Timestamp: now, ExecutionID: execID, Token: tok,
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

	// 11. Concurrent replay race: only 1 of 8 simultaneous identical execution_ids may execute
	t.Run("ConcurrentReplayRejectedAtomically", func(t *testing.T) {
		resetReplayStoreForTests()
		var concurrentCount atomic.Int32
		commandExecutor = func(cmd string, params map[string]interface{}) map[string]interface{} {
			concurrentCount.Add(1)
			time.Sleep(40 * time.Millisecond)
			return map[string]interface{}{"status": "success", "message": "PONG"}
		}

		execID := "EXEC-RACE-001"
		tok := signLinuxCommand(testSecret, "PING", now, execID, map[string]interface{}{})
		reqBytes, _ := json.Marshal(CommandPayload{
			Command: "PING", Params: map[string]interface{}{}, Timestamp: now, ExecutionID: execID, Token: tok,
		})

		const workers = 8
		var wg sync.WaitGroup
		var successes atomic.Int32
		var rejections atomic.Int32
		startCh := make(chan struct{})

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				resp := sendCommandOverPipe(t, string(reqBytes))
				if resp["status"] == "success" {
					successes.Add(1)
				} else {
					rejections.Add(1)
				}
			}()
		}
		close(startCh)
		wg.Wait()

		if concurrentCount.Load() != 1 || successes.Load() != 1 || rejections.Load() != workers-1 {
			t.Fatalf("SECURITY REGRESSION: concurrent replay race failed (execs=%d, ok=%d, rejected=%d)",
				concurrentCount.Load(), successes.Load(), rejections.Load())
		}
	})

	// 16. Unknown command and raw shell commands rejected even with valid HMAC
	t.Run("UnknownAndShellCommandsRejected", func(t *testing.T) {
		commandExecutor = executeAgentCommand
		for idx, badCmd := range []string{"ARBITRARY_UNKNOWN_CMD", "CMD", "BASH", "POWERSHELL"} {
			execID := fmt.Sprintf("EXEC-BADCMD-%d", idx)
			tok := signLinuxCommand(testSecret, badCmd, now, execID, map[string]interface{}{})
			reqBytes, _ := json.Marshal(CommandPayload{
				Command: badCmd, Params: map[string]interface{}{}, Timestamp: now, ExecutionID: execID, Token: tok,
			})
			resp := sendCommandOverPipe(t, string(reqBytes))
			if resp["status"] != "error" {
				t.Fatalf("SECURITY REGRESSION: disallowed command %q returned %v", badCmd, resp)
			}
		}
	})
}
