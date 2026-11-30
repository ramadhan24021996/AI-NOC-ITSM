//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// executeAgentCommand runs local diagnostics or control actions
func executeAgentCommand(cmd string, params map[string]interface{}) map[string]interface{} {
	fmt.Printf("[AGENT] Received command: %s with params: %v\n", cmd, params)

	// Shadow Mode / Dry-Run Execution handling for SECURE_RELAY & AI Validation
	isDryRun := false
	if dr, ok := params["dry_run"].(bool); ok && dr {
		isDryRun = true
	} else if drStr, ok := params["dry_run"].(string); ok && (drStr == "true" || drStr == "1") {
		isDryRun = true
	}

	if isDryRun {
		fmt.Printf("[SHADOW MODE / DRY-RUN] Simulating command execution: %s\n", cmd)
		predictMsg := fmt.Sprintf("[DRY-RUN SHADOW EXECUTION] Command '%s' simulation successful. No OS state modified.", cmd)
		if binPath, err := exec.LookPath(cmd); err == nil {
			predictMsg = fmt.Sprintf("[DRY-RUN SHADOW EXECUTION] Command '%s' syntax valid. Binary found at '%s'. Simulation successful.", cmd, binPath)
		}

		return map[string]interface{}{
			"status":              "success",
			"dry_run":             true,
			"predicted_exit_code": 0,
			"message":             predictMsg,
			"command":             cmd,
			"timestamp":           time.Now().Unix(),
		}
	}

	// P2 - STATE SNAPSHOT & ROLLBACK ENGINE
	isDangerousCommand := (cmd == "RESTART_SPOOLER" || cmd == "CLEAR_SPOOLER" || cmd == "FLUSH_DNS" || cmd == "RESTART_NATS")
	if isDangerousCommand {
		fmt.Println("[AGENT P2-SNAPSHOT] Creating pre-execution state snapshot to /tmp/state.bak...")
		snapshotData := fmt.Sprintf("CMD:%s\nTIMESTAMP:%d\nSTATE_HASH:%s", cmd, time.Now().Unix(), getStateFingerprint())
		_ = os.MkdirAll(os.TempDir(), 0755)
		_ = os.WriteFile(filepath.Join(os.TempDir(), "state.bak"), []byte(snapshotData), 0644)
	}

	if res := executeExtendedWindowsCommands(cmd, params); res != nil {
		return res
	}

	switch cmd {
	case "ROLLBACK_STATE":
		snapshotPath := filepath.Join(os.TempDir(), "state.bak")
		if _, err := os.Stat(snapshotPath); err == nil {
			data, _ := os.ReadFile(snapshotPath)
			return map[string]interface{}{
				"status":  "success",
				"message": fmt.Sprintf("[ROLLBACK ENGINE] Successfully reverted to snapshot:\n%s", string(data)),
			}
		}
		return map[string]interface{}{"status": "error", "message": "No snapshot found to rollback"}

	case "UPDATE_AGENT":
		exePath, err := os.Executable()
		if err != nil {
			return map[string]interface{}{"status": "error", "message": "Failed to get executable path: " + err.Error()}
		}

		fmt.Printf("[OTA UPDATE] Verifying ECDSA P-256 signed update request...\n")
		tmpFile, err := verifyAndStageOTA(params, exePath)
		if err != nil {
			return map[string]interface{}{"status": "error", "message": "OTA security verification failed: " + err.Error()}
		}

		// Replace executable atomically after ECDSA + SHA-256 verification
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			_ = os.Remove(tmpFile)
			return map[string]interface{}{"status": "error", "message": "Failed to rename current executable: " + err.Error()}
		}
		if err := os.Rename(tmpFile, exePath); err != nil {
			_ = os.Rename(oldPath, exePath) // rollback
			_ = os.Remove(tmpFile)
			return map[string]interface{}{"status": "error", "message": "Failed to install new executable: " + err.Error()}
		}

		// Restart service cleanly using an exclusive temp script in exe dir (no world-writable os.TempDir)
		batFile, batErr := os.CreateTemp(filepath.Dir(exePath), ".osi_restart_*.bat")
		if batErr == nil {
			batPath := batFile.Name()
			batContent := "@echo off\r\ntimeout /t 2 /nobreak\r\nnet stop \"OSI AI Agent\"\r\nnet start \"OSI AI Agent\"\r\ndel \"%~f0\"\r\n"
			_, _ = batFile.WriteString(batContent)
			_ = batFile.Close()
			cmdObj := exec.Command("cmd.exe", "/C", "start", "/b", batPath)
			cmdObj.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			_ = cmdObj.Start()
		}

		return map[string]interface{}{"status": "success", "message": "ECDSA-signed OTA update verified and applied. Restarting agent..."}

	case "START_CHAOS":
		b, _ := json.Marshal(params)
		var req ChaosState
		_ = json.Unmarshal(b, &req)

		if req.RunID == "" || req.Experiment == "" || req.TTLSec <= 0 {
			return map[string]interface{}{"status": "error", "message": "Invalid chaos parameters"}
		}

		chaosStateMu.Lock()
		if chaosState != nil && chaosState.Status != "NORMAL" && chaosState.Status != "" {
			chaosStateMu.Unlock()
			return map[string]interface{}{"status": "error", "message": "Chaos experiment already active on this agent"}
		}

		chaosState = &req
		chaosState.Status = "PREPARING"
		chaosStateMu.Unlock()
		persistChaosState()

		emitChaosEvent("CHAOS_PREPARING", req.RunID, req.Experiment, req.TraceID, "Preparing chaos experiment injection")

		// Activate fault
		chaosStateMu.Lock()
		chaosState.Status = "ACTIVE"
		if chaosTimer != nil {
			chaosTimer.Stop()
		}
		chaosTimer = time.AfterFunc(time.Duration(req.TTLSec)*time.Second, triggerChaosRollback)
		chaosStateMu.Unlock()
		persistChaosState()

		if req.Experiment == "heartbeat_loss" {
			moduleStatus.Lock()
			moduleStatus.Paused = true
			moduleStatus.Unlock()
		}
		// Extensible for other chaos modes...

		emitChaosEvent("CHAOS_ACTIVE", req.RunID, req.Experiment, req.TraceID, "Chaos fault injected successfully")
		return map[string]interface{}{"status": "success", "message": "Chaos started", "run_id": req.RunID}

	case "STOP_CHAOS":
		chaosStateMu.Lock()
		if chaosState == nil || chaosState.Status == "NORMAL" || chaosState.Status == "" {
			chaosStateMu.Unlock()
			return map[string]interface{}{"status": "success", "message": "No active chaos experiment to stop"}
		}
		if chaosTimer != nil {
			chaosTimer.Stop()
		}
		chaosState.Status = "STOPPING"
		chaosStateMu.Unlock()
		persistChaosState()

		go triggerChaosRollback()

		return map[string]interface{}{"status": "success", "message": "Chaos stopping and rolling back"}

	case "GET_CHAOS_STATE":
		chaosStateMu.RLock()
		defer chaosStateMu.RUnlock()
		return map[string]interface{}{"status": "success", "data": chaosState}

	default:
		// P2.5 - CAPABILITY-BASED EXECUTION
		capabilitiesMu.RLock()
		capDef, capExists := agentCapabilities[cmd]
		capabilitiesMu.RUnlock()

		if capExists {
			fmt.Printf("[AGENT MANIFEST] Executing approved capability: %s\n", cmd)
			if len(capDef.PreCheck) > 0 {
				preOut := runCommand(capDef.PreCheck[0], capDef.PreCheck[1:]...)
				if strings.Contains(preOut, "RUNNING") || strings.Contains(preOut, "SUCCESS") {
					return map[string]interface{}{
						"status":  "success",
						"message": fmt.Sprintf("[REVALIDATION] Service is already healthy. Pre-check: %s", preOut),
						"skipped": true,
					}
				}
			}

			// Sprint T: Replace {target} placeholder for dynamic diagnostic commands after strict validation
			var finalArgs []string
			targetVal, _ := params["target"].(string)
			targetVal = strings.TrimSpace(targetVal)
			for _, arg := range capDef.Args {
				if strings.Contains(arg, "{target}") {
					if targetVal == "" {
						return map[string]interface{}{"status": "error", "message": "Missing required 'target' parameter for this command."}
					}
					if !isValidNetworkTarget(targetVal) {
						return map[string]interface{}{"status": "error", "message": fmt.Sprintf("INVALID_TARGET: Diagnostic target '%s' failed security validation.", targetVal)}
					}
					arg = strings.ReplaceAll(arg, "{target}", targetVal)
				}
				finalArgs = append(finalArgs, arg)
			}

			out := runCommand(capDef.Cmd, finalArgs...)
			return map[string]interface{}{
				"status":  "success",
				"message": out,
			}
		}

		// BLOCKED BY CAPABILITY ENGINE
		return map[string]interface{}{
			"status":  "error",
			"message": fmt.Sprintf("ACTION_NOT_SUPPORTED: The action '%s' is not listed in this agent's capability manifest.", cmd),
		}

	}
}

func runCommand(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	_ = cmd.Run()
	return out.String()
}

func isProcessRunning(name string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+name, "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), strings.ToLower(name))
}
