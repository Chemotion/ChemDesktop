package notify

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// Messages mapping titles to description bodies, matching the C# app logic.
var bodyMessages = map[string]string{
	"Kept files can not be uploaded!":         "Please download file again to edit and upload it.",
	"Failed to download file":                 "URL is false or expired. Try again with a different one.",
	"File downloaded successfully!":           "Heroic action! Please continue like that!",
	"File(s) uploaded successfully":           "Heroic action! Please continue like that!",
	"File access error!":                      "Make sure the file exists and you have sufficient permissions.",
	"Not edited yet!":                         "File(s) not edited yet.",
	"Invalid URL format!":                     "Ensure the URL matches the expected pattern.",
	"Auto-minimize!":                          "Minimized due to inactivity.",
	"Network error!":                          "Please check your connection or contact support if the problem persists.",
	"No downloaded files":                     "There are no downloaded files at the moment.",
	"Failed to upload file(s)":                "URL is expired. You have to download it again using a new link.",
	"Another transfer is already in progress": "Please wait for the current download or upload to finish.",
	"Unexpected error!":                       "Unexpected behavior, please report.",
}

// sanitizeNotificationText drops NUL bytes and replaces CR/LF with spaces.
func sanitizeNotificationText(s string) string {
	return strings.NewReplacer("\x00", "", "\r", " ", "\n", " ").Replace(s)
}

func buildNotificationCommand(goos, title, body string) (string, []string) {
	title = sanitizeNotificationText(title)
	body = sanitizeNotificationText(body)

	switch goos {
	case "linux":
		// "--" prevents titles starting with "-" from being parsed as flags.
		return "notify-send", []string{"--", title, body}

	case "darwin":
		return "osascript", []string{
			"-e", "on run argv",
			"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
			"-e", "end run",
			"--", title, body,
		}

	case "windows":
		psQuote := func(s string) string {
			return "'" + strings.ReplaceAll(s, "'", "''") + "'"
		}
		psCmd := fmt.Sprintf(
			`[void] [System.Reflection.Assembly]::LoadWithPartialName('System.Windows.Forms'); `+
				`$t = New-Object System.Windows.Forms.NotifyIcon; `+
				`$t.Icon = [System.Drawing.SystemIcons]::Information; `+
				`$t.Visible = $true; `+
				`$t.ShowBalloonTip(5000, %s, %s, [System.Windows.Forms.ToolTipIcon]::Info)`,
			psQuote(title),
			psQuote(body),
		)
		return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", psCmd}
	}

	return "", nil
}

// ShowNotification triggers a platform-native desktop notification.
func ShowNotification(title string, body string) {
	if body == "" {
		if val, ok := bodyMessages[title]; ok {
			body = val
		}
	}

	cmd, args := buildNotificationCommand(runtime.GOOS, title, body)
	if cmd == "" {
		return
	}
	_ = exec.Command(cmd, args...).Run()
}
