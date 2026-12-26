package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/caanmert/ai-session-tool/internal/rpc"
	"github.com/caanmert/ai-session-tool/internal/workspace"
)

// roleEnv makes this test binary act as ais or as a fake agent; see TestMain
// in e2e_test.go.
const roleEnv = "AIS_TEST_ROLE"

// shortDir is a folder whose socket path fits every system's limit.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "aisd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "d")
}

// isolate points ais and the agents at empty folders.
func isolate(t *testing.T) {
	t.Helper()
	for _, name := range []string{"AIS_DATA_DIR", "AIS_CACHE_DIR", "CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
		t.Setenv(name, t.TempDir())
	}
}

type running struct {
	dir  string
	ws   *workspace.Workspace
	emit func(string, any)
	done chan error
	stop context.CancelFunc
}

// runDaemon starts a daemon in this process.
func runDaemon(t *testing.T, idle time.Duration) *running {
	t.Helper()
	isolate(t)
	r := &running{dir: shortDir(t), done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	r.stop = cancel
	opened := make(chan struct{})
	go func() {
		r.done <- Run(ctx, Options{
			Dir: r.dir, Version: "test", IdleTimeout: idle,
			Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			checkEvery: 10 * time.Millisecond,
			workspace: func(emit func(string, any)) *workspace.Workspace {
				r.emit = emit
				defer close(opened)
				r.ws = workspace.New(workspace.Options{Emit: emit})
				return r.ws
			},
		})
	}()
	select {
	case <-opened:
	case err := <-r.done:
		t.Fatalf("daemon did not start: %v", err)
	}
	if _, err := waitReady(context.Background(), SocketPath(r.dir), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
			t.Error("daemon did not stop")
		}
	})
	return r
}

func dial(t *testing.T, dir string) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func connect(t *testing.T, dir string, onEvent func(Event)) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Connect(ctx, dial(t, dir), ClientInfo{Name: "test"}, onEvent)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestHandshakeComesFirst(t *testing.T) {
	r := runDaemon(t, 0)
	conn := rpc.NewConn(dial(t, r.dir), nil)
	defer conn.Close()
	ctx := context.Background()
	var rpcErr *rpc.Error
	if err := conn.Call(ctx, "workspace/ListChats", []any{}, nil); !errors.As(err, &rpcErr) || rpcErr.Code != rpc.CodeNotInitialized {
		t.Fatalf("before initialize: %v", err)
	}
	// Status works before the handshake, so a newer ais can manage an older daemon.
	var status Status
	if err := conn.Call(ctx, MethodStatus, nil, &status); err != nil || status.ProtocolVersion != ProtocolVersion || status.Version != "test" || status.Clients < 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	err := conn.Call(ctx, MethodInitialize, InitializeParams{ProtocolVersion: ProtocolVersion + 1}, nil)
	if !errors.As(err, &rpcErr) || rpcErr.Code != rpc.CodeIncompatible || !strings.Contains(rpcErr.Message, "update ais on this machine") {
		t.Fatalf("newer client: %v", err)
	}
	var data IncompatibleData
	if json.Unmarshal(rpcErr.Data, &data) != nil || data.ProtocolVersion != ProtocolVersion || data.Version != "test" {
		t.Fatalf("incompatible data: %s", rpcErr.Data)
	}
	err = conn.Call(ctx, MethodInitialize, InitializeParams{ProtocolVersion: ProtocolVersion - 1}, nil)
	if !errors.As(err, &rpcErr) || !strings.Contains(rpcErr.Message, "update the app") {
		t.Fatalf("older client: %v", err)
	}
	var info InitializeResult
	if err := conn.Call(ctx, MethodInitialize, InitializeParams{ProtocolVersion: ProtocolVersion}, &info); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(info.Methods, "ReadChat") || slices.Contains(info.Methods, "Close") {
		t.Fatalf("methods: %v", info.Methods)
	}
	if !slices.Contains(info.Capabilities, CapabilityEvents) || !slices.Contains(info.Capabilities, CapabilityCancel) {
		t.Fatalf("capabilities: %v", info.Capabilities)
	}
	if err := conn.Call(ctx, MethodInitialize, InitializeParams{ProtocolVersion: ProtocolVersion}, nil); !errors.As(err, &rpcErr) || rpcErr.Code != rpc.CodeInvalidRequest {
		t.Fatalf("second initialize: %v", err)
	}
	for method, code := range map[string]int{"workspace/Nope": rpc.CodeMethodNotFound, "other/Thing": rpc.CodeMethodNotFound, "workspace/ReadChat": rpc.CodeInvalidParams} {
		if err := conn.Call(ctx, method, []any{}, nil); !errors.As(err, &rpcErr) || rpcErr.Code != code {
			t.Errorf("%s: %v", method, err)
		}
	}
	// A method's own error passes through with its text.
	if err := conn.Call(ctx, "workspace/ReadChat", []any{"missing", 0}, nil); !errors.As(err, &rpcErr) || rpcErr.Code != rpc.CodeFailed || rpcErr.Message != "conversation not found" {
		t.Fatalf("workspace error: %v", err)
	}
}

