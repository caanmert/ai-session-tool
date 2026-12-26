package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/caanmert/ai-session-tool/internal/daemon"
)

func newDaemonCmd(app *App) *cobra.Command {
	var idle time.Duration
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "Run this machine's background service for the desktop app on another machine",
		Long: `ais daemon serves this machine's sessions and conversations to the ais
desktop app on another machine, which reaches it over SSH with ais serve --stdio.
It owns the agents it starts, so their turns keep running while the app is
disconnected or the other machine sleeps.

You rarely run it yourself: ais serve --stdio starts it when needed. It listens
only on a Unix socket in ais's data folder that only you can open, never on a
network port, and it stops after --idle-timeout with no client, running agent,
enabled scheduled task or usage window setting. Its log is daemon.log in the same folder.

On Linux with systemd, ais daemon install also starts it whenever the machine
starts, so scheduled tasks run after a restart without the app connecting.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if idle < 0 {
				return errors.New("--idle-timeout cannot be negative")
			}
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			return daemon.Run(cmd.Context(), daemon.Options{Dir: dir, Version: app.Version, IdleTimeout: idle})
		},
	}
	cmd.Flags().DurationVar(&idle, "idle-timeout", daemon.DefaultIdleTimeout, "stop after this long with nothing to do, such as 10m; 0 never stops")
	cmd.AddCommand(newDaemonStatusCmd(app), newDaemonStopCmd(app), newDaemonInstallCmd(app), newDaemonUninstallCmd(app))
	return cmd
}

// daemonReport is what the daemon commands print with --json, on one line.
// The desktop app reads it.
type daemonReport struct {
	// Running is missing when no daemon runs.
	Running *daemon.Status `json:"running,omitempty"`
	Boot    daemon.Boot    `json:"boot"`
}

func jsonFlag(cmd *cobra.Command, asJSON *bool) *cobra.Command {
	cmd.Flags().BoolVar(asJSON, "json", false, "print JSON")
	return cmd
}

func newDaemonStatusCmd(app *App) *cobra.Command {
	var asJSON bool
	return jsonFlag(&cobra.Command{
		Use:   "status",
		Short: "Show whether the daemon is running, what it is doing and whether it starts at boot",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			report := daemonReport{Boot: daemon.ReadBoot(cmd.Context(), dir)}
			status, err := daemon.ReadStatus(cmd.Context(), dir)
			if err == nil {
				report.Running = &status
			} else if !errors.Is(err, daemon.ErrNotRunning) {
				return err
			}
			if asJSON {
				return json.NewEncoder(app.Out).Encode(report)
			}
			if report.Running == nil {
				fmt.Fprintln(app.Out, "Not running.")
			} else {
				fmt.Fprintf(app.Out, "Running: ais %s, protocol %d, process %d.\n", status.Version, status.ProtocolVersion, status.PID)
				fmt.Fprintf(app.Out, "Clients: %d. Agents working: %d. Scheduled tasks on: %d. Usage window settings on: %d. Backlog jobs waiting: %d.\n", status.Clients-1, status.Running, status.Schedules, status.Warmups, status.Backlog)
				fmt.Fprintf(app.Out, "Log: %s\n", daemon.LogPath(dir))
			}
			printBoot(app, report.Boot)
			return nil
		},
	}, &asJSON)
}

// lingerHint has two forms because minimal systems, without polkit, let only
// root turn lingering on.
const lingerHint = "Turn it on with: loginctl enable-linger (or: sudo loginctl enable-linger $USER)"

// printBoot says whether the daemon starts at boot. Systems that cannot do
// that, such as macOS, get no line.
func printBoot(app *App, boot daemon.Boot) {
	switch {
	case !boot.Supported && !boot.On:
		return
	case !boot.Supported:
		fmt.Fprintf(app.Out, "Starts at boot: on, but %s.\n", boot.Reason)
		return
	case !boot.On:
		fmt.Fprintln(app.Out, "Starts at boot: off. Turn it on with: ais daemon install")
		return
	}
	fmt.Fprintf(app.Out, "Starts at boot: on (%s).\n", boot.Unit)
	switch {
	case boot.Linger == nil:
		fmt.Fprintln(app.Out, "Could not read whether lingering is on. Without it, systemd starts ais only after you log in. "+lingerHint)
	case !*boot.Linger:
		fmt.Fprintln(app.Out, "Lingering is off, so systemd starts it only after you log in. "+lingerHint)
	}
}

func newDaemonInstallCmd(app *App) *cobra.Command {
	var asJSON bool
	return jsonFlag(&cobra.Command{
		Use:   "install",
		Short: "Start the daemon whenever this machine starts (Linux with systemd)",
		Long: `ais daemon install has systemd start the daemon whenever this machine starts,
and now if it is not running, so scheduled tasks run after a restart without the
desktop app connecting. While it is on, the daemon does not stop for being idle.

It writes a systemd user service that keeps this shell's PATH, so run it where
claude and codex are found, and again after your PATH changes. Variables that
can hold secrets, such as API keys, are not written: put those the agents need
in the file it names, one NAME=value per line.

systemd starts a user's services at boot only when lingering is on; turn it on
once with loginctl enable-linger.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			executable, err := os.Executable()
			if err != nil {
				return err
			}
			boot, err := daemon.EnableBoot(cmd.Context(), dir, executable)
			if err != nil {
				return fmt.Errorf("start at boot was not turned on: %w", err)
			}
			if asJSON {
				return encodeReport(cmd.Context(), app, dir, boot)
			}
			printBoot(app, boot)
			if len(boot.NotSaved) > 0 {
				fmt.Fprintf(app.Out, "Not saved, because they can hold secrets: %s. If agents need them, add them to %s\n", strings.Join(boot.NotSaved, ", "), boot.EnvFile)
			}
			return nil
		},
	}, &asJSON)
}

