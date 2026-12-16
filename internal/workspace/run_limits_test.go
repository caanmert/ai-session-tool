package workspace

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunWaitsForAFreeAgent(t *testing.T) {
	repo := newGitRepo(t)
	m := fakeChats(t, "hold")
	started, err := m.startRun(context.Background(), repo.dir, "codex", "retries", []string{"First part\nin detail", "Second part", "Third part"}, RunLimits{Agents: 1, Turns: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(started.Chats) != 3 || started.Problem != "" {
		t.Fatalf("started: %+v", started)
	}
	first, second, third := started.Chats[0], started.Chats[1], started.Chats[2]
	if first.Title != "First part in detail" || first.Limits == nil || first.Limits.Part != 1 || first.Limits.Sent != 1 || first.Limits.Waiting != "" || !busyChat(first.Status) {
		t.Fatalf("the first part starts: %+v %+v", first, first.Limits)
	}
	for i, part := range []ChatState{second, third} {
		if part.Limits == nil || part.Limits.Waiting == "" || part.Limits.Sent != 0 || busyChat(part.Status) || len(part.Messages) != 0 {
			t.Fatalf("part %d waits: %+v %+v", i+2, part, part.Limits)
		}
		if part.Copy == nil || part.Copy.Run != "retries" {
			t.Fatalf("part %d is in the run: %+v", i+2, part.Copy)
		}
	}
	if err := m.send(third.ID, "jump the queue"); err == nil || !strings.Contains(err.Error(), "waiting for a free agent") {
		t.Fatalf("a waiting part takes no message: %v", err)
	}
	// When the working part stops, the next one starts with its task. Its
	// turn began before startRun returned, and working time is counted in
	// whole milliseconds, so let it work for some before stopping it.
	time.Sleep(5 * time.Millisecond)
	if err := m.stop(first.ID); err != nil {
		t.Fatal(err)
	}
	next := waitChat(t, m, second.ID, func(s ChatState) bool { return busyChat(s.Status) })
	if next.Limits.Waiting != "" || next.Limits.Sent != 1 || len(next.Messages) == 0 || next.Messages[0].Text != "Second part" {
		t.Fatalf("second part: %+v %+v", next, next.Limits)
	}
	if still, _ := m.read(third.ID); still.State.Limits.Waiting == "" || busyChat(still.State.Status) {
		t.Fatalf("the third part still waits: %+v", still.State.Limits)
	}
	if done, _ := m.read(first.ID); done.State.Limits.Worked <= 0 {
		t.Fatalf("working time is counted: %+v", done.State.Limits)
	}
	if err := m.stop(second.ID); err != nil {
		t.Fatal(err)
	}
	waitChat(t, m, third.ID, func(s ChatState) bool { return busyChat(s.Status) })
	if err := m.stop(third.ID); err != nil {
		t.Fatal(err)
	}
	waitChat(t, m, third.ID, func(s ChatState) bool { return s.Status == "stopped" })
}

func TestRunTimeLimit(t *testing.T) {
	repo := newGitRepo(t)
	m := fakeChats(t, "hold")
	m.minute = 150 * time.Millisecond
	started, err := m.startRun(context.Background(), repo.dir, "codex", "slow", []string{"Take your time"}, RunLimits{Minutes: 1})
	if err != nil {
		t.Fatal(err)
	}
	part := started.Chats[0]
	stopped := waitChat(t, m, part.ID, func(s ChatState) bool { return s.Status == "stopped" })
	if !stopped.Limits.TimedOut || !strings.Contains(stopped.Error, "1-minute limit") {
		t.Fatalf("the part stops at its limit: %q %+v", stopped.Error, stopped.Limits)
	}
	if err := m.send(part.ID, "keep going"); err == nil || !strings.Contains(err.Error(), "used its 1 minute") {
		t.Fatalf("no more time: %v", err)
	}
	if err := m.liftLimits(part.ID); err != nil {
		t.Fatal(err)
	}
	lifted, _ := m.read(part.ID)
	if lifted.State.Limits.Minutes != 0 || lifted.State.Limits.TimedOut || strings.Contains(lifted.State.Error, "limit.") {
		t.Fatalf("limits lifted: %q %+v", lifted.State.Error, lifted.State.Limits)
	}
	if err := m.send(part.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * m.minute)
	if now, _ := m.read(part.ID); !busyChat(now.State.Status) {
		t.Fatalf("a part without limits keeps working: %+v", now.State)
	}
	if err := m.stop(part.ID); err != nil {
		t.Fatal(err)
	}
	waitChat(t, m, part.ID, func(s ChatState) bool { return s.Status == "stopped" })
}

func TestRunTurnLimit(t *testing.T) {
	repo := newGitRepo(t)
	m := fakeChats(t, "normal")
	started, err := m.startRun(context.Background(), repo.dir, "codex", "short", []string{"Do one thing"}, RunLimits{Turns: 1})
	if err != nil {
		t.Fatal(err)
	}
	part := started.Chats[0]
	waitChat(t, m, part.ID, func(s ChatState) bool { return s.Status == "idle" })
	if err := m.send(part.ID, "and another"); err == nil || !strings.Contains(err.Error(), "used its 1 turn;") {
		t.Fatalf("no more turns: %v", err)
	}
	if err := m.liftLimits(part.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.send(part.ID, "and another"); err != nil {
		t.Fatal(err)
	}
	done := waitChat(t, m, part.ID, func(s ChatState) bool { return !busyChat(s.Status) })
	if done.Limits.Sent != 2 {
		t.Fatalf("turns counted: %+v", done.Limits)
	}
	// A conversation outside a run has no limits to lift.
	plain := createChat(t, m, t.TempDir(), "codex", "")
	if err := m.liftLimits(plain.ID); err == nil {
		t.Fatal("no limits to lift")
	}
	if err := m.startWaitingFor(plain.ID); err == nil {
		t.Fatal("not a run with limits")
	}
}

func TestRunLimitInputs(t *testing.T) {
	for _, limits := range []RunLimits{{Agents: -1}, {Agents: 9}, {Minutes: -1}, {Minutes: 481}, {Turns: -1}, {Turns: 21}} {
		if checkLimits(limits) == nil {
			t.Errorf("limits %+v are refused", limits)
		}
	}
	if err := checkLimits(RunLimits{Agents: 2, Minutes: 30, Turns: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := runTasks([]string{" ", ""}); err == nil {
		t.Fatal("a run needs a task")
	}
	if _, err := runTasks(make([]string, 9)); err == nil {
		t.Fatal("empty tasks are dropped first")
	}
	many := []string{}
	for range 9 {
		many = append(many, "task")
	}
	if _, err := runTasks(many); err == nil || !strings.Contains(err.Error(), "at most 8") {
		t.Fatalf("too many tasks: %v", err)
	}
	if tasks, err := runTasks([]string{" one ", "", "two"}); err != nil || len(tasks) != 2 || tasks[0] != "one" {
		t.Fatalf("tasks: %q %v", tasks, err)
	}
}
