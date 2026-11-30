package api

import (
	"math"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	lastCPUTotal uint64
	lastCPUIdle  uint64
	lastCPUPct   float64
	cpuMutex     sync.Mutex
)

func readHostStats() (cpuPct, ramPct, diskPct float64) {
	// 1. RAM from /proc/meminfo
	if memBytes, err := os.ReadFile("/proc/meminfo"); err == nil {
		lines := strings.Split(string(memBytes), "\n")
		var total, avail float64
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				switch fields[0] {
				case "MemTotal:":
					total, _ = strconv.ParseFloat(fields[1], 64)
				case "MemAvailable:":
					avail, _ = strconv.ParseFloat(fields[1], 64)
				}
			}
		}
		if total > 0 {
			ramPct = ((total - avail) / total) * 100.0
		}
	}

	// 2. Disk from syscall.Statfs("/app" or "/") using Bavail to match df & Storage panel
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/app", &stat); err == nil && stat.Blocks > 0 {
		free := stat.Bavail
		total := stat.Blocks
		diskPct = (float64(total-free) / float64(total)) * 100.0
	} else if err := syscall.Statfs("/", &stat); err == nil && stat.Blocks > 0 {
		free := stat.Bavail
		total := stat.Blocks
		diskPct = (float64(total-free) / float64(total)) * 100.0
	}

	// 3. CPU from /proc/stat with loadavg fallback on first sample
	if statBytes, err := os.ReadFile("/proc/stat"); err == nil {
		lines := strings.Split(string(statBytes), "\n")
		if len(lines) > 0 && strings.HasPrefix(lines[0], "cpu ") {
			fields := strings.Fields(lines[0])
			if len(fields) >= 5 {
				user, _ := strconv.ParseUint(fields[1], 10, 64)
				nice, _ := strconv.ParseUint(fields[2], 10, 64)
				sys, _ := strconv.ParseUint(fields[3], 10, 64)
				idle, _ := strconv.ParseUint(fields[4], 10, 64)
				var iowait, irq, softirq, steal uint64
				if len(fields) >= 6 {
					iowait, _ = strconv.ParseUint(fields[5], 10, 64)
				}
				if len(fields) >= 7 {
					irq, _ = strconv.ParseUint(fields[6], 10, 64)
				}
				if len(fields) >= 8 {
					softirq, _ = strconv.ParseUint(fields[7], 10, 64)
				}
				if len(fields) >= 9 {
					steal, _ = strconv.ParseUint(fields[8], 10, 64)
				}

				total := user + nice + sys + idle + iowait + irq + softirq + steal
				idleTotal := idle + iowait

				cpuMutex.Lock()
				if lastCPUTotal > 0 && total > lastCPUTotal {
					totalDiff := float64(total - lastCPUTotal)
					idleDiff := float64(idleTotal - lastCPUIdle)
					cpuPct = ((totalDiff - idleDiff) / totalDiff) * 100.0
					lastCPUPct = cpuPct
				} else if lastCPUPct > 0 {
					cpuPct = lastCPUPct
				}
				lastCPUTotal = total
				lastCPUIdle = idleTotal
				cpuMutex.Unlock()
			}
		}
	}

	if cpuPct <= 0 {
		if loadBytes, err := os.ReadFile("/proc/loadavg"); err == nil {
			fields := strings.Fields(string(loadBytes))
			if len(fields) >= 1 {
				if load1, errP := strconv.ParseFloat(fields[0], 64); errP == nil && load1 > 0 {
					cores := float64(runtime.NumCPU())
					if cores < 1 {
						cores = 1
					}
					cpuPct = math.Min(100.0, (load1/cores)*100.0)
				}
			}
		}
	}
	return cpuPct, ramPct, diskPct
}

func pingIPTarget(targetIP string) (online bool, latencyMs int, pktLoss float64) {
	if targetIP == "" || targetIP == "-" {
		return false, -1, 100.0
	}
	// SECURITY: Validate IP/hostname to prevent command injection
	if ip := net.ParseIP(targetIP); ip == nil {
		// Not a valid IP — check if it's a safe hostname
		reHostname := regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9\-\.]{0,253}[a-zA-Z0-9])?$`)
		if !reHostname.MatchString(targetIP) || strings.Contains(targetIP, "..") {
			return false, -1, 100.0
		}
	}
	// Try ICMP ping command with 1 count and 1s timeout
	cmd := exec.Command("ping", "-c", "1", "-W", "1", targetIP)
	outBytes, err := cmd.CombinedOutput()
	out := string(outBytes)

	if err == nil || strings.Contains(out, "bytes from") || strings.Contains(out, "ttl=") {
		online = true
		pktLoss = 0.0
		if idx := strings.Index(out, "time="); idx != -1 {
			sub := out[idx+5:]
			if endIdx := strings.Index(sub, " "); endIdx != -1 {
				valStr := strings.TrimSuffix(sub[:endIdx], "ms")
				if f, errParse := strconv.ParseFloat(valStr, 64); errParse == nil {
					latencyMs = int(f)
				}
			}
		}
		if latencyMs <= 0 {
			latencyMs = 2
		}
		return true, latencyMs, 0.0
	}

	// TCP fallback check (Parallel goroutine scan across candidate ports)
	ports := []string{"10000", "80", "443", "22", "9100", "8080", "19999", "9999"}
	type tcpResult struct {
		online    bool
		latencyMs int
	}
	resChan := make(chan tcpResult, len(ports))
	var tcpWg sync.WaitGroup

	for _, p := range ports {
		tcpWg.Add(1)
		go func(port string) {
			defer tcpWg.Done()
			start := time.Now()
			conn, errDial := net.DialTimeout("tcp", net.JoinHostPort(targetIP, port), 400*time.Millisecond)
			if errDial == nil {
				conn.Close()
				lat := int(time.Since(start).Milliseconds())
				if lat <= 0 {
					lat = 3
				}
				select {
				case resChan <- tcpResult{online: true, latencyMs: lat}:
				default:
				}
			}
		}(p)
	}

	// Close channel when all goroutines finish
	go func() {
		tcpWg.Wait()
		close(resChan)
	}()

	// Wait for first successful connection or completion
	if firstRes, ok := <-resChan; ok && firstRes.online {
		return true, firstRes.latencyMs, 0.0
	}

	return false, -1, 100.0
}
