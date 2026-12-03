//go:build !windows && !linux

package core

func ensureProtocolRegisteredOS(exePath string, _ bool) (ProtocolRegistrationStatus, error) {
	return ProtocolRegistrationStatus{
		Scheme:         chemotionURIScheme,
		Action:         "unsupported",
		ExecutablePath: exePath,
		Message:        "macOS registers chemotion:// via ChemDesktop.app bundle Info.plist",
	}, nil
}

func unregisterProtocolOS() (ProtocolRegistrationStatus, error) {
	return ProtocolRegistrationStatus{
		Scheme:  chemotionURIScheme,
		Action:  "unsupported",
		Message: "macOS unregistration is handled by removing ChemDesktop.app",
	}, nil
}
