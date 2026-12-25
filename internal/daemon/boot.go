package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Starting at boot is a persistent systemd user service, turned on per
// daemon folder. While it is on, every start of the daemon goes through that
// service, and the daemon does not stop for being idle.

// Files of start at boot in the daemon's folder.
const (
	// bootLink is what the service runs: a link to the ais in use. The app
	// installs each of its builds in a folder of its own and removes old ones,
	// so the service must not name a build.
	bootLink = "ais"
	// bootEnvName holds variables the user adds for the service, such as an
	// API key.
	bootEnvName = "daemon.env"
)

// Boot says whether this user's daemon starts when the machine does.
type Boot struct {
	// Supported is false where nothing can start the daemon at boot, and
	// Reason says why.
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
	On        bool   `json:"on"`
	// Linger says whether systemd starts this user's services at boot rather
	// than at the first login. It is missing when systemd did not say.
	Linger *bool `json:"linger,omitempty"`
	// Unit is the service's name, and EnvFile where the user can add
	// variables for it.
	Unit    string `json:"unit,omitempty"`
	EnvFile string `json:"envFile,omitempty"`
	// NotSaved names variables agents may need that are set now but were not
	// written to the service, because they can hold secrets. Set only when
	// turning start at boot on.
	NotSaved []string `json:"notSaved,omitempty"`
}

// bootUnitName differs from the name of an on-demand start (see unitName),
// so turning start at boot on or off never clashes with a running daemon.
func bootUnitName(dir string) string {
	return strings.Replace(unitName(dir), "ais-daemon-", "ais-daemon-boot-", 1)
}

// userUnitDir is where systemd reads a user's own services.
func userUnitDir() (string, error) {
	if config := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(config) {
		return filepath.Join(config, "systemd", "user"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "systemd", "user"), nil
}

// bootFiles are the service file and the link systemd makes to enable it.
func bootFiles(dir string) (unit, wanted string, err error) {
	units, err := userUnitDir()
	if err != nil {
		return "", "", err
	}
	name := bootUnitName(dir)
	return filepath.Join(units, name), filepath.Join(units, "default.target.wants", name), nil
}

// bootOn reports whether the daemon of dir is set to start at boot. It only
// looks at files, so a running daemon can ask often.
func bootOn(dir string) bool {
	if goos != "linux" {
		return false
	}
	_, wanted, err := bootFiles(dir)
	if err != nil {
		return false
	}
	_, err = os.Stat(wanted)
	return err == nil
}

// ReadBoot says whether the daemon of dir starts at boot.
func ReadBoot(ctx context.Context, dir string) Boot {
	b := Boot{On: bootOn(dir)}
	if b.Reason = bootUnsupported(ctx); b.Reason != "" {
		return b
	}
	b.Supported = true
	b.Unit = bootUnitName(dir)
	b.EnvFile = filepath.Join(dir, bootEnvName)
	b.Linger = lingering(ctx)
	return b
}

func bootUnsupported(ctx context.Context) string {
	if goos != "linux" {
		return "starting at boot needs Linux with systemd"
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return "starting at boot needs systemd, which this machine does not use"
	}
	if err := systemctl(ctx, "show-environment"); err != nil {
		return "your systemd user instance does not answer: " + err.Error()
	}
	return ""
}

// lingering asks logind whether this user's services start at boot.
func lingering(ctx context.Context) *bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger").Output()
	if err != nil {
		return nil
	}
	value, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "Linger=")
	if !ok {
		return nil
	}
	on := value == "yes"
	return &on
}

// EnableBoot makes systemd start the daemon of dir at boot, running
// executable, and starts it now when none is running. Repeating it writes
// the service again, with the current PATH. If it fails, start at boot is
// left as it was before, or off.
func EnableBoot(ctx context.Context, dir, executable string) (Boot, error) {
	if reason := bootUnsupported(ctx); reason != "" {
		return Boot{Reason: reason}, errors.New(reason)
	}
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "$\n\r") {
		return Boot{}, fmt.Errorf("systemd cannot use the daemon folder %q; set AIS_DATA_DIR to a full path without $", dir)
	}
	if err := prepareDir(dir); err != nil {
		return Boot{}, err
	}
	was := bootOn(dir)
	notSaved, err := enableBoot(ctx, dir, executable)
	if err != nil {
		if !was {
			_ = DisableBoot(ctx, dir)
		}
		return Boot{}, err
	}
	b := ReadBoot(ctx, dir)
	b.NotSaved = notSaved
	return b, nil
}

