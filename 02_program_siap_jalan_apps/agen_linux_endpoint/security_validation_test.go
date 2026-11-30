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
	"testing"
	"time"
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
