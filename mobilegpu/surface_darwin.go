//go:build darwin && cgo

package mobilegpu

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>

static void mg_cf_retain(uintptr_t p) {
	if (p != 0) {
		CFRetain((CFTypeRef)p);
	}
}

static void mg_cf_release(uintptr_t p) {
	if (p != 0) {
		CFRelease((CFTypeRef)p);
	}
}
*/
import "C"

import "sync"

const (
	isApplePlatform   = true
	isAndroidPlatform = false
)

var (
	metalHooksMu      sync.RWMutex
	retainMetalLayer  = func(ptr uintptr) { C.mg_cf_retain(C.uintptr_t(ptr)) }
	releaseMetalLayer = func(ptr uintptr) { C.mg_cf_release(C.uintptr_t(ptr)) }
)

func releaseAndroidWindow(_ uintptr) {}
