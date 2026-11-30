//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"go_incident_analysis/03_logika_server_go/1_aturan_dan_keamanan_atoms/security"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestP02_ConcurrentAndFailClosedMatrix(t *testing.T) {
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
	_ = execCalls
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
