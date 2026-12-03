package config

import "testing"

func TestUnquotePath(t *testing.T) {
	cases := map[string]string{
		`"C:\Program Files\x.exe"`: `C:\Program Files\x.exe`,
		`  "/usr/bin/x"  `:         `/usr/bin/x`,
		`'/usr/bin/x'`:             `/usr/bin/x`,
		`/usr/bin/x`:               `/usr/bin/x`,
		`"unbalanced`:              `"unbalanced`,
		`"`:                        `"`,
		`""`:                       ``,
	}
	for in, want := range cases {
		if got := UnquotePath(in); got != want {
			t.Errorf("UnquotePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateExecutableAcceptsQuotedPath(t *testing.T) {
	plain, err := ValidateExecutable("sh")
	if err != nil {
		t.Skip("sh not on PATH")
	}
	got, err := ValidateExecutable(`"` + plain + `"`)
	if err != nil || got != plain {
		t.Fatalf("quoted %q: got %q, %v; want %q", plain, got, err, plain)
	}
}
