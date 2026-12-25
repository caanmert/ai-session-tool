package remote

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// Dialer reaches machines with the system ssh, so ~/.ssh/config, SSH
// agents, ProxyJump and Tailscale SSH all work as they do in Terminal.
type Dialer struct {
	// SSH is the ssh program; empty means "ssh" on PATH.
	SSH string
	// ControlDir holds connection-sharing sockets; empty turns sharing off.
	ControlDir string
	// Client names the app to the daemon.
	Client daemon.ClientInfo
	// Timeout bounds connecting and the handshake, not counting time spent
	// on the user's answers; zero means 30 seconds.
	Timeout time.Duration
	// Build names the ais this app installs on machines (see Install). A
	// machine that has it uses it before any other ais.
	Build string
	// Askpass is the program ssh runs to ask a question, and Ask answers it,
	// for dials marked Interactive. Without both, ssh never asks.
	Askpass string
	Ask     Asker
}

// maxControlPath leaves room under the 104-byte Unix socket limit for the
// random suffix ssh adds while it creates the socket.
const maxControlPath = 80

// Args are the ssh arguments for a machine.
func (d *Dialer) Args(m Machine) []string {
	return append(d.options(m, false), "--", m.Alias, RemoteCommandFor(m.AIS, d.Build))
}

// options are ssh's options for a machine. Without asking, BatchMode makes
// ssh fail at once where it would wait for an answer.
func (d *Dialer) options(m Machine, asking bool) []string {
	args := []string{"-T"}
	if !asking {
		args = append(args, "-o", "BatchMode=yes")
	}
	args = append(args,
		"-o", "ConnectTimeout=15",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
	)
	if path := d.controlPath(m); path != "" {
		args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPath="+sshValue(path), "-o", "ControlPersist=60")
	}
	// The caller adds "--", which ends the options, so the alias is never
	// read as one.
	return args
}

// controlPath is a short socket path per alias. ssh's own %C token makes
// paths too long for the socket limit in a macOS Application Support folder.
func (d *Dialer) controlPath(m Machine) string {
	if d.ControlDir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(m.Alias))
	path := filepath.Join(d.ControlDir, hex.EncodeToString(sum[:5]))
	if len(path) > maxControlPath || strings.ContainsAny(path, "\"\\\n") {
		return ""
	}
	return path
}

// sshValue makes a path one value of an ssh option, as on macOS, where the
// app's folder is in Application Support: ssh splits values at spaces and
// expands % tokens in paths.
func sshValue(path string) string {
	return `"` + strings.ReplaceAll(path, "%", "%%") + `"`
}

// notFound marks the remote command's own report that ais is missing, and
// outdated that only builds of ais from other versions of the app are there.
const (
	notFound = "ais-not-found"
	outdated = "ais-outdated"
)

// usualPlaces are where ais is installed when a non-interactive SSH shell
// does not have it on PATH.
var usualPlaces = []string{
	`"$HOME/.local/bin/ais"`,
	`"$HOME/go/bin/ais"`,
	"/home/linuxbrew/.linuxbrew/bin/ais",
	"/opt/homebrew/bin/ais",
	"/usr/local/bin/ais",
}

// RemoteCommand is what ssh runs on the machine: ais serve --stdio, with ais
// found on PATH or in a usual place, or at path when it is set. It is a
// single sh -c script with no single quotes, backslashes or "!", so any
// login shell, fish and tcsh included, passes it to sh unchanged.
func RemoteCommand(path string) string { return RemoteCommandFor(path, "") }

// RemoteCommandFor is RemoteCommand that first tries the ais this app
// installed, build, when path is not set.
func RemoteCommandFor(path, build string) string {
	return "sh -c '" + aisScript(path, build, "serve --stdio") + "'"
}