func newDaemonUninstallCmd(app *App) *cobra.Command {
	var asJSON bool
	return jsonFlag(&cobra.Command{
		Use:   "uninstall",
		Short: "Stop starting the daemon when this machine starts",
		Long: `ais daemon uninstall removes the systemd service that ais daemon install wrote.
A running daemon and its agents keep running. From then on the daemon starts when
the desktop app connects and stops when it has nothing to do.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			if err := daemon.DisableBoot(cmd.Context(), dir); err != nil {
				return fmt.Errorf("start at boot was not turned off: %w", err)
			}
			if asJSON {
				return encodeReport(cmd.Context(), app, dir, daemon.ReadBoot(cmd.Context(), dir))
			}
			fmt.Fprintln(app.Out, "Starts at boot: off.")
			return nil
		},
	}, &asJSON)
}

func encodeReport(ctx context.Context, app *App, dir string, boot daemon.Boot) error {
	report := daemonReport{Boot: boot}
	if status, err := daemon.ReadStatus(ctx, dir); err == nil {
		report.Running = &status
	}
	return json.NewEncoder(app.Out).Encode(report)
}

func newDaemonStopCmd(app *App) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the daemon; with --force, also while agents are working",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			err = daemon.Stop(cmd.Context(), dir, force)
			if errors.Is(err, daemon.ErrNotRunning) {
				fmt.Fprintln(app.Out, "Not running.")
				return nil
			}
			if err != nil {
				return fmt.Errorf("%w; use --force to stop them", err)
			}
			fmt.Fprintln(app.Out, "Stopped.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "stop working agents too")
	return cmd
}

func newServeCmd(app *App) *cobra.Command {
	var stdio bool
	cmd := &cobra.Command{
		Use:   "serve --stdio",
		Short: "Connect standard input and output to this machine's daemon, for the desktop app over SSH",
		Long: `ais serve --stdio is what the ais desktop app runs over SSH to reach this
machine: ssh <host> ais serve --stdio. It connects its standard input and output
to this user's daemon (see ais daemon), starting the daemon when it is not
running, and relays until the app disconnects. The daemon and its agents keep
running after that.`,
		Args: cobra.NoArgs,
		PreRunE: func(*cobra.Command, []string) error {
			if !stdio {
				return errors.New("ais serve needs --stdio")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			executable, err := os.Executable()
			if err != nil {
				return err
			}
			return daemon.Serve(cmd.Context(), daemon.ServeOptions{Dir: dir, Executable: executable, Version: app.Version, Stdin: app.In, Stdout: app.Out})
		},
	}
	cmd.Flags().BoolVar(&stdio, "stdio", false, "use standard input and output (required)")
	return cmd
}
