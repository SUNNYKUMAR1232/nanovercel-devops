package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var kernelMetrics = syscall.NewLazyDLL("kernel32.dll")
var memoryStatus = kernelMetrics.NewProc("GlobalMemoryStatusEx")
var diskSpace = kernelMetrics.NewProc("GetDiskFreeSpaceExW")
var tickCount = kernelMetrics.NewProc("GetTickCount64")
var systemTimes = kernelMetrics.NewProc("GetSystemTimes")

func platformMetrics(m *SystemMetrics) {
	var mem struct {
		Length, Load     uint32
		Total, Available uint64
		Other            [5]uint64
	}
	mem.Length = uint32(unsafe.Sizeof(mem))
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&mem))); ok != 0 && mem.Total > 0 {
		m.MemTotalMB = int64(mem.Total >> 20)
		m.MemUsedMB = int64((mem.Total - mem.Available) >> 20)
		m.MemPercent = 100 * float64(mem.Total-mem.Available) / float64(mem.Total)
	}
	var total, free uint64
	if ok, _, _ := diskSpace.Call(0, 0, uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free))); ok != 0 && total > 0 {
		gib := func(n uint64) string { return fmt.Sprintf("%.1fG", float64(n)/(1<<30)) }
		m.DiskUsed = gib(total - free)
		m.DiskTotal = gib(total)
		m.DiskAvail = gib(free)
		m.DiskPctNum = 100 * float64(total-free) / float64(total)
		m.DiskPercent = fmt.Sprintf("%.0f%%", m.DiskPctNum)
	}
	ms, _, _ := tickCount.Call()
	minutes := ms / 60000
	m.Uptime = fmt.Sprintf("%dd %dh %dm", minutes/1440, minutes/60%24, minutes%60)
	var idle, kernel, user uint64
	if ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok != 0 {
		m.CPUPercent = sampleCPU(kernel+user, idle)
	}
}
