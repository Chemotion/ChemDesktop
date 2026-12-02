package core

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
	charmlog "github.com/charmbracelet/log"
)

const (
	logFileName       = "chemdesktop.log"
	defaultMaxLogSize = 5 * 1024 * 1024 // 5 MiB
)

var (
	loggerMu  sync.RWMutex
	appLogger = charmlog.NewWithOptions(os.Stderr, charmlog.Options{ReportTimestamp: true, TimeFormat: time.DateTime})
)

// Logger returns the shared structured Charm logger wired to ChemDesktop's rotating log file.
func Logger() *charmlog.Logger {
	loggerMu.RLock()
	l := appLogger
	loggerMu.RUnlock()
	return l
}

type bestEffortMultiWriter struct {
	writers []io.Writer
}

func (m *bestEffortMultiWriter) Write(p []byte) (int, error) {
	for _, w := range m.writers {
		if w != nil {
			_, _ = w.Write(p)
		}
	}
	return len(p), nil
}

type rotatingFileWriter struct {
	mu      sync.Mutex
	path    string
	maxSize int64
	file    *os.File
	size    int64
}

func newRotatingFileWriter(path string, maxSize int64) (*rotatingFileWriter, error) {
	if maxSize <= 0 {
		maxSize = defaultMaxLogSize
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	f, size, err := openLogFile(path)
	if err != nil {
		return nil, err
	}
	return &rotatingFileWriter{
		path:    path,
		maxSize: maxSize,
		file:    f,
		size:    size,
	}, nil
}

func openLogFile(path string) (*os.File, int64, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, 0, fmt.Errorf("open log file: %w", err)
	}
	_ = os.Chmod(path, 0600)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("stat log file: %w", err)
	}
	return f, info.Size(), nil
}

func (w *rotatingFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		f, size, err := openLogFile(w.path)
		if err != nil {
			return 0, err
		}
		w.file = f
		w.size = size
	}

	if w.size > 0 && w.size+int64(len(p)) > w.maxSize {
		_ = w.file.Close()
		w.file = nil
		_ = os.Rename(w.path, w.path+".1")
		f, size, err := openLogFile(w.path)
		if err != nil {
			return 0, err
		}
		w.file = f
		w.size = size
	}

	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

type logSessionCloser struct {
	fileWriter *rotatingFileWriter
	prevOutput io.Writer
	prevFlags  int
	prevLogger *charmlog.Logger
}

func (c *logSessionCloser) Close() error {
	log.SetOutput(c.prevOutput)
	log.SetFlags(c.prevFlags)
	if c.prevLogger != nil {
		loggerMu.Lock()
		appLogger = c.prevLogger
		loggerMu.Unlock()
	}
	if c.fileWriter != nil {
		return c.fileWriter.Close()
	}
	return nil
}

// InitLogging configures standard logging and Charm structured logging to tee into
// <AppDataDir>/chemdesktop.log with automatic 5 MiB size rotation.
func InitLogging() (io.Closer, error) {
	return initLogging(config.GetAppDataDir(), defaultMaxLogSize, os.Stderr)
}

func initLogging(dir string, maxSize int64, console io.Writer) (io.Closer, error) {
	rw, err := newRotatingFileWriter(filepath.Join(dir, logFileName), maxSize)
	if err != nil {
		return nil, err
	}

	prevOut := log.Writer()
	prevFlags := log.Flags()

	var target io.Writer
	if console != nil {
		target = &bestEffortMultiWriter{writers: []io.Writer{console, rw}}
	} else {
		target = rw
	}

	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.SetOutput(target)

	loggerMu.Lock()
	prevLogger := appLogger
	appLogger = charmlog.NewWithOptions(target, charmlog.Options{
		ReportTimestamp: true,
		TimeFormat:      time.DateTime,
	})
	loggerMu.Unlock()

	return &logSessionCloser{
		fileWriter: rw,
		prevOutput: prevOut,
		prevFlags:  prevFlags,
		prevLogger: prevLogger,
	}, nil
}
