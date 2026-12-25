package workspace

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func finishFake(t *testing.T, m *chatManager, id, provider string) ChatState {
	t.Helper()
	done := waitChat(t, m, id, func(s ChatState) bool { return !busyChat(s.Status) })
	if done.Status != "idle" || done.Error != "" || done.Messages[len(done.Messages)-1].Text != "Hello from "+provider {
		t.Fatalf("unexpected result: %+v", done)
	}
	c, _ := m.get(id)
	<-c.done
	return done
}

func TestApprovalOptions(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		// The agent offers a wider grant: it is shown, and choosing it is what
		// the agent receives.
		t.Run(provider+"/offered", func(t *testing.T) {
			m := fakeChats(t, "wide")
			state := createChat(t, m, t.TempDir(), provider, "")
			if err := m.send(state.ID, "Run the tests"); err != nil {
				t.Fatal(err)
			}
			pending := waitChat(t, m, state.ID, func(s ChatState) bool { return len(s.Approvals) == 1 })
			options := pending.Approvals[0].Options
			if len(options) != 1 {
				t.Fatalf("expected one offered option: %+v", pending.Approvals[0])
			}
			if provider == "claude" && (options[0].Label != "Always allow in this project" || !strings.Contains(options[0].Detail, "Bash(npm test:*)")) {
				t.Fatalf("the option must name the rule and where it is kept: %+v", options[0])
			}
			if provider == "codex" && (options[0].Label != "Always allow this command" || !strings.Contains(options[0].Detail, "npm test")) {
				t.Fatalf("option: %+v", options[0])
			}
			if err := m.approveOption(state.ID, pending.Approvals[0].ID, "something-else"); err == nil {
				t.Fatal("an option the agent did not offer must be refused")
			}
			if err := m.approveOption(state.ID, pending.Approvals[0].ID, options[0].ID); err != nil {
				t.Fatal(err)
			}
			if err := m.approveOption(state.ID, pending.Approvals[0].ID, options[0].ID); err == nil {
				t.Fatal("allowed a second answer")
			}
			finishFake(t, m, state.ID, provider)
		})
		// The agent offers nothing safe to widen: only a one-time answer exists.
		t.Run(provider+"/not offered", func(t *testing.T) {
			m := fakeChats(t, "narrow")
			state := createChat(t, m, t.TempDir(), provider, "")
			if err := m.send(state.ID, "Run the tests"); err != nil {
				t.Fatal(err)
			}
			pending := waitChat(t, m, state.ID, func(s ChatState) bool { return len(s.Approvals) == 1 })
			if len(pending.Approvals[0].Options) != 0 {
				t.Fatalf("no option should be offered: %+v", pending.Approvals[0].Options)
			}
			if err := m.approveOption(state.ID, pending.Approvals[0].ID, claudeRuleOption); err == nil {
				t.Fatal("a wider grant must be refused when none was offered")
			}
			if err := m.approve(state.ID, pending.Approvals[0].ID, true, nil); err != nil {
				t.Fatal(err)
			}
			finishFake(t, m, state.ID, provider)
		})
	}
}

func TestPermissionModes(t *testing.T) {
	t.Run("codex/plan runs read-only", func(t *testing.T) {
		m := fakeChats(t, "plan")
		state := createChat(t, m, t.TempDir(), "codex", "")
		if err := m.setMode(state.ID, modeAutoEdit); err == nil {
			t.Fatal("Codex has no separate auto-edit mode")
		}
		if err := m.setMode(state.ID, modePlan); err != nil {
			t.Fatal(err)
		}
		if err := m.send(state.ID, "Plan it"); err != nil {
			t.Fatal(err)
		}
		finishFake(t, m, state.ID, "codex")
	})
	t.Run("claude/plan asks to approve the plan, then leaves plan mode", func(t *testing.T) {
		m := fakeChats(t, "plan")
		state := createChat(t, m, t.TempDir(), "claude", "")
		if err := m.setMode(state.ID, modePlan); err != nil {
			t.Fatal(err)
		}
		if err := m.send(state.ID, "Plan it"); err != nil {
			t.Fatal(err)
		}
		if err := m.setMode(state.ID, modeDefault); err == nil {
			t.Fatal("the mode must not change during a response")
		}
		pending := waitChat(t, m, state.ID, func(s ChatState) bool { return len(s.Approvals) == 1 })
		request := pending.Approvals[0]
		if request.Title != "Approve this plan?" || request.Plan != "1. Add retries" || len(request.Options) != 0 {
			t.Fatalf("plan approval: %+v", request)
		}
		if err := m.approve(state.ID, request.ID, true, nil); err != nil {
			t.Fatal(err)
		}
		done := finishFake(t, m, state.ID, "claude")
		if done.Mode != modeDefault {
			t.Fatalf("an approved plan should leave plan mode, got %q", done.Mode)
		}
	})
	t.Run("claude/auto-edit is passed to the agent and saved", func(t *testing.T) {
		m := fakeChats(t, "autoedit")
		state := createChat(t, m, t.TempDir(), "claude", "")
		if err := m.setMode(state.ID, "bypassPermissions"); err == nil {
			t.Fatal("only listed modes may be set")
		}
		if err := m.setMode(state.ID, modeAutoEdit); err != nil {
			t.Fatal(err)
		}
		if err := m.send(state.ID, "Edit it"); err != nil {
			t.Fatal(err)
		}
		done := finishFake(t, m, state.ID, "claude")
		if done.Mode != modeAutoEdit {
			t.Fatalf("mode: %q", done.Mode)
		}
		reloaded := newChats(m.dataDir)
		t.Cleanup(reloaded.close)
		if err := reloaded.load(); err != nil {
			t.Fatal(err)
		}
		saved, _ := reloaded.read(state.ID)
		if saved.State.Mode != modeAutoEdit {
			t.Fatalf("the mode should survive a restart: %q", saved.State.Mode)
		}
	})
}

