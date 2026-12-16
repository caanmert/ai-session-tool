package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/caanmert/ai-session-tool/internal/cli"
	"github.com/caanmert/ai-session-tool/internal/daemon"
)

// TestMain lets this test binary stand in for the programs around a daemon:
// with AIS_TEST_ROLE=ais it is the ais command (serve and the daemon it
// starts), and with AIS_TEST_ROLE=claude it is a fake Claude Code that asks
// one approval per turn. No model is contacted.
func TestMain(m *testing.M) {
	switch os.Getenv("AIS_TEST_ROLE") {
	case "ais":
		os.Exit(runAIS())
	case "claude":
		os.Exit(fakeClaude(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runAIS() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app := cli.DefaultApp("e2e")
	defer app.Close()
	root := cli.NewRootCmd(app)
	root.SetArgs(os.Args[1:])
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "ais:", err)
		return 1
	}
	return 0
}

// fakeClaude speaks Claude Code's stream-JSON control protocol as the chat
// tests' fake does: it answers the initialize request, then for each message
// asks to write a file, waits for the answer and replies.
func fakeClaude(args []string) int {
	if slices.Contains(args, "--version") {
		fmt.Println("2.1.999 (Claude Code)")
		return 0
	}
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	read := func() map[string]any {
		var v map[string]any
		if decoder.Decode(&v) != nil {
			os.Exit(0)
		}
		return v
	}
	emit := func(v any) {
		if encoder.Encode(v) != nil {
			os.Exit(3)
		}
	}
	first := read()
	if first["type"] != "control_request" || first["request_id"] != "ais-initialize" {
		// Another kind of query, such as the model list: answer nothing.
		for {
			read()
		}
	}
	emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": "ais-initialize"}})
	message := fmt.Sprintf("message-%d", os.Getpid())
	for {
		if read()["type"] != "user" {
			continue
		}
		emit(map[string]any{"type": "control_request", "request_id": "approval", "request": map[string]any{
			"subtype": "can_use_tool", "tool_name": "Write", "input": map[string]any{"file_path": "app.txt", "content": "example"},
		}})
		for read()["type"] != "control_response" {
		}
		emit(map[string]any{"type": "assistant", "message": map[string]any{"id": message, "model": "model-a", "content": []any{map[string]any{"type": "text", "text": "Hello from claude"}}}})
		emit(map[string]any{"type": "result", "is_error": false, "result": "Hello from claude"})
	}
}

// served is one `ais serve --stdio`, as the desktop app would run it over SSH.
type served struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
}

func (s *served) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *served) Write(p []byte) (int, error) { return s.in.Write(p) }
func (s *served) Close() error                { return s.in.Close() }

func serve(t *testing.T, env []string) (*daemon.Client, *served) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "serve", "--stdio")
	cmd.Env = env
	cmd.Stderr = os.Stderr
	s := &served{cmd: cmd}
	if s.in, err = cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if s.out, err = cmd.StdoutPipe(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := daemon.Connect(ctx, s, daemon.ClientInfo{Name: "e2e"}, nil)
	if err != nil {
		t.Fatalf("connect through ais serve: %v", err)
	}
	return client, s
}

type chat struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Approvals []struct {
		ID string `json:"id"`
	} `json:"approvals"`
	Messages []struct {
		Text string `json:"text"`
	} `json:"messages"`
}

func call(t *testing.T, c *daemon.Client, result any, method string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := c.Call(ctx, method, args...)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	if result != nil {
		if err := json.Unmarshal(raw, result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}
}

func waitChat(t *testing.T, c *daemon.Client, id string, done func(chat) bool) chat {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var update struct {
			State *chat `json:"state"`
		}
		call(t, c, &update, "ReadChat", id, 0)
		if update.State != nil && done(*update.State) {
			return *update.State
		}
		if time.Now().After(deadline) {
			t.Fatalf("conversation did not get there: %+v", update.State)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTurnOutlivesTheConnection(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.MkdirTemp("", "aise")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nAIS_TEST_ROLE=claude exec '" + executable + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	env := os.Environ()
	for name, value := range map[string]string{
		"AIS_TEST_ROLE":     "ais",
		daemon.LaunchEnv:    "process",
		"AIS_DATA_DIR":      filepath.Join(base, "data"),
		"AIS_CACHE_DIR":     filepath.Join(base, "cache"),
		"CLAUDE_CONFIG_DIR": filepath.Join(base, "claude"),
		"CODEX_HOME":        filepath.Join(base, "codex"),
		"PATH":              bin + string(os.PathListSeparator) + os.Getenv("PATH"),
	} {
		env = append(env, name+"="+value)
	}
	dir := filepath.Join(base, "data", "daemon")
	t.Cleanup(func() {
		_ = daemon.Stop(context.Background(), dir, true)
		if t.Failed() {
			log, _ := os.ReadFile(daemon.LogPath(dir))
			t.Logf("daemon log:\n%s", log)
		}
	})
	project := filepath.Join(base, "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}

	first, firstServe := serve(t, env)
	var state chat
	call(t, first, &state, "NewChat", project, "claude")
	call(t, first, nil, "SendChat", state.ID, "Help me")
	waiting := waitChat(t, first, state.ID, func(c chat) bool { return len(c.Approvals) == 1 })

	// The connection drops while the agent waits for an answer.
	_ = firstServe.cmd.Process.Kill()
	_ = firstServe.cmd.Wait()
	ctx := context.Background()
	before, err := daemon.ReadStatus(ctx, dir)
	if err != nil || before.Running != 1 {
		t.Fatalf("daemon after the drop: %+v %v", before, err)
	}
	if err := daemon.Stop(ctx, dir, false); err == nil || !strings.Contains(err.Error(), "1 agent is still running") {
		t.Fatalf("stopping a busy daemon without --force: %v", err)
	}

	// Two clients now watch the same conversation, like the app on two Macs.
	second, _ := serve(t, env)
	third, _ := serve(t, env)
	again := waitChat(t, second, state.ID, func(c chat) bool { return len(c.Approvals) == 1 })
	if again.Approvals[0].ID != waiting.Approvals[0].ID {
		t.Fatalf("approval changed: %+v", again.Approvals)
	}
	waitChat(t, third, state.ID, func(c chat) bool { return len(c.Approvals) == 1 })
	call(t, second, nil, "AnswerChat", state.ID, again.Approvals[0].ID, true, map[string]string{})
	answered := func(c chat) bool {
		return c.Status != "running" && c.Status != "waiting" && slices.ContainsFunc(c.Messages, func(m struct {
			Text string `json:"text"`
		}) bool {
			return m.Text == "Hello from claude"
		})
	}
	waitChat(t, third, state.ID, answered)
	waitChat(t, second, state.ID, answered)
	// The first answer wins; a late one from the other client is refused.
	if _, err := third.Call(ctx, "AnswerChat", state.ID, again.Approvals[0].ID, false, map[string]string{}); err == nil {
		t.Fatal("a second answer to the same approval was accepted")
	}
	after, err := daemon.ReadStatus(ctx, dir)
	if err != nil || after.PID != before.PID || after.Running != 0 {
		t.Fatalf("daemon after the turn: %+v %v (before %+v)", after, err, before)
	}
	if err := daemon.Stop(ctx, dir, false); err != nil && !errors.Is(err, daemon.ErrNotRunning) {
		t.Fatal(err)
	}
}
