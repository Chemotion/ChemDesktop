package notify

import (
	"reflect"
	"strings"
	"testing"
)

func TestShowNotification(t *testing.T) {
	// 1. Verify default body lookup map works correctly
	title := "File downloaded successfully!"
	expectedBody := "Heroic action! Please continue like that!"

	// Test if it exists in the bodyMessages map
	body, ok := bodyMessages[title]
	if !ok {
		t.Fatalf("expected title %q to be in the bodyMessages map", title)
	}
	if body != expectedBody {
		t.Errorf("expected body %q, got %q", expectedBody, body)
	}

	// 2. Invoke ShowNotification (should not crash/panic, even if the OS shell utility is missing)
	// We pass a title that will fall back to bodyMessages mapping.
	ShowNotification(title, "")

	// We pass an explicit body
	ShowNotification("Custom Title", "Custom body content")
}

func TestBuildNotificationCommand(t *testing.T) {
	t.Run("linux", func(t *testing.T) {
		cmd, args := buildNotificationCommand("linux", "-u critical", "line1\r\nline2\x00!")
		if cmd != "notify-send" {
			t.Fatalf("expected notify-send, got %q", cmd)
		}
		want := []string{"--", "-u critical", "line1  line2!"}
		if !reflect.DeepEqual(args, want) {
			t.Errorf("got args %#v, want %#v", args, want)
		}
	})

	t.Run("darwin", func(t *testing.T) {
		cmd, args := buildNotificationCommand("darwin", `"quote" $(calc)`, "'single'\n\x00end")
		if cmd != "osascript" {
			t.Fatalf("expected osascript, got %q", cmd)
		}
		want := []string{
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			"--", `"quote" $(calc)`, "'single' end",
		}
		if !reflect.DeepEqual(args, want) {
			t.Errorf("got args %#v, want %#v", args, want)
		}
	})

	t.Run("windows", func(t *testing.T) {
		cmd, args := buildNotificationCommand("windows", "$(calc) 'single'", "\"quote\" `id`\r\n\x00")
		if cmd != "powershell" {
			t.Fatalf("expected powershell, got %q", cmd)
		}
		if len(args) != 4 || args[0] != "-NoProfile" || args[1] != "-NonInteractive" || args[2] != "-Command" {
			t.Fatalf("unexpected powershell flags: %#v", args)
		}
		psCmd := args[3]
		if !strings.Contains(psCmd, `'$(calc) ''single'''`) {
			t.Errorf("expected single-quoted escaped title in %q", psCmd)
		}
		if !strings.Contains(psCmd, `'"quote" `+"`id`  '"+`,`) {
			t.Errorf("expected single-quoted sanitized body in %q", psCmd)
		}
	})

	t.Run("unsupported_os", func(t *testing.T) {
		cmd, args := buildNotificationCommand("plan9", "title", "body")
		if cmd != "" || args != nil {
			t.Errorf("expected empty command for unsupported OS, got (%q, %#v)", cmd, args)
		}
	})
}
