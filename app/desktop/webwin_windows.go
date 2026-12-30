package main

// WebView2 windows (decision B): the app window and the overlay show local pages of this app in Microsoft's
// built-in browser engine, instead of starting a hidden external browser like version 1 did.
//
// Each window runs in its own small child process ("poecrew-app -webwin app|overlay -url …"). The WebView2 library
// ends the process on some internal errors; in a child process that only closes the window, while the app itself
// (heartbeat, game log, solo server) keeps running and can fall back to the normal browser or restart the overlay.
//
// The overlay is a borderless, always-on-top, transparent window that does not take focus. How Windows lets mouse
// clicks pass through a WebView2 window differs between setups, so there are three window variants
// (POECREW_OVERLAY_STYLE=1, 2 or 3, chosen under "Advanced"); 3 is the standard (overlayStyles).

import (
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

var (
	user32                      = windows.NewLazySystemDLL("user32.dll")
	pCreateSolidBrush           = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
	pRegisterClassExW           = user32.NewProc("RegisterClassExW")
	pCreateWindowExW            = user32.NewProc("CreateWindowExW")
	pAdjustWindowRectEx         = user32.NewProc("AdjustWindowRectEx")
	pDefWindowProcW             = user32.NewProc("DefWindowProcW")
	pGetMessageW                = user32.NewProc("GetMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessageW           = user32.NewProc("DispatchMessageW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pUpdateWindow               = user32.NewProc("UpdateWindow")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	pLoadCursorW                = user32.NewProc("LoadCursorW")
	pSetWindowPos               = user32.NewProc("SetWindowPos")
	pGetWindowRect              = user32.NewProc("GetWindowRect")
	pSystemParametersInfoW      = user32.NewProc("SystemParametersInfoW")
	pMonitorFromPoint           = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	pSetProcessDpiAwarenessCtx  = user32.NewProc("SetProcessDpiAwarenessContext") // Windows 10 1703 and later
	pSetProcessDPIAware         = user32.NewProc("SetProcessDPIAware")
	pGetDpiForSystem            = user32.NewProc("GetDpiForSystem") // Windows 10 1607 and later
)

const (
	wsOverlapped     = 0x00CF0000 // WS_OVERLAPPEDWINDOW
	wsMaximizeBox    = 0x00010000
	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	wsExNoRedirBmp   = 0x00200000
	wmSize           = 0x0005
	wmSetFocus       = 0x0007
	wmGetMinMaxInfo  = 0x0024
	wmDestroy        = 0x0002
	wmDpiChanged     = 0x02E0
	swpNoZOrderNoAct = 0x0014 // SWP_NOZORDER | SWP_NOACTIVATE
	spiGetWorkArea   = 0x0030
	cwUseDefault     = 0x80000000
	swShowNoActivate = 4
	swShow           = 5
	lwaAlpha         = 0x2
	smCxScreen       = 0
	smCyScreen       = 1
)

type winRect struct{ left, top, right, bottom int32 }

// minMaxInfo is what Windows asks a window for before it is sized (WM_GETMINMAXINFO).
type minMaxInfo struct{ reserved, maxSize, maxPos, minTrack, maxTrack struct{ x, y int32 } }

// appLimits: this process is the app window, dragged only between its smallest and largest page area (winsize.go).
var appLimits bool

// appStyle is the app window's frame: a border to drag, no maximize button (the largest size is not the screen's).
const appStyle = wsOverlapped &^ wsMaximizeBox

// appFrame is the window size, frame and title bar included, of a page area in pixels at 100 %, at the scale now.
func appFrame(w, h int32) (int32, int32) {
	r := winRect{0, 0, w * curDPI / 96, h * curDPI / 96}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), appStyle, 0, 0)
	return r.right - r.left, r.bottom - r.top
}

// appMinMax fills in the app window's limits. A screen smaller than the smallest size wins: the window still fits.
func appMinMax(mm *minMaxInfo) {
	mm.minTrack.x, mm.minTrack.y = appFrame(appMinW, appMinH)
	mm.maxTrack.x, mm.maxTrack.y = appFrame(appMaxW, appMaxH)
	var wa winRect
	if ok, _, _ := pSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); ok != 0 {
		mm.minTrack.x, mm.minTrack.y = min(mm.minTrack.x, wa.right-wa.left), min(mm.minTrack.y, wa.bottom-wa.top)
	}
}

var curDPI int32 = 96 // the scale the window is drawn for now

