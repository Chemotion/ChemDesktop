package core

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("console closed")
}

func TestLoggingRotationAndBestEffortConsole(t *testing.T) {
	dir := t.TempDir()
	closer, err := initLogging(dir, 120, failingWriter{})
	if err != nil {
		t.Fatalf("initLogging failed: %v", err)
	}
	defer closer.Close()

	log.Println("first line exceeding half of the tiny rotation limit for test purposes")
	log.Println("second line exceeding half of the tiny rotation limit to trigger rotation")

	activePath := filepath.Join(dir, logFileName)
	backupPath := activePath + ".1"

	activeData, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatalf("read active log: %v", err)
	}
	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("expected rotated backup log %q: %v", backupPath, err)
	}

	if !strings.Contains(string(backupData), "first line") {
		t.Errorf("expected first line in backup log, got %q", string(backupData))
	}
	if !strings.Contains(string(activeData), "second line") {
		t.Errorf("expected second line in active log, got %q", string(activeData))
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(activePath)
		if err != nil {
			t.Fatalf("stat active log: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("expected 0600 log permissions, got %o", info.Mode().Perm())
		}
	}

	var buf bytes.Buffer
	mw := &bestEffortMultiWriter{writers: []io.Writer{failingWriter{}, &buf}}
	n, err := mw.Write([]byte("kept"))
	if err != nil || n != 4 || buf.String() != "kept" {
		t.Fatalf("bestEffortMultiWriter unexpected result: n=%d err=%v buf=%q", n, err, buf.String())
	}
}
