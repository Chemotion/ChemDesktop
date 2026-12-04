//go:build !linux

package core

import "context"

// waitForTrayHost: Windows and macOS always provide a tray / menu bar.
func waitForTrayHost(context.Context, func()) bool { return true }
