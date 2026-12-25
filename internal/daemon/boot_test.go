package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl keeps the state a test sets in $FAKE: "down" makes every call
// fail, "refuse" makes enable fail, and "active" holds is-active's answer. It
// logs its arguments, enables and disables as systemd does, and start runs
// $FAKE/start.
const fakeSystemctl = `#!/bin/sh
echo "$*" >> "$FAKE/log"
if [ -e "$FAKE/down" ]; then echo "Failed to connect to bus: No medium found" >&2; exit 1; fi
units="$HOME/.config/systemd/user"
case "$2" in
enable)
	if [ -e "$FAKE/refuse" ]; then echo "Failed to enable unit: refused" >&2; exit 1; fi
	mkdir -p "$units/default.target.wants"; ln -sf "$units/$3" "$units/default.target.wants/$3" ;;
disable) rm -f "$units/default.target.wants/$3" ;;
is-active) cat "$FAKE/active" 2>/dev/null || { echo inactive; exit 3; } ;;
start) if [ -x "$FAKE/start" ]; then exec "$FAKE/start"; fi ;;
esac
exit 0
`

type fakeSystemd struct {
	state, home, dir string
}

// withSystemd makes this process see Linux with a fake systemctl and loginctl.
func withSystemd(t *testing.T) *fakeSystemd {
	t.Helper()
	isolate(t)
	base := filepath.Dir(shortDir(t))
	f := &fakeSystemd{state: filepath.Join(base, "fake"), home: filepath.Join(base, "home"), dir: filepath.Join(base, "data", "daemon")}
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{f.state, f.home, bin} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range map[string]string{
		"systemctl":   fakeSystemctl,
		"systemd-run": "#!/bin/sh\necho \"systemd-run $*\" >> \"$FAKE/log\"\n",
		"loginctl":    "#!/bin/sh\necho \"Linger=$(cat \"$FAKE/linger\" 2>/dev/null || echo no)\"\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	was := goos
	goos = "linux"
	t.Cleanup(func() { goos = was })
	// Whatever starts this test binary gets ais, never the tests again.
	t.Setenv(roleEnv, "ais")
	t.Setenv("FAKE", f.state)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("AIS_DATA_DIR", filepath.Dir(f.dir))
	t.Setenv(LaunchEnv, "")
	return f
}

func (f *fakeSystemd) set(t *testing.T, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.state, name), []byte(value), 0o700); err != nil {
		t.Fatal(err)
	}
}

// starts makes `systemctl start` run this test binary as ais daemon, through
// the service's link, as systemd would.
func (f *fakeSystemd) starts(t *testing.T) {
	t.Helper()
	f.set(t, "start", "#!/bin/sh\n'"+filepath.Join(f.dir, bootLink)+"' daemon </dev/null >/dev/null 2>&1 &\n")
	t.Cleanup(func() { _ = Stop(context.Background(), f.dir, true) })
}

func (f *fakeSystemd) calls(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.state, "log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *fakeSystemd) unit() string {
	return filepath.Join(f.home, ".config", "systemd", "user", bootUnitName(f.dir))
}

func self(t *testing.T) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return executable
}

func TestBootUnit(t *testing.T) {
	unit := bootUnit(`/home/me/50% "x"\y/daemon`, []string{"PATH=/home/me/.nvm/bin:/usr/bin", `CODEX_HOME=/a "b"`})
	for _, line := range []string{
		`ExecStart="/home/me/50%% \"x\"\\y/daemon/ais" daemon`,
		`Environment="PATH=/home/me/.nvm/bin:/usr/bin"`,
		`Environment="CODEX_HOME=/a \"b\""`,
		`EnvironmentFile=-/home/me/50%% "x"\y/daemon/daemon.env`,
		"Restart=on-failure",
		"KillMode=process",
		"WantedBy=default.target",
	} {
		if !slices.Contains(strings.Split(unit, "\n"), line) {
			t.Errorf("missing %s in\n%s", line, unit)
		}
	}
	if a, b := bootUnitName("/a"), bootUnitName("/b"); a == b || a == unitName("/a") || !strings.HasSuffix(a, ".service") {
		t.Errorf("unit names: %s %s, on demand %s", a, b, unitName("/a"))
	}
}

func TestBootEnvironmentLeavesSecretsOut(t *testing.T) {
	saved, notSaved := bootEnv([]string{
		"PATH=/bin", "TZ=Europe/Istanbul", "CODEX_HOME=/c", "CLAUDE_CONFIG_DIR=", "LANG=a\nb", "HOME=/home/me", "EDITOR=vi",
		"ANTHROPIC_API_KEY=secret", "https_proxy=http://me:secret@proxy", "GH_TOKEN=secret", "OPENAI_API_KEY=",
	})
	if got := strings.Join(saved, " "); got != "CODEX_HOME=/c PATH=/bin TZ=Europe/Istanbul" {
		t.Errorf("saved %q", got)
	}
	if got := strings.Join(notSaved, " "); got != "ANTHROPIC_API_KEY GH_TOKEN https_proxy" {
		t.Errorf("not saved %q", got)
	}
}

