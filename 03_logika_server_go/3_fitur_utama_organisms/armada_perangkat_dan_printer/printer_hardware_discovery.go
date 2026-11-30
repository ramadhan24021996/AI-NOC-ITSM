package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// USBDeviceInfo represents a physical USB device detected by the OS.
type USBDeviceInfo struct {
	Bus          string `json:"bus"`
	Device       string `json:"device"`
	VendorID     string `json:"vendor_id"`
	ProductID    string `json:"product_id"`
	VendorName   string `json:"vendor_name"`
	ProductName  string `json:"product_name"`
	SerialNumber string `json:"serial_number,omitempty"`
	IsPrinter    bool   `json:"is_printer"`
	DeviceNode   string `json:"device_node,omitempty"`
}

// KernelPrinterNode represents an OS-level character device node.
type KernelPrinterNode struct {
	Path       string `json:"path"`
	Exists     bool   `json:"exists"`
	Readable   bool   `json:"readable"`
	Writable   bool   `json:"writable"`
	DeviceType string `json:"device_type"` // e.g. "USB_LP", "TTY_USB", "TTY_ACM", "PARALLEL_LP"
}

// CUPSQueueInfo represents a configured CUPS / LPR printer queue.
type CUPSQueueInfo struct {
	Name        string `json:"name"`
	DeviceURI   string `json:"device_uri"`
	Status      string `json:"status"` // "IDLE", "PRINTING", "DISABLED", "UNKNOWN"
	IsDefault   bool   `json:"is_default"`
	QueueCount  int    `json:"queue_count"`
	Description string `json:"description,omitempty"`
}

// PrinterCertificationState represents the 7-step hardware state machine.
type PrinterCertificationState struct {
	Step1USBDeviceDetected    bool   `json:"step_1_usb_device_detected"`
	Step2USBIdentified        bool   `json:"step_2_usb_identified"`
	Step3PrinterEnumerated    bool   `json:"step_3_printer_enumerated"`
	Step4CUPSSpoolerAvailable bool   `json:"step_4_cups_spooler_available"`
	Step5DeviceConnectionTest bool   `json:"step_5_device_connection_test"`
	Step6ESCPOSCommandTest    bool   `json:"step_6_escpos_command_test"`
	Step7TestPrintVerified    bool   `json:"step_7_test_print_verified"`
	CurrentStage              string `json:"current_stage"`
	CertificationVerdict      string `json:"certification_verdict"` // "CERTIFIED" or "PENDING_PHYSICAL_HARDWARE"
	FailingReason             string `json:"failing_reason,omitempty"`
	DiagnosticSummary         string `json:"diagnostic_summary"`
}

// PrinterHardwareDiscoveryReport encapsulates the full multi-layer detection.
type PrinterHardwareDiscoveryReport struct {
	Timestamp            string                    `json:"timestamp"`
	HostOS               string                    `json:"host_os"`
	KernelNodes          []KernelPrinterNode       `json:"kernel_nodes"`
	USBDevices           []USBDeviceInfo           `json:"usb_devices"`
	PrinterUSBCount      int                       `json:"printer_usb_count"`
	CUPSAvailable        bool                      `json:"cups_available"`
	CUPSQueues           []CUPSQueueInfo           `json:"cups_queues"`
	ActiveDefaultPrinter string                    `json:"active_default_printer"`
	StateMachine         PrinterCertificationState `json:"state_machine"`
}

// Known thermal & POS printer vendor IDs
var knownPrinterVendors = map[string]string{
	"04b8": "Seiko Epson Corp. (POS/ESC-POS)",
	"0519": "Star Micronics Co., Ltd.",
	"1d90": "Citizen Systems",
	"0416": "Winbond Electronics / XPrinter / POS-58",
	"1fc9": "NXP Thermal Receipt Printer",
	"0a5f": "Zebra Technologies",
	"1504": "Bixolon Co., Ltd.",
	"0922": "Dymo-CoStar Corp.",
	"0fe6": "ICS Advent / POS Thermal",
	"20d1": "Custom S.p.A. POS",
	"154f": "SNBC / Orient Technologies",
}

