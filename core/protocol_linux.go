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

func xdgDataDirs() []string {
	v := strings.TrimSpace(os.Getenv("XDG_DATA_DIRS"))
	if v == "" {
		v = "/usr/local/share:/usr/share"
	}
	var dirs []string
	for _, d := range strings.Split(v, ":") {
		if d = strings.TrimSpace(d); d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// desktopFileInstalled reports whether a desktop file ID (e.g. "foo.desktop")
// exists in an XDG applications directory, as a launcher would find it. A
// "vendor-foo.desktop" ID may also live at applications/vendor/foo.desktop.
func desktopFileInstalled(id string) bool {
	if id == "" || strings.ContainsAny(id, "/\x00") {
		return false
	}
	rels := []string{id}
	for i := 0; i < len(id); i++ {
		if id[i] == '-' {
			rels = append(rels, filepath.Join(id[:i], id[i+1:]))
		}
	}
	for _, dir := range append([]string{xdgDataHome()}, xdgDataDirs()...) {
		for _, rel := range rels {
			if existingFilePath(filepath.Join(dir, "applications", rel)) {
				return true
			}
		}
	}
	return false
}

// desktopExecQuote quotes one argument of a desktop file's Exec key as the
// Desktop Entry Specification requires: inside double quotes, '"', '`', '$' and
// '\' are escaped with a backslash, '%' is written "%%", and every backslash is
// then doubled once more by the string-value escaping that applies first.
func desktopExecQuote(arg string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range arg {
		switch r {
		case '"', '`', '$':
			b.WriteString(`\\`)
			b.WriteRune(r)
		case '\\':
			b.WriteString(`\\\\`)
		case '%':
			b.WriteString("%%")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// desktopExecProgram returns the program (first argument) of an Exec value,
// undoing desktopExecQuote: string-value escapes first, then quoting, then "%%".
func desktopExecProgram(execValue string) string {
	var v strings.Builder
	for i := 0; i < len(execValue); i++ {
		c := execValue[i]
		if c == '\\' && i+1 < len(execValue) {
			switch execValue[i+1] {
			case '\\':
				v.WriteByte('\\')
				i++
				continue
			case 's':
				v.WriteByte(' ')
				i++
				continue
			case 't':
				v.WriteByte('\t')
				i++
				continue
			case 'n':
				v.WriteByte('\n')
				i++
				continue
			case 'r':
				v.WriteByte('\r')
				i++
				continue
			}
		}
		v.WriteByte(c)
	}
	s := strings.TrimLeft(v.String(), " \t")
	var arg strings.Builder
	if strings.HasPrefix(s, `"`) {
		for i := 1; i < len(s); i++ {
			c := s[i]
			if c == '\\' && i+1 < len(s) {
				arg.WriteByte(s[i+1])
				i++
				continue
			}
			if c == '"' {
				break
			}
			arg.WriteByte(c)
		}
	} else {
		end := strings.IndexAny(s, " \t")
		if end < 0 {
			end = len(s)
		}
		arg.WriteString(s[:end])
	}
	return strings.ReplaceAll(arg.String(), "%%", "%")
}

func formatLinuxDesktopEntry(exePath string) string {
	quoted := desktopExecQuote(exePath)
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
	return execLine, desktopExecProgram(execLine), true
}

// splitMimeHandlers splits a mimeapps.list value ("a.desktop" or the list form
// "a.desktop;b.desktop;") into its desktop file IDs, in order of preference.
func splitMimeHandlers(val string) []string {
	var ids []string
	for _, id := range strings.Split(val, ";") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// mimeHandlers returns the chemotion:// handlers listed in [Default
// Applications], in order of preference.
func mimeHandlers(mimeAppsContent string) []string {
	inDefault := false
	for _, rawLine := range strings.Split(mimeAppsContent, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inDefault = strings.EqualFold(line, "[Default Applications]")
			continue
		}
		if inDefault && strings.HasPrefix(line, linuxMimeSchemeKey+"=") {
			return splitMimeHandlers(strings.TrimPrefix(line, linuxMimeSchemeKey+"="))
		}
	}
	return nil
}

// hasMimeHandlerRegistered reports whether ChemDesktop is the preferred
// chemotion:// handler, in the plain or the list form of the value.
func hasMimeHandlerRegistered(mimeAppsContent string) bool {
	h := mimeHandlers(mimeAppsContent)
	return len(h) > 0 && h[0] == linuxDesktopFileName
}

// mimeHandlerLine builds the chemotion:// line for register (ChemDesktop first)
// or unregister (ChemDesktop removed), keeping any other handlers listed after
// it. It returns "" when no handler is left.
func mimeHandlerLine(existing []string, register bool) string {
	var ids []string
	if register {
		ids = append(ids, linuxDesktopFileName)
	}
	for _, id := range existing {
		if id != linuxDesktopFileName {
			ids = append(ids, id)
		}
	}
	switch len(ids) {
	case 0:
		return ""
	case 1:
		return linuxMimeSchemeKey + "=" + ids[0]
	default:
		return linuxMimeSchemeKey + "=" + strings.Join(ids, ";") + ";"
	}
}

func updateMimeAppsContent(content string, register bool) string {
	targetLine := mimeHandlerLine(mimeHandlers(content), register)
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
			// Replace the first chemotion:// line, keeping the other handlers it
			// lists; drop duplicates.
			if !inserted {
				if targetLine != "" {
					out = append(out, targetLine)
				}
				inserted = true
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

// writeTarget returns the file a write to path should change: the target of a
// symlink (e.g. a mimeapps.list managed as a dotfile), so the link survives.
func writeTarget(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		// A link whose target does not exist yet: create the target.
		if target, err := os.Readlink(path); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(path), target)
			}
			return target
		}
	}
	return path
}

func writeFileAtomic(path string, content []byte, perm os.FileMode) error {
	path = writeTarget(path)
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
		// Another application set as the chemotion:// handler stays, as long as
		// its desktop file is installed.
		if h := mimeHandlers(string(mimeRaw)); len(h) > 0 && h[0] != linuxDesktopFileName && desktopFileInstalled(h[0]) {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "skipped_existing_other",
				ExecutablePath:    exePath,
				RegisteredCommand: h[0],
				Message:           fmt.Sprintf("keeping %s as the chemotion:// handler (run 'chemdesktop register' to switch)", h[0]),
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
