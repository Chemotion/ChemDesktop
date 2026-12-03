//go:build windows

package core

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const (
	winSchemeKeyPath  = `Software\Classes\` + chemotionURIScheme
	winIconKeyPath    = winSchemeKeyPath + `\DefaultIcon`
	winShellKeyPath   = winSchemeKeyPath + `\shell`
	winOpenKeyPath    = winShellKeyPath + `\open`
	winCommandKeyPath = winOpenKeyPath + `\command`
)

func readWindowsProtocolState() (commandVal string, hasURLProto bool) {
	if schemeKey, err := registry.OpenKey(registry.CURRENT_USER, winSchemeKeyPath, registry.QUERY_VALUE); err == nil {
		if _, _, err := schemeKey.GetStringValue("URL Protocol"); err == nil {
			hasURLProto = true
		}
		_ = schemeKey.Close()
	}
	if cmdKey, err := registry.OpenKey(registry.CURRENT_USER, winCommandKeyPath, registry.QUERY_VALUE); err == nil {
		commandVal, _, _ = cmdKey.GetStringValue("")
		_ = cmdKey.Close()
	}
	return commandVal, hasURLProto
}

func ensureProtocolRegisteredOS(exePath string, force bool) (ProtocolRegistrationStatus, error) {
	existingCmd, hasURLProto := readWindowsProtocolState()
	existingExe := extractCommandExecutable(existingCmd)
	desiredCmd := fmt.Sprintf(`"%s" "%%1"`, exePath)

	if !force && existingExe != "" {
		if pathsReferToSameFile(existingExe, exePath) && hasURLProto {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "already_registered",
				ExecutablePath:    exePath,
				RegisteredCommand: existingCmd,
				Message:           "chemotion:// already points to this executable",
			}, nil
		}
		if !pathsReferToSameFile(existingExe, exePath) && existingFilePath(existingExe) {
			return ProtocolRegistrationStatus{
				Scheme:            chemotionURIScheme,
				Action:            "skipped_existing_other",
				ExecutablePath:    exePath,
				RegisteredCommand: existingCmd,
				Message:           fmt.Sprintf("keeping existing handler %q (run 'chemdesktop register' to switch)", existingExe),
			}, nil
		}
	}

	schemeKey, _, err := registry.CreateKey(registry.CURRENT_USER, winSchemeKeyPath, registry.SET_VALUE)
	if err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}
	_ = schemeKey.SetStringValue("", "URL:Chemotion Protocol")
	if err := schemeKey.SetStringValue("URL Protocol", ""); err != nil {
		_ = schemeKey.Close()
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}
	_ = schemeKey.Close()

	iconKey, _, err := registry.CreateKey(registry.CURRENT_USER, winIconKeyPath, registry.SET_VALUE)
	if err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}
	_ = iconKey.SetStringValue("", fmt.Sprintf(`"%s",0`, exePath))
	_ = iconKey.Close()

	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, winCommandKeyPath, registry.SET_VALUE)
	if err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}
	err = cmdKey.SetStringValue("", desiredCmd)
	_ = cmdKey.Close()
	if err != nil {
		return ProtocolRegistrationStatus{Scheme: chemotionURIScheme, ExecutablePath: exePath}, err
	}

	return ProtocolRegistrationStatus{
		Scheme:            chemotionURIScheme,
		Action:            "registered",
		ExecutablePath:    exePath,
		RegisteredCommand: desiredCmd,
		Message:           "registered HKCU chemotion:// URL handler",
	}, nil
}

func deleteRegKeyIfExists(path string) error {
	err := registry.DeleteKey(registry.CURRENT_USER, path)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func unregisterProtocolOS() (ProtocolRegistrationStatus, error) {
	for _, keyPath := range []string{
		winCommandKeyPath,
		winOpenKeyPath,
		winShellKeyPath,
		winIconKeyPath,
		winSchemeKeyPath,
	} {
		if err := deleteRegKeyIfExists(keyPath); err != nil {
			return ProtocolRegistrationStatus{Scheme: chemotionURIScheme}, err
		}
	}
	return ProtocolRegistrationStatus{
		Scheme:  chemotionURIScheme,
		Action:  "unregistered",
		Message: "removed HKCU chemotion:// URL handler",
	}, nil
}