// aisScript finds ais on the machine and runs it with args, for sh.
func aisScript(path, build, args string) string {
	var script string
	if path != "" {
		target := path
		if rest, ok := strings.CutPrefix(path, "~/"); ok {
			target = `"$HOME/` + rest + `"`
		}
		script = fmt.Sprintf(`if command -v %[1]s >/dev/null 2>&1; then exec %[1]s %[4]s; fi; echo "%[2]s: %[3]s" >&2; exit 127`, target, notFound, path, args)
	} else {
		places := strings.Join(usualPlaces, " ")
		missing := fmt.Sprintf(`echo "%s" >&2; exit 127`, notFound)
		if validBuild(build) {
			places = `"` + installedPath(build) + `" ais ` + places
			// Another version of the app installed its own build here.
			missing = fmt.Sprintf(`for o in "%s/"*/ais; do if [ -x "$o" ]; then echo "%s" >&2; exit 127; fi; done; `, serverDir, outdated) + missing
		} else {
			places = "ais " + places
		}
		script = fmt.Sprintf(`for a in %s; do if command -v "$a" >/dev/null 2>&1; then exec "$a" %s; fi; done; %s`, places, args, missing)
	}
	return script
}

// Conn is a connection to a machine's daemon.
type Conn struct {
	*daemon.Client
	machine Machine
	cmd     *exec.Cmd
	stdin   *os.File
	stdout  *os.File
	stderr  *tail
	exited  chan struct{}
	waitErr error

	closeOnce sync.Once
}

// pipe is the ssh process's standard input and output as one connection.
type pipe struct{ r, w *os.File }

func (p pipe) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p pipe) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p pipe) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

// Dial connects to the machine's daemon. onEvent receives its workspace
// events. A failure is an *Error that says what went wrong.
func (d *Dialer) Dial(ctx context.Context, m Machine, onEvent func(daemon.Event)) (*Conn, error) {
	if err := m.Validate(); err != nil {
		return nil, &Error{Kind: KindSettings, Machine: m.Label(), Message: err.Error()}
	}
	if d.ControlDir != "" {
		_ = os.MkdirAll(d.ControlDir, 0o700)
	}
	program := d.SSH
	if program == "" {
		program = "ssh"
	}
	// Pipes of our own, so the process exiting never closes our ends
	// before every byte is read.
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		return nil, err
	}
	c := &Conn{machine: m, stdin: inW, stdout: outR, stderr: &tail{limit: 4096}, exited: make(chan struct{})}
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	hello, cancel := context.WithCancel(ctx)
	defer cancel()
	clock := startClock(timeout, cancel)
	defer clock.stop()

	asking := interactive(ctx) && d.Ask != nil && d.Askpass != ""
	args := append(d.options(m, asking), "--", m.Alias, RemoteCommandFor(m.AIS, d.Build))
	cmd := exec.Command(program, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, c.stderr
	if asking {
		questions, err := startAskpass(hello, m, d.Ask, clock.pause, clock.resume)
		if err != nil {
			for _, f := range []*os.File{inR, inW, outR, outW} {
				_ = f.Close()
			}
			return nil, err
		}
		defer questions.close()
		cmd.Env = append(os.Environ(), questions.env(d.Askpass)...)
	}
	// No controlling terminal: ssh must never wait on a prompt nobody sees.
	// Its own session is also a process group, so a ProxyCommand it started
	// ends with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Do not wait for a leftover child that still holds standard error.
	cmd.WaitDelay = 2 * time.Second
	c.cmd = cmd
	if err := cmd.Start(); err != nil {
		for _, f := range []*os.File{inR, inW, outR, outW} {
			_ = f.Close()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &Error{Kind: KindFailed, Machine: m.Label(), Message: "ssh was not found on this Mac"}
		}
		return nil, err
	}
	_ = inR.Close()
	_ = outW.Close()
	go func() {
		c.waitErr = cmd.Wait()
		close(c.exited)
	}()

	client, err := daemon.Connect(hello, pipe{r: outR, w: inW}, d.Client, onEvent)
	if err != nil {
		timedOut := clock.expired() && ctx.Err() == nil
		if !timedOut {
			// Give ssh a moment to exit and say why.
			select {
			case <-c.exited:
			case <-time.After(2 * time.Second):
			}
		}
		c.kill()
		if timedOut {
			return nil, &Error{Kind: KindUnreachable, Machine: m.Label(), Message: fmt.Sprintf("%s did not answer within %s", m.Label(), timeout), Output: c.stderr.String()}
		}
		return nil, classify(m, err, c.exitCode(), c.stderr.String())
	}
	c.Client = client
	return c, nil
}

