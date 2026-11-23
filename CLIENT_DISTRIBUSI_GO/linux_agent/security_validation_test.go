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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go_incident_analysis/SERVER/go_core/security"
)

func signLinuxCommandV2(t *testing.T, secret []byte, agentID, cmd, target string, ts int64, execID string, params map[string]interface{}) string {
	t.Helper()
	if params == nil {
		params = map[string]interface{}{}
	}
	sig, err := security.ComputeCommandHMACV2(secret, security.CommandProtocolVersionV2, agentID, cmd, target, ts, execID, params)
	if err != nil {
		t.Fatalf("ComputeCommandHMACV2 failed: %v", err)
	}
	return sig
}

func TestLinuxAgentCommandHMACV2AndNoLegacyFallback(t *testing.T) {
	testKey := []byte("linux-agent-test-security-key-2026")
	now := time.Now().Unix()

	cmd := "PING"
	agentID := "LINUX-NODE-01"
	target := "127.0.0.1"
	execID := "EXEC-LINUX-1001"
	params := map[string]interface{}{"target": target}
	validToken := signLinuxCommandV2(t, testKey, agentID, cmd, target, now, execID, params)

	validPayload := CommandPayload{
		ProtocolVersion: security.CommandProtocolVersionV2,
		Command:         cmd,
		AgentID:         agentID,
		Target:          target,
		Params:          params,
		Timestamp:       now,
		ExecutionID:     execID,
		Token:           validToken,
	}
	if ok, msg := verifyCommandHMAC(testKey, validPayload); !ok {
		t.Fatalf("valid canonical v2 signature rejected: %s", msg)
	}

	// F-01: Stripping AgentID after signing must be rejected
	strippedAgent := validPayload
	strippedAgent.AgentID = ""
	if ok, _ := verifyCommandHMAC(testKey, strippedAgent); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): stripped AgentID accepted")
	}

	// F-01: Modifying outer Target after signing must be rejected
	modifiedTarget := validPayload
	modifiedTarget.Target = "10.0.0.99"
	if ok, _ := verifyCommandHMAC(testKey, modifiedTarget); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): modified outer Target accepted")
	}

	// F-01: Missing or v1 protocol_version must be rejected
	missingVer := validPayload
	missingVer.ProtocolVersion = ""
	if ok, _ := verifyCommandHMAC(testKey, missingVer); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): missing protocol_version accepted")
	}
	v1Ver := validPayload
	v1Ver.ProtocolVersion = "v1"
	if ok, _ := verifyCommandHMAC(testKey, v1Ver); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): v1 protocol_version accepted")
	}

	// F-01: Legacy v1 signature (cmd:ts:paramsHash:execID) must be rejected
	paramsBytes, _ := json.Marshal(params)
	paramsHash := sha256.Sum256(paramsBytes)
	macV1 := hmac.New(sha256.New, testKey)
	macV1.Write([]byte(fmt.Sprintf("%s:%d:%s:%s", cmd, now, hex.EncodeToString(paramsHash[:]), execID)))
	v1Payload := validPayload
	v1Payload.Token = hex.EncodeToString(macV1.Sum(nil))
	if ok, _ := verifyCommandHMAC(testKey, v1Payload); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): legacy v1 cmd:ts:paramsHash:execID token accepted")
	}

	// Legacy signature cmd:ts must be rejected
	macLegacy := hmac.New(sha256.New, testKey)
	macLegacy.Write([]byte(fmt.Sprintf("%s:%d", cmd, now)))
	legacyPayload := validPayload
	legacyPayload.Token = hex.EncodeToString(macLegacy.Sum(nil))
	if ok, _ := verifyCommandHMAC(testKey, legacyPayload); ok {
		t.Fatalf("SECURITY REGRESSION: legacy cmd:ts token accepted by Linux agent")
	}

	// Missing execution_id must be rejected
	noExec := validPayload
	noExec.ExecutionID = ""
	if ok, _ := verifyCommandHMAC(testKey, noExec); ok {
		t.Fatalf("SECURITY REGRESSION: missing execution_id accepted by Linux agent")
	}

	// F-01: Colon or pipe in execution_id must be rejected
	badExec := validPayload
	badExec.ExecutionID = "EXEC:BAD:ID"
	if ok, _ := verifyCommandHMAC(testKey, badExec); ok {
		t.Fatalf("SECURITY REGRESSION (F-01): delimiter in execution_id accepted")
	}

	// Expired timestamp > 300s must be rejected
	expiredPayload := validPayload
	expiredPayload.Timestamp = now - 350
	if ok, _ := verifyCommandHMAC(testKey, expiredPayload); ok {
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

	// Security failures must NEVER invoke commandExecutor or leak secrets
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

	// Concurrent replay race: only 1 of 8 simultaneous identical execution_ids may execute
	t.Run("ConcurrentReplayRejectedAtomically", func(t *testing.T) {
		cacheDir = t.TempDir()
		resetReplayStoreForTests()
		var concurrentCount atomic.Int32
		commandExecutor = func(cmd string, params map[string]interface{}) map[string]interface{} {
			concurrentCount.Add(1)
			time.Sleep(40 * time.Millisecond)
			return map[string]interface{}{"status": "success", "message": "PONG"}
		}

		execID := "EXEC-RACE-001"
		tok := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, execID, map[string]interface{}{})
		reqBytes, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          map[string]interface{}{},
			Timestamp:       now,
			ExecutionID:     execID,
			Token:           tok,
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

	// F-02: Durable replay store fail-closed guarantees
	t.Run("ReplayStoreFailClosedOnCorruptionSymlinkReadOnlyAndSaturation", func(t *testing.T) {
		var f02ExecCalls atomic.Int32
		commandExecutor = func(cmd string, params map[string]interface{}) map[string]interface{} {
			f02ExecCalls.Add(1)
			return map[string]interface{}{"status": "success", "message": "PONG"}
		}

		// (a) Corrupted replay_store.json fails closed
		corruptDir := t.TempDir()
		cacheDir = corruptDir
		if err := os.WriteFile(filepath.Join(corruptDir, "replay_store.json"), []byte("{not-valid-json"), 0600); err != nil {
			t.Fatal(err)
		}
		resetReplayStoreForTests()
		loadDurableReplayStore()
		tokCorrupt := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, "EXEC-F02-CORRUPT", map[string]interface{}{})
		reqCorrupt, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          map[string]interface{}{},
			Timestamp:       now,
			ExecutionID:     "EXEC-F02-CORRUPT",
			Token:           tokCorrupt,
		})
		respCorrupt := sendCommandOverPipe(t, string(reqCorrupt))
		if respCorrupt["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION (F-02): corrupted replay store did not fail closed: %v", respCorrupt)
		}

		// (b) Symlink replay_store.json fails closed
		symDir := t.TempDir()
		cacheDir = symDir
		targetFile := filepath.Join(symDir, "real.json")
		if err := os.WriteFile(targetFile, []byte(`{"OLD":1}`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(targetFile, filepath.Join(symDir, "replay_store.json")); err != nil {
			t.Fatal(err)
		}
		resetReplayStoreForTests()
		loadDurableReplayStore()
		tokSym := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, "EXEC-F02-SYMLINK", map[string]interface{}{})
		reqSym, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          map[string]interface{}{},
			Timestamp:       now,
			ExecutionID:     "EXEC-F02-SYMLINK",
			Token:           tokSym,
		})
		respSym := sendCommandOverPipe(t, string(reqSym))
		if respSym["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION (F-02): symlink replay store did not fail closed: %v", respSym)
		}

		// (c) Unwritable cacheDir (e.g., cacheDir path is a regular file) fails closed on persist
		fileAsDir := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(fileAsDir, []byte("block"), 0600); err != nil {
			t.Fatal(err)
		}
		cacheDir = fileAsDir
		resetReplayStoreForTests()
		tokRO := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, "EXEC-F02-RO", map[string]interface{}{})
		reqRO, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          map[string]interface{}{},
			Timestamp:       now,
			ExecutionID:     "EXEC-F02-RO",
			Token:           tokRO,
		})
		respRO := sendCommandOverPipe(t, string(reqRO))
		if respRO["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION (F-02): unwritable replay store did not fail closed: %v", respRO)
		}

		// (d) Saturated replay store with >= maxReplayEntries active (<300s) entries fails closed without eviction
		satDir := t.TempDir()
		cacheDir = satDir
		resetReplayStoreForTests()
		replayStoreMu.Lock()
		for i := 0; i < maxReplayEntries; i++ {
			executedReplayMap[fmt.Sprintf("ACTIVE-%04d", i)] = now - 10
		}
		replayStoreMu.Unlock()

		tokSat := signLinuxCommandV2(t, testSecret, agentName, "PING", "", now, "EXEC-F02-SATURATED", map[string]interface{}{})
		reqSat, _ := json.Marshal(CommandPayload{
			ProtocolVersion: security.CommandProtocolVersionV2,
			Command:         "PING",
			AgentID:         agentName,
			Params:          map[string]interface{}{},
			Timestamp:       now,
			ExecutionID:     "EXEC-F02-SATURATED",
			Token:           tokSat,
		})
		respSat := sendCommandOverPipe(t, string(reqSat))
		if respSat["status"] != "error" {
			t.Fatalf("SECURITY REGRESSION (F-02): saturated active replay store did not fail closed: %v", respSat)
		}
		// Ensure ACTIVE-0000 was NOT evicted
		replayStoreMu.Lock()
		_, stillPresent := executedReplayMap["ACTIVE-0000"]
		replayStoreMu.Unlock()
		if !stillPresent {
			t.Fatalf("SECURITY REGRESSION (F-02): active replay window entry was evicted under saturation")
		}

		if f02ExecCalls.Load() != 0 {
			t.Fatalf("SECURITY REGRESSION (F-02): commandExecutor invoked %d times during fail-closed replay store states", f02ExecCalls.Load())
		}
	})

	// Unknown command and raw shell commands rejected even with valid HMAC
	t.Run("UnknownAndShellCommandsRejected", func(t *testing.T) {
		cacheDir = t.TempDir()
		resetReplayStoreForTests()
		commandExecutor = executeAgentCommand
		for idx, badCmd := range []string{"ARBITRARY_UNKNOWN_CMD", "CMD", "BASH", "POWERSHELL"} {
			execID := fmt.Sprintf("EXEC-BADCMD-%d", idx)
			tok := signLinuxCommandV2(t, testSecret, agentName, badCmd, "", now, execID, map[string]interface{}{})
			reqBytes, _ := json.Marshal(CommandPayload{
				ProtocolVersion: security.CommandProtocolVersionV2,
				Command:         badCmd,
				AgentID:         agentName,
				Params:          map[string]interface{}{},
				Timestamp:       now,
				ExecutionID:     execID,
				Token:           tok,
			})
			resp := sendCommandOverPipe(t, string(reqBytes))
			if resp["status"] != "error" {
				t.Fatalf("SECURITY REGRESSION: disallowed command %q returned %v", badCmd, resp)
			}
		}
	})
}
