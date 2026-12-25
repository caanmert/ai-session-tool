package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// The app installs the ais it was built with into a folder per build on the
// machine, as editors install their servers. A build in use by a daemon
// stays where it is until that daemon ends.
const serverDir = `$HOME/.local/share/ais/server`

var buildPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func validBuild(build string) bool { return buildPattern.MatchString(build) }

// installedPath is where build's ais lives on a machine, for sh.
func installedPath(build string) string { return serverDir + "/" + build + "/ais" }

// Platform is a machine's system as Go names it, such as linux/amd64.
type Platform struct{ OS, Arch string }

func (p Platform) String() string { return p.OS + "/" + p.Arch }

// platform reads uname's answer.
func platform(uname string) (Platform, error) {
	fields := strings.Fields(uname)
	if len(fields) != 2 {
		return Platform{}, fmt.Errorf("could not read the machine's system from %q", strings.TrimSpace(uname))
	}
	p := Platform{OS: strings.ToLower(fields[0]), Arch: fields[1]}
	switch p.Arch {
	case "x86_64", "amd64":
		p.Arch = "amd64"
	case "aarch64", "arm64":
		p.Arch = "arm64"
	}
	return p, nil
}

// Binaries finds the ais this app carries for each system, in
// <dir>/<os>-<arch>/ais.
type Binaries struct {
	Dir string
	// Build names this set; see Dialer.Build.
	Build string
}

func (b Binaries) path(p Platform) string {
	return filepath.Join(b.Dir, p.OS+"-"+p.Arch, "ais")
}

// Install puts this app's ais on the machine and returns where, for the
// machine's shell. It reads the machine's system, sends the matching
// binary over ssh, checks that it runs, and only then puts it in place. It
// needs no SFTP and no internet there. Older builds' folders are removed,
// except the newest two, which running daemons may still use.
func (d *Dialer) Install(ctx context.Context, m Machine, b Binaries) (string, error) {
	if err := m.Validate(); err != nil {
		return "", &Error{Kind: KindSettings, Machine: m.Label(), Message: err.Error()}
	}
	if !validBuild(b.Build) || b.Dir == "" {
		return "", &Error{Kind: KindFailed, Machine: m.Label(), Message: "this build of the app carries no ais to install; install ais on " + m.Label() + " by hand"}
	}
	out, err := d.run(ctx, m, installing, "uname -s; uname -m", nil)
	if err != nil {
		return "", err
	}
	p, err := platform(strings.ReplaceAll(out, "\n", " "))
	if err != nil {
		return "", &Error{Kind: KindFailed, Machine: m.Label(), Message: err.Error()}
	}
	binary, err := os.Open(b.path(p))
	if err != nil {
		return "", &Error{Kind: KindFailed, Machine: m.Label(), Message: fmt.Sprintf("this app carries no ais for %s, the system of %s; install ais there by hand", p, m.Label())}
	}
	defer binary.Close()
	dir := serverDir + "/" + b.Build
	// The binary arrives under a temporary name and is moved into place only
	// after it runs, so a broken transfer never replaces a working ais.
	// Like RemoteCommand, the script has no single quotes, backslashes or
	// "!", so any login shell passes it to sh unchanged.
	script := strings.Join([]string{
		`d="` + dir + `"`,
		`mkdir -p "$d" || exit 1`,
		`t="$d/ais.part.$$"`,
		`if cat > "$t" && chmod 755 "$t" && "$t" --version >/dev/null 2>&1; then mv -f "$t" "$d/ais" || exit 1; else rm -f "$t"; echo "the ais sent there does not run" >&2; exit 1; fi`,
		`cd "` + serverDir + `" && ls -1t | tail -n +3 | while read -r old; do [ "$old" = "` + b.Build + `" ] || rm -rf "./$old"; done`,
		`exit 0`,
	}, "; ")
	if _, err := d.run(ctx, m, installing, script, binary); err != nil {
		return "", err
	}
	return installedPath(b.Build), nil
}

const installing = "installing ais"

// run runs a script with sh on the machine, without asking the user
// anything, and returns its output. doing names it in an error.
func (d *Dialer) run(ctx context.Context, m Machine, doing, script string, stdin *os.File) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	program := d.SSH
	if program == "" {
		program = "ssh"
	}
	if strings.ContainsAny(script, `'\!`) {
		return "", fmt.Errorf("internal error: the script for %s has a character a login shell may change", m.Label())
	}
	args := append(d.options(m, false), "--", m.Alias, "sh -c '"+script+"'")
	cmd := exec.CommandContext(ctx, program, args...)
	var stdout bytes.Buffer
	stderr := &tail{limit: 4096}
	cmd.Stdout, cmd.Stderr = &stdout, stderr
	if stdin != nil {
		cmd.Stdin = stdin
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", &Error{Kind: KindUnreachable, Machine: m.Label(), Message: m.Label() + " did not finish in time", Output: stderr.String()}
		}
		code := -1
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		e := classify(m, err, code, stderr.String())
		if code != 255 && stderr.String() != "" && e.Kind != KindNotFound && e.Kind != KindIncompatible {
			return "", &Error{Kind: KindFailed, Machine: m.Label(), Message: doing + " on " + m.Label() + " failed", Output: stderr.String()}
		}
		return "", e
	}
	return stdout.String(), nil
}