func enableBoot(ctx context.Context, dir, executable string) (notSaved []string, err error) {
	if err := linkBoot(dir, stableExecutable(executable)); err != nil {
		return nil, err
	}
	saved, notSaved := bootEnv(os.Environ())
	unit, _, err := bootFiles(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		return nil, err
	}
	if err := writeFile(unit, bootUnit(dir, saved)); err != nil {
		return nil, err
	}
	if err := systemctl(ctx, "daemon-reload"); err != nil {
		return nil, err
	}
	if err := systemctl(ctx, "enable", filepath.Base(unit)); err != nil {
		return nil, err
	}
	// A running daemon is left alone: it sees the setting and stays, and
	// systemd starts it from the next boot.
	if _, err := probe(ctx, SocketPath(dir)); err == nil {
		return notSaved, nil
	}
	if err := startBoot(ctx, dir); err != nil {
		return nil, err
	}
	_, err = waitReady(ctx, SocketPath(dir), 15*time.Second)
	return notSaved, err
}

// DisableBoot stops systemd from starting the daemon of dir at boot. A
// running daemon and its agents keep running; it is on demand from then on,
// so it stops once it has nothing to do.
func DisableBoot(ctx context.Context, dir string) error {
	if goos != "linux" {
		return nil
	}
	unit, wanted, err := bootFiles(dir)
	if err != nil {
		return err
	}
	keepUntilStopped(ctx, unit)
	// Without systemd to ask, removing the files is enough.
	_ = systemctl(ctx, "disable", filepath.Base(unit))
	for _, path := range []string{wanted, unit, filepath.Join(dir, bootLink)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	_ = systemctl(ctx, "daemon-reload")
	return nil
}

// keepUntilStopped leaves a copy of a running service in the folder systemd
// reads until the machine restarts. Without it, systemd would forget how to
// stop the service, and end parallel runs with the daemon; see bootUnit.
func keepUntilStopped(ctx context.Context, unit string) {
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	text, err := os.ReadFile(unit)
	if err != nil || runtimeDir == "" || !activeState(ctx, filepath.Base(unit)) {
		return
	}
	dir := filepath.Join(runtimeDir, "systemd", "user")
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	// It is on demand from now on, so it is not started again if it fails.
	_ = writeFile(filepath.Join(dir, filepath.Base(unit)), strings.Replace(string(text), "Restart=on-failure\n", "", 1))
}

// startBoot has systemd start the service of dir. It never stops a daemon:
// one that was just asked to stop may still be closing its agents, and
// starting a service that is still active does nothing, so it waits.
func startBoot(ctx context.Context, dir string) error {
	unit := bootUnitName(dir)
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := probe(ctx, SocketPath(dir)); err == nil {
			return nil
		}
		if !activeState(ctx, unit) {
			// Forget failures of earlier starts, which can block this one.
			_ = systemctl(ctx, "reset-failed", unit)
			return systemctl(ctx, "start", unit)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the daemon runs but does not answer; see %s and systemctl --user status %s", LogPath(dir), unit)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// activeState reports whether a service runs, starts or stops.
func activeState(ctx context.Context, unit string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// It exits with an error for a service that is not active.
	out, _ := exec.CommandContext(ctx, "systemctl", "--user", "is-active", unit).Output()
	switch strings.TrimSpace(string(out)) {
	case "active", "activating", "deactivating", "reloading":
		return true
	}
	return false
}

func systemctl(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err == nil {
		return nil
	}
	return fmt.Errorf("systemctl --user %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
}

// linkBoot points the service at target. It replaces the link in one step,
// so the service always has something to run.
func linkBoot(dir, target string) error {
	link := filepath.Join(dir, bootLink)
	if target == link {
		return nil
	}
	if current, err := os.Readlink(link); err == nil && current == target {
		return nil
	}
	temp := link + ".new." + strconv.Itoa(os.Getpid())
	_ = os.Remove(temp)
	if err := os.Symlink(target, temp); err != nil {
		return err
	}
	if err := os.Rename(temp, link); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// stableExecutable is the path ais was run by, when that leads to
// executable: Homebrew, for example, keeps its bin/ais across updates but not
// the versioned folder it leads to.
func stableExecutable(executable string) string {
	run, err := exec.LookPath(os.Args[0])
	if err != nil || !filepath.IsAbs(run) {
		return executable
	}
	a, errA := filepath.EvalSymlinks(run)
	b, errB := filepath.EvalSymlinks(executable)
	if errA != nil || errB != nil || a != b {
		return executable
	}
	return run
}

// savedEnv are the variables written to the service: where agents, sessions
// and ais's own data are, and the clock and language to use. None of them
// holds a secret.
var savedEnv = []string{
	"PATH", "LANG", "LC_ALL", "LC_CTYPE", "TZ",
	"AIS_DATA_DIR", "AIS_CACHE_DIR", "AIS_CONFIG",
	"CLAUDE_CONFIG_DIR", "CODEX_HOME", "CODEX_SQLITE_HOME",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMUX_TMPDIR",
}

// bootEnv picks what the service keeps of this environment, and names what
// agents may miss there. A daemon started on demand gets all of the caller's
// variables (see passedEnv), but these would be written to a file.
func bootEnv(environ []string) (saved, notSaved []string) {
	for _, item := range environ {
		name, value, _ := strings.Cut(item, "=")
		switch {
		case value == "":
		case slices.Contains(savedEnv, name):
			if !strings.ContainsAny(value, "\n\r") {
				saved = append(saved, item)
			}
		case agentSetting(name):
			notSaved = append(notSaved, name)
		}
	}
	slices.Sort(saved)
	slices.Sort(notSaved)
	return saved, notSaved
}

// agentSetting reports whether agents, git or gh may read a variable that can
// hold a secret.
func agentSetting(name string) bool {
	switch strings.ToUpper(name) {
	case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "GH_TOKEN", "GITHUB_TOKEN", "CODEX_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN":
		return true
	}
	for _, prefix := range []string{"ANTHROPIC_", "OPENAI_", "AWS_", "CLAUDE_CODE_USE_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// bootUnit is the service file.
//
// A daemon that is asked to stop exits without an error and stays stopped;
// one that fails is started again, but not forever, as while another daemon
// holds the folder. KillMode=process leaves parallel runs alone, whose tmux
// server the daemon may have started; the daemon itself ends its agents.
func bootUnit(dir string, env []string) string {
	var b strings.Builder
	b.WriteString(`# Written by ais daemon install, which replaces changes made here.
# ais daemon uninstall removes it.
[Unit]
Description=ais daemon, for the ais desktop app on another machine
Documentation=https://github.com/caanmert/ai-session-tool/blob/main/docs/USAGE.md
StartLimitIntervalSec=300
StartLimitBurst=10

[Service]
`)
	fmt.Fprintf(&b, "ExecStart=%s daemon\n", unitQuote(filepath.Join(dir, bootLink)))
	for _, item := range env {
		fmt.Fprintf(&b, "Environment=%s\n", unitQuote(item))
	}
	fmt.Fprintf(&b, "EnvironmentFile=-%s\n", strings.ReplaceAll(filepath.Join(dir, bootEnvName), "%", "%%"))
	b.WriteString(`Restart=on-failure
RestartSec=2
KillMode=process

[Install]
WantedBy=default.target
`)
	return b.String()
}

// unitQuote makes text one word of a service file, where % and \ are special.
func unitQuote(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(text) + `"`
}

// writeFile replaces a file in one step.
func writeFile(path, text string) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".ais-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(text)
	if err == nil {
		err = temp.Chmod(0o644)
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
