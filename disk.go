package main

import (
	"bufio"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

type DiskUsage struct {
	Path  string
	Total uint64
	Used  uint64
	Free  uint64
}

func (d DiskUsage) UsedPct() float64 {
	if d.Total == 0 {
		return 0
	}
	return float64(d.Used) / float64(d.Total) * 100
}

func GetDiskUsage(path string) (DiskUsage, error) {
	cmd := exec.Command("df", "-k", path)
	out, err := cmd.Output()
	if err != nil {
		return DiskUsage{}, err
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Scan()
	if !sc.Scan() {
		return DiskUsage{}, fmt.Errorf("df: no data line")
	}
	line := sc.Text()
	// Handle case where the filesystem name wraps to its own line
	fields := strings.Fields(line)
	if len(fields) < 4 {
		if sc.Scan() {
			line = sc.Text()
			fields = strings.Fields(line)
		}
	}
	if len(fields) < 4 {
		return DiskUsage{}, fmt.Errorf("df: unexpected output %q", line)
	}
	// On some systems (macOS) fields shift when the filesystem name is on its own line
	offset := 1
	if _, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
		offset = 0
	}
	total, _ := strconv.ParseUint(fields[offset], 10, 64)
	used, _ := strconv.ParseUint(fields[offset+1], 10, 64)
	free, _ := strconv.ParseUint(fields[offset+2], 10, 64)
	return DiskUsage{
		Path:  path,
		Total: total * 1024,
		Used:  used * 1024,
		Free:  free * 1024,
	}, nil
}

func FormatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func FormatBytesSigned(b int64) string {
	if b < 0 {
		return "-" + FormatBytes(uint64(-b))
	}
	return FormatBytes(uint64(b))
}
