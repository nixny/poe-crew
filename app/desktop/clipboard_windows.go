package main

import (
	"runtime"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clipUser32       = windows.NewLazySystemDLL("user32.dll")
	clipKernel32     = windows.NewLazySystemDLL("kernel32.dll")
	pOpenClipboard   = clipUser32.NewProc("OpenClipboard")
	pCloseClipboard  = clipUser32.NewProc("CloseClipboard")
	pClipboardCount  = clipUser32.NewProc("GetClipboardSequenceNumber")
	pGetClipboard    = clipUser32.NewProc("GetClipboardData")
	pGlobalLock      = clipKernel32.NewProc("GlobalLock")
	pGlobalUnlock    = clipKernel32.NewProc("GlobalUnlock")
	pGlobalSize      = clipKernel32.NewProc("GlobalSize")
	pRtlMoveMemoryCB = clipKernel32.NewProc("RtlMoveMemory")
)

const cfUnicodeText = 13

// clipboardText reads the clipboard's text once, at most limit characters of it; "" if there is none or it is longer.
func clipboardText(limit int) string {
	runtime.LockOSThread() // the clipboard belongs to the thread that opened it
	defer runtime.UnlockOSThread()
	for try := 0; ; try++ { // another program may hold it for a moment, the game too while it writes
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			break
		}
		if try == 9 {
			return ""
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboard.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := pGlobalSize.Call(h)
	if size < 2 || size > uintptr(limit)*2 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	buf := make([]uint16, size/2)
	pRtlMoveMemoryCB.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
	for i, c := range buf {
		if c == 0 {
			buf = buf[:i]
			break
		}
	}
	return string(utf16.Decode(buf))
}

// clipboardCount goes up whenever something is copied, without telling what.
func clipboardCount() int64 {
	n, _, _ := pClipboardCount.Call()
	return int64(uint32(n))
}
