package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// allow turns autonomy on for a project of the test's conversations.
func allow(t *testing.T, m *chatManager, setting ProjectAutonomy) {
	t.Helper()
	if m.autonomy == nil {
		m.autonomy = openAutonomy(filepath.Join(t.TempDir(), "autonomy.json"))
	}
	if err := checkAutonomy(context.Background(), &setting); err != nil {
		t.Fatal(err)
	}
	if err := m.autonomy.set(setting); err != nil {
		t.Fatal(err)
	}
}

// systemNotes are the lines ais itself wrote in a conversation.
func systemNotes(state ChatState) string {
	notes := []string{}
	for _, message := range state.Messages {
		if message.Role == "system" {
			notes = append(notes, message.Text)
		}
	}
	return strings.Join(notes, "\n")
}

func TestAutonomySetting(t *testing.T) {
	ctx := context.Background()
	repo := newGitRepo(t)
	if err := os.Mkdir(filepath.Join(repo.dir, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	setting := ProjectAutonomy{Project: filepath.Join(repo.dir, "web"), Commands: []string{" npm test ", "", "npm test", "make lint"}, Check: " make check ", Tries: 3}
	if err := checkAutonomy(ctx, &setting); err != nil {
		t.Fatal(err)
	}
	root, _ := repoRoot(ctx, repo.dir)
	if setting.Project != root || strings.Join(setting.Commands, "|") != "npm test|make lint" || setting.Check != "make check" {
		t.Fatalf("tidied: %+v", setting)
	}
	for name, bad := range map[string]ProjectAutonomy{
		"missing":   {Project: filepath.Join(repo.dir, "gone")},
		"two lines": {Project: repo.dir, Commands: []string{"npm test\nrm -rf ."}},
		"long":      {Project: repo.dir, Commands: []string{strings.Repeat("x", preapprovedLimit+1)}},
		"commit":    {Project: repo.dir, Commands: []string{"git commit -am done"}},
		"push":      {Project: repo.dir, Commands: []string{"npm test && git -C . push"}},
		"github":    {Project: repo.dir, Commands: []string{"gh pr merge 3"}},
		"check":     {Project: repo.dir, Check: "git push", Tries: 1},
		"no check":  {Project: repo.dir, Tries: 1},
		"tries":     {Project: repo.dir, Check: "make check", Tries: maxCheckTries + 1},
	} {
		if err := checkAutonomy(ctx, &bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	fine := ProjectAutonomy{Project: repo.dir, Commands: []string{"git status", "npm run gh-pages", "make digit commit"}}
	if err := checkAutonomy(ctx, &fine); err != nil {
		t.Errorf("harmless commands: %v", err)
	}

	path := filepath.Join(t.TempDir(), "autonomy.json")
	store := openAutonomy(path)
	if err := store.set(setting); err != nil {
		t.Fatal(err)
	}
	if got := openAutonomy(path).find(root); got.Tries != 3 || len(got.Commands) != 2 {
		t.Fatalf("saved: %+v", got)
	}
	// Allowing nothing removes the project.
	if err := store.set(ProjectAutonomy{Project: root}); err != nil {
		t.Fatal(err)
	}
	if list, err := openAutonomy(path).all(); err != nil || len(list) != 0 {
		t.Fatalf("removed: %+v %v", list, err)
	}
	// A damaged file allows nothing, says so, and isn't overwritten.
	if err := os.WriteFile(path, []byte(`[{"project":"`+root+`","commands":["npm test"]},`), 0o600); err != nil {
		t.Fatal(err)
	}
	damaged := openAutonomy(path)
	if _, err := damaged.all(); err == nil || len(damaged.find(root).Commands) != 0 {
		t.Fatal("a damaged file must allow nothing")
	}
	if err := damaged.set(setting); err == nil {
		t.Fatal("a damaged file must be kept for the user")
	}
}

func TestRequestedCommand(t *testing.T) {
	const run = "item/commandExecution/requestApproval"
	for _, test := range []struct{ method, params, want string }{
		{run, `{"command":"npm test"}`, "npm test"},
		{run, `{"itemId":"i","threadId":"t","turnId":"u","startedAtMs":1,"kind":"command","networkApprovalContext":null,"cwd":"/work/app/web","command":"/bin/zsh -lc 'npm test'"}`, "npm test"},
		{run, `{"command":"/bin/bash -lc make"}`, "make"},
		{run, `{"command":"/bin/zsh -lc 'npm test' && echo 'x'"}`, "'npm test' && echo 'x'"},
		{run, `{"cwd":"/work/app-other","command":"npm test"}`, ""},
		{run, `{"cwd":"/work","command":"npm test"}`, ""},
		{run, `{"kind":"stdin","command":"npm test"}`, ""},
		{run, `{"networkApprovalContext":{"host":"example.com"},"command":"npm test"}`, ""},
		{run, `{"additionalPermissions":{"fileSystem":{}},"command":"npm test"}`, ""},
		{"item/fileChange/requestApproval", `{"command":"npm test"}`, ""},
	} {
		if got := codexCommand(test.method, object([]byte(test.params)), "/work/app"); got != test.want {
			t.Errorf("Codex %s: %q, want %q", test.params, got, test.want)
		}
	}
	for _, test := range []struct{ tool, input, want string }{
		{"Bash", `{"command":" npm test ","description":"Run tests","timeout":60000}`, "npm test"},
		{"Bash", `{"command":"npm test","dangerouslyDisableSandbox":false}`, "npm test"},
		{"Bash", `{"command":"npm test","dangerouslyDisableSandbox":true}`, ""},
		{"Bash", `{"command":"npm test","run_in_background":true}`, ""},
		{"Write", `{"command":"npm test"}`, ""},
	} {
		if got := claudeCommand(test.tool, object([]byte(test.input))); got != test.want {
			t.Errorf("Claude %s %s: %q, want %q", test.tool, test.input, got, test.want)
		}
	}
}

func TestCommandsApprovedInAdvance(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			repo := newGitRepo(t)
			m := fakeChats(t, "commands")
			allow(t, m, ProjectAutonomy{Project: repo.dir, Commands: []string{"npm test"}})
			state := createChat(t, m, repo.dir, provider, "")
			if err := m.send(state.ID, "Test it"); err != nil {
				t.Fatal(err)
			}
			// Only the longer command is asked about.
			waiting := waitChat(t, m, state.ID, func(s ChatState) bool { return s.Status == "waiting" })
			if len(waiting.Approvals) != 1 || !strings.Contains(waiting.Approvals[0].Detail, "npm publish") {
				t.Fatalf("asked: %+v", waiting.Approvals)
			}
			if notes := systemNotes(waiting); strings.Count(notes, "Allowed `npm test`") != 1 {
				t.Fatalf("notes: %s", notes)
			}
			if err := m.approve(state.ID, waiting.Approvals[0].ID, true, nil); err != nil {
				t.Fatal(err)
			}
			waitChat(t, m, state.ID, func(s ChatState) bool { return s.Status == "idle" })
		})
	}
	// Neither another project nor Plan mode is covered.
	repo, other := newGitRepo(t), newGitRepo(t)
	m := fakeChats(t, "commands")
	allow(t, m, ProjectAutonomy{Project: repo.dir, Commands: []string{"npm test"}})
	for name, state := range map[string]ChatState{"another project": createChat(t, m, other.dir, "codex", ""), "plan": createChat(t, m, repo.dir, "codex", "")} {
		c, _ := m.get(state.ID)
		c.mu.Lock()
		if name == "plan" {
			c.state.Mode = modePlan
		}
		c.state.Status = "running"
		c.mu.Unlock()
		if m.approvedInAdvance(context.Background(), c, "r", "npm test") {
			t.Errorf("%s: allowed", name)
		}
		c.mu.Lock()
		c.state.Status = "idle"
		c.mu.Unlock()
	}
}

// lines is a check that passes once the agent has changed the file n times.
func lines(n string) string {
	return `test "$(grep -c . work.txt)" -ge ` + n + ` || { echo "too few lines"; exit 3; }`
}

func TestKeepGoing(t *testing.T) {
	for _, test := range []struct {
		name, provider, mode, check string
		tries, turns                int
		want                        []string
	}{
		{"passes at once", "codex", "work", lines("1"), 3, 1, []string{"The check passed"}},
		{"passes on the third", "codex", "work", lines("3"), 5, 3, []string{"try 1 of 5", "try 2 of 5", "The check passed"}},
		{"claude", "claude", "work", lines("2"), 2, 2, []string{"try 1 of 2", "The check passed"}},
		{"stops at the cap", "codex", "work", "false", 2, 3, []string{"try 2 of 2", "still fails after 2 tries"}},
		{"a broken check is not the agent's", "codex", "work", "no-such-command-here", 3, 1, []string{"could not run (exit 127)"}},
		{"nothing changed", "codex", "normal", "false", 3, 1, nil},
		{"off", "codex", "work", "false", 0, 1, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repo := newGitRepo(t)
			m := fakeChats(t, test.mode)
			allow(t, m, ProjectAutonomy{Project: repo.dir, Check: test.check, Tries: test.tries})
			state := createChat(t, m, repo.dir, test.provider, "")
			if err := m.send(state.ID, "Do the work"); err != nil {
				t.Fatal(err)
			}
			done := waitChat(t, m, state.ID, func(s ChatState) bool { return !busyChat(s.Status) })
			sent, auto := 0, 0
			for _, message := range done.Messages {
				if message.Role == "user" {
					sent++
					if message.Auto {
						auto++
						if !strings.Contains(message.Text, "without weakening the check") || message.Turn == nil {
							t.Errorf("message sent by ais: %+v", message)
						}
					}
				}
			}
			notes := systemNotes(done)
			if done.Status != "idle" || sent != test.turns || auto != test.turns-1 || len(done.Checkpoints) != test.turns {
				t.Fatalf("status %s, %d turns (%d by ais), %d checkpoints, want %d turns\n%s", done.Status, sent, auto, len(done.Checkpoints), test.turns, notes)
			}
			if (len(test.want) == 0) != (notes == "") {
				t.Fatalf("notes: %q", notes)
			}
			for _, want := range test.want {
				if !strings.Contains(notes, want) {
					t.Errorf("notes lack %q:\n%s", want, notes)
				}
			}
		})
	}
}

