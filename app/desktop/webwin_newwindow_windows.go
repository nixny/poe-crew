package main

// Links that ask for a new window. Left alone, WebView2 opens a bare window of its own for them; the user expects the
// browser (newWindowTarget). go-webview2 does not offer this event, so the little COM it takes is here.

import (
	"errors"
	"fmt"
	"log"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// comObject is any COM object: a pointer to the table of its functions. Their places are fixed by WebView2.h.
type comObject struct{ vtbl *[64]uintptr }

const (
	comRelease                 = 2
	controllerGetCoreWebView2  = 25 // ICoreWebView2Controller
	webviewAddNewWindowRequest = 44 // ICoreWebView2
	newWindowArgsGetURI        = 3  // ICoreWebView2NewWindowRequestedEventArgs
	newWindowArgsPutHandled    = 6
)

func (o *comObject) call(fn int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vtbl[fn], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(r) < 0 {
		return fmt.Errorf("WebView2 call %d: 0x%08x", fn, uint32(r))
	}
	return nil
}

// newWindowHandler is the ICoreWebView2NewWindowRequestedEventHandler. There is one per process (a child process has
// one window) and it lives as long as the process, so nothing is counted.
type newWindowHandler struct {
	vtbl *[4]uintptr
	own  string
}

var (
	newWindows           newWindowHandler
	iidUnknown           = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidNewWindowsHandler = windows.GUID{Data1: 0xD4C185FE, Data2: 0xC81C, Data3: 0x4989, Data4: [8]byte{0x97, 0xAF, 0x2D, 0x3F, 0xA7, 0xAB, 0x56, 0x51}}
)

// linksToBrowser hands links that ask for a new window to the default browser; own is the address of this window.
func linksToBrowser(c *edge.Chromium, own string) error {
	ctl := (*comObject)(unsafe.Pointer(c.GetController()))
	if ctl == nil {
		return errors.New("no WebView2 controller")
	}
	var view *comObject
	if err := ctl.call(controllerGetCoreWebView2, uintptr(unsafe.Pointer(&view))); err != nil {
		return err
	}
	defer view.call(comRelease)
	newWindows.own = own
	newWindows.vtbl = &[4]uintptr{
		windows.NewCallback(func(h *newWindowHandler, iid *windows.GUID, out **newWindowHandler) uintptr {
			if *iid != iidUnknown && *iid != iidNewWindowsHandler {
				*out = nil
				return uintptr(windows.E_NOINTERFACE)
			}
			*out = h
			return 0
		}),
		windows.NewCallback(func(*newWindowHandler) uintptr { return 1 }), // AddRef
		windows.NewCallback(func(*newWindowHandler) uintptr { return 1 }), // Release
		windows.NewCallback(func(h *newWindowHandler, _ uintptr, args *comObject) uintptr {
			h.asked(args)
			return 0
		}),
	}
	var token int64
	return view.call(webviewAddNewWindowRequest, uintptr(unsafe.Pointer(&newWindows)), uintptr(unsafe.Pointer(&token)))
}

func (h *newWindowHandler) asked(args *comObject) {
	var s *uint16
	u := ""
	if err := args.call(newWindowArgsGetURI, uintptr(unsafe.Pointer(&s))); err == nil && s != nil {
		u = windows.UTF16PtrToString(s)
		windows.CoTaskMemFree(unsafe.Pointer(s))
	}
	to := newWindowTarget(u, h.own)
	if to == newWindowApp {
		return // WebView2 opens its window, as for the overlay examples
	}
	if err := args.call(newWindowArgsPutHandled, 1); err != nil {
		log.Printf("link: %v", err)
		return // WebView2 opens its window: better there than twice
	}
	if to == newWindowBrowser {
		go openBrowser(u) // starting a program can take a moment, the window must not wait for it
	}
}
