//go:build !(darwin && cgo)

package mobilegpu

import (
	"runtime"
	"sync"
)

const isApplePlatform = false

var isAndroidPlatform = runtime.GOOS == "android"

var (
	metalHooksMu      sync.RWMutex
	retainMetalLayer  func(uintptr)
	releaseMetalLayer func(uintptr)
)

func releaseAndroidWindow(_ uintptr) {}
