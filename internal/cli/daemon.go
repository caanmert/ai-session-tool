package cli

import (
	"errors"
	"fmt"
	"os"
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
enabled scheduled task or usage window setting. Its log is daemon.log in the same folder.`,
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
	cmd.AddCommand(newDaemonStatusCmd(app), newDaemonStopCmd(app))
	return cmd
}

func newDaemonStatusCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the daemon is running and what it is doing",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := daemon.DefaultDir()
			if err != nil {
				return err
			}
			status, err := daemon.ReadStatus(cmd.Context(), dir)
			if errors.Is(err, daemon.ErrNotRunning) {
				fmt.Fprintln(app.Out, "Not running.")
				return nil
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(app.Out, "Running: ais %s, protocol %d, process %d.\n", status.Version, status.ProtocolVersion, status.PID)
			fmt.Fprintf(app.Out, "Clients: %d. Agents working: %d. Scheduled tasks on: %d. Usage window settings on: %d.\n", status.Clients-1, status.Running, status.Schedules, status.Warmups)
			fmt.Fprintf(app.Out, "Log: %s\n", daemon.LogPath(dir))
			return nil
		},
	}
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
			return daemon.Serve(cmd.Context(), daemon.ServeOptions{Dir: dir, Executable: executable, Stdin: app.In, Stdout: app.Out})
		},
	}
	cmd.Flags().BoolVar(&stdio, "stdio", false, "use standard input and output (required)")
	return cmd
}
