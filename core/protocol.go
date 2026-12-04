package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const chemotionURIScheme = "chemotion"

// ProtocolRegistrationStatus describes the result of checking or updating OS chemotion:// registration.
type ProtocolRegistrationStatus struct {
	Scheme            string `json:"scheme"`
	Action            string `json:"action"` // registered | already_registered | skipped_existing_other | skipped_disabled | skipped_dev_binary | unregistered | unsupported
	ExecutablePath    string `json:"executablePath,omitempty"`
	RegisteredCommand string `json:"registeredCommand,omitempty"`
	Message           string `json:"message,omitempty"`
}

func isEnvRegisterDisabled() bool {
	val := strings.TrimSpace(os.Getenv("CHEMDESKTOP_NO_REGISTER"))
	return val == "1" || strings.EqualFold(val, "true")
}

func isTempOrTestExecutable(exePath string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(exePath))
	if cleaned == "" || cleaned == "." {
		return true
	}
	lower := strings.ToLower(cleaned)
	if strings.HasSuffix(lower, ".test") || strings.HasSuffix(lower, ".test.exe") {
		return true
	}

	tmpDir := strings.TrimSpace(os.TempDir())
	if tmpDir != "" {
		tmpClean := filepath.Clean(tmpDir)
		if rel, err := filepath.Rel(tmpClean, cleaned); err == nil {
			if rel == "." || (rel != "" && !strings.HasPrefix(rel, "..")) {
				return true
			}
		}
	}
	return false
}

func extractCommandExecutable(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		if end := strings.IndexByte(s[1:], quote); end >= 0 {
			return strings.TrimSpace(s[1 : 1+end])
		}
		return strings.TrimSpace(s[1:])
	}
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

func pathsReferToSameFile(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if ca == "" || cb == "" || ca == "." || cb == "." {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	if ca == cb {
		return true
	}
	fiA, errA := os.Stat(ca)
	fiB, errB := os.Stat(cb)
	if errA == nil && errB == nil {
		return os.SameFile(fiA, fiB)
	}
	return false
}

func existingFilePath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	info, err := os.Stat(filepath.Clean(trimmed))
	return err == nil && !info.IsDir()
}

// EnsureProtocolRegistered verifies or registers chemotion:// for exePath (defaulting to os.Executable()).
// When force is false, it refuses to hijack an existing valid handler pointing to another binary.
func EnsureProtocolRegistered(exePath string, force bool) (ProtocolRegistrationStatus, error) {
	if !force && isEnvRegisterDisabled() {
		return ProtocolRegistrationStatus{
			Scheme:  chemotionURIScheme,
			Action:  "skipped_disabled",
			Message: "protocol registration disabled via CHEMDESKTOP_NO_REGISTER",
		}, nil
	}

	resolved := strings.TrimSpace(exePath)
	if resolved == "" {
		p, err := os.Executable()
		if err != nil {
			return ProtocolRegistrationStatus{Scheme: chemotionURIScheme}, err
		}
		resolved = p
	}
	if abs, err := filepath.Abs(resolved); err == nil {
		resolved = abs
	}

	if !force && isTempOrTestExecutable(resolved) {
		return ProtocolRegistrationStatus{
			Scheme:         chemotionURIScheme,
			Action:         "skipped_dev_binary",
			ExecutablePath: resolved,
			Message:        "skipping auto-registration for temporary/test binary",
		}, nil
	}

	return ensureProtocolRegisteredOS(resolved, force)
}

// UnregisterProtocol removes per-user chemotion:// protocol handler entries created by ChemDesktop.
func UnregisterProtocol() (ProtocolRegistrationStatus, error) {
	return unregisterProtocolOS()
}