func TestKeepGoingStops(t *testing.T) {
	start := func(t *testing.T, check string) (*chatManager, ChatState, *gitRepo) {
		repo := newGitRepo(t)
		m := fakeChats(t, "work")
		allow(t, m, ProjectAutonomy{Project: repo.dir, Check: check, Tries: 5})
		return m, createChat(t, m, repo.dir, "codex", ""), repo
	}
	t.Run("by the user", func(t *testing.T) {
		m, state, _ := start(t, "sleep 30")
		if err := m.send(state.ID, "Do the work"); err != nil {
			t.Fatal(err)
		}
		checking := waitChat(t, m, state.ID, func(s ChatState) bool { return strings.Contains(systemNotes(s), "Running the check") })
		if !busyChat(checking.Status) {
			t.Fatalf("a check keeps the conversation busy: %s", checking.Status)
		}
		if err := m.send(state.ID, "Another"); err == nil {
			t.Fatal("no message is taken during a check")
		}
		if err := m.stop(state.ID); err != nil {
			t.Fatal(err)
		}
		done := waitChat(t, m, state.ID, func(s ChatState) bool { return s.Status == "stopped" })
		if run, _ := m.readProjectRun(state.ID); run.Running || !strings.Contains(systemNotes(done), "was stopped") {
			t.Fatalf("the check goes too: %+v %s", run, systemNotes(done))
		}
	})
	t.Run("at a spending limit", func(t *testing.T) {
		m, state, _ := start(t, "false")
		m.spending = SpendingLimits{Codex: 75}
		m.usageFor = func(context.Context, string) AgentUsage {
			return AgentUsage{Limits: []UsageLimit{{Label: "Weekly", Percent: 80}}}
		}
		if err := m.send(state.ID, "Do the work"); err != nil {
			t.Fatal(err)
		}
		done := waitChat(t, m, state.ID, func(s ChatState) bool { return s.Status == "idle" })
		if len(done.Checkpoints) != 1 || !strings.Contains(systemNotes(done), "at or over your stop at 75%") {
			t.Fatalf("notes: %s", systemNotes(done))
		}
	})
	t.Run("when a check takes too long", func(t *testing.T) {
		limit := checkTimeout
		checkTimeout = 100 * time.Millisecond
		t.Cleanup(func() { checkTimeout = limit })
		m, state, _ := start(t, "sleep 30")
		if err := m.send(state.ID, "Do the work"); err != nil {
			t.Fatal(err)
		}
		done := waitChat(t, m, state.ID, func(s ChatState) bool { return s.Status == "idle" })
		if !strings.Contains(systemNotes(done), "still running after") {
			t.Fatalf("notes: %s", systemNotes(done))
		}
	})
	t.Run("at a part's turns", func(t *testing.T) {
		m, _, repo := start(t, "false")
		started, err := m.startRun(context.Background(), repo.dir, "codex", "night", []string{"Do the work"}, RunLimits{Turns: 2})
		if err != nil {
			t.Fatal(err)
		}
		// The project's setting covers its copies.
		done := waitChat(t, m, started.Chats[0].ID, func(s ChatState) bool { return s.Status == "idle" })
		if done.Limits.Sent != 2 || !strings.Contains(systemNotes(done), "used its 2 turns") {
			t.Fatalf("limits: %+v\n%s", done.Limits, systemNotes(done))
		}
	})
}

func TestCheckFailureMessage(t *testing.T) {
	long := strings.Repeat("é", checkTailBytes) + "\nlast line\n"
	message := checkFailure(ProjectRunState{Command: "make check", ExitCode: 2, Output: long})
	if !strings.Contains(message, "`make check`") || !strings.Contains(message, "exit code 2") || !strings.Contains(message, "The end of its output:") || !strings.HasSuffix(message, "last line\n```") || len(message) > checkTailBytes+400 {
		t.Fatalf("message of %d bytes: %s", len(message), message[:300])
	}
	if message := checkFailure(ProjectRunState{Command: "x", ExitCode: 1, Output: "a\n```\nb\n"}); !strings.Contains(message, "````text\na\n```\nb\n````") {
		t.Fatalf("fence: %s", message)
	}
	if message := checkFailure(ProjectRunState{Command: "x", ExitCode: 1, Output: "\n"}); !strings.HasSuffix(message, "It printed nothing.") {
		t.Fatalf("no output: %s", message)
	}
}
