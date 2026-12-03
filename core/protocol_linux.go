//go:build linux

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	linuxDesktopFileName = "chemdesktop.desktop"
	linuxMimeSchemeKey   = "x-scheme-handler/chemotion"
)

// systemDesktopPath can be overridden in unit tests.
var systemDesktopPath = "/usr/share/applications/chemdesktop.desktop"

func xdgDataHome() string {
	if v := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".local", "share")
}

func xdgConfigHome() string {
	if v := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".config")
}

func userDesktopFilePath() string {
	return filepath.Join(xdgDataHome(), "applications", linuxDesktopFileName)
}

func userMimeAppsPath() string {
	return filepath.Join(xdgConfigHome(), "mimeapps.list")
}

func formatLinuxDesktopEntry(exePath string) string {
	quoted := `"` + strings.ReplaceAll(exePath, `"`, `\"`) + `"`
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=ChemDesktop
Comment=Modular desktop companion for Chemotion ELN
Exec=%s %%u
Icon=chemdesktop
Terminal=false
Categories=Science;Chemistry;Network;
MimeType=%s;
StartupNotify=false
`, quoted, linuxMimeSchemeKey)
}

func parseDesktopExecLine(content string) string {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Exec=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Exec="))
		}
	}
	return ""
}

func readDesktopExec(path string) (execLine string, exePath string, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", false
	}
	execLine = parseDesktopExecLine(string(data))
	if execLine == "" {
		return "", "", false
	}
	return execLine, extractCommandExecutable(execLine), true
}

func hasMimeHandlerRegistered(mimeAppsContent string) bool {
	inDefault := false
	for _, rawLine := range strings.Split(mimeAppsContent, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inDefault = strings.EqualFold(line, "[Default Applications]")
			continue
		}
		if inDefault && strings.HasPrefix(line, linuxMimeSchemeKey+"=") {
			val := strings.TrimSpace(strings.TrimPrefix(line, linuxMimeSchemeKey+"="))
			return val == linuxDesktopFileName
		}
	}
	return false
}

func updateMimeAppsContent(content string, register bool) string {
	targetLine := linuxMimeSchemeKey + "=" + linuxDesktopFileName
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")

	var out []string
	inDefault := false
	seenDefaultSection := false
	inserted := false

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if inDefault && register && !inserted {
				out = append(out, targetLine)
				inserted = true
			}
			inDefault = strings.EqualFold(trimmed, "[Default Applications]")
			if inDefault {
				seenDefaultSection = true
			}
			out = append(out, rawLine)
			continue
		}
		if inDefault && strings.HasPrefix(trimmed, linuxMimeSchemeKey+"=") {
			if register {
				if !inserted {
					out = append(out, targetLine)
					inserted = true
				}
			}
			continue
		}
		out = append(out, rawLine)
	}

	if register && !inserted {
		if !seenDefaultSection {
			if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
				out = append(out, "")
			}
			out = append(out, "[Default Applications]")
		}
		out = append(out, targetLine)
	}

	res := strings.Join(out, "\n")
	if !strings.HasSuffix(res, "\n") {
		res += "\n"
	}
	return res
}

func writeFileAtomic(path string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

func ensureProtocolRegisteredOS(exePath string, force bool) (ProtocolRegistrationStatus, error) {
	userDesktop := userDesktopFilePath()
	mimePath := userMimeAppsPath()
	mimeRaw, _ := os.ReadFile(mimePath)
	mimeOK := hasMimeHandlerRegistered(string(mimeRaw))

	userExecLine, userExe, hasUserDesktop := readDesktopExec(userDesktop)
	sysExecLine, sysExe, hasSysDesktop := readDesktopExec(systemDesktopPath)

	if !force {
		if hasSysDesktop && pathsReferToSameFile(sysExe, exePath) {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "already_registered",
				ExecutablePath:    exePath,
				RegisteredCommand: sysExecLine,
				Message:           "chemotion:// already handled by system desktop entry",
			}, nil
		}
		if hasUserDesktop && pathsReferToSameFile(userExe, exePath) && mimeOK {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "already_registered",
				ExecutablePath:    exePath,
				RegisteredCommand: userExecLine,
				Message:           "chemotion:// already points to this executable",
			}, nil
		}
		if hasUserDesktop && !pathsReferToSameFile(userExe, exePath) && existingFilePath(userExe) {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "skipped_existing_other",
				ExecutablePath:    exePath,
				RegisteredCommand: userExecLine,
				Message:           fmt.Sprintf("keeping existing desktop handler %q (run 'chemdesktop register' to switch)", userExe),
			}, nil
		}
		if !hasUserDesktop && hasSysDesktop && !pathsReferToSameFile(sysExe, exePath) && existingFilePath(sysExe) {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "skipped_existing_other",
				ExecutablePath:    exePath,
				RegisteredCommand: sysExecLine,
				Message:           fmt.Sprintf("keeping existing system handler %q (run 'chemdesktop register' to override)", sysExe),
			}, nil
		}
	}

	desktopContent := formatLinuxDesktopEntry(exePath)
	if err := writeFileAtomic(userDesktop, []byte(desktopContent), 0644); err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}

	updatedMime := updateMimeAppsContent(string(mimeRaw), true)
	if err := writeFileAtomic(mimePath, []byte(updatedMime), 0644); err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}

	return ProtocolRegistrationStatus{
		Scheme:            chemotionURIScheme,
		Action:            "registered",
		ExecutablePath:    exePath,
		RegisteredCommand: parseDesktopExecLine(desktopContent),
		Message:           fmt.Sprintf("registered XDG handler at %s", userDesktop),
	}, nil
}

func unregisterProtocolOS() (ProtocolRegistrationStatus, error) {
	userDesktop := userDesktopFilePath()
	if err := os.Remove(userDesktop); err != nil && !os.IsNotExist(err) {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme}, err
	}

	mimePath := userMimeAppsPath()
	if raw, err := os.ReadFile(mimePath); err == nil {
		cleaned := updateMimeAppsContent(string(raw), false)
		if err := writeFileAtomic(mimePath, []byte(cleaned), 0644); err != nil {
			return ProtocolRegistrationStatus{Scheme: chemotionURIScheme}, err
		}
	}

	return ProtocolRegistrationStatus{
		Scheme:  chemotionURIScheme,
		Action:  "unregistered",
		Message: "removed user XDG chemotion:// handler",
	}, nil
}
