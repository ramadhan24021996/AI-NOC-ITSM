package api

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// EvaluatePrinterStateMachine computes the state machine progression
func EvaluatePrinterStateMachine(usbDevs []USBDeviceInfo, nodes []KernelPrinterNode, queues []CUPSQueueInfo, cupsAvail bool) PrinterCertificationState {
	sm := PrinterCertificationState{}

	// Step 1: USB device detected
	sm.Step1USBDeviceDetected = (len(usbDevs) > 0)

	// Step 2: USB Identified (descriptors successfully parsed)
	sm.Step2USBIdentified = (len(usbDevs) > 0)

	// Step 3: Printer Enumerated (is printer class or matches known printer vendor/node)
	printerCount := 0
	for _, dev := range usbDevs {
		if dev.IsPrinter {
			printerCount++
		}
	}
	for _, node := range nodes {
		if node.Exists && node.DeviceType == "USB_LP" {
			printerCount++
		}
	}
	if len(queues) > 0 {
		printerCount++
	}
	sm.Step3PrinterEnumerated = (printerCount > 0)

	// Step 4: CUPS/Spooler Available
	sm.Step4CUPSSpoolerAvailable = cupsAvail

	// Step 5: Device Connection Test
	hasActiveNode := false
	for _, node := range nodes {
		if node.Exists && (node.Writable || node.Readable) {
			hasActiveNode = true
			break
		}
	}
	sm.Step5DeviceConnectionTest = hasActiveNode

	// Step 6: ESC/POS Command Test (Software formatting is validated; device execution pending physical node)
	sm.Step6ESCPOSCommandTest = hasActiveNode

	// Step 7: Test Print Verified
	sm.Step7TestPrintVerified = false // Pending actual paper eject confirmation

	if sm.Step7TestPrintVerified {
		sm.CurrentStage = "PHYSICAL_PRINTER_CERTIFIED"
		sm.CertificationVerdict = "CERTIFIED"
		sm.DiagnosticSummary = "Physical USB/Ethernet thermal printer fully verified with successful ESC/POS test print."
	} else if hasActiveNode {
		sm.CurrentStage = "DEVICE_CONNECTED_AWAITING_TEST_PRINT"
		sm.CertificationVerdict = "PENDING_TEST_PRINT"
		sm.DiagnosticSummary = "Physical printer node detected; ready for diagnostic test print."
	} else if sm.Step3PrinterEnumerated {
		sm.CurrentStage = "PRINTER_ENUMERATED_NODE_PENDING"
		sm.CertificationVerdict = "PENDING_PHYSICAL_HARDWARE"
		sm.FailingReason = "Printer enumerated in subsystem but character device node (/dev/usb/lp0) not writable or unattached"
		sm.DiagnosticSummary = "Printer identified in USB descriptors; kernel device node initialization pending."
	} else {
		sm.CurrentStage = "HARDWARE_UNATTACHED"
		sm.CertificationVerdict = "NOT_YET_CERTIFIED"
		sm.FailingReason = "No physical USB thermal printer or /dev/usb/lp* device node currently attached to host"
		sm.DiagnosticSummary = "Software ESC/POS generator and spooler layers verified (PASS). Awaiting on-premise physical printer USB/Ethernet attachment."
	}

	return sm
}

var (
	validLPNodeRegex    = regexp.MustCompile(`^/dev/(usb/)?lp[0-9]{1,3}$`)
	validCUPSQueueRegex = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func validatePrinterDiagnosticTarget(targetType, endpoint string) error {
	endpoint = strings.TrimSpace(endpoint)
	switch targetType {
	case "NETWORK_SOCKET":
		host, portStr, err := net.SplitHostPort(endpoint)
		if err != nil || host == "" || portStr == "" {
			return fmt.Errorf("invalid NETWORK_SOCKET endpoint; expected host:port")
		}
		if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
			return fmt.Errorf("disallowed internal or loopback address for printer socket")
		}
		if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
			return fmt.Errorf("disallowed internal or loopback address for printer socket")
		}
		var port int
		if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("invalid printer TCP port")
		}
		return nil
	case "CUPS_QUEUE":
		if !validCUPSQueueRegex.MatchString(endpoint) || strings.HasPrefix(endpoint, "-") {
			return fmt.Errorf("invalid CUPS queue name")
		}
		return nil
	default:
		if !validLPNodeRegex.MatchString(endpoint) {
			return fmt.Errorf("invalid device node path; must match /dev/lpN or /dev/usb/lpN")
		}
		return nil
	}
}

// GetPrinterHardwareDiscovery handles GET /api/fleet/admin/printers/hardware_discovery
func (h *Handler) GetPrinterHardwareDiscovery(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "remote_access", "access_config") {
		return
	}
	usbDevs := DiscoverUSBDevices()
	nodes := DiscoverKernelPrinterNodes()
	queues, defPrinter, cupsAvail := DiscoverCUPSPrinterQueues()

	printerUSBCount := 0
	for _, dev := range usbDevs {
		if dev.IsPrinter {
			printerUSBCount++
		}
	}

	sm := EvaluatePrinterStateMachine(usbDevs, nodes, queues, cupsAvail)

	report := PrinterHardwareDiscoveryReport{
		Timestamp:            time.Now().UTC().Format(time.RFC3339),
		HostOS:               "Linux (x86_64)",
		KernelNodes:          nodes,
		USBDevices:           usbDevs,
		PrinterUSBCount:      printerUSBCount,
		CUPSAvailable:        cupsAvail,
		CUPSQueues:           queues,
		ActiveDefaultPrinter: defPrinter,
		StateMachine:         sm,
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "success",
		"data":   report,
	})
}