func TestChatModesAndSuggestions(t *testing.T) {
	if got := chatModes("claude"); len(got) != 4 || got[1].ID != modeDefault || got[3].ID != modeAuto {
		t.Fatalf("claude modes: %+v", got)
	}
	if got := chatModes("codex"); len(got) != 2 {
		t.Fatalf("codex modes: %+v", got)
	}
	suggest := func(v any) (ApprovalOption, bool) {
		data, _ := json.Marshal(v)
		return claudeSuggestionOption(data)
	}
	rule := map[string]any{"type": "addRules", "behavior": "allow", "destination": "session", "rules": []any{map[string]any{"toolName": "Edit"}}}
	if option, ok := suggest([]any{rule}); !ok || option.Label != "Allow for this conversation" || !strings.Contains(option.Detail, "Edit") {
		t.Fatalf("session rule: %+v %v", option, ok)
	}
	for name, bad := range map[string]any{
		"none":                []any{},
		"deny rule":           []any{map[string]any{"type": "addRules", "behavior": "deny", "destination": "session", "rules": []any{map[string]any{"toolName": "Edit"}}}},
		"mode change":         []any{map[string]any{"type": "setMode", "mode": "bypassPermissions", "destination": "session"}},
		"mixed":               []any{rule, map[string]any{"type": "addDirectories", "directories": []string{"/"}, "destination": "session"}},
		"unknown destination": []any{map[string]any{"type": "addRules", "behavior": "allow", "destination": "elsewhere", "rules": []any{map[string]any{"toolName": "Edit"}}}},
		"two destinations":    []any{rule, map[string]any{"type": "addRules", "behavior": "allow", "destination": "userSettings", "rules": []any{map[string]any{"toolName": "Edit"}}}},
		"no rules":            []any{map[string]any{"type": "addRules", "behavior": "allow", "destination": "session", "rules": []any{}}},
		"not a list":          "addRules",
	} {
		if option, ok := suggest(bad); ok {
			t.Errorf("%s must not be offered: %+v", name, option)
		}
	}
}