// Machine is the machine this connects to.
func (c *Conn) Machine() Machine { return c.machine }

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.Client.Done() }

// Lost says why an ended connection ended.
func (c *Conn) Lost() error {
	select {
	case <-c.exited:
	case <-time.After(time.Second):
	}
	output := c.stderr.String()
	return &Error{Kind: KindLost, Machine: c.machine.Label(), Message: "lost the connection to " + c.machine.Label(), Output: output}
}

// Close ends the connection. The daemon and its agents keep running.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() {
		if c.Client != nil {
			_ = c.Client.Close()
		}
		_ = c.stdin.Close()
		select {
		case <-c.exited:
		case <-time.After(3 * time.Second):
			c.kill()
		}
		_ = c.stdout.Close()
	})
	return nil
}

func (c *Conn) kill() {
	if c.cmd.Process != nil {
		// The whole group: ssh and anything it started.
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		_ = c.cmd.Process.Kill()
	}
	<-c.exited
	_ = c.stdin.Close()
	_ = c.stdout.Close()
}

func (c *Conn) exitCode() int {
	select {
	case <-c.exited:
	default:
		return -1
	}
	var exit *exec.ExitError
	if errors.As(c.waitErr, &exit) {
		return exit.ExitCode()
	}
	if c.waitErr == nil {
		return 0
	}
	return -1
}

// Kind is what went wrong reaching a machine.
type Kind string

// The kinds of Error.
const (
	KindSettings     Kind = "settings"
	KindUnreachable  Kind = "unreachable"
	KindAuth         Kind = "auth"
	KindHostKey      Kind = "host-key"
	KindNotFound     Kind = "not-found"
	KindIncompatible Kind = "incompatible"
	KindLost         Kind = "lost"
	KindFailed       Kind = "failed"
)

// Error says why a machine could not be reached, with the end of ssh's
// error output.
type Error struct {
	Kind    Kind
	Machine string
	Message string
	// Output is the end of what ssh and the remote command wrote to standard
	// error.
	Output string
	// MachineOutdated is set when the machine's ais is too old for this app,
	// so installing this app's ais there fixes it.
	MachineOutdated bool
}

func (e *Error) Error() string {
	if e.Output == "" {
		return e.Message
	}
	return e.Message + "\n\nssh said: " + e.Output
}