// dpiAware makes the window process per-monitor DPI aware, so WebView2 draws sharp at 125 % or 150 % and the
// page fills exactly the window (seen in the VM test: unaware, the overlay cut its text off at 150 %). It returns
// the scale for sizes given at 100 %.
func dpiAware() func(uintptr) uintptr {
	if pSetProcessDpiAwarenessCtx.Find() == nil {
		pSetProcessDpiAwarenessCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	} else if pSetProcessDPIAware.Find() == nil {
		pSetProcessDPIAware.Call()
	}
	dpi := uintptr(96)
	if pGetDpiForSystem.Find() == nil {
		if d, _, _ := pGetDpiForSystem.Call(); d >= 96 {
			dpi = d
		}
	}
	curDPI = int32(dpi)
	return func(v uintptr) uintptr { return v * dpi / 96 }
}

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background windows.Handle
	menuName, className                *uint16
	iconSm                             windows.Handle
}

type winMsg struct {
	hwnd    windows.Handle
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

// errNoWebView2 means the WebView2 runtime is not installed (point H in v2/FRAGEN.md).
var errNoWebView2 = errors.New("WebView2 runtime not installed")

// webView2Version returns the installed WebView2 runtime version, or "" if there is none.
func webView2Version() string {
	v, err := webviewloader.GetInstalledVersion()
	if err != nil {
		return ""
	}
	return v
}

var activeChromium *edge.Chromium // the one browser of this child process, for resizing

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmSize:
		if activeChromium != nil {
			activeChromium.Resize()
		}
	case wmSetFocus: // the window came to the front: the page in it gets the focus (keys, document.hasFocus)
		if activeChromium != nil {
			activeChromium.Focus()
		}
		return 0
	case wmDpiChanged: // moved to a screen with another scale: keep the size the same to the eye
		if nd := int32(wp & 0xFFFF); nd >= 96 && nd != curDPI {
			var r winRect
			pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			w, h := (r.right-r.left)*nd/curDPI, (r.bottom-r.top)*nd/curDPI
			curDPI = nd
			pSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(w), uintptr(h), swpNoZOrderNoAct)
		}
		return 0
	case wmGetMinMaxInfo:
		if appLimits && lp != 0 {
			appMinMax((*minMaxInfo)(*(*unsafe.Pointer)(unsafe.Pointer(&lp)))) // lp is Windows' pointer to the structure
			return 0
		}
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