// Auto is Claude Code's own mode, chosen by the user only, and confirmed
// before each message: Claude Code otherwise falls back to asking silently.
func TestAutoMode(t *testing.T) {
	send := func(t *testing.T, m *chatManager, id string) ChatState {
		t.Helper()
		if err := m.send(id, "Run the tests"); err != nil {
			t.Fatal(err)
		}
		return finishFake(t, m, id, "claude")
	}
	permissions := func(s ChatState) string {
		for i := len(s.Messages) - 1; i >= 0; i-- {
			if s.Messages[i].Sent != nil {
				return s.Messages[i].Sent.Permissions
			}
		}
		return ""
	}
	t.Run("is passed to the agent and kept", func(t *testing.T) {
		m := fakeChats(t, "auto")
		state := createChat(t, m, t.TempDir(), "claude", "")
		if state.Mode != modeDefault {
			t.Fatalf("a new conversation must ask: %q", state.Mode)
		}
		if err := m.setMode(state.ID, modeAuto); err != nil {
			t.Fatal(err)
		}
		done := send(t, m, state.ID)
		if done.Mode != modeAuto || done.ModeNotice != "" || !strings.HasPrefix(permissions(done), "Auto: ") {
			t.Fatalf("mode %q, notice %q, sent with %q", done.Mode, done.ModeNotice, permissions(done))
		}
	})
	t.Run("unavailable: the message still runs, in Ask, and says why", func(t *testing.T) {
		m := fakeChats(t, "auto-off")
		state := createChat(t, m, t.TempDir(), "claude", "")
		if err := m.setMode(state.ID, modeAuto); err != nil {
			t.Fatal(err)
		}
		done := send(t, m, state.ID)
		if done.Mode != modeDefault || !strings.Contains(done.ModeNotice, "(auto mode unavailable for this model)") || !strings.HasPrefix(permissions(done), "Ask: ") {
			t.Fatalf("mode %q, notice %q, sent with %q", done.Mode, done.ModeNotice, permissions(done))
		}
		// The next message is an ordinary one, and the notice is gone.
		if done = send(t, m, state.ID); done.Mode != modeDefault || done.ModeNotice != "" {
			t.Fatalf("mode %q, notice %q", done.Mode, done.ModeNotice)
		}
	})
	t.Run("an older Claude Code is refused when choosing it", func(t *testing.T) {
		m := fakeChats(t, "auto-old")
		state := createChat(t, m, t.TempDir(), "claude", "")
		if err := m.setMode(state.ID, modeAuto); !errors.Is(err, errNoAuto) {
			t.Fatalf("error: %v", err)
		}
		if s, _ := m.read(state.ID); s.State.Mode != modeDefault {
			t.Fatalf("a refused mode must not be set: %q", s.State.Mode)
		}
		// Replaced by an older version after Auto was chosen.
		c, _ := m.get(state.ID)
		c.mu.Lock()
		c.state.Mode = modeAuto
		c.mu.Unlock()
		if err := m.send(state.ID, "Run the tests"); err != nil {
			t.Fatal(err)
		}
		failed := waitChat(t, m, state.ID, func(s ChatState) bool { return !busyChat(s.Status) })
		if !strings.Contains(failed.Error, errNoAuto.Error()) {
			t.Fatalf("status %q, error %q", failed.Status, failed.Error)
		}
	})
	t.Run("a check that fails for another reason says so", func(t *testing.T) {
		m := fakeTool(t, `echo "cannot start" >&2; exit 3`)
		if err := m.checkAuto(); err == nil || errors.Is(err, errNoAuto) || !strings.Contains(err.Error(), "cannot start") {
			t.Fatalf("error: %v", err)
		}
	})
	t.Run("only Claude Code has it", func(t *testing.T) {
		m := fakeChats(t, "")
		state := createChat(t, m, t.TempDir(), "codex", "")
		if err := m.setMode(state.ID, modeAuto); err == nil {
			t.Fatal("Codex has no Auto mode")
		}
	})
}

// An approved plan returns the conversation, and the rest of that response,
// to the mode it had before Plan.
func TestPlanReturnsToEarlierMode(t *testing.T) {
	for name, test := range map[string]struct{ from, then, want, notice string }{
		"plan":               {modeDefault, "Ask: ", modeDefault, ""},
		"plan-from-edit":     {modeAutoEdit, "Auto-edit: ", modeAutoEdit, ""},
		"plan-from-auto":     {modeAuto, "Auto: ", modeAuto, ""},
		"plan-from-auto-off": {modeAuto, "Auto: ", modeDefault, "(auto mode disabled by settings)"},
	} {
		t.Run(name, func(t *testing.T) {
			m := fakeChats(t, name)
			state := createChat(t, m, t.TempDir(), "claude", "")
			// Choosing Plan twice must not forget the earlier mode.
			for _, mode := range []string{test.from, modePlan, modePlan} {
				if err := m.setMode(state.ID, mode); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.send(state.ID, "Plan it"); err != nil {
				t.Fatal(err)
			}
			pending := waitChat(t, m, state.ID, func(s ChatState) bool { return len(s.Approvals) == 1 })
			if got := pending.Approvals[0].AfterPlan; !strings.HasPrefix(got, test.then) {
				t.Fatalf("the plan must say what approving leads to, got %q", got)
			}
			if err := m.approve(state.ID, pending.Approvals[0].ID, true, nil); err != nil {
				t.Fatal(err)
			}
			done := finishFake(t, m, state.ID, "claude")
			if done.Mode != test.want || done.PlanFrom != "" || !strings.Contains(done.ModeNotice, test.notice) || (test.notice == "") != (done.ModeNotice == "") {
				t.Fatalf("mode %q, from %q, notice %q", done.Mode, done.PlanFrom, done.ModeNotice)
			}
		})
	}
	t.Run("leaving Plan by hand forgets the earlier mode", func(t *testing.T) {
		m := fakeChats(t, "plan")
		state := createChat(t, m, t.TempDir(), "claude", "")
		for _, mode := range []string{modeAutoEdit, modePlan, modeDefault, modePlan} {
			if err := m.setMode(state.ID, mode); err != nil {
				t.Fatal(err)
			}
		}
		if s, _ := m.read(state.ID); s.State.PlanFrom != modeDefault {
			t.Fatalf("from %q", s.State.PlanFrom)
		}
	})
}
