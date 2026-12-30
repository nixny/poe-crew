package main

// The app's processes on Windows: this program, its window processes and the WebView2 processes that work for them,
// with processor time and private memory, as the Task Manager shows them (version 1's way,
// launcher/usage_windows.go). Which process belongs to which part is decided in perf.go (webviewGroups), where it is
// tested; here are only the questions to the system. Not run on Windows yet.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	perfKernel        = syscall.NewLazyDLL("kernel32.dll")
	pGetProcessTimes  = perfKernel.NewProc("GetProcessTimes")
	pGetProcessMemory = perfKernel.NewProc("K32GetProcessMemoryInfo")
	pNtQueryProcess   = syscall.NewLazyDLL("ntdll.dll").NewProc("NtQueryInformationProcess")
)

// perfWebDir is the folder the windows' web view keeps its data in, lower case (main.go gives it to each window).
var perfWebDir atomic.Value

type procMemCounters struct {
	cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

// procUsage is the processor time (kernel and user) and the private memory of one process.
func procUsage(pid uint32) (cpu time.Duration, ram uint64, ok bool) {
	h, err := syscall.OpenProcess(0x1000|0x10, false, pid) // QUERY_LIMITED_INFORMATION | VM_READ
	if err != nil {
		if h, err = syscall.OpenProcess(0x1000, false, pid); err != nil {
			return 0, 0, false
		}
	}
	defer syscall.CloseHandle(h)
	var c, e, k, u syscall.Filetime
	if r, _, _ := pGetProcessTimes.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&e)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u))); r == 0 {
		return 0, 0, false
	}
	ticks := (uint64(k.HighDateTime)<<32 | uint64(k.LowDateTime)) + (uint64(u.HighDateTime)<<32 | uint64(u.LowDateTime)) // 100 ns each
	var m procMemCounters
	m.cb = uint32(unsafe.Sizeof(m))
	if r, _, _ := pGetProcessMemory.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); r != 0 {
		ram = uint64(m.PrivateUsage)
	}
	return time.Duration(ticks) * 100, ram, true
}

// perfChild notes, before a window process starts, where its web view keeps its data: beside the settings file the
// window is started with (main.go). The web view's processes carry that folder in their command line, which is how
// they are found when the window that started them is gone (webviewGroups).
func perfChild(cmd *exec.Cmd) {
	for i, a := range cmd.Args {
		if a == "-settings" && i+1 < len(cmd.Args) {
			perfWebDir.Store(strings.ToLower(filepath.Join(filepath.Dir(cmd.Args[i+1]), "webview2")))
		}
	}
}

// procCommandLine is the command line a process was started with ("" if the system does not tell).
func procCommandLine(pid int) string {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // QUERY_LIMITED_INFORMATION
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	buf := make([]byte, 16<<10)
	for try := 0; try < 2; try++ {
		var need uint32
		// ProcessCommandLineInformation (60): a UNICODE_STRING, its text behind it in the same buffer.
		r, _, _ := pNtQueryProcess.Call(uintptr(h), 60, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&need)))
		if r == 0 {
			us := (*struct {
				Length, MaximumLength uint16
				Buffer                uintptr
			})(unsafe.Pointer(&buf[0]))
			base := uintptr(unsafe.Pointer(&buf[0]))
			if us.Buffer < base || us.Buffer+uintptr(us.Length) > base+uintptr(len(buf)) || us.Length < 2 {
				return ""
			}
			off := us.Buffer - base
			return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[off])), us.Length/2))
		}
		if int(need) <= len(buf) || need > 1<<20 {
			return ""
		}
		buf = make([]byte, need)
	}
	return ""
}

// appProcs lists this program, its window processes and the web view's processes that work for them. Which window
// a child is, the app noted when it started it (perfNote).
func appProcs() ([]procInfo, error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	var all []treeProc
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		all = append(all, treeProc{int(e.ProcessID), int(e.ParentProcessID), strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))})
	}
	syscall.CloseHandle(snap)

	dir, _ := perfWebDir.Load().(string)
	ours := func(pid int) bool {
		return dir != "" && strings.Contains(strings.ToLower(procCommandLine(pid)), dir)
	}
	var out []procInfo
	for pid, g := range webviewGroups(os.Getpid(), all, perfKindOf, ours) {
		if cpu, ram, ok := procUsage(uint32(pid)); ok {
			out = append(out, procInfo{PID: pid, Group: g, CPU: cpu, RAM: ram})
		}
	}
	return out, nil
}

// perfKindOf tells which part a child process of the app is, from what was noted when it was started: a window, or
// the solo server, which counts to the program itself.
func perfKindOf(pid int) string {
	perfKindsMu.Lock()
	defer perfKindsMu.Unlock()
	switch k := perfKinds[pid]; k {
	case "app", "tool-prices", "tool-item", "tool-builds", "tool-craft":
		return "window"
	case "overlay", "dash":
		return k
	case planKind, cardKind:
		return "overlay"
	case "solo":
		return "main"
	}
	return ""
}