func TestOneDaemonPerFolderAndPrivateFiles(t *testing.T) {
	r := runDaemon(t, 0)
	err := Run(context.Background(), Options{Dir: r.dir, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if !errors.Is(err, errRunning) {
		t.Fatalf("second daemon: %v", err)
	}
	for path, want := range map[string]os.FileMode{r.dir: 0o700, SocketPath(r.dir): 0o600, filepath.Join(r.dir, lockName): 0o600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", path, info.Mode().Perm(), err)
		}
	}
	// The first daemon still answers.
	if _, err := ReadStatus(context.Background(), r.dir); err != nil {
		t.Fatal(err)
	}
}

func TestPeerCheck(t *testing.T) {
	dir := shortDir(t)
	if err := prepareDir(dir); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := net.Dial("unix", SocketPath(dir))
		if err == nil {
			defer conn.Close()
			time.Sleep(time.Second)
		}
	}()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := checkPeer(conn, os.Getuid()); err != nil {
		t.Fatalf("own user refused: %v", err)
	}
	if err := checkPeer(conn, os.Getuid()+1); err == nil || !strings.Contains(err.Error(), "is not the daemon's user") {
		t.Fatalf("another user accepted: %v", err)
	}
}

// TestSocketMatchesInProcess calls the same methods on the daemon's
// workspace directly, as the desktop app does for This Mac, and through the
// socket, as it will for other machines, and expects the same answers.
func TestSocketMatchesInProcess(t *testing.T) {
	r := runDaemon(t, 0)
	client := connect(t, r.dir, nil)
	local := workspace.NewDispatcher(r.ws)
	ctx := context.Background()
	if !slices.Equal(local.Methods(), client.Info.Methods) {
		t.Fatalf("methods differ:\n%v\n%v", local.Methods(), client.Info.Methods)
	}
	project := t.TempDir()
	calls := []struct {
		method string
		args   string
	}{
		{"ListChats", `[]`},
		{"ListSavedChats", `[]`},
		{"ListRuns", `[]`},
		{"Schedules", `[]`},
		{"SpendingLimits", `[]`},
		{"UsageWarmup", `[]`},
		{"LiveSessions", `[]`},
		{"Search", `[""]`},
		{"ReadInstruction", `[` + strconvQuote(project) + `, "CLAUDE.md"]`},
		{"ReadChat", `["missing", 0]`},
		{"ReadChat", `["missing"]`},
		{"ReadChat", `{"id": "missing"}`},
		{"ReadTerminal", `["missing", 0]`},
		{"Nope", `[]`},
	}
	for _, c := range calls {
		want, wantErr := local.Call(ctx, c.method, json.RawMessage(c.args))
		got, gotErr := client.CallRaw(ctx, c.method, json.RawMessage(c.args))
		if (wantErr == nil) != (gotErr == nil) {
			t.Errorf("%s %s: in process %v, over the socket %v", c.method, c.args, wantErr, gotErr)
			continue
		}
		if wantErr != nil {
			var rpcErr *rpc.Error
			if !errors.As(gotErr, &rpcErr) || rpcErr.Message != wantErr.Error() {
				t.Errorf("%s %s: in process %q, over the socket %v", c.method, c.args, wantErr, gotErr)
			}
			continue
		}
		if !jsonEqual(t, want, got) {
			t.Errorf("%s %s:\nin process     %s\nover the socket %s", c.method, c.args, want, got)
		}
	}
}

