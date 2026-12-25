package main

// Installing the WebView2 runtime when it is missing (point H in v2/FRAGEN.md), only when the player clicks for it.
// The setup comes from Microsoft's official link over HTTPS and is started only if Windows confirms its digital
// signature (WinVerifyTrust). Without admin rights it installs for the current user only.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// webView2Bootstrapper is Microsoft's "Evergreen Bootstrapper" (about 2 MB; it downloads the rest).
const webView2Bootstrapper = "https://go.microsoft.com/fwlink/p/?LinkId=2124703"

func installWebView2() error {
	resp, err := countedClient("other", 2*time.Minute).Get(webView2Bootstrapper) // counts as traffic (netcount.go)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	dir, err := os.MkdirTemp("", "poecrew-wv2")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "MicrosoftEdgeWebview2Setup.exe")
	f, err := os.Create(p)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 20<<20))
	f.Close()
	if err != nil {
		return err
	}
	if err := verifySignature(p); err != nil {
		os.Remove(p)
		return err
	}
	return exec.Command(p, "/install").Start()
}

var (
	wintrust          = windows.NewLazySystemDLL("wintrust.dll")
	pWinVerifyTrust   = wintrust.NewProc("WinVerifyTrust")
	actionGenericVer2 = windows.GUID{Data1: 0x00AAC56B, Data2: 0xCD44, Data3: 0x11D0,
		Data4: [8]byte{0x8C, 0xC2, 0x00, 0xC0, 0x4F, 0xC2, 0x95, 0xEE}} // WINTRUST_ACTION_GENERIC_VERIFY_V2
)

type wintrustFileInfo struct {
	size      uint32
	filePath  *uint16
	file      windows.Handle
	knownSubj *windows.GUID
}

type wintrustData struct {
	size               uint32
	policyCallbackData uintptr
	sipClientData      uintptr
	uiChoice           uint32
	revocationChecks   uint32
	unionChoice        uint32
	file               *wintrustFileInfo
	stateAction        uint32
	stateData          windows.Handle
	urlReference       *uint16
	provFlags          uint32
	uiContext          uint32
	signatureSettings  uintptr
}

// verifySignature asks Windows whether the file carries a valid, trusted digital signature.
func verifySignature(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	fi := wintrustFileInfo{filePath: p}
	fi.size = uint32(unsafe.Sizeof(fi))
	data := wintrustData{uiChoice: 2 /* WTD_UI_NONE */, unionChoice: 1 /* WTD_CHOICE_FILE */, file: &fi,
		stateAction: 1 /* WTD_STATEACTION_VERIFY */}
	data.size = uint32(unsafe.Sizeof(data))
	r, _, _ := pWinVerifyTrust.Call(uintptr(windows.InvalidHandle), uintptr(unsafe.Pointer(&actionGenericVer2)), uintptr(unsafe.Pointer(&data)))
	data.stateAction = 2 // WTD_STATEACTION_CLOSE
	pWinVerifyTrust.Call(uintptr(windows.InvalidHandle), uintptr(unsafe.Pointer(&actionGenericVer2)), uintptr(unsafe.Pointer(&data)))
	if r != 0 {
		return errors.New("the downloaded WebView2 setup is not validly signed")
	}
	return nil
}