// DiscoverUSBDevices scans lsusb and /sys/bus/usb/devices
func DiscoverUSBDevices() []USBDeviceInfo {
	devices := []USBDeviceInfo{}

	if _, err := exec.LookPath("lsusb"); err == nil {
		out, err := exec.Command("lsusb").CombinedOutput()
		if err == nil {
			// e.g. "Bus 001 Device 002: ID 046d:c534 Logitech, Inc. Nano Receiver"
			re := regexp.MustCompile(`Bus\s+(\d+)\s+Device\s+(\d+):\s+ID\s+([0-9a-fA-F]{4}):([0-9a-fA-F]{4})\s*(.*)`)
			lines := strings.Split(string(out), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				matches := re.FindStringSubmatch(line)
				if len(matches) >= 6 {
					vid := strings.ToLower(matches[3])
					pid := strings.ToLower(matches[4])
					name := matches[5]

					isPrinter := false
					if vendorName, exists := knownPrinterVendors[vid]; exists {
						isPrinter = true
						if name == "" || strings.HasPrefix(name, "ID ") {
							name = vendorName
						}
					}
					if strings.Contains(strings.ToLower(name), "printer") ||
						strings.Contains(strings.ToLower(name), "pos") ||
						strings.Contains(strings.ToLower(name), "receipt") ||
						strings.Contains(strings.ToLower(name), "epson") ||
						strings.Contains(strings.ToLower(name), "thermal") {
						isPrinter = true
					}

					devices = append(devices, USBDeviceInfo{
						Bus:         matches[1],
						Device:      matches[2],
						VendorID:    vid,
						ProductID:   pid,
						VendorName:  knownPrinterVendors[vid],
						ProductName: name,
						IsPrinter:   isPrinter,
					})
				}
			}
		}
	}

	return devices
}

// DiscoverKernelPrinterNodes inspects character devices under /dev/
func DiscoverKernelPrinterNodes() []KernelPrinterNode {
	nodes := []KernelPrinterNode{}

	checkNode := func(pattern, devType string) {
		matches, _ := filepath.Glob(pattern)
		for _, p := range matches {
			info, err := os.Stat(p)
			exists := err == nil && info != nil
			readable := false
			writable := false
			if exists {
				if f, rErr := os.OpenFile(p, os.O_RDONLY, 0); rErr == nil {
					readable = true
					_ = f.Close()
				}
				if f, wErr := os.OpenFile(p, os.O_WRONLY, 0); wErr == nil {
					writable = true
					_ = f.Close()
				}
			}
			nodes = append(nodes, KernelPrinterNode{
				Path:       p,
				Exists:     exists,
				Readable:   readable,
				Writable:   writable,
				DeviceType: devType,
			})
		}
	}

	checkNode("/dev/usb/lp*", "USB_LP")
	checkNode("/dev/ttyUSB*", "TTY_USB")
	checkNode("/dev/ttyACM*", "TTY_ACM")
	checkNode("/dev/lp*", "PARALLEL_LP")

	return nodes
}

// DiscoverCUPSPrinterQueues queries lpstat and lpinfo
func DiscoverCUPSPrinterQueues() ([]CUPSQueueInfo, string, bool) {
	queues := []CUPSQueueInfo{}
	defaultPrinter := ""
	cupsAvailable := false

	if _, err := exec.LookPath("lpstat"); err == nil {
		cupsAvailable = true
		// 1. Get default printer
		if defOut, err := exec.Command("lpstat", "-d").CombinedOutput(); err == nil {
			// "system default destination: Printer_Name"
			parts := strings.Split(string(defOut), ":")
			if len(parts) >= 2 {
				defaultPrinter = strings.TrimSpace(parts[1])
			}
		}

		// 2. Get list of printers
		if pOut, err := exec.Command("lpstat", "-p").CombinedOutput(); err == nil {
			// "printer Printer_Name is idle.  enabled since ..."
			lines := strings.Split(string(pOut), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "printer ") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						pName := fields[1]
						status := "IDLE"
						if strings.Contains(line, "disabled") {
							status = "DISABLED"
						} else if strings.Contains(line, "printing") {
							status = "PRINTING"
						}

						isDef := (pName == defaultPrinter)
						queues = append(queues, CUPSQueueInfo{
							Name:      pName,
							Status:    status,
							IsDefault: isDef,
						})
					}
				}
			}
		}

		// 3. Get Device URIs via lpstat -v if available
		if vOut, err := exec.Command("lpstat", "-v").CombinedOutput(); err == nil {
			// "device for Printer_Name: usb://..."
			lines := strings.Split(string(vOut), "\n")
			for _, line := range lines {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "device for ") {
					parts := strings.Split(strings.TrimPrefix(line, "device for "), ":")
					if len(parts) >= 2 {
						pName := strings.TrimSpace(parts[0])
						uri := strings.TrimSpace(strings.Join(parts[1:], ":"))
						for i := range queues {
							if queues[i].Name == pName {
								queues[i].DeviceURI = uri
								break
							}
						}
					}
				}
			}
		}
	}

	return queues, defaultPrinter, cupsAvailable
}