func strconvQuote(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func jsonEqual(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return string(ja) == string(jb)
}

func TestPrepareDirRefusesOthersAndLongPaths(t *testing.T) {
	dir := filepath.Join(filepath.Dir(shortDir(t)), "open")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := prepareDir(dir); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("an open folder was not made private: %v", info.Mode().Perm())
	}
	long := filepath.Join(t.TempDir(), strings.Repeat("x", 120))
	if err := prepareDir(long); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("long folder: %v", err)
	}
}

func TestUsageWindowSettingKeepsTheDaemonRunning(t *testing.T) {
	r := runDaemon(t, 50*time.Millisecond)
	client := connect(t, r.dir, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.CallRaw(ctx, "SaveUsageWarmup", json.RawMessage(`["codex", {"enabled": true, "start": "09:00", "days": "daily"}]`)); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	time.Sleep(300 * time.Millisecond)
	select {
	case err := <-r.done:
		t.Fatalf("stopped while the setting was on: %v", err)
	default:
	}
	status, err := ReadStatus(ctx, r.dir)
	if err != nil || status.Warmups != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	if _, err := r.ws.SaveUsageWarmup("codex", workspace.WarmupAgent{Start: "09:00", Days: "daily"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-r.done:
		r.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("kept running after the setting was turned off")
	}
}

func TestBacklogKeepsTheDaemonRunning(t *testing.T) {
	r := runDaemon(t, 50*time.Millisecond)
	// A connected client keeps it running until a job waits.
	client := connect(t, r.dir, nil)
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=ais", "-c", "user.email=ais@example.invalid", "commit", "-q", "--allow-empty", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	job, err := r.ws.SaveBacklogJob(workspace.BacklogJob{Name: "Docs", Project: repo, Tool: "codex", Prompt: "Update the docs"})
	if err != nil {
		t.Fatal(err)
	}
	rule := workspace.BacklogRule{Enabled: true, Hours: 1, Below: 50, StopAt: 80, AtOnce: 1, PerWeek: 1, Minutes: 30}
	if err := r.ws.SetBacklogRule(rule); err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if status, err := ReadStatus(ctx, r.dir); err != nil || status.Backlog != 1 {
		t.Fatalf("a waiting job keeps the daemon: %+v %v", status, err)
	}
	if err := r.ws.DeleteBacklogJob(job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-r.done:
		r.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("kept running without jobs")
	}
}

func TestIdleDaemonStops(t *testing.T) {
	r := runDaemon(t, 50*time.Millisecond)
	// A connected client keeps it running.
	client := connect(t, r.dir, nil)
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-r.done:
		t.Fatalf("stopped with a client connected: %v", err)
	default:
	}
	_ = client.Close()
	select {
	case err := <-r.done:
		r.done <- err
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("idle daemon kept running")
	}
	if _, err := os.Stat(SocketPath(r.dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket left behind: %v", err)
	}
}

func TestEventsReachInitializedClients(t *testing.T) {
	r := runDaemon(t, 0)
	events := make(chan Event, 1)
	connect(t, r.dir, func(e Event) { events <- e })
	// A connection that has not said hello gets nothing.
	silent := rpc.NewConn(dial(t, r.dir), func(context.Context, *rpc.Conn, string, json.RawMessage) (any, error) {
		t.Error("an uninitialized client received an event")
		return nil, nil
	})
	defer silent.Close()
	time.Sleep(50 * time.Millisecond)
	r.emit("schedule:started", map[string]string{"id": "chat-1"})
	select {
	case e := <-events:
		if e.Name != "schedule:started" || string(e.Data) != `{"id":"chat-1"}` {
			t.Fatalf("event: %+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
}

func TestShutdownAndStop(t *testing.T) {
	r := runDaemon(t, 0)
	if err := Stop(context.Background(), r.dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatus(context.Background(), r.dir); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("status after stop: %v", err)
	}
	if err := Stop(context.Background(), r.dir, false); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("second stop: %v", err)
	}
}

// oldDaemon answers on dir's socket as a daemon of another protocol would.
func oldDaemon(t *testing.T, dir string, busy int) (stopped <-chan struct{}) {
	t.Helper()
	if err := prepareDir(dir); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", SocketPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			rpc.NewConn(conn, func(_ context.Context, _ *rpc.Conn, method string, _ json.RawMessage) (any, error) {
				switch method {
				case MethodStatus:
					return Status{ProtocolVersion: ProtocolVersion - 1, Version: "old", Running: busy}, nil
				case MethodShutdown:
					go func() {
						time.Sleep(20 * time.Millisecond)
						_ = listener.Close()
						close(done)
					}()
					return nil, nil
				}
				return nil, rpc.Errorf(rpc.CodeMethodNotFound, "unknown")
			})
		}
	}()
	return done
}

