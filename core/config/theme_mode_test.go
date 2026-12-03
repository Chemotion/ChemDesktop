package config

import "testing"

func TestThemeModeDefaultsToSystem(t *testing.T) {
	setTestEnvDirs(t, t.TempDir())

	if got := LoadThemeMode(); got != ThemeSystem {
		t.Fatalf("default theme mode = %q; want system", got)
	}
	for _, mode := range []string{ThemeDark, ThemeLight, ThemeSystem} {
		if err := SaveThemeMode(mode); err != nil {
			t.Fatalf("SaveThemeMode(%q): %v", mode, err)
		}
		if got := LoadThemeMode(); got != mode {
			t.Fatalf("after saving %q, mode = %q", mode, got)
		}
		if LoadCurrentTheme() != (mode == ThemeDark) {
			t.Fatalf("LoadCurrentTheme() wrong for mode %q", mode)
		}
	}
	if err := SaveThemeMode("purple"); err == nil {
		t.Fatal("SaveThemeMode accepted an invalid mode")
	}
	if _, err := ImportPortableSettings(PortableSettings{SchemaVersion: CurrentSchemaVersion, Theme: "system"}); err != nil {
		t.Fatalf("import of theme system: %v", err)
	}
	if got := ExportPortableSettings().Theme; got != ThemeSystem {
		t.Fatalf("exported theme = %q; want system", got)
	}
}
