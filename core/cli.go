package core

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

// ExitCodeError signals a non-zero process exit status returned from Cobra commands.
type ExitCodeError struct {
	Code int
	Err  error
}

func (e *ExitCodeError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

var (
	cliTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	cliOkStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	cliMutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

// NewRootCommand constructs the Cobra root CLI for ChemDesktop, layering Viper
// environment/config values and mounting subcommands from active SubcommandModules.
func NewRootCommand(cfg HostConfig, registerModules func(*Host) error) (*cobra.Command, error) {
	// ChemDesktop is a desktop app, meant to be double-clicked. On Windows, Cobra's
	// "mousetrap" otherwise treats a launch from explorer.exe (double-click,
	// Start-menu shortcut) as a mistake: it prints "This is a command line tool",
	// waits 5 s and exits. The GUI build has no console, so that looked like
	// nothing happening at all.
	cobra.MousetrapHelpText = ""

	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "0.1.0"
	}
	if strings.TrimSpace(cfg.Port) == "" {
		cfg.Port = DefaultPort
	}

	v := config.NewRuntimeViper()
	host := NewHost(cfg)
	if registerModules != nil {
		if err := registerModules(host); err != nil {
			return nil, err
		}
	}

	var showVersion bool
	var disableUpdate bool
	var enableUpdate bool
	noTrayFlag := cfg.NoTray

	rootCmd := &cobra.Command{
		Use:          "chemdesktop [chemotion://...]",
		Short:        "Modular desktop companion for Chemotion ELN",
		SilenceUsage: true,
		Args:         cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if showVersion {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ChemDesktop %s\n", host.AppVersion())
				return nil
			}
			if disableUpdate {
				info, err := DisableUpdateChecks(host.AppVersion())
				if err != nil {
					return fmt.Errorf("failed to disable update checks: %w", err)
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Auto-update checks disabled until %s.\n", info.DisabledUntil)
				return nil
			}
			if enableUpdate {
				if err := config.SaveUpdateState("", "", ""); err != nil {
					return fmt.Errorf("failed to re-enable update checks: %w", err)
				}
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Auto-update checks re-enabled.")
				return nil
			}

			var deepLinkURI string
			if len(args) == 1 {
				candidate := strings.TrimSpace(args[0])
				if !strings.HasPrefix(strings.ToLower(candidate), "chemotion://") {
					return fmt.Errorf("unexpected argument %q (expected a chemotion:// URI or subcommand)", candidate)
				}
				deepLinkURI = candidate
			}

			port := strings.TrimSpace(v.GetString("port"))
			if port == "" {
				port = DefaultPort
			}
			noTray := v.GetBool("no-tray")
			noRegister := v.GetBool("no-register")
			caCert := strings.TrimSpace(v.GetString("ca-cert"))

			if ForwardToRunningInstance(port, deepLinkURI) {
				// Say so: otherwise a second launch from a terminal exits silently.
				out := cmd.ErrOrStderr()
				_, _ = fmt.Fprintf(out, "ChemDesktop is already running at http://127.0.0.1:%s; opened it in your browser.\n", port)
				if tok, err := ReadSessionTokenFile(""); err == nil {
					_, _ = fmt.Fprintf(out, "Access token for the login screen: %s\n", tok)
				}
				return nil
			}

			host.applyRuntimeOptions(noTray, noRegister, caCert, port)
			if code := host.Run(cmd.Context(), deepLinkURI); code != 0 {
				return &ExitCodeError{Code: code}
			}
			return nil
		},
	}

	flags := rootCmd.Flags()
	flags.BoolVar(&noTrayFlag, "no-tray", cfg.NoTray, "Run without system tray icon")
	flags.Bool("no-register", cfg.NoRegister, "Do not auto-register chemotion:// URI handler on startup")
	flags.String("ca-cert", cfg.CACertFlag, "Path to custom PEM CA certificate bundle")
	flags.String("port", cfg.Port, "Loopback HTTP port for ChemDesktop BFF")
	flags.BoolVarP(&showVersion, "version", "v", false, "Print ChemDesktop version and exit")
	flags.BoolVar(&disableUpdate, "disable-update-check", false, "Disable passive update checks")
	flags.BoolVar(&enableUpdate, "enable-update-check", false, "Re-enable passive update checks")

	_ = v.BindPFlag("no-tray", flags.Lookup("no-tray"))
	_ = v.BindPFlag("no-register", flags.Lookup("no-register"))
	_ = v.BindPFlag("ca-cert", flags.Lookup("ca-cert"))
	_ = v.BindPFlag("port", flags.Lookup("port"))

	rootCmd.AddCommand(newVersionCmd(host))
	rootCmd.AddCommand(newStatusCmd(v))
	rootCmd.AddCommand(newUpdateCmd(host))
	rootCmd.AddCommand(newRegisterCmd())
	rootCmd.AddCommand(newUnregisterCmd())
	for _, modCmd := range host.ModuleCommands() {
		rootCmd.AddCommand(modCmd)
	}

	return rootCmd, nil
}

func newVersionCmd(host *Host) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print ChemDesktop version and registered modules",
		Run: func(cmd *cobra.Command, _ []string) {
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(out, "%s %s\n", cliTitleStyle.Render("ChemDesktop"), host.AppVersion())
			for _, m := range host.ModuleMetas() {
				state := cliOkStyle.Render("enabled")
				if !m.Enabled {
					state = cliMutedStyle.Render("disabled")
				}
				_, _ = fmt.Fprintf(out, "  • %s (%s) — %s\n", m.Name, m.ID, state)
			}
		},
	}
}