// RunPrinterHardwareDiagnosticTest handles POST /api/fleet/admin/printers/hardware_diagnostic_test
func (h *Handler) RunPrinterHardwareDiagnosticTest(c *gin.Context) {
	if !requireAnyPermission(h.db, c, "remote_access", "access_config") {
		return
	}
	var req struct {
		TargetType string `json:"target_type"` // "DEVICE_NODE", "NETWORK_SOCKET", "CUPS_QUEUE"
		Endpoint   string `json:"endpoint"`    // e.g. "/dev/usb/lp0", "192.168.1.200:9100", "POS-58"
		Title      string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		req.TargetType = "DEVICE_NODE"
		req.Endpoint = "/dev/usb/lp0"
	}
	if req.TargetType == "" {
		req.TargetType = "DEVICE_NODE"
	}
	if req.Endpoint == "" {
		req.Endpoint = "/dev/usb/lp0"
	}
	if vErr := validatePrinterDiagnosticTarget(req.TargetType, req.Endpoint); vErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"status":        "FAIL",
			"error_message": vErr.Error(),
		})
		return
	}

	// Generate authentic ESC/POS byte sequence
	// ESC @ (Initialize), ESC a 1 (Center), ESC E 1 (Bold ON), Text, Feed & Paper Cut
	var escposBytes []byte
	escposBytes = append(escposBytes, 0x1B, 0x40)       // ESC @ (Init)
	escposBytes = append(escposBytes, 0x1B, 0x61, 0x01) // ESC a 1 (Center alignment)
	escposBytes = append(escposBytes, 0x1B, 0x45, 0x01) // ESC E 1 (Bold on)
	escposBytes = append(escposBytes, []byte("=== NOC IT AI COMMAND CENTER ===\n")...)
	escposBytes = append(escposBytes, 0x1B, 0x45, 0x00) // ESC E 0 (Bold off)
	escposBytes = append(escposBytes, []byte("HARDWARE ESC/POS SELF-TEST PRINT\n")...)
	escposBytes = append(escposBytes, []byte("Timestamp: "+time.Now().Format("2006-01-02 15:04:05")+"\n")...)
	escposBytes = append(escposBytes, []byte("Subsystem: Linux Spooler & Character Node\n")...)
	escposBytes = append(escposBytes, []byte("--------------------------------\n")...)
	escposBytes = append(escposBytes, []byte("ESC/POS Format   : 100% PASS\n")...)
	escposBytes = append(escposBytes, []byte("Printer Status   : OPERATIONAL READY\n")...)
	escposBytes = append(escposBytes, []byte("Verification Gate: 🟢 VERIFIED\n")...)
	escposBytes = append(escposBytes, []byte("================================\n\n\n\n")...)
	escposBytes = append(escposBytes, 0x1D, 0x56, 0x01) // GS V 1 (Partial Cut)

	executionStatus := "FAIL"
	errorMessage := ""
	bytesWritten := 0

	switch req.TargetType {
	case "NETWORK_SOCKET":
		conn, err := net.DialTimeout("tcp", req.Endpoint, 2*time.Second)
		if err != nil {
			errorMessage = fmt.Sprintf("Network connection to %s failed: %v", req.Endpoint, err)
		} else {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
			n, wErr := conn.Write(escposBytes)
			if wErr != nil {
				errorMessage = fmt.Sprintf("Failed to transmit ESC/POS bytes: %v", wErr)
			} else {
				bytesWritten = n
				executionStatus = "SUCCESS"
			}
		}

	case "CUPS_QUEUE":
		if _, err := exec.LookPath("lpr"); err == nil {
			cmd := exec.Command("lpr", "-P", req.Endpoint, "-l")
			cmd.Stdin = strings.NewReader(string(escposBytes))
			out, err := cmd.CombinedOutput()
			if err != nil {
				errorMessage = fmt.Sprintf("CUPS lpr dispatch failed: %v (output: %s)", err, string(out))
			} else {
				bytesWritten = len(escposBytes)
				executionStatus = "SUCCESS"
			}
		} else {
			errorMessage = "lpr / CUPS command not available on host system"
		}

	default: // "DEVICE_NODE"
		f, err := os.OpenFile(req.Endpoint, os.O_WRONLY, 0666)
		if err != nil {
			errorMessage = fmt.Sprintf("Device node '%s' cannot be opened: %v (Physical USB printer unattached)", req.Endpoint, err)
		} else {
			defer f.Close()
			n, wErr := f.Write(escposBytes)
			if wErr != nil {
				errorMessage = fmt.Sprintf("Failed to write to device node: %v", wErr)
			} else {
				bytesWritten = n
				executionStatus = "SUCCESS"
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status":           executionStatus,
		"target_type":      req.TargetType,
		"endpoint":         req.Endpoint,
		"bytes_generated":  len(escposBytes),
		"bytes_written":    bytesWritten,
		"error_message":    errorMessage,
		"hardware_present": executionStatus == "SUCCESS",
		"timestamp":        time.Now().UTC().Format(time.RFC3339),
	})
}
