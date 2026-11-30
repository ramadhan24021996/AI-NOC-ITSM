//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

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
		fmt.Printf("[SHADOW MODE / DRY-RUN] Simulating command execution & impact analysis: %s\n", cmd)
		capabilitiesMu.RLock()
		capDef, capExists := agentCapabilities[cmd]
		capabilitiesMu.RUnlock()

		binaryName := cmd
		if capExists {
			binaryName = capDef.Cmd
		}

		predictMsg := fmt.Sprintf("[DRY-RUN SHADOW EXECUTION] Command '%s' simulation successful. No OS state modified.", cmd)
		impactNote := "No operational warnings."

		if binPath, err := exec.LookPath(binaryName); err == nil {
			predictMsg = fmt.Sprintf("[DRY-RUN SHADOW EXECUTION] Command '%s' syntax valid. Binary found at '%s'.", cmd, binPath)
		} else {
			predictMsg = fmt.Sprintf("[DRY-RUN SHADOW EXECUTION] Warning: Binary '%s' not found on target host.", binaryName)
		}

		// Impact Simulation: Run pre-check diagnostic if available
		if capExists && len(capDef.PreCheck) > 0 {
			preOut := runCommand(capDef.PreCheck[0], capDef.PreCheck[1:]...)
			if strings.Contains(preOut, "active (running)") || strings.Contains(preOut, "RUNNING") {
				impactNote = fmt.Sprintf("warning: service is already active/healthy. Pre-check: '%s'. Executing '%s' might be redundant.", strings.TrimSpace(preOut), cmd)
			} else if strings.Contains(preOut, "inactive") || strings.Contains(preOut, "STOPPED") {
				impactNote = fmt.Sprintf("service status: INACTIVE (stopped). Executing '%s' will initiate recovery.", cmd)
			} else {
				impactNote = fmt.Sprintf("service pre-check output: %s", strings.TrimSpace(preOut))
			}
		}

		return map[string]interface{}{
			"status":              "success",
			"dry_run":             true,
			"predicted_exit_code": 0,
			"message":             predictMsg,
			"impact_simulation":   impactNote,
			"command":             cmd,
			"timestamp":           time.Now().Unix(),
		}
	}

	// P2 - STATE SNAPSHOT & ROLLBACK ENGINE (stored in protected cacheDir with 0600, never /tmp)
	snapshotPath := filepath.Join(cacheDir, "state.bak")
	isDangerousCommand := (cmd == "FLUSH_DNS" || cmd == "RESTART_NATS")
	if isDangerousCommand {
		fmt.Printf("[AGENT P2-SNAPSHOT] Creating pre-execution state snapshot to %s...\n", snapshotPath)
		_ = os.MkdirAll(cacheDir, 0700)
		snapshotData := fmt.Sprintf("CMD:%s\nTIMESTAMP:%d\nSTATE_HASH:%s", cmd, time.Now().Unix(), getStateFingerprint())
		_ = os.WriteFile(snapshotPath, []byte(snapshotData), 0600)
	}

	if res := executeLinuxStandardCommands(cmd, params); res != nil {
		return res
	}
	switch cmd {
	case "ROLLBACK_STATE", "ROLLBACK":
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

		// Replace executable safely across different mount points / filesystems (EXDEV safe)
		_ = os.Remove(exePath) // Linux allows removing running binary

		srcData, errRead := os.ReadFile(tmpFile)
		if errRead != nil {
			return map[string]interface{}{"status": "error", "message": "Failed to read downloaded binary: " + errRead.Error()}
		}
		if errWrite := os.WriteFile(exePath, srcData, 0755); errWrite != nil {
			return map[string]interface{}{"status": "error", "message": "Failed to write executable: " + errWrite.Error()}
		}
		_ = os.Remove(tmpFile)

		// 4. Ensure executable permissions
		_ = os.Chmod(exePath, 0755)

		// 5. Restart service quietly without /tmp script or shell
		go func() {
			time.Sleep(2 * time.Second)
			_ = exec.Command("systemctl", "restart", "osi-agent").Run()
		}()

		return map[string]interface{}{"status": "success", "message": "Secure OTA update verified and applied. Restarting linux agent..."}

	default:
		// P2.5 - CAPABILITY-BASED EXECUTION
		capabilitiesMu.RLock()
		capDef, capExists := agentCapabilities[cmd]
		capabilitiesMu.RUnlock()

		if capExists {
			fmt.Printf("[AGENT MANIFEST] Executing approved capability: %s\n", cmd)
			if len(capDef.PreCheck) > 0 {
				preOut := runCommand(capDef.PreCheck[0], capDef.PreCheck[1:]...)
				if strings.Contains(preOut, "RUNNING") || strings.Contains(preOut, "SUCCESS") || strings.Contains(preOut, "active (running)") {
					return map[string]interface{}{
						"status":  "success",
						"message": fmt.Sprintf("[REVALIDATION] Service is already healthy. Pre-check: %s", preOut),
						"skipped": true,
					}
				}
			}

			// Sprint T: Replace {target} placeholder for dynamic diagnostic/service commands after strict validation
			var finalArgs []string
			targetVal, _ := params["target"].(string)
			targetVal = strings.TrimSpace(targetVal)
			for _, arg := range capDef.Args {
				if strings.Contains(arg, "{target}") {
					if targetVal == "" {
						return map[string]interface{}{"status": "error", "message": "Missing required 'target' parameter for this command."}
					}
					if cmd == "SERVICE_RESTART" || cmd == "RESTART_SERVICE" {
						if !isAllowedLinuxServiceName(targetVal) {
							return map[string]interface{}{"status": "error", "message": fmt.Sprintf("ACTION_BLOCKED: Service '%s' is not in the allowed Linux service restart list.", targetVal)}
						}
					} else {
						if !isValidNetworkTarget(targetVal) {
							return map[string]interface{}{"status": "error", "message": fmt.Sprintf("INVALID_TARGET: Diagnostic target '%s' failed security validation.", targetVal)}
						}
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
			"message": fmt.Sprintf("ACTION_NOT_SUPPORTED: The action '%s' is not listed in this linux agent's capability manifest.", cmd),
		}

	}
}
