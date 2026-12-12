//go:build !windows

package main

import (
	"os"
	"strconv"
	"strings"
)

func platformMetrics(m *SystemMetrics) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return
	}
	line, _, _ := strings.Cut(string(data), "\n")
	cols := strings.Fields(line)
	if len(cols) < 6 || cols[0] != "cpu" {
		return
	}
	var total, idle uint64
	for i, v := range cols[1:min(9, len(cols))] {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return
		}
		total += n
		if i == 3 || i == 4 {
			idle += n
		}
	}
	m.CPUPercent = sampleCPU(total, idle)
}
