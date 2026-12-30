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
*/
import "C"

import "math"

// KeySeconds is how long ago a key was pressed last, in any program.
func KeySeconds() float64 { return float64(C.crewKeySeconds()) }

func init() {
	IdleSeconds = func() (float64, bool) {
		s := float64(C.crewIdleSeconds())
		if math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
			return 0, false
		}
		return s, true
	}
}
