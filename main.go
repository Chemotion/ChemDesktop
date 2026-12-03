package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/modules/locallink"
	"github.com/Chemotion/ChemDesktop/modules/notifications"
)

//go:embed frontend
var frontendFS embed.FS

//go:embed assets
var assetsFS embed.FS

// appVersion is overridden at build time via -ldflags "-X main.appVersion=...".
var appVersion = "0.1.0"

func main() {
	// Windows GUI builds: print to the console chemdesktop.exe was started from.
	core.AttachParentConsole()

	rootCmd, err := core.NewRootCommand(core.HostConfig{
		Version:    appVersion,
		Port:       core.DefaultPort,
		FrontendFS: frontendFS,
		AssetsFS:   assetsFS,
	}, func(host *core.Host) error {
		if err := host.RegisterModule(locallink.New(host.Context())); err != nil {
			return fmt.Errorf("register locallink module: %w", err)
		}
		if err := host.RegisterModule(notifications.New(host.Context())); err != nil {
			return fmt.Errorf("register notifications module: %w", err)
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize ChemDesktop: %v\n", err)
		os.Exit(1)
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := rootCmd.ExecuteContext(sigCtx); err != nil {
		var exitErr *core.ExitCodeError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.Code)
		}
		os.Exit(1)
	}
}
