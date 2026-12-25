package core

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procGetLastInputInfo         = user32.NewProc("GetLastInputInfo")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetTickCount             = kernel32.NewProc("GetTickCount")
	xinput                       = syscall.NewLazyDLL("xinput1_4.dll")
	procXInputGetState           = xinput.NewProc("XInputGetState")
	padLast                      [4]uint32
	padSeen                      [4]bool
)

// lastInputInfo is Windows' LASTINPUTINFO: when the last input (mouse, keyboard) came, in ticks since boot.
type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

func init() {
	IdleSeconds = func() (float64, bool) {
		li := lastInputInfo{cbSize: uint32(unsafe.Sizeof(lastInputInfo{}))}
		if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
			return 0, false
		}
		now, _, _ := procGetTickCount.Call()
		return float64(uint32(now)-li.dwTime) / 1000, true // uint32: right across the tick counter's wrap (49 days)
	}
	GameFocused = winGameFocused
	PadActive = winPadActive
}

// winGameFocused: is the window in front one of a PathOfExile*.exe (as version 1 asked)?
func winGameFocused() (bool, bool) {
	hw, _, _ := procGetForegroundWindow.Call()
	if hw == 0 {
		return false, true // no window in front (the desktop, a lock screen)
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hw, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false, false
	}
	h, err := syscall.OpenProcess(0x1000, false, pid) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false, false
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := procQueryFullProcessImageW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return false, false
	}
	return strings.HasPrefix(strings.ToLower(filepath.Base(syscall.UTF16ToString(buf[:n]))), "pathofexile"), true
}

// winPadActive: did anything happen on a controller since the last call (XInput, up to 4 controllers; the packet
// number changes with every change of its state)?
func winPadActive() (active, ok bool) {
	if procXInputGetState.Find() != nil {
		return false, false
	}
	for i := 0; i < 4; i++ {
		var st struct {
			Packet  uint32
			Buttons uint16
			LT, RT  uint8
			LX, LY  int16
			RX, RY  int16
		}
		if r, _, _ := procXInputGetState.Call(uintptr(i), uintptr(unsafe.Pointer(&st))); r != 0 {
			padSeen[i] = false // not connected
			continue
		}
		if padSeen[i] && st.Packet != padLast[i] {
			active = true
		}
		padLast[i], padSeen[i] = st.Packet, true
	}
	return active, true
}
