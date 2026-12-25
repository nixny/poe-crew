package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

var vdfPath = regexp.MustCompile(`"path"\s+"([^"]+)"`)

// gameDirs lists folders where PoE 2 may be installed: next to a running game, Steam libraries from
// libraryfolders.vdf, and the usual folders on every drive.
func gameDirs() []string {
	var out []string
	out = append(out, runningGameDirs()...)
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		root := os.Getenv(env)
		if root == "" {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(root, "Steam", "steamapps", "libraryfolders.vdf")); err == nil {
			for _, m := range vdfPath.FindAllStringSubmatch(string(b), -1) {
				lib := strings.ReplaceAll(m[1], `\\`, `\`)
				out = append(out, filepath.Join(lib, "steamapps", "common", "Path of Exile 2"))
			}
		}
	}
	for d := 'C'; d <= 'Z'; d++ {
		root := string(d) + `:\`
		if _, err := os.Stat(root); err != nil {
			continue
		}
		for _, sub := range []string{
			`Program Files (x86)\Grinding Gear Games\Path of Exile 2`, `Program Files\Grinding Gear Games\Path of Exile 2`,
			`Program Files (x86)\Steam\steamapps\common\Path of Exile 2`, `Program Files\Steam\steamapps\common\Path of Exile 2`,
			`SteamLibrary\steamapps\common\Path of Exile 2`, `Steam\steamapps\common\Path of Exile 2`,
			`Games\Path of Exile 2`, `Games\Steam\steamapps\common\Path of Exile 2`,
			`Games\SteamLibrary\steamapps\common\Path of Exile 2`, `Grinding Gear Games\Path of Exile 2`, `Path of Exile 2`,
		} {
			out = append(out, filepath.Join(root, sub))
		}
	}
	return out
}

var (
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	procQueryFullProcessImageW = kernel32.NewProc("QueryFullProcessImageNameW")
)

// runningGameDirs returns the folders of running PathOfExile*.exe processes.
func runningGameDirs() []string {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []string
	for err := syscall.Process32First(snap, &pe); err == nil; err = syscall.Process32Next(snap, &pe) {
		if !strings.HasPrefix(strings.ToLower(syscall.UTF16ToString(pe.ExeFile[:])), "pathofexile") {
			continue
		}
		h, err := syscall.OpenProcess(0x1000, false, pe.ProcessID) // PROCESS_QUERY_LIMITED_INFORMATION
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		r, _, _ := procQueryFullProcessImageW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
		syscall.CloseHandle(h)
		if r != 0 {
			out = append(out, filepath.Dir(syscall.UTF16ToString(buf[:n])))
		}
	}
	return out
}