func newStatusCmd(v interface{ GetString(string) string }) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Inspect running ChemDesktop daemon status",
		RunE: func(cmd *cobra.Command, _ []string) error {
			port := strings.TrimSpace(v.GetString("port"))
			if port == "" {
				port = DefaultPort
			}
			out := cmd.OutOrStdout()
			token, err := ReadSessionTokenFile("")
			if err != nil {
				_, _ = fmt.Fprintf(out, "%s (no active session on 127.0.0.1:%s)\n", cliMutedStyle.Render("ChemDesktop stopped"), port)
				return nil
			}
			req, err := http.NewRequestWithContext(cmd.Context(), http.MethodGet, "http://127.0.0.1:"+port+"/api/core/status", nil)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+token)
			cl := &http.Client{Timeout: 2 * time.Second}
			resp, err := cl.Do(req)
			if err != nil {
				_, _ = fmt.Fprintf(out, "%s (127.0.0.1:%s unreachable)\n", cliMutedStyle.Render("ChemDesktop stopped"), port)
				return nil
			}
			defer resp.Body.Close()

			var snap struct {
				AppVersion string       `json:"appVersion"`
				StatusText string       `json:"statusText"`
				Modules    []ModuleMeta `json:"modules"`
			}
			if decErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&snap); decErr != nil {
				return fmt.Errorf("decode status response: %w", decErr)
			}
			_, _ = fmt.Fprintf(out, "%s v%s on 127.0.0.1:%s\n", cliOkStyle.Render("ChemDesktop running"), snap.AppVersion, port)
			_, _ = fmt.Fprintf(out, "Access token: %s\n", token)
			if snap.StatusText != "" {
				_, _ = fmt.Fprintf(out, "Status: %s\n", snap.StatusText)
			}
			for _, m := range snap.Modules {
				state := "enabled"
				if !m.Enabled {
					state = "disabled"
				}
				_, _ = fmt.Fprintf(out, "  • %s (%s): %s\n", m.Name, m.ID, state)
			}
			return nil
		},
	}
}

func newUpdateCmd(host *Host) *cobra.Command {
	updCmd := &cobra.Command{
		Use:   "update",
		Short: "Check or configure passive GitHub Release update checks",
	}

	updCmd.AddCommand(&cobra.Command{
		Use:   "check",
		Short: "Check GitHub Releases immediately for a newer ChemDesktop release",
		Run: func(cmd *cobra.Command, _ []string) {
			info := CheckForUpdates(cmd.Context(), host.AppVersion(), true)
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(out, "Current: v%s | Severity: %s\n", info.CurrentVersion, info.Severity)
			if info.LatestVersion != "" {
				_, _ = fmt.Fprintf(out, "Latest:  v%s (%s)\n", info.LatestVersion, info.ReleaseURL)
			}
		},
	})

	updCmd.AddCommand(&cobra.Command{
		Use:   "disable",
		Short: "Disable automatic update checks",
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, err := DisableUpdateChecks(host.AppVersion())
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Auto-update checks disabled until %s.\n", info.DisabledUntil)
			return nil
		},
	})

	updCmd.AddCommand(&cobra.Command{
		Use:   "enable",
		Short: "Re-enable automatic update checks",
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, err := EnableUpdateChecks(cmd.Context(), host.AppVersion())
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Auto-update checks re-enabled (severity: %s).\n", info.Severity)
			return nil
		},
	})

	return updCmd
}

func newRegisterCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "register",
		Short: "Register chemotion:// URI handler for this ChemDesktop binary",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := EnsureProtocolRegistered("", true)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if st.Action == "unsupported" {
				_, _ = fmt.Fprintf(out, "%s %s\n", cliMutedStyle.Render("ChemDesktop:"), st.Message)
				return nil
			}
			_, _ = fmt.Fprintf(out, "%s (%s): %s\n", cliOkStyle.Render("chemotion://"), st.Action, st.Message)
			return nil
		},
	}
}

func newUnregisterCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "unregister",
		Short: "Remove user-level chemotion:// URI handler registration",
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := UnregisterProtocol()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if st.Action == "unsupported" {
				_, _ = fmt.Fprintf(out, "%s %s\n", cliMutedStyle.Render("ChemDesktop:"), st.Message)
				return nil
			}
			_, _ = fmt.Fprintf(out, "%s (%s): %s\n", cliOkStyle.Render("chemotion://"), st.Action, st.Message)
			return nil
		},
	}
}