// classify turns a failed connection into a message for the user.
func classify(m Machine, err error, code int, output string) *Error {
	name := m.Label()
	e := &Error{Machine: name, Output: output}
	var rpcErr *rpc.Error
	if errors.As(err, &rpcErr) {
		e.Output = ""
		if rpcErr.Code == rpc.CodeIncompatible {
			e.Kind = KindIncompatible
			e.Message, e.MachineOutdated = incompatible(name, rpcErr)
			return e
		}
		e.Kind = KindFailed
		e.Message = fmt.Sprintf("ais on %s could not start: %s", name, rpcErr.Message)
		return e
	}
	lower := strings.ToLower(output)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(lower, strings.ToLower(w)) {
				return true
			}
		}
		return false
	}
	switch {
	case has("REMOTE HOST IDENTIFICATION HAS CHANGED"):
		e.Kind = KindHostKey
		e.Message = fmt.Sprintf("%s's host key has changed since you last connected, which can mean someone is intercepting the connection. If you expected it (the machine was reinstalled), remove the old key with ssh-keygen -R in Terminal, then connect once with ssh %s.", name, m.Alias)
	case has("Host key verification failed", "host key is known", "No matching host key"):
		e.Kind = KindHostKey
		e.Message = fmt.Sprintf("%s's host key is not known yet. Connect once from Terminal with ssh %s and accept it, then try again.", name, m.Alias)
	case has("Permission denied", "Too many authentication failures", "no supported authentication methods"):
		e.Kind = KindAuth
		e.Message = fmt.Sprintf("%s refused the SSH login. Check that ssh %s works in Terminal without asking for a password, using a key or an SSH agent.", name, m.Alias)
	case has(outdated):
		e.Kind = KindIncompatible
		e.Message = fmt.Sprintf("Update ais on %s: it is from another version of this app.", name)
		e.MachineOutdated = true
	case has(notFound) || code == 127:
		e.Kind = KindNotFound
		e.Message = fmt.Sprintf("ais was not found on %s. Install it there, or set its path for this machine in Settings → Machines.", name)
	case has(`unknown command "serve"`, `unknown command "daemon"`, `for "ais daemon"`, "unknown flag: --json"):
		e.Kind = KindIncompatible
		e.Message = fmt.Sprintf("Update ais on %s: it is too old to work with the app.", name)
		e.MachineOutdated = true
	case has("Could not resolve hostname", "Name or service not known", "nodename nor servname"):
		e.Kind = KindUnreachable
		e.Message = fmt.Sprintf("%s could not be found. Check the SSH host, and that ssh %s works in Terminal.", name, m.Alias)
	case has("Connection refused", "timed out", "No route to host", "Network is unreachable", "Connection closed", "Connection reset", "kex_exchange_identification", "Host is down"):
		e.Kind = KindUnreachable
		e.Message = fmt.Sprintf("%s could not be reached. Check that it is on and on your network, such as Tailscale, and that ssh %s works in Terminal.", name, m.Alias)
	case code == 255:
		e.Kind = KindUnreachable
		e.Message = fmt.Sprintf("Could not connect to %s over SSH.", name)
	default:
		e.Kind = KindFailed
		e.Message = fmt.Sprintf("ais on %s stopped before it was ready.", name)
	}
	return e
}

func incompatible(name string, err *rpc.Error) (string, bool) {
	var data daemon.IncompatibleData
	if len(err.Data) == 0 || json.Unmarshal(err.Data, &data) != nil {
		// A busy daemon of another version says so itself.
		return fmt.Sprintf("%s: %s", name, err.Message), false
	}
	if data.ProtocolVersion < daemon.ProtocolVersion {
		return fmt.Sprintf("Update ais on %s: it speaks protocol %d, this app needs %d.", name, data.ProtocolVersion, daemon.ProtocolVersion), true
	}
	return fmt.Sprintf("Update this app: %s runs ais %s, which speaks protocol %d, and this app speaks %d.", name, data.Version, data.ProtocolVersion, daemon.ProtocolVersion), false
}

// tail keeps the last bytes written to it.
type tail struct {
	mu    sync.Mutex
	limit int
	buf   []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.limit; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// clock is a dial's time limit, stopped while the user answers ssh.
type clock struct {
	mu        sync.Mutex
	left      time.Duration
	started   time.Time
	timer     *time.Timer
	paused    int
	ran       bool
	onExpired func()
}

func startClock(limit time.Duration, onExpired func()) *clock {
	c := &clock{left: limit, onExpired: onExpired}
	c.mu.Lock()
	c.run()
	c.mu.Unlock()
	return c
}

func (c *clock) run() {
	c.started = time.Now()
	c.timer = time.AfterFunc(c.left, func() {
		c.mu.Lock()
		c.ran = true
		c.mu.Unlock()
		c.onExpired()
	})
}

func (c *clock) pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused++
	if c.paused == 1 && c.timer.Stop() {
		c.left -= time.Since(c.started)
	}
}

func (c *clock) resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused--
	if c.paused == 0 && !c.ran {
		c.run()
	}
}

func (c *clock) expired() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ran
}

func (c *clock) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timer.Stop()
}