func TestEnableAndDisableBoot(t *testing.T) {
	f := withSystemd(t)
	f.starts(t)
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	ctx := context.Background()
	if b := ReadBoot(ctx, f.dir); !b.Supported || b.On || b.Linger == nil || *b.Linger {
		t.Fatalf("before: %+v", b)
	}
	b, err := EnableBoot(ctx, f.dir, self(t))
	if err != nil {
		t.Fatal(err)
	}
	if !b.On || b.Unit != filepath.Base(f.unit()) || strings.Join(b.NotSaved, " ") != "ANTHROPIC_API_KEY" {
		t.Fatalf("enabled: %+v", b)
	}
	raw, err := os.ReadFile(f.unit())
	if err != nil || !strings.Contains(string(raw), `Environment="PATH=`+os.Getenv("PATH")+`"`) || strings.Contains(string(raw), "secret") {
		t.Fatalf("service: %v\n%s", err, raw)
	}
	first, err := ReadStatus(ctx, f.dir)
	if err != nil {
		t.Fatalf("the daemon was not started: %v", err)
	}

	// Again, as after a PATH change: the running daemon stays.
	f.set(t, "linger", "yes")
	t.Setenv("PATH", os.Getenv("PATH")+":/opt/agents")
	if b, err = EnableBoot(ctx, f.dir, self(t)); err != nil || b.Linger == nil || !*b.Linger {
		t.Fatalf("again: %+v %v", b, err)
	}
	if raw, _ = os.ReadFile(f.unit()); !strings.Contains(string(raw), ":/opt/agents\"") {
		t.Fatalf("the new PATH was not written:\n%s", raw)
	}
	if again, err := ReadStatus(ctx, f.dir); err != nil || again.PID != first.PID {
		t.Fatalf("daemon: %+v %v, was %d", again, err, first.PID)
	}

	// Off: the files go, the daemon stays. Until it stops, systemd still
	// knows to leave parallel runs alone.
	f.set(t, "active", "active\n")
	if err := DisableBoot(ctx, f.dir); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "systemd", "user", filepath.Base(f.unit())))
	if err != nil || !strings.Contains(string(kept), "KillMode=process\n") || strings.Contains(string(kept), "Restart=") {
		t.Fatalf("kept for the running daemon: %v\n%s", err, kept)
	}
	for _, path := range []string{f.unit(), filepath.Join(f.dir, bootLink)} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}
	if b := ReadBoot(ctx, f.dir); b.On || !b.Supported {
		t.Fatalf("after: %+v", b)
	}
	if after, err := ReadStatus(ctx, f.dir); err != nil || after.PID != first.PID {
		t.Fatalf("turning it off stopped the daemon: %+v %v", after, err)
	}
	if err := DisableBoot(ctx, f.dir); err != nil {
		t.Fatalf("turning it off twice: %v", err)
	}
}

func TestBootFailuresLeaveItOff(t *testing.T) {
	f := withSystemd(t)
	ctx := context.Background()
	f.set(t, "refuse", "")
	if _, err := EnableBoot(ctx, f.dir, self(t)); err == nil || !strings.Contains(err.Error(), "Failed to enable unit: refused") {
		t.Fatalf("refused: %v", err)
	}
	if _, err := os.Stat(f.unit()); !os.IsNotExist(err) || bootOn(f.dir) {
		t.Fatalf("the service was left behind: %v", err)
	}
	f.set(t, "down", "")
	if _, err := EnableBoot(ctx, f.dir, self(t)); err == nil || !strings.Contains(err.Error(), "systemd user instance does not answer") {
		t.Fatalf("no user instance: %v", err)
	}
	if _, err := EnableBoot(ctx, "relative/daemon", self(t)); err == nil {
		t.Fatal("accepted a relative folder")
	}
	goos = "darwin"
	if b := ReadBoot(ctx, f.dir); b.Supported || !strings.Contains(b.Reason, "needs Linux with systemd") {
		t.Fatalf("macOS: %+v", b)
	}
}

