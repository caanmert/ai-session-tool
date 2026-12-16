package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/caanmert/ai-session-tool/internal/cli"
	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/fakeagent"
	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// TestMain lets this test binary stand in for ais on the "remote" machine:
// AIS_TEST_ROLE=ais is the real command, and the other roles are an ais of
// another protocol or one too old to know serve.
func TestMain(m *testing.M) {
	switch os.Getenv("AIS_TEST_ROLE") {
	case "ais":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		app := cli.DefaultApp("remote-test")
		root := cli.NewRootCmd(app)
		root.SetArgs(os.Args[1:])
		err := root.ExecuteContext(ctx)
		app.Close()
		stop()
		if err != nil {
			fmt.Fprintln(os.Stderr, "ais:", err)
			os.Exit(1)
		}
		os.Exit(0)
	case "other-protocol":
		version, _ := strconv.Atoi(os.Getenv("AIS_TEST_PROTOCOL"))
		data, _ := json.Marshal(daemon.IncompatibleData{ProtocolVersion: version, Version: "9.9.9"})
		conn := rpc.NewConn(stdio{}, func(context.Context, *rpc.Conn, string, json.RawMessage) (any, error) {
			return nil, &rpc.Error{Code: rpc.CodeIncompatible, Message: "incompatible", Data: data}
		})
		<-conn.Done()
		os.Exit(0)
	case "claude":
		os.Exit(fakeagent.Claude(os.Args[1:]))
	case "codex":
		os.Exit(fakeagent.Codex(os.Args[1:]))
	case "askpass":
		AskpassMain()
		os.Exit(2)
	case "ancient":
		fmt.Fprintln(os.Stderr, `Error: unknown command "serve" for "ais"`)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return os.Stdin.Close() }

// fakeSSH stands in for ssh: it skips the options, answers a few aliases with
// ssh's own error messages, and runs the remote command locally, through a
// shell as sshd would, so no sshd is needed.
const fakeSSH = `#!/bin/sh
batch=0
while [ "$1" != "--" ]; do [ "$1" = "BatchMode=yes" ] && batch=1; shift; done
shift
host=$1
shift
case "$host" in
flaky)
	n=$(cat "$HOME/.flaky" 2>/dev/null || echo 0); echo $((n + 1)) > "$HOME/.flaky"
	if [ "$n" -lt 2 ]; then echo "ssh: connect to host flaky port 22: Connection refused" >&2; exit 255; fi ;;
asks)
	if [ $batch = 1 ] || [ -z "$SSH_ASKPASS" ]; then echo "Host key verification failed." >&2; exit 255; fi
	yes=$("$SSH_ASKPASS" "The authenticity of host 'asks' can't be established.
ED25519 key fingerprint is SHA256:fake.
Are you sure you want to continue connecting (yes/no/[fingerprint])? ")
	if [ "$yes" != yes ]; then echo "Host key verification failed." >&2; exit 255; fi
	pass=$("$SSH_ASKPASS" "Enter passphrase for key '/home/me/.ssh/id_ed25519': ")
	if [ "$pass" != secret ]; then echo "me@asks: Permission denied (publickey)." >&2; exit 255; fi ;;
unreachable) echo "ssh: connect to host unreachable port 22: Connection refused" >&2; exit 255 ;;
nowhere) echo "ssh: Could not resolve hostname nowhere: nodename nor servname provided, or not known" >&2; exit 255 ;;
denied) echo "me@denied: Permission denied (publickey)." >&2; exit 255 ;;
newkey) echo "No ED25519 host key is known for newkey and you have requested strict checking." >&2; echo "Host key verification failed." >&2; exit 255 ;;
changed) echo "@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @" >&2; exit 255 ;;
silent) exec sleep 30 ;;
esac
exec sh -c "$1"
`

type world struct {
	dialer  *Dialer
	bin     string
	home    string
	dataDir string
}

// setup makes a fake ssh, a home folder and ais data folders for one test.
func setup(t *testing.T) *world {
	t.Helper()
	base, err := os.MkdirTemp("", "aisr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	w := &world{bin: filepath.Join(base, "bin"), home: filepath.Join(base, "home"), dataDir: filepath.Join(base, "data")}
	for _, dir := range []string{w.bin, w.home} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ssh := filepath.Join(base, "ssh")
	if err := os.WriteFile(ssh, []byte(fakeSSH), 0o700); err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	t.Setenv("HOME", w.home)
	t.Setenv("PATH", w.bin+":/usr/bin:/bin")
	t.Setenv("AIS_DATA_DIR", w.dataDir)
	t.Setenv("AIS_CACHE_DIR", filepath.Join(base, "cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "testdata", "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(root, "testdata", "codex"))
	t.Setenv(daemon.LaunchEnv, "process")
	t.Setenv("AIS_TEST_ROLE", "")
	t.Cleanup(func() { _ = daemon.Stop(context.Background(), filepath.Join(w.dataDir, "daemon"), true) })
	w.dialer = &Dialer{SSH: ssh, Client: daemon.ClientInfo{Name: "remote-test"}, Timeout: 20 * time.Second}
	return w
}

// install puts this test binary at path as ais, playing role.
func install(t *testing.T, path, role string, env ...string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nAIS_TEST_ROLE=%s %s exec '%s' \"$@\"\n", role, strings.Join(env, " "), executable)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func dial(t *testing.T, w *world, m Machine) *Conn {
	t.Helper()
	conn, err := w.dialer.Dial(context.Background(), m, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", m.Alias, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestBrowseSessionsOverSSH(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	conn := dial(t, w, Machine{Alias: "homeserver"})
	if !slices.Contains(conn.Info.Methods, "Refresh") || conn.Info.OS == "" {
		t.Fatalf("info: %+v", conn.Info)
	}
	ctx := context.Background()
	raw, err := conn.Call(ctx, "Refresh")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Sessions []struct {
			Key   string `json:"key"`
			Tool  string `json:"tool"`
			Title string `json:"title"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	tools := map[string]bool{}
	for _, s := range snapshot.Sessions {
		tools[s.Tool] = true
	}
	if !tools["claude"] || !tools["codex"] {
		t.Fatalf("sessions from both agents expected: %+v", snapshot.Sessions)
	}
	raw, err = conn.Call(ctx, "Search", "auth token")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	if err := json.Unmarshal(raw, &keys); err != nil || len(keys) == 0 {
		t.Fatalf("search: %s %v", raw, err)
	}
	raw, err = conn.Call(ctx, "Transcript", keys[0])
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(raw, &preview); err != nil || len(preview.Messages) == 0 {
		t.Fatalf("transcript: %s %v", raw, err)
	}
}

func TestFindsAisInUsualPlacesOrAtItsPath(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.home, ".local", "bin", "ais"), "ais")
	dial(t, w, Machine{Alias: "found-in-local-bin"})
	install(t, filepath.Join(w.home, "tools", "ais-1"), "ais")
	dial(t, w, Machine{Alias: "at-its-path", AIS: "~/tools/ais-1"})
}

func TestEachFailureSaysWhatWentWrong(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais-newer"), "other-protocol", "AIS_TEST_PROTOCOL="+strconv.Itoa(daemon.ProtocolVersion+1))
	install(t, filepath.Join(w.bin, "ais-older"), "other-protocol", "AIS_TEST_PROTOCOL="+strconv.Itoa(daemon.ProtocolVersion-1))
	install(t, filepath.Join(w.bin, "ais-ancient"), "ancient")
	bin := func(name string) string { return filepath.Join(w.bin, name) }
	cases := []struct {
		machine Machine
		kind    Kind
		message string
		output  string
	}{
		{Machine{Alias: "unreachable"}, KindUnreachable, "could not be reached", "Connection refused"},
		{Machine{Alias: "nowhere"}, KindUnreachable, "could not be found", "Could not resolve hostname"},
		{Machine{Alias: "denied", Name: "Home server"}, KindAuth, "Home server refused the SSH login", "Permission denied"},
		{Machine{Alias: "newkey"}, KindHostKey, "Connect once from Terminal with ssh newkey", "Host key verification failed"},
		{Machine{Alias: "changed"}, KindHostKey, "host key has changed", "REMOTE HOST IDENTIFICATION"},
		{Machine{Alias: "home", AIS: "~/nowhere/ais"}, KindNotFound, "ais was not found on home", "ais-not-found"},
		{Machine{Alias: "home", AIS: bin("ais-older")}, KindIncompatible, fmt.Sprintf("Update ais on home: it speaks protocol %d, this app needs %d.", daemon.ProtocolVersion-1, daemon.ProtocolVersion), ""},
		{Machine{Alias: "home", AIS: bin("ais-newer")}, KindIncompatible, "Update this app: home runs ais 9.9.9", ""},
		{Machine{Alias: "home", AIS: bin("ais-ancient")}, KindIncompatible, "Update ais on home", "unknown command"},
		{Machine{Alias: "-oProxyCommand=evil"}, KindSettings, "cannot start with -", ""},
	}
	for _, c := range cases {
		_, err := w.dialer.Dial(context.Background(), c.machine, nil)
		var e *Error
		if !errors.As(err, &e) {
			t.Errorf("%+v: %v", c.machine, err)
			continue
		}
		if outdated := strings.HasPrefix(e.Message, "Update ais on"); e.MachineOutdated != outdated {
			t.Errorf("%+v: MachineOutdated is %v", c.machine, e.MachineOutdated)
		}
		if e.Kind != c.kind || !strings.Contains(e.Message, c.message) || !strings.Contains(e.Output, c.output) {
			t.Errorf("%+v:\n got %s %q (output %q)\nwant %s %q (output with %q)", c.machine, e.Kind, e.Message, e.Output, c.kind, c.message, c.output)
		}
	}
}

func TestSilentHostTimesOut(t *testing.T) {
	w := setup(t)
	w.dialer.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := w.dialer.Dial(context.Background(), Machine{Alias: "silent"}, nil)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindUnreachable || !strings.Contains(e.Message, "did not answer") {
		t.Fatalf("silent host: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

func TestDroppedConnection(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	conn := dial(t, w, Machine{Alias: "homeserver"})
	// The network goes away: ssh ends, and with it the relay it ran.
	if err := syscall.Kill(-conn.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case <-conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the dropped connection was not noticed")
	}
	if _, err := conn.Call(context.Background(), "Refresh"); !errors.Is(err, rpc.ErrClosed) {
		t.Fatalf("call after the drop: %v", err)
	}
	var e *Error
	if err := conn.Lost(); !errors.As(err, &e) || e.Kind != KindLost || !strings.Contains(e.Message, "lost the connection to homeserver") {
		t.Fatalf("lost: %v", err)
	}
	// Connecting again works, to the same daemon.
	again := dial(t, w, Machine{Alias: "homeserver"})
	if _, err := again.Call(context.Background(), "Refresh"); err != nil {
		t.Fatal(err)
	}
}

// ssh reads the options as one value each, as from macOS's Application
// Support folder: a space or a % in the folder is part of the path.
func TestControlPathReachesSSHWhole(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("no ssh")
	}
	dir := "/tmp/Application Support/ais 100%/ssh"
	d := &Dialer{ControlDir: dir}
	args := d.options(Machine{Alias: "home"}, false)
	// -G prints the configuration ssh would use, without connecting; -F
	// leaves the user's own configuration out.
	out, err := exec.Command(ssh, append(append([]string{"-G", "-F", "/dev/null"}, args...), "home")...).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh refused the options: %v\n%s", err, out)
	}
	want := "controlpath " + d.controlPath(Machine{Alias: "home"})
	if !slices.Contains(strings.Split(string(out), "\n"), want) {
		t.Fatalf("ssh reads the control path as something else; want %q in:\n%s", want, out)
	}
}

// The remote command runs this app's own build of ais, and tells a machine
// with only another version's build from one with none.
func TestRemoteCommandFindsTheAppsBuild(t *testing.T) {
	for _, place := range usualPlaces {
		if !strings.Contains(place, "$HOME") {
			if _, err := os.Stat(place); err == nil {
				t.Skipf("ais is installed at %s here", place)
			}
		}
	}
	home := t.TempDir()
	run := func() (string, error) {
		cmd := exec.Command("sh", "-c", RemoteCommandFor("", "0.2.0-new"))
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	put := func(build, script string) {
		dir := filepath.Join(home, ".local/share/ais/server", build)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ais"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := run(); out != notFound || err == nil {
		t.Fatalf("nothing installed: %q %v", out, err)
	}
	put("0.1.0-old", "echo old")
	if out, err := run(); out != outdated || err == nil {
		t.Fatalf("another version's build: %q %v", out, err)
	}
	put("0.2.0-new", `echo "this build: $*"`)
	if out, err := run(); out != "this build: serve --stdio" || err != nil {
		t.Fatalf("this app's build: %q %v", out, err)
	}
	// Without a build of its own, the app does not look for others.
	cmd := exec.Command("sh", "-c", RemoteCommandFor("", ""))
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if out, _ := cmd.CombinedOutput(); strings.TrimSpace(string(out)) != notFound {
		t.Fatalf("no build: %q", out)
	}
	if e := classify(Machine{Alias: "home"}, errors.New("exit status 127"), 127, outdated+"\n"); e.Kind != KindIncompatible ||
		!e.MachineOutdated || !strings.HasPrefix(e.Message, "Update ais on home") {
		t.Fatalf("outdated: %+v", e)
	}
}

func TestArgsKeepTheAliasAnArgument(t *testing.T) {
	d := &Dialer{ControlDir: "/tmp/ais-ssh"}
	args := d.Args(Machine{Alias: "me@home.tailnet", AIS: "~/bin/ais"})
	at := slices.Index(args, "--")
	if at < 0 || args[at+1] != "me@home.tailnet" || len(args) != at+3 {
		t.Fatalf("args: %q", args)
	}
	for _, want := range []string{"-T", "BatchMode=yes", "ServerAliveInterval=15", "ServerAliveCountMax=3", "ControlMaster=auto", "ControlPersist=60"} {
		if !slices.Contains(args, want) {
			t.Errorf("missing %s in %q", want, args)
		}
	}
	if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, `ControlPath="/tmp/ais-ssh/`) }) {
		t.Errorf("no control path: %q", args)
	}
	if slices.Contains((&Dialer{ControlDir: `/tmp/a"b`}).Args(Machine{Alias: "home"}), "ControlMaster=auto") {
		t.Error("a control path ssh cannot take whole was used")
	}
	long := &Dialer{ControlDir: "/" + strings.Repeat("x", 90)}
	if slices.Contains(long.Args(Machine{Alias: "home"}), "ControlMaster=auto") {
		t.Error("a control path too long for a socket was used")
	}
	if slices.Contains((&Dialer{}).Args(Machine{Alias: "home"}), "ControlMaster=auto") {
		t.Error("sharing without a folder")
	}
	for _, command := range []string{RemoteCommand(""), RemoteCommand("~/bin/ais"), RemoteCommand("/opt/ais/bin/ais"), RemoteCommandFor("", "0.1.0-abc")} {
		inner := strings.TrimSuffix(strings.TrimPrefix(command, "sh -c '"), "'")
		if strings.ContainsAny(inner, `'\!`) {
			t.Errorf("the remote command needs quoting in some shells: %s", command)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, alias := range []string{"home", "me@home", "home.tailnet.ts.net", "[::1]", "home:2222"} {
		if err := ValidateAlias(alias); err != nil {
			t.Errorf("%q: %v", alias, err)
		}
	}
	for _, alias := range []string{"", "-oProxyCommand=x", "-p", "home server", "home\n", "home\t", "a\x00b"} {
		if err := ValidateAlias(alias); err == nil {
			t.Errorf("%q accepted", alias)
		}
	}
	for _, path := range []string{"", "/usr/local/bin/ais", "~/bin/ais", "/opt/ais-1.2/bin/ais"} {
		if err := ValidateAIS(path); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
	for _, path := range []string{"ais", "bin/ais", "~ais", "/a b", "/a'b", "/a;rm", "/a$(x)", "/a`x`", "~/", "/a\\b"} {
		if err := ValidateAIS(path); err == nil {
			t.Errorf("%q accepted", path)
		}
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ais", "machines.json")
	s := NewStore(path)
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Fatalf("empty: %v %v", list, err)
	}
	home, err := s.Save(Machine{Alias: " homeserver ", Name: " Home "})
	if err != nil || home.ID == "" || home.Alias != "homeserver" || home.Name != "Home" {
		t.Fatalf("save: %+v %v", home, err)
	}
	work, _ := s.Save(Machine{Alias: "work", AIS: "~/bin/ais"})
	home.Name = "Home server"
	if _, err := s.Save(home); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Machine{ID: "m-gone", Alias: "x"}); err == nil {
		t.Error("saved a machine that does not exist")
	}
	if _, err := s.Save(Machine{Alias: "-x"}); err == nil {
		t.Error("saved an invalid alias")
	}
	list, _ := s.List()
	if len(list) != 2 || list[0].Name != "Home server" || list[1].ID != work.ID {
		t.Fatalf("list: %+v", list)
	}
	if got, err := NewStore(path).Get(work.ID); err != nil || got != work {
		t.Fatalf("get: %+v %v", got, err)
	}
	if err := s.Remove(home.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 1 || list[0].ID != work.ID {
		t.Fatalf("after remove: %+v", list)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder: %v %v", info.Mode().Perm(), err)
	}
	if (Machine{Alias: "a"}).Label() != "a" || (Machine{Alias: "a", Name: "b"}).Label() != "b" {
		t.Error("label")
	}
}

type chatState struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Approvals []struct {
		ID string `json:"id"`
	} `json:"approvals"`
	Messages []struct {
		Text string `json:"text"`
	} `json:"messages"`
}

func callInto(t *testing.T, c *Conn, result any, method string, args ...any) {
	t.Helper()
	raw, err := c.Call(context.Background(), method, args...)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	if result != nil {
		if err := json.Unmarshal(raw, result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
}

func waitFor(t *testing.T, c *Conn, id string, done func(chatState) bool) chatState {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var update struct {
			State *chatState `json:"state"`
		}
		callInto(t, c, &update, "ReadChat", id, 0)
		if update.State != nil && done(*update.State) {
			return *update.State
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversation did not get there: %+v", update.State)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A conversation on another machine, through ssh: started, its approval
// answered after the connection dropped and came back, and stopped. The
// agents are fakes of Claude Code and Codex; no model is contacted.
func TestChatOverSSHOutlivesTheConnection(t *testing.T) {
	for _, tool := range []string{"claude", "codex"} {
		t.Run(tool, func(t *testing.T) { chatOverSSH(t, tool) })
	}
}

func chatOverSSH(t *testing.T, tool string) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	install(t, filepath.Join(w.bin, tool), tool)
	project := filepath.Join(w.home, "app")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	machine := Machine{Alias: "homeserver"}
	conn := dial(t, w, machine)
	var listing struct {
		Folders []struct {
			Path string `json:"path"`
		} `json:"folders"`
	}
	callInto(t, conn, &listing, "ListFolders", "")
	if len(listing.Folders) != 1 || listing.Folders[0].Path != project {
		t.Fatalf("folders under home: %+v", listing)
	}
	var added string
	callInto(t, conn, &added, "AddProjectFolder", project)
	var state chatState
	callInto(t, conn, &state, "NewChat", added, tool)
	callInto(t, conn, nil, "SendChat", state.ID, "Help me")
	waiting := waitFor(t, conn, state.ID, func(c chatState) bool { return len(c.Approvals) == 1 })

	// The Mac sleeps or the network drops while the agent waits.
	if err := syscall.Kill(-conn.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-conn.Done()

	again := dial(t, w, machine)
	still := waitFor(t, again, state.ID, func(c chatState) bool { return len(c.Approvals) == 1 })
	if still.Approvals[0].ID != waiting.Approvals[0].ID {
		t.Fatalf("the approval changed: %+v", still.Approvals)
	}
	callInto(t, again, nil, "AnswerChat", state.ID, still.Approvals[0].ID, true, map[string]string{})
	waitFor(t, again, state.ID, func(c chatState) bool {
		return !slices.Contains([]string{"running", "waiting", "starting"}, c.Status) &&
			slices.ContainsFunc(c.Messages, func(m struct {
				Text string `json:"text"`
			}) bool {
				return m.Text == "Hello from "+tool
			})
	})
	// Another turn, stopped from here.
	callInto(t, again, nil, "SendChat", state.ID, "Once more")
	waitFor(t, again, state.ID, func(c chatState) bool { return len(c.Approvals) == 1 })
	callInto(t, again, nil, "StopChat", state.ID)
	waitFor(t, again, state.ID, func(c chatState) bool { return len(c.Approvals) == 0 && c.Status != "running" && c.Status != "waiting" })
	var chats []chatState
	callInto(t, again, &chats, "ListChats")
	if len(chats) != 1 || chats[0].ID != state.ID {
		t.Fatalf("open conversations there: %+v", chats)
	}
}
