package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

func init() {
	uninstallApp = func(dataDir, exe string) error {
		if err := removeLater(dataDir, exe, installedHere(exe)); err != nil {
			return err
		}
		uninstallTraces()
		if sideName == "" { // the entries are the installed app's
			uninstallEntries()
		}
		return nil
	}
}

// removeLater starts a detached cmd that waits until the app has ended, ends its window processes (they hold the
// program file), then deletes the data folder, what an update or a failed one left next to the program
// (core/update.go: .prev, .bad, .new) and the program. Windows deletes nothing that is still open, and the web view's
// own processes end a little after the app: what is still there is tried again, for up to half a minute.
func removeLater(dataDir, exe string, own bool) error {
	script := `ping -n 3 127.0.0.1 >nul & taskkill /f /im "` + filepath.Base(exe) + `" >nul 2>&1 & ping -n 2 127.0.0.1 >nul`
	again := func(del, path string) {
		script += ` & (for /l %i in (1,1,30) do if exist "` + path + `" (` + del + ` "` + path + `" >nul 2>&1 & if exist "` + path + `" ping -n 2 127.0.0.1 >nul))`
	}
	if dataDir != "" {
		again("rmdir /s /q", dataDir)
	}
	for _, end := range []string{".prev", ".bad", ".new", ".new.part", ""} {
		again("del /f /q", exe+end)
	}
	if own {
		again("rmdir", filepath.Dir(exe)) // the folder the app made for itself, if nothing else is in it
	}
	cmd := exec.Command("cmd.exe")
	cmd.Dir = os.TempDir() // Windows keeps the folder a program works in, and from the start menu that is the app's own
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /c "` + script + `"`,
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000008, // CREATE_NO_WINDOW | DETACHED_PROCESS
	}
	return cmd.Start()
}

// uninstallTraces removes the rest: the note Windows keeps when the player switched the autostart off in the Task
// Manager, and the downloaded setup of WebView2 (wv2install_windows.go). A rule in the Windows firewall stays: only an
// administrator can delete it.
func uninstallTraces() {
	if k, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE); err == nil {
		k.DeleteValue(appName())
		k.Close()
	}
	setups, _ := filepath.Glob(filepath.Join(os.TempDir(), "poecrew-wv2*"))
	for _, dir := range setups {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("uninstall: %v", err)
		}
	}
}

const approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
