package core

import (
	"strings"
	"syscall"
	"unsafe"
)

// GameRunning tells whether Path of Exile runs: any process whose name starts with "PathOfExile"
// (Steam and standalone, 32 and 64 bit). ok is false if the process list could not be read.
// Adapted from the 1.x companion (companion/sys_windows.go).
func GameRunning() (running, ok bool) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, false
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := syscall.Process32First(snap, &pe); err != nil {
		return false, false
	}
	for {
		if strings.HasPrefix(strings.ToLower(syscall.UTF16ToString(pe.ExeFile[:])), "pathofexile") {
			return true, true
		}
		if err := syscall.Process32Next(snap, &pe); err != nil {
			return false, true
		}
	}
}
