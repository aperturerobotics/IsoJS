package live

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const (
	// LinuxClockTicksPerSecond converts /proc/self/stat user+sys ticks into seconds.
	LinuxClockTicksPerSecond = 100.0
	procStatUtimeIndex       = 11
	procStatStimeIndex       = 12
	secondsPerUnit           = 60.0
	procSelfStatPath         = "/proc/self/stat"
)

// ProcessMetrics provides process-level CPU time and resident memory measurements.
type ProcessMetrics interface {
	// CPUSeconds returns the CPU time the process has used in seconds.
	CPUSeconds() float64
	// RSSKB returns the resident memory of the process in kilobytes.
	RSSKB() uint64
}

// OSMetrics reads CPU time and RSS for the current process from /proc or ps.
type OSMetrics struct{}

// CPUSeconds returns the process's cumulative CPU time in seconds.
func (OSMetrics) CPUSeconds() float64 {
	if data, err := os.ReadFile(procSelfStatPath); err == nil {
		if seconds, ok := ParseProcStatCPUSeconds(string(data)); ok {
			return seconds
		}
	}
	return ParsePSCpuTime(runPS("cputime="))
}

// RSSKB returns the process's current resident set size in kilobytes.
func (OSMetrics) RSSKB() uint64 {
	return ParsePSRSSKB(runPS("rss="))
}

// ParseProcStatCPUSeconds extracts user+system CPU seconds from a /proc/self/stat line.
func ParseProcStatCPUSeconds(statContent string) (float64, bool) {
	// Skip past the process name in parentheses, which may contain spaces.
	closeParen := strings.LastIndexByte(statContent, ')')
	if closeParen < 0 || closeParen+1 >= len(statContent) {
		return 0, false
	}
	fields := strings.Fields(statContent[closeParen+1:])
	if len(fields) <= procStatStimeIndex {
		return 0, false
	}

	// Sum utime and stime ticks and convert to seconds.
	var ticks float64
	for _, raw := range fields[procStatUtimeIndex : procStatStimeIndex+1] {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			ticks += v
		}
	}
	return ticks / LinuxClockTicksPerSecond, true
}

// ParsePSCpuTime parses a ps cputime string formatted as [[hh:]mm:]ss.cc into seconds.
func ParsePSCpuTime(output string) float64 {
	// Reject empty output before splitting colon-separated time units.
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return 0
	}

	// Accumulate hours, minutes, and fractional seconds in base 60.
	var total float64
	for _, part := range strings.Split(trimmed, ":") {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			v = 0
		}
		total = total*secondsPerUnit + v
	}
	return total
}

// ParsePSRSSKB parses a ps rss output string into kilobytes.
func ParsePSRSSKB(output string) uint64 {
	v, err := strconv.ParseUint(strings.TrimSpace(output), 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func runPS(field string) string {
	// Query ps for the current PID and return raw stdout on success.
	cmd := exec.Command("ps", "-o", field, "-p", strconv.Itoa(os.Getpid()))
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}
