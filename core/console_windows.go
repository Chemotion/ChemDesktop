//go:build windows

package core

import (
	"log"
	"os"

	"golang.org/x/sys/windows"
)

var procAttachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS ((DWORD)-1)

// AttachParentConsole makes a GUI-subsystem build (-H=windowsgui) print to the
// console it was started from, e.g. PowerShell or cmd. Such a process gets no
// console of its own, so without this the startup messages, the access token
// and subcommand output (`chemdesktop.exe status`) go nowhere. Streams that are
// already usable (redirected to a file or pipe, or a console build) are left
// alone, and a double-click from Explorer has no parent console, so nothing
// changes there and no console window appears. Returns whether it attached.
func AttachParentConsole() bool {
	needOut := !usableStdHandle(windows.STD_OUTPUT_HANDLE)
	needErr := !usableStdHandle(windows.STD_ERROR_HANDLE)
	if !needOut && !needErr {
		return false
	}
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r == 0 {
		return false
	}
	// Read-write, not write-only: Go only recognises a console (and writes
	// Unicode through WriteConsoleW instead of raw UTF-8 bytes, which shows "•"
	// as "ΓÇó") if it can query the console mode, which needs read access.
	if needOut {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stdout = f
		}
	}
	if needErr {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			os.Stderr = f
		}
	}
	// Both loggers captured the old (invalid) stderr when the package loaded.
	log.SetOutput(os.Stderr)
	loggerMu.Lock()
	appLogger.SetOutput(os.Stderr)
	loggerMu.Unlock()
	// A newline first: the shell has usually printed its prompt already, because
	// it does not wait for GUI programs to exit.
	_, _ = os.Stderr.WriteString("\n")
	return true
}

func usableStdHandle(which uint32) bool {
	h, err := windows.GetStdHandle(which)
	if err != nil || h == 0 || h == windows.InvalidHandle {
		return false
	}
	t, err := windows.GetFileType(h)
	return err == nil && t != windows.FILE_TYPE_UNKNOWN
}
