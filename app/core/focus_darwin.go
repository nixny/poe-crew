//go:build darwin && cgo

package core

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework GameController
#import <AppKit/AppKit.h>
#import <GameController/GameController.h>
#include <stdlib.h>
#include <string.h>

// crewFrontApp: name and program file of the app in front (lower case is done in Go); NULL if none. The caller
// frees the string.
static char *crewFrontApp(void) {
	@autoreleasepool {
		NSRunningApplication *a = NSWorkspace.sharedWorkspace.frontmostApplication;
		if (!a) return NULL;
		NSString *s = [NSString stringWithFormat:@"%@\n%@", a.localizedName ?: @"", a.executableURL.lastPathComponent ?: @""];
		return strdup(s.UTF8String ?: "");
	}
}

// crewPadState: a fingerprint of every button, trigger and stick of all connected controllers; it changes when
// anything is touched. *n gets the number of controllers. Input reaches a background app only with
// shouldMonitorBackgroundEvents (macOS 11.3); the Crew app is in the background while the game is played.
static double crewPadState(int *n) {
	@autoreleasepool {
		if (@available(macOS 11.3, *)) GCController.shouldMonitorBackgroundEvents = YES;
		NSArray<GCController *> *cs = GCController.controllers;
		*n = (int)cs.count;
		double sum = 0;
		int i = 0;
		for (GCController *c in cs) {
			i++;
			if (@available(macOS 11.0, *)) {
				GCPhysicalInputProfile *p = c.physicalInputProfile;
				for (NSString *name in p.buttons) sum += (i * 131 + (double)(name.hash % 997)) * p.buttons[name].value;
				for (NSString *name in p.axes) sum += (i * 137 + (double)(name.hash % 991)) * p.axes[name].value;
				for (NSString *name in p.dpads) {
					GCControllerDirectionPad *d = p.dpads[name];
					sum += (i * 139 + (double)(name.hash % 983)) * (d.xAxis.value * 3 + d.yAxis.value * 7);
				}
			}
		}
		return sum;
	}
}
*/
import "C"

import (
	"strings"
	"sync"
	"unsafe"
)

var padLast struct {
	sync.Mutex
	seen  bool
	state float64
}

func init() {
	GameFocused = func() (bool, bool) {
		p := C.crewFrontApp()
		if p == nil {
			return false, false
		}
		s := strings.ToLower(C.GoString(p))
		C.free(unsafe.Pointer(p))
		return strings.Contains(s, "pathofexile") || strings.Contains(s, "path of exile"), true
	}
	// PadActive compares the controllers' fingerprint with the one of the last call (every 15 s): a change means
	// the controller was used in between. The first call only remembers.
	PadActive = func() (bool, bool) {
		var n C.int
		st := float64(C.crewPadState(&n))
		padLast.Lock()
		defer padLast.Unlock()
		used := padLast.seen && n > 0 && st != padLast.state
		padLast.seen, padLast.state = true, st
		return used, true
	}
}