// runWebWindow shows url in a WebView2 window and returns when the window is closed.
// kind is "app" or "dash" (normal windows: the app page, the dashboard on this PC) or "overlay" (transparent, always
// on top). dataDir holds WebView2's own files.
func runWebWindow(kind, url, dataDir string) error {
	runtime.LockOSThread() // all window and WebView2 calls must happen on one OS thread
	if webView2Version() == "" {
		return errNoWebView2
	}
	go exitWithParent()
	px := dpiAware()
	// Sounds must play without a click in the page (the overlay never gets clicked). POECREW_WEBVIEW_ARGS adds more
	// for diagnosis, e.g. --remote-debugging-port=9222.
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", strings.TrimSpace("--autoplay-policy=no-user-gesture-required "+os.Getenv("POECREW_WEBVIEW_ARGS")))
	over := overlayKind(kind)
	if over {
		os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "00000000") // transparent page background
	}

	inst, err := getModuleHandle()
	if err != nil {
		return err
	}
	cls, _ := windows.UTF16PtrFromString(windowClass(kind))
	cursor, _, _ := pLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassEx{wndProc: windows.NewCallback(wndProc), instance: inst, cursor: windows.Handle(cursor), className: cls}
	if !over {
		// The app's sign in the title bar and on the taskbar button; without it Windows shows its placeholder.
		wc.icon, wc.iconSm = windows.Handle(appIcon(11)), windows.Handle(appIcon(49)) // SM_CXICON, SM_CXSMICON
		// The app's dark ground (#04061A) from the first moment (design §48): without a brush the window shows
		// whatever was behind it, then WebView2's white, until the page has drawn. A COLORREF is 0x00BBGGRR.
		brush, _, _ := pCreateSolidBrush.Call(0x001A0604)
		wc.background = windows.Handle(brush)
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("register window class: %v", err)
	}

	title, _ := windows.UTF16PtrFromString("Crew")
	var exStyle, style uintptr
	// The app window opens at the size its pages need without scrolling (wish from the test, 21.12.): wider than
	// 900 px, where the design switches to its narrow, stacked layout, and as high as the assistant's steps.
	x, y, w, h := uintptr(cwUseDefault), uintptr(cwUseDefault), px(appStdW), px(appStdH)
	opens := func() (uintptr, uintptr) { w, h := winSize(kind); return px(uintptr(w)), px(uintptr(h)) }
	if kind == "dash" { // the dashboard's pages are wide
		title, _ = windows.UTF16PtrFromString("Crew – Dashboard")
		w, h = opens()
	}
	if name := toolTitle(kind, os.Getenv("POECREW_LANG")); name != "" {
		title, _ = windows.UTF16PtrFromString("Crew – " + name)
		w, h = opens()
	}
	if over {
		if exStyle, style = overlayStyles(); kind == cardKind {
			exStyle |= wsExLayered // it stands in the middle of the game: clicks pass through it in every variant
		}
		// A column along the chosen side, as high as the screen above the taskbar: the cards stack at its top or
		// bottom (overlay.css). Wider with the size setting. Click-through, so its empty part never gets in the way.
		size, err := strconv.Atoi(os.Getenv("POECREW_OVERLAY_SIZE"))
		if err != nil || size == 0 {
			size = 100
		}
		size = min(max(size, 50), 200)
		screenW, _, _ := pGetSystemMetrics.Call(smCxScreen)
		left, top, right, bottom := uintptr(0), uintptr(0), screenW, uintptr(px(1080))
		var wa winRect
		if r, _, _ := pSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); r != 0 {
			left, top, right, bottom = uintptr(wa.left), uintptr(wa.top), uintptr(wa.right), uintptr(wa.bottom)
		}
		w, h = px(uintptr(420*size/100+16)), bottom-top
		y = top
		switch c := os.Getenv("POECREW_OVERLAY_CORNER"); {
		case kind == planKind: // wide, in the middle (craftmenu.go)
			screenH, _, _ := pGetSystemMetrics.Call(smCyScreen) // the game's panels go by the whole screen, not by what the taskbar leaves
			w = uintptr(planWidth(int(screenW), int(screenH), size, float64(px(1000))/1000))
			x = (screenW - w) / 2
		case strings.HasSuffix(c, "l"):
			x = left + px(8)
		case strings.HasSuffix(c, "c"): // the middle of the screen's width
			x = left + (right-left-w)/2
		default:
			x = right - w - px(8)
		}
	} else {
		style = wsOverlapped
		if kind == "app" { // dragged freely within its limits (nixny, 24.12.; winsize.go); the dashboard has none
			style, appLimits = appStyle, true
		}
		r := winRect{0, 0, int32(w), int32(h)} // w and h are the page's size: add the frame and the title bar
		if ok, _, _ := pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), style, 0, exStyle); ok != 0 {
			w, h = uintptr(r.right-r.left), uintptr(r.bottom-r.top)
		}
		var wa winRect // small or highly scaled screens: the window fits above the taskbar, centred
		if r, _, _ := pSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0); r != 0 {
			waW, waH := uintptr(wa.right-wa.left), uintptr(wa.bottom-wa.top)
			w, h = min(w, waW), min(h, waH)
			x, y = uintptr(wa.left)+(waW-w)/2, uintptr(wa.top)+(waH-h)/2
			// The tools' windows lie beside each other a little, so each can be seen: one step per tool, where there is room.
			if i := strings.Index("prices item builds", strings.TrimPrefix(kind, toolKind)); strings.HasPrefix(kind, toolKind) && i > 0 {
				d := px(32)
				if i > 7 {
					d *= 2
				}
				x, y = x+min(d, (waW-w)/2), y+min(d, (waH-h)/2)
			}
		}
	}
	hwnd, _, err := pCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		style, x, y, w, h, 0, 0, uintptr(inst), 0)
	if hwnd == 0 {
		return fmt.Errorf("create window: %v", err)
	}
	if exStyle&wsExLayered != 0 {
		pSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha) // fully visible; layered only for click-through
	}

	// The window must be shown before WebView2 is put into it, else WebView2 stays white (seen on Windows 11 26H2).
	show := uintptr(swShow)
	if over {
		show = swShowNoActivate // never steal the focus from the game
	}
	pShowWindow.Call(hwnd, show)
	pUpdateWindow.Call(hwnd)
	if !over {
		windowToFront(hwnd) // opened again from the tray or by a second start, it came up behind the other windows
	}

	chromium := edge.NewChromium()
	chromium.DataPath = dataDir
	if kind == cardKind {
		chromium.MessageCallback = func(word string) { placeCard(hwnd, chromium, cardWidth(word)) }
	}
	activeChromium = chromium
	if !chromium.Embed(hwnd) {
		return errors.New("WebView2 could not be started")
	}
	chromium.Resize()
	chromium.Show()
	if settings, err := chromium.GetSettings(); err == nil {
		settings.PutAreDevToolsEnabled(os.Getenv("POECREW_DEVTOOLS") == "1")
		settings.PutAreDefaultContextMenusEnabled(false)
		settings.PutIsStatusBarEnabled(false)
		settings.PutIsZoomControlEnabled(!over)
	}
	if c2 := chromium.GetController().GetICoreWebView2Controller2(); c2 != nil {
		if over {
			c2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{}) // fully transparent
		} else {
			c2.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 255, R: 4, G: 6, B: 26}) // dark before the page draws (design §48)
		}
	}
	if err := linksToBrowser(chromium, url); err != nil {
		log.Printf("links open in a window of the app: %v", err)
	}
	chromium.Navigate(url)
	if fg, _, _ := pGetForegroundWindow.Call(); !over && fg == hwnd { // it came to the front before its page was there (wmSetFocus)
		chromium.Focus()
	}

	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // 0 = WM_QUIT, -1 = error
			return nil
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// placeCard puts the card's window beside the mouse, on the screen the mouse is on, and tells its page how far down that is.
// The mouse is looked at once for that. w: the page's width, 0 = nothing was asked.
func placeCard(hwnd uintptr, page *edge.Chromium, w int) {
	var pt struct{ x, y int32 }
	if r, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); w <= 0 || r == 0 {
		return
	}
	mi := struct {
		size          uint32
		monitor, work winRect
		flags         uint32
	}{size: 40}
	mon, _, _ := pMonitorFromPoint.Call(*(*uintptr)(unsafe.Pointer(&pt)), 2) // MONITOR_DEFAULTTONEAREST; a POINT goes by value
	if r, _, _ := pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return
	}
	wa, y := mi.work, 0.0
	for range 2 { // on a screen with another scale Windows tells the window so in between, and wndProc makes it another size
		wide, x := min(w*int(curDPI)/96, int(wa.right-wa.left)), 0
		x, y = cardPlace(int(pt.x), int(pt.y), int(wa.left), int(wa.top), int(wa.right), int(wa.bottom), int(mi.monitor.bottom-mi.monitor.top), wide)
		pSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(wa.top), uintptr(wide), uintptr(wa.bottom-wa.top), swpNoZOrderNoAct)
	}
	page.Eval(fmt.Sprintf("cardAt(%.4f)", y))
}

