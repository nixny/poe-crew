//go:build darwin && cgo

package core

/*
#cgo LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>

// crewIdleSeconds: seconds since the last mouse, keyboard or trackpad input in this login session (all apps, not
// only ours). Needs no permission: the system only says how long it was, not what was typed.
static double crewIdleSeconds(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGAnyInputEventType);
}

// crewKeySeconds: seconds since any key was pressed; which one it does not say. Needs no permission either.
static double crewKeySeconds(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGEventKeyDown);
}

// crewClickSeconds: seconds since a mouse button was pressed. Needs no permission either.
static double crewClickSeconds(void) {
	double l = CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGEventLeftMouseDown);
	double r = CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGEventRightMouseDown);
	return l < r ? l : r;
}

// crewCtrlOrShift: whether Ctrl or Shift is held now, or one of the keys beside them was a moment ago. Needs no permission either.
static int crewCtrlOrShift(void) {
	return (CGEventSourceFlagsState(kCGEventSourceStateCombinedSessionState) & (kCGEventFlagMaskControl | kCGEventFlagMaskShift)) != 0
		|| CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGEventFlagsChanged) < 0.06;
}
*/
import "C"

import "math"

// KeySeconds is how long ago a key was pressed last, in any program.
func KeySeconds() float64 { return float64(C.crewKeySeconds()) }

// ClickSeconds is how long ago a mouse button was pressed last, in any program.
func ClickSeconds() float64 { return float64(C.crewClickSeconds()) }

// CtrlOrShift tells whether one of the two is held now or was a moment ago.
func CtrlOrShift() bool { return C.crewCtrlOrShift() != 0 }

func init() {
	IdleSeconds = func() (float64, bool) {
		s := float64(C.crewIdleSeconds())
		if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
			return 0, false
		}
		return s, true
	}
}
