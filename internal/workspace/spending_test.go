package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func usageAt(percent float64) func(context.Context, string) AgentUsage {
	return func(_ context.Context, tool string) AgentUsage {
		return AgentUsage{Tool: tool, Limits: []UsageLimit{{Label: "5-hour session", Percent: 12}, {Label: "Weekly", Percent: percent}}}
	}
}

func TestSpendingLimitsAreSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spending.json")
	if limits, err := readSpending(path); err != nil || limits != (SpendingLimits{}) {
		t.Fatalf("off until set: %+v %v", limits, err)
	}
	if err := writeSpending(path, SpendingLimits{Claude: 90, Codex: 75}); err != nil {
		t.Fatal(err)
	}
	if limits, err := readSpending(path); err != nil || limits != (SpendingLimits{Claude: 90, Codex: 75}) {
		t.Fatalf("saved: %+v %v", limits, err)
	}
	for _, bad := range []SpendingLimits{{Claude: 80}, {Codex: -1}, {Codex: 100}} {
		if checkSpending(bad) == nil {
			t.Errorf("%+v is refused", bad)
		}
	}
	if err := os.WriteFile(path, []byte(`{"claude":33}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSpending(path); err == nil {
		t.Fatal("a stop that isn't offered is not read")
	}
}

func TestSpendingHold(t *testing.T) {
	m := newChats(t.TempDir())
	t.Cleanup(m.close)
	ctx := context.Background()
	m.usageFor = usageAt(92)
	if err := m.spendingHold(ctx, "codex"); err != nil {
		t.Fatalf("off holds nothing: %v", err)
	}
	m.spending = SpendingLimits{Codex: 90}
	err := m.spendingHold(ctx, "codex")
	if err == nil || err.Error() != "Codex: Weekly is 92% used, at or over your stop at 90%" {
		t.Fatalf("held: %v", err)
	}
	if err := m.spendingHold(ctx, "claude"); err != nil {
		t.Fatalf("each agent has its own stop: %v", err)
	}
	m.usageFor = usageAt(89.9)
	if err := m.spendingHold(ctx, "codex"); err != nil {
		t.Fatalf("under the stop: %v", err)
	}
	m.usageFor = func(_ context.Context, tool string) AgentUsage {
		return AgentUsage{Tool: tool, Limits: []UsageLimit{}, Blocked: true}
	}
	if err := m.spendingHold(ctx, "codex"); err == nil || !strings.Contains(err.Error(), "plan limit is reached") {
		t.Fatalf("blocked: %v", err)
	}
	// Usage that can't be read holds nothing.
	m.usageFor = func(_ context.Context, tool string) AgentUsage {
		return AgentUsage{Tool: tool, Limits: []UsageLimit{}, Reason: "Codex did not report its limits."}
	}
	if err := m.spendingHold(ctx, "codex"); err != nil {
		t.Fatalf("unread usage: %v", err)
	}
}

func TestSpendingHoldsADueScheduledTask(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC)}
	s := newScheduler(filepath.Join(t.TempDir(), "schedules.json"), clock.get)
	if err := s.load(); err != nil {
		t.Fatal(err)
	}
	runs := 0
	s.run = func(Schedule) (string, error) {
		runs++
		return "chat", nil
	}
	held := errors.New("Codex: Weekly is 92% used, at or over your stop at 90%")
	s.hold = func(Schedule) error { return held }
	task, err := s.put(Schedule{Name: "Evening review", Project: t.TempDir(), Tool: "codex", Prompt: "Review", Days: "daily", Time: "18:00"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.start(task, clock.now, true); err == nil || runs != 0 {
		t.Fatalf("a due task is held: %v, %d runs", err, runs)
	}
	view := s.view()[0]
	if view.LastResult != "skipped" || view.LastNote != "Held: Codex: Weekly is 92% used, at or over your stop at 90%." {
		t.Fatalf("history says why: %+v", view)
	}
	// Run now is the user's choice and is not held.
	if _, err := s.runNow(task.ID); err != nil || runs != 1 {
		t.Fatalf("run now: %v, %d runs", err, runs)
	}
	s.hold = func(Schedule) error { return nil }
	if _, err := s.start(task, clock.now, true); err != nil || runs != 2 {
		t.Fatalf("under the stop: %v, %d runs", err, runs)
	}
}

func TestSpendingHoldsWaitingParts(t *testing.T) {
	repo := newGitRepo(t)
	m := fakeChats(t, "hold")
	m.spending = SpendingLimits{Codex: 90}
	m.usageFor = usageAt(95)
	// The user starts the run, so its first part starts despite the stop.
	started, err := m.startRun(context.Background(), repo.dir, "codex", "late", []string{"First", "Second"}, RunLimits{Agents: 1})
	if err != nil {
		t.Fatal(err)
	}
	first, second := started.Chats[0], started.Chats[1]
	if !busyChat(first.Status) {
		t.Fatalf("first part: %+v", first)
	}
	// When it finishes, ais would start the next part on its own: held.
	if err := m.stop(first.ID); err != nil {
		t.Fatal(err)
	}
	held := waitChat(t, m, second.ID, func(s ChatState) bool { return s.Limits.Held != "" })
	if busyChat(held.Status) || held.Limits.Waiting == "" || !strings.Contains(held.Limits.Held, "95% used") {
		t.Fatalf("held part: %+v %+v", held, held.Limits)
	}
	// Start waiting parts is the user's choice.
	if err := m.startWaitingFor(second.ID); err != nil {
		t.Fatal(err)
	}
	now, _ := m.read(second.ID)
	if !busyChat(now.State.Status) || now.State.Limits.Held != "" || now.State.Limits.Waiting != "" {
		t.Fatalf("started by the user: %+v", now.State.Limits)
	}
	if err := m.stop(second.ID); err != nil {
		t.Fatal(err)
	}
	waitChat(t, m, second.ID, func(s ChatState) bool { return s.Status == "stopped" })
}