// overlayStyles returns the window styles of the chosen overlay variant (POECREW_OVERLAY_STYLE; without a choice 3).
//
//	1: layered + transparent  – the classic click-through window
//	2: no redirection bitmap  – the composition way WebView2 prefers for transparency; clicks may not pass through
//	3: both combined
//
// 3 is the standard since 25.12.: with 1, the standard before, the window's empty part came up black instead of
// transparent when the PC was busy while the overlay started (6 of 17 starts with all cores loaded in the Windows
// test VM, the cards drawn on top of the black), and it stayed black until the window was started again. A window
// without a redirection bitmap has no surface of its own that could show: 0 of 15 starts with 3, 0 of 5 with 2,
// and 3 also stayed clear when the screen's scale changed while it ran. With 3 clicks pass through, the window
// takes no focus and the keys work (seen there). Setting the page's background transparent earlier did not help.
// Not seen yet: a real graphics card, the real game. Who chose 1 or 2 keeps it.
func overlayStyles() (exStyle, style uintptr) {
	base := uintptr(wsExTopmost | wsExToolWindow | wsExNoActivate | wsExTransparent)
	n, _ := strconv.Atoi(os.Getenv("POECREW_OVERLAY_STYLE"))
	switch n {
	case 1:
		return base | wsExLayered, wsPopup
	case 2:
		return base | wsExNoRedirBmp, wsPopup
	default:
		return base | wsExNoRedirBmp | wsExLayered, wsPopup
	}
}

// exitWithParent ends this window process when the app that started it ends, whatever way it ended (closed,
// crashed, killed), so no overlay is left behind on its own.
func exitWithParent() {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(os.Getppid()))
	if err != nil {
		os.Exit(0) // the app is already gone
	}
	windows.WaitForSingleObject(h, windows.INFINITE)
	os.Exit(0)
}

func getModuleHandle() (windows.Handle, error) {
	var h windows.Handle
	err := windows.GetModuleHandleEx(0, nil, &h)
	return h, err
}
