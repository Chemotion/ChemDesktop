package locallink

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/monitor"
)

func substituteFilePlaceholder(args []string, filePath string) ([]string, bool) {
	if len(args) == 0 {
		return nil, false
	}
	out := make([]string, len(args))
	replaced := false
	for i, a := range args {
		if strings.Contains(a, "{file}") {
			out[i] = strings.ReplaceAll(a, "{file}", filePath)
			replaced = true
		} else {
			out[i] = a
		}
	}
	return out, replaced
}

// buildOpenFileCommand builds the executable and arguments for opening a local file.
func buildOpenFileCommand(goos, filePath string, handler config.FileHandler, hasHandler bool) (string, []string) {
	if hasHandler {
		if goos == "darwin" && strings.HasSuffix(strings.ToLower(handler.Executable), ".app") {
			if len(handler.Args) == 0 {
				return "open", []string{"-a", handler.Executable, filePath}
			}
			substitutedArgs, replaced := substituteFilePlaceholder(handler.Args, filePath)
			if !replaced {
				args := make([]string, 0, 4+len(substitutedArgs))
				args = append(args, "-a", handler.Executable, filePath, "--args")
				args = append(args, substitutedArgs...)
				return "open", args
			}
			args := make([]string, 0, 3+len(substitutedArgs))
			args = append(args, "-a", handler.Executable, "--args")
			args = append(args, substitutedArgs...)
			return "open", args
		}

		finalArgs, replaced := substituteFilePlaceholder(handler.Args, filePath)
		if !replaced {
			finalArgs = append(finalArgs, filePath)
		}
		return handler.Executable, finalArgs
	}

	switch goos {
	case "windows":
		// Avoid cmd.exe shell parsing so metacharacters cannot inject commands.
		return "rundll32", []string{"url.dll,FileProtocolHandler", filePath}
	case "darwin":
		return "open", []string{filePath}
	default:
		return "xdg-open", []string{filePath}
	}
}

// openFileInOS opens the local file in the configured application or default OS editor.
func openFileInOS(filePath string) error {
	baseDir := config.GetDownloadDirectory()
	if !monitor.IsSafePath(filePath, baseDir) {
		return errors.New("security error: path escapes sandbox")
	}

	handler, ok := config.GetFileHandlerForPath(filePath)
	if ok {
		resolvedExec, err := config.ValidateExecutable(handler.Executable)
		if err != nil {
			return fmt.Errorf("configured application for %s is unavailable", filepath.Ext(filePath))
		}
		handler.Executable = resolvedExec
	}

	bin, args := buildOpenFileCommand(runtime.GOOS, filePath, handler, ok)
	return exec.Command(bin, args...).Start()
}

// openDirInOS opens the file directory in the OS file manager.
func openDirInOS(filePath string) error {
	dir := filepath.Dir(filePath)
	baseDir := config.GetDownloadDirectory()
	if !monitor.IsSafePath(dir, baseDir) && dir != baseDir {
		return errors.New("security error: folder path escapes sandbox")
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	return cmd.Start()
}