// While start at boot is on, a start goes through its service, and falls back
// to one on demand when the service does not start.
func TestStartUsesTheBootService(t *testing.T) {
	f := withSystemd(t)
	f.starts(t)
	ctx := context.Background()
	if err := start(ctx, f.dir, self(t)); err != nil {
		t.Fatal(err)
	}
	// Parallel runs outlive a daemon started on demand too.
	if calls := f.calls(t); !strings.Contains(calls, "systemd-run") || !strings.Contains(calls, "--property=KillMode=process") || strings.Contains(calls, "--user start") {
		t.Fatalf("off: %s", calls)
	}
	if _, err := EnableBoot(ctx, f.dir, self(t)); err != nil {
		t.Fatal(err)
	}
	if err := Stop(ctx, f.dir, true); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(f.state, "log"))
	if err := start(ctx, f.dir, self(t)); err != nil {
		t.Fatal(err)
	}
	if calls := f.calls(t); strings.Contains(calls, "systemd-run") || !strings.Contains(calls, "--user start "+bootUnitName(f.dir)) {
		t.Fatalf("on: %s", calls)
	}
	if _, err := waitReady(ctx, SocketPath(f.dir), 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := Stop(ctx, f.dir, true); err != nil {
		t.Fatal(err)
	}
	f.set(t, "start", "#!/bin/sh\nexit 1\n")
	if err := start(ctx, f.dir, self(t)); err != nil || !strings.Contains(f.calls(t), "systemd-run") {
		t.Fatalf("a service that does not start: %v\n%s", err, f.calls(t))
	}
}

// A service still closing its agents is waited for, never started over.
func TestStartWaitsForAStoppingService(t *testing.T) {
	f := withSystemd(t)
	f.set(t, "active", "deactivating\n")
	done := make(chan error, 1)
	go func() { done <- startBoot(context.Background(), f.dir) }()
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(f.calls(t), "--user start") {
		t.Fatal("started while the service was stopping")
	}
	if err := os.Remove(filepath.Join(f.state, "active")); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || !strings.Contains(f.calls(t), "--user start") {
		t.Fatalf("after it stopped: %v", err)
	}
}

// Connecting with an updated ais makes the service run it, now when the daemon
// is idle and from the next start otherwise.
func TestUpdatedAisTakesOver(t *testing.T) {
	f := withSystemd(t)
	f.starts(t)
	ctx := context.Background()
	old := filepath.Join(f.home, "old-ais")
	if err := os.Symlink(self(t), old); err != nil {
		t.Fatal(err)
	}
	if _, err := EnableBoot(ctx, f.dir, old); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.dir, bootLink)
	before, err := ReadStatus(ctx, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	// "e2e" is the version this test binary reports as ais.
	connectAs := func(executable, version string) Status {
		t.Helper()
		conn, err := connectDaemon(ctx, ServeOptions{Dir: f.dir, Executable: executable, Version: version, Ready: 10 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		status, err := ReadStatus(ctx, f.dir)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	if same := connectAs(old, "e2e"); same.PID != before.PID {
		t.Fatal("the same version replaced the daemon")
	}
	updated := filepath.Join(f.home, "new-ais")
	if err := os.WriteFile(updated, []byte("#!/bin/sh\nexec '"+self(t)+"' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	// Another client is connected: only the next start changes.
	client := connect(t, f.dir, nil)
	if busy := connectAs(updated, "newer"); busy.PID != before.PID {
		t.Fatal("a daemon in use was replaced")
	}
	if target, _ := os.Readlink(link); target != updated {
		t.Fatalf("the service runs %s", target)
	}
	_ = client.Close()
	deadline := time.Now().Add(5 * time.Second)
	for connectAs(updated, "newer").PID == before.PID {
		if time.Now().After(deadline) {
			t.Fatal("an idle daemon of the previous version was kept")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDaemonStaysWhileItStartsAtBoot(t *testing.T) {
	f := withSystemd(t)
	r := runDaemon(t, 50*time.Millisecond)
	t.Setenv("HOME", f.home)
	wanted := filepath.Join(f.home, ".config", "systemd", "user", "default.target.wants", bootUnitName(r.dir))
	if err := os.MkdirAll(filepath.Dir(wanted), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wanted, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	select {
	case err := <-r.done:
		t.Fatalf("stopped although it starts at boot: %v", err)
	default:
	}
	if err := os.Remove(wanted); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-r.done:
		r.done <- err
	case <-time.After(5 * time.Second):
		t.Fatal("kept running after start at boot was turned off")
	}
}

func TestStableExecutable(t *testing.T) {
	was := os.Args
	t.Cleanup(func() { os.Args = was })
	base := t.TempDir()
	versioned, stable := filepath.Join(base, "ais-1.2"), filepath.Join(base, "ais")
	if err := os.WriteFile(versioned, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(versioned, stable); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", base)
	for run, want := range map[string]string{"ais": stable, stable: stable, versioned: versioned, "/bin/sh": versioned, "none": versioned} {
		os.Args = []string{run}
		if got := stableExecutable(versioned); got != want {
			t.Errorf("run as %s: %s, want %s", run, got, want)
		}
	}
	// The service's own link never points at itself.
	link := filepath.Join(base, "daemon", bootLink)
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := linkBoot(filepath.Dir(link), versioned); err != nil {
		t.Fatal(err)
	}
	if err := linkBoot(filepath.Dir(link), link); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(link); target != versioned {
		t.Errorf("the link points at %s", target)
	}
}
