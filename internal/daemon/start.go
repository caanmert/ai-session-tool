package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// LaunchEnv chooses how a daemon is started: "systemd", "process", or unset
// to use systemd when the user's systemd instance is reachable.
const LaunchEnv = "AIS_DAEMON_LAUNCH"

// goos is this system; replaced in tests.
var goos = runtime.GOOS

// start launches `executable daemon` so that it outlives the caller, which
// is usually an SSH session.
func start(ctx context.Context, dir, executable string) error {
	mode := os.Getenv(LaunchEnv)
	if mode == "" {
		mode = "process"
		if systemdAvailable(ctx) {
			mode = "systemd"
		}
	}
	switch mode {
	case "systemd":
		if bootOn(dir) && startBoot(ctx, dir) == nil {
			return nil
		}
		// Also when the boot service does not start, so a broken one never
		// keeps the app out.
		return startSystemd(ctx, dir, executable)
	case "process":
		return startProcess(executable)
	}
	return fmt.Errorf("%s must be systemd or process, not %q", LaunchEnv, mode)
}

// systemdAvailable reports whether this user's systemd instance answers.
// Lingering users and SSH logins normally have one on systemd systems.
func systemdAvailable(ctx context.Context) bool {
	if goos != "linux" {
		return false
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", "--user", "show-environment").Run() == nil
}

// startSystemd runs the daemon as a transient user service, outside the
// SSH session, so logind does not end it at logout when KillUserProcesses is
// set. The service gets the caller's environment by name, so values are not
// put on a command line. When the daemon stops, parallel runs go on in the
// tmux server it may have started; see bootUnit.
func startSystemd(ctx context.Context, dir, executable string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemd-run", systemdArgs(dir, executable, os.Environ())...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemd-run: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func systemdArgs(dir, executable string, environ []string) []string {
	args := []string{"--user", "--collect", "--quiet", "--property=KillMode=process", "--unit=" + unitName(dir)}
	for _, name := range passedEnv(environ) {
		args = append(args, "--setenv="+name)
	}
	return append(args, "--", executable, "daemon")
}

// unitName is a service name per daemon folder, so separate data folders do
// not collide.
func unitName(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return "ais-daemon-" + hex.EncodeToString(sum[:4]) + ".service"
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// passedEnv names the variables a daemon keeps from the caller: everything
// but what belongs to one SSH login or terminal, and names systemd rejects.
func passedEnv(environ []string) []string {
	var names []string
	for _, item := range environ {
		name, _, _ := strings.Cut(item, "=")
		switch {
		case !envName.MatchString(name),
			strings.HasPrefix(name, "SSH_"),
			strings.HasPrefix(name, "XDG_SESSION_"),
			name == "TERM", name == "SHLVL", name == "PWD", name == "OLDPWD", name == "_",
			name == "MAIL", name == "MOTD_SHOWN", name == LaunchEnv:
			continue
		}
		names = append(names, name)
	}
	return names
}

// startProcess runs the daemon in its own session, detached from the
// caller's terminal and process group.
func startProcess(executable string) error {
	cmd := exec.Command(executable, "daemon")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start the daemon: %w", err)
	}
	// Reap it if it exits while this process still runs.
	go func() { _ = cmd.Wait() }()
	return nil
}