func TestServeReplacesAnIdleOlderDaemon(t *testing.T) {
	isolate(t)
	t.Setenv(LaunchEnv, "process")
	t.Setenv(roleEnv, "ais")
	// The daemon that starts finds its folder from AIS_DATA_DIR.
	data := filepath.Dir(shortDir(t))
	t.Setenv("AIS_DATA_DIR", data)
	dir := filepath.Join(data, "daemon")
	stopped := oldDaemon(t, dir, 0)
	executable, _ := os.Executable()
	conn, err := connectDaemon(context.Background(), ServeOptions{Dir: dir, Executable: executable, Ready: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Stop(context.Background(), dir, true) })
	defer conn.Close()
	select {
	case <-stopped:
	default:
		t.Fatal("the older daemon was not asked to stop")
	}
	status, err := ReadStatus(context.Background(), dir)
	if err != nil || status.ProtocolVersion != ProtocolVersion {
		t.Fatalf("new daemon: %+v %v", status, err)
	}
}

func TestServeLeavesABusyOlderDaemonAndSaysWhy(t *testing.T) {
	isolate(t)
	dir := shortDir(t)
	stopped := oldDaemon(t, dir, 2)
	in, client := io.Pipe()
	var out strings.Builder
	go func() {
		_, _ = io.WriteString(client, `{"jsonrpc":"2.0","id":7,"method":"initialize","params":{}}`+"\n")
	}()
	err := Serve(context.Background(), ServeOptions{Dir: dir, Executable: "/no/such/ais", Stdin: in, Stdout: &out})
	var rpcErr *rpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != rpc.CodeIncompatible || !strings.Contains(err.Error(), "2 agents are still running on the previous version") {
		t.Fatalf("serve: %v", err)
	}
	select {
	case <-stopped:
		t.Fatal("a busy daemon was stopped")
	default:
	}
	var reply struct {
		ID    json.RawMessage `json:"id"`
		Error rpc.Error       `json:"error"`
	}
	if line, _ := bufio.NewReader(strings.NewReader(out.String())).ReadString('\n'); json.Unmarshal([]byte(line), &reply) != nil || string(reply.ID) != "7" || reply.Error.Code != rpc.CodeIncompatible {
		t.Fatalf("reply to the client: %q", out.String())
	}
}

func TestSystemdLaunch(t *testing.T) {
	args := systemdArgs("/home/me/.local/share/ais/daemon", "/usr/local/bin/ais", []string{
		"PATH=/usr/bin", "HOME=/home/me", "ANTHROPIC_API_KEY=secret", "SSH_AUTH_SOCK=/tmp/agent", "SSH_CONNECTION=x",
		"TERM=xterm", "XDG_SESSION_ID=3", "XDG_RUNTIME_DIR=/run/user/1000", "BASH_FUNC_x%%=() {}", "_=/usr/bin/ais", LaunchEnv + "=systemd",
	})
	joined := strings.Join(args, " ")
	for _, want := range []string{"--user", "--collect", "--unit=" + unitName("/home/me/.local/share/ais/daemon"), "--setenv=PATH", "--setenv=HOME", "--setenv=ANTHROPIC_API_KEY", "--setenv=XDG_RUNTIME_DIR", "-- /usr/local/bin/ais daemon"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, unwanted := range []string{"secret", "SSH_", "TERM", "XDG_SESSION", "BASH_FUNC", "--setenv=_", LaunchEnv} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("%q passed: %s", unwanted, joined)
		}
	}
	if unitName("/a") == unitName("/b") || !strings.HasSuffix(unitName("/a"), ".service") {
		t.Error("unit names must differ per folder")
	}
}
