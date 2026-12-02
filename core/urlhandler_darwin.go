//go:build darwin && cgo

package core

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa

void registerMacOSURLHandler(void);
*/
import "C"

import "sync"

var (
	macOSURLMu      sync.RWMutex
	macOSURLHandler func(string)
)

// SetMacOSURLHandler registers the Go callback invoked by macOS Apple Events.
func SetMacOSURLHandler(fn func(string)) {
	macOSURLMu.Lock()
	macOSURLHandler = fn
	macOSURLMu.Unlock()
}

//export goHandleMacOSURL
func goHandleMacOSURL(rawURL *C.char) {
	if rawURL == nil {
		return
	}
	raw := C.GoString(rawURL)
	macOSURLMu.RLock()
	fn := macOSURLHandler
	macOSURLMu.RUnlock()
	if fn != nil {
		fn(raw)
	}
}

func registerOSURLHandler() {
	C.registerMacOSURLHandler()
}
