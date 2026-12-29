package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	comdlg32              = windows.NewLazySystemDLL("comdlg32.dll")
	pGetOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	pCommDlgExtendedError = comdlg32.NewProc("CommDlgExtendedError")
)

// openFileName is OPENFILENAMEW.
type openFileName struct {
	structSize    uint32
	owner         uintptr
	instance      uintptr
	filter        *uint16
	customFilter  *uint16
	maxCustFilter uint32
	filterIndex   uint32
	file          *uint16
	maxFile       uint32
	fileTitle     *uint16
	maxFileTitle  uint32
	initialDir    *uint16
	title         *uint16
	flags         uint32
	fileOffset    uint16
	fileExtension uint16
	defExt        *uint16
	custData      uintptr
	hook          uintptr
	templateName  *uint16
	reserved      uintptr
	reserved2     uint32
	flagsEx       uint32
}

func init() {
	pickFile = func(title, startDir string) (string, error) {
		type result struct {
			path string
			err  error
		}
		done := make(chan result, 1)
		go func() { // the dialog runs on a thread of its own, in front of the app window
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			// Whatever goes wrong in here ends as an error of the dialog, never as the end of the app: then the page
			// offers its field to type the path into.
			defer func() {
				if r := recover(); r != nil {
					done <- result{"", fmt.Errorf("file dialog: %v", r)}
				}
			}()
			cls, _ := windows.UTF16PtrFromString(windowClass("app"))
			owner, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(cls)), 0)
			buf := make([]uint16, 4096)
			// The filter is a list of texts with a NUL between them and two at its end. windows.StringToUTF16 panics on
			// a NUL inside the text: "choose …" ended the whole app, since the first version (found by the Windows
			// session with a real click, 28.12.).
			filter := utf16.Encode([]rune("Client.txt\x00Client.txt;*.txt\x00*.*\x00*.*\x00\x00"))
			ofn := openFileName{owner: owner, filter: &filter[0], file: &buf[0], maxFile: uint32(len(buf)),
				flags: 0x00080000 | 0x00001000 | 0x00000800 | 0x00000008} // EXPLORER, FILEMUSTEXIST, PATHMUSTEXIST, NOCHANGEDIR
			ofn.structSize = uint32(unsafe.Sizeof(ofn))
			ofn.title, _ = windows.UTF16PtrFromString(title)
			if startDir != "" {
				ofn.initialDir, _ = windows.UTF16PtrFromString(startDir)
			}
			if r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
				if code, _, _ := pCommDlgExtendedError.Call(); code != 0 {
					done <- result{"", syscall.Errno(code)}
					return
				}
				done <- result{"", nil} // cancelled
				return
			}
			done <- result{windows.UTF16ToString(buf), nil}
		}()
		r := <-done
		return r.path, r.err
	}
}
