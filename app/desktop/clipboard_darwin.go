//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=13.0
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>
#include <string.h>
#import <Cocoa/Cocoa.h>

// crewClipboard is the clipboard's text, or NULL if there is none or it is longer than max bytes. The caller frees it.
static char *crewClipboard(int max) {
	@autoreleasepool {
		NSString *s = [NSPasteboard.generalPasteboard stringForType:NSPasteboardTypeString];
		if (!s || [s lengthOfBytesUsingEncoding:NSUTF8StringEncoding] > (NSUInteger)max) return NULL;
		return strdup(s.UTF8String);
	}
}

// crewClipboardCount goes up whenever something is copied; it does not look at what.
static long crewClipboardCount(void) { @autoreleasepool { return (long)NSPasteboard.generalPasteboard.changeCount; } }
*/
import "C"

import "unsafe"

// clipboardText reads the clipboard's text once; "" if there is none or it is longer than limit. Newer macOS versions
// ask the player the first time whether Crew may.
func clipboardText(limit int) string {
	c := C.crewClipboard(C.int(limit))
	if c == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

// clipboardCount goes up whenever something is copied, without telling what.
func clipboardCount() int64 { return int64(C.crewClipboardCount()) }
