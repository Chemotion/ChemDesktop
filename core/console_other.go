//go:build !windows

package core

// AttachParentConsole is a no-op outside Windows: programs there always inherit
// the terminal's standard streams.
func AttachParentConsole() bool { return false }
