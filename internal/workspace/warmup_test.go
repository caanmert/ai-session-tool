package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNextWarmup(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 11, day, hour, minute, 0, 0, zone) }
	// 19 November 2026 is a Thursday, 20 a Friday, 22 a Sunday, 23 a Monday.
	cases := []struct {
		start, days string
		after, want time.Time
	}{
		{"09:00", "weekdays", at(19, 6, 0), at(19, 6, 30)},
		{"09:00", "weekdays", at(19, 6, 30), at(20, 6, 30)},
		{"09:00", "weekdays", at(20, 7, 0), at(23, 6, 30)},
		// An early start sends the evening before, also before a weekday.
		{"01:00", "daily", at(19, 12, 0), at(19, 22, 30)},
		{"01:00", "weekdays", at(22, 12, 0), at(22, 22, 30)},
		{"01:00", "weekdays", at(20, 23, 0), at(22, 22, 30)},
		{"10:00", "mon", at(19, 12, 0), at(23, 7, 30)},
	}
	for _, c := range cases {
		got := nextWarmup(WarmupAgent{Start: c.start, Days: c.days}, c.after)
		if !got.Equal(c.want) {
			t.Errorf("%s %s after %v: %v, want %v", c.start, c.days, c.after, got, c.want)
		}
	}
	if !nextWarmup(WarmupAgent{Start: "bad", Days: "daily"}, at(19, 0, 0)).IsZero() {
		t.Error("a bad start never sends")
	}
}

func TestWindowRunning(t *testing.T) {
	read := time.Date(2026, 12, 24, 17, 9, 44, 0, time.UTC)
	stamp := func(d time.Duration) string { return read.Add(d).Format(time.RFC3339) }
	cases := []struct {
		name    string
		limit   UsageLimit
		running bool
	}{
		// What Codex reported, idle, on 24 December 2026: nothing used and a
		// reset a full window from the read.
		{"idle with a rolling reset", UsageLimit{Percent: 0, ResetsAt: stamp(5*time.Hour - time.Second)}, false},
		{"idle with no reset", UsageLimit{Percent: 0}, false},
		{"used", UsageLimit{Percent: 30, ResetsAt: stamp(2 * time.Hour)}, true},
		{"barely used, started a while ago", UsageLimit{Percent: 0, ResetsAt: stamp(4 * time.Hour)}, true},
		{"used with no reset", UsageLimit{Percent: 10}, true},
		{"a reset already passed", UsageLimit{Percent: 80, ResetsAt: stamp(-time.Minute)}, false},
	}
	for _, c := range cases {
		if _, running := windowRunning(c.limit, read); running != c.running {
			t.Errorf("%s: running %v, want %v", c.name, running, c.running)
		}
	}
}

// warmupFake is a warmup with a fake clock, usage, hold and agent.
type warmupFake struct {
	w     *warmup
	clock *fakeClock
	mu    sync.Mutex
	usage map[string]AgentUsage
	held  error
	fail  error
	pings []string
}

func newWarmupFake(t *testing.T, now time.Time) *warmupFake {
	t.Helper()
	f := &warmupFake{clock: &fakeClock{now: now}, usage: map[string]AgentUsage{}}
	f.w = newWarmup(context.Background(), filepath.Join(t.TempDir(), "desktop-warmup.json"), f.clock.get)
	f.w.usage = func(_ context.Context, tool string) AgentUsage {
		f.mu.Lock()
		defer f.mu.Unlock()
		usage, ok := f.usage[tool]
		if !ok {
			usage = idleUsage(tool, f.clock.now)
		}
		return usage
	}
	f.w.hold = func(context.Context, string) error { f.mu.Lock(); defer f.mu.Unlock(); return f.held }
	f.w.ping = func(_ context.Context, tool string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pings = append(f.pings, tool)
		return f.fail
	}
	return f
}

func (f *warmupFake) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.pings...)
}

func (f *warmupFake) tick() {
	f.w.tick()
	f.w.wg.Wait()
}

func idleUsage(tool string, at time.Time) AgentUsage {
	return AgentUsage{Tool: tool, ReadAt: at.UTC().Format(time.RFC3339), Limits: []UsageLimit{
		{Label: "5-hour session", Window: "session", Percent: 0, ResetsAt: at.Add(warmupWindow).UTC().Format(time.RFC3339)},
		{Label: "Weekly", Window: "weekly", Percent: 20},
	}}
}

func runningUsage(tool string, at time.Time, resets time.Time) AgentUsage {
	return AgentUsage{Tool: tool, ReadAt: at.UTC().Format(time.RFC3339), Limits: []UsageLimit{
		{Label: "5-hour session", Window: "session", Percent: 12, ResetsAt: resets.UTC().Format(time.RFC3339)},
	}}
}

func TestWarmupSendsOncePerDayOnlyWhenNoWindowRuns(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	thursday := time.Date(2026, 11, 19, 5, 0, 0, 0, zone)
	f := newWarmupFake(t, thursday)
	if _, err := f.w.put("claude", WarmupAgent{Enabled: true, Start: "09:00", Days: "weekdays"}); err != nil {
		t.Fatal(err)
	}
	if next := f.w.view().Claude.Next; next != time.Date(2026, 11, 19, 6, 30, 0, 0, zone).Format(time.RFC3339) {
		t.Fatalf("next: %s", next)
	}
	if f.w.view().Codex.Next != "" {
		t.Fatal("an agent that is off has no next message")
	}

	f.clock.now = thursday.Add(80 * time.Minute) // 06:20
	f.tick()
	if len(f.sent()) != 0 {
		t.Fatal("sent before its time")
	}
	f.clock.now = thursday.Add(91 * time.Minute) // 06:31
	f.tick()
	f.tick()
	if got := f.sent(); !slices.Equal(got, []string{"claude"}) {
		t.Fatalf("sent %v, want one message to Claude Code", got)
	}
	claude := f.w.view().Claude
	if claude.LastResult != "sent" || claude.LastAt != time.Date(2026, 11, 19, 6, 30, 0, 0, zone).Format(time.RFC3339) {
		t.Fatalf("recorded %+v", claude)
	}

	// Friday a window is already running: no message, and it says until when.
	friday := time.Date(2026, 11, 20, 6, 31, 0, 0, zone)
	f.clock.now = friday
	f.usage["claude"] = runningUsage("claude", friday, time.Date(2026, 11, 20, 8, 0, 0, 0, zone))
	f.tick()
	if len(f.sent()) != 1 {
		t.Fatal("sent while a window was running")
	}
	claude = f.w.view().Claude
	if claude.LastResult != "skipped" || claude.LastNote != "A 5-hour window was already running; it resets at 08:00." {
		t.Fatalf("recorded %+v", claude)
	}
}

func TestWarmupHoldsSkipsAndFails(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	start := time.Date(2026, 11, 19, 5, 0, 0, 0, zone)
	due := start.Add(91 * time.Minute)
	cases := []struct {
		name   string
		setup  func(*warmupFake)
		result string
		note   string
		sent   int
	}{
		{"held by a spending limit", func(f *warmupFake) {
			f.held = errors.New("Codex: Weekly is 92% used, at or over your stop at 90%")
		}, "held", "Held: Codex: Weekly is 92% used, at or over your stop at 90%.", 0},
		{"no 5-hour window", func(f *warmupFake) {
			f.usage["codex"] = AgentUsage{Tool: "codex", ReadAt: due.UTC().Format(time.RFC3339), Limits: []UsageLimit{{Label: "Weekly", Window: "weekly", Percent: 3}}}
		}, "skipped", "Codex reports no 5-hour window for this sign-in.", 0},
		{"usage can't be read", func(f *warmupFake) {
			f.usage["codex"] = AgentUsage{Tool: "codex", Reason: "Codex did not report its limits within 25 seconds."}
		}, "sent", "", 1},
		{"the agent fails", func(f *warmupFake) {
			f.fail = errors.New("Codex is not signed in")
		}, "failed", "Not sent: Codex is not signed in", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newWarmupFake(t, start)
			if _, err := f.w.put("codex", WarmupAgent{Enabled: true, Start: "09:00", Days: "daily"}); err != nil {
				t.Fatal(err)
			}
			c.setup(f)
			f.clock.now = due
			f.tick()
			codex := f.w.view().Codex
			if codex.LastResult != c.result || codex.LastNote != c.note || len(f.sent()) != c.sent {
				t.Fatalf("got %s %q with %d sent, want %s %q with %d", codex.LastResult, codex.LastNote, len(f.sent()), c.result, c.note, c.sent)
			}
		})
	}
}

func TestWarmupMissesTimesItCannotReach(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	start := time.Date(2026, 11, 19, 5, 0, 0, 0, zone)
	f := newWarmupFake(t, start)
	if _, err := f.w.put("claude", WarmupAgent{Enabled: true, Start: "09:00", Days: "daily"}); err != nil {
		t.Fatal(err)
	}
	// The machine slept through 06:30 and wakes at 06:45.
	f.clock.now = start.Add(105 * time.Minute)
	f.tick()
	claude := f.w.view().Claude
	if claude.LastResult != "missed" || !strings.Contains(claude.LastNote, "asleep") || len(f.sent()) != 0 {
		t.Fatalf("late: %+v, sent %v", claude, f.sent())
	}

	// ais starts again on Saturday after missing Friday and Saturday's times:
	// only the latest counts, and it is missed, never made up.
	path := f.w.path
	saturday := time.Date(2026, 11, 21, 12, 0, 0, 0, zone)
	g := newWarmupFake(t, saturday)
	g.w.path = path
	if err := g.w.load(); err != nil {
		t.Fatal(err)
	}
	g.tick()
	claude = g.w.view().Claude
	if claude.LastResult != "missed" || claude.LastNote != "ais was not running." || claude.LastAt != time.Date(2026, 11, 21, 6, 30, 0, 0, zone).Format(time.RFC3339) || len(g.sent()) != 0 {
		t.Fatalf("restart: %+v, sent %v", claude, g.sent())
	}
}

func TestWarmupSettingIsCheckedAndKept(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	now := time.Date(2026, 11, 19, 5, 0, 0, 0, zone)
	f := newWarmupFake(t, now)
	if got := f.w.view(); got.Claude.Enabled || got.Claude.Start != "09:00" || got.Claude.Days != "weekdays" {
		t.Fatalf("default: %+v", got.Claude)
	}
	for name, change := range map[string]WarmupAgent{
		"time":  {Start: "25:00", Days: "daily"},
		"short": {Start: "9:00", Days: "daily"},
		"days":  {Start: "09:00", Days: "someday"},
	} {
		if _, err := f.w.put("claude", change); err == nil {
			t.Errorf("%s: a bad setting was accepted", name)
		}
	}
	if _, err := f.w.put("other", WarmupAgent{Start: "09:00", Days: "daily"}); err == nil {
		t.Error("an unknown agent was accepted")
	}
	saved, err := f.w.put("codex", WarmupAgent{Enabled: true, Start: "08:15", Days: "fri", LastResult: "sent", Since: "2000-01-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Since != now.Format(time.RFC3339) || saved.LastResult != "" {
		t.Fatalf("turning on counts from now and keeps only the setting: %+v", saved)
	}
	if f.w.enabled() != 1 {
		t.Fatalf("enabled: %d", f.w.enabled())
	}
	data, err := os.ReadFile(f.w.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "next") || strings.Contains(string(data), "sending") {
		t.Fatalf("worked-out fields were saved: %s", data)
	}
	g := newWarmupFake(t, now)
	g.w.path = f.w.path
	if err := g.w.load(); err != nil {
		t.Fatal(err)
	}
	if codex := g.w.view().Codex; !codex.Enabled || codex.Start != "08:15" || codex.Days != "fri" || codex.Next == "" {
		t.Fatalf("loaded: %+v", codex)
	}
	if err := os.WriteFile(f.w.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := g.w.load(); err == nil {
		t.Fatal("a broken file was read")
	}
}

func TestWarmupSendNowIgnoresWindowAndHold(t *testing.T) {
	now := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	f := newWarmupFake(t, now)
	f.usage["claude"] = runningUsage("claude", now, now.Add(time.Hour))
	f.held = errors.New("held")
	claude, err := f.w.sendNow("claude")
	if err != nil || claude.LastResult != "sent" || len(f.sent()) != 1 {
		t.Fatalf("send now: %v %+v %v", err, claude, f.sent())
	}
	f.fail = errors.New("Claude Code is not installed")
	if _, err := f.w.sendNow("claude"); err == nil || err.Error() != "Claude Code is not installed" {
		t.Fatalf("a failure is returned: %v", err)
	}
	f.w.sending["codex"] = true
	if _, err := f.w.sendNow("codex"); err == nil || !strings.Contains(err.Error(), "already on its way") {
		t.Fatalf("a second message at once: %v", err)
	}
}

// TestWarmupAgentProcess stands in for an agent receiving the message.
func TestWarmupAgentProcess(t *testing.T) {
	marker := slices.Index(os.Args, "ais-fake-warmup")
	if marker < 0 {
		return
	}
	provider, mode := os.Args[marker+1], os.Args[marker+2]
	dir, _ := os.Getwd()
	record, _ := json.Marshal(map[string]any{"args": os.Args[marker+3:], "dir": dir})
	_ = os.WriteFile(os.Getenv("AIS_FAKE_WARMUP_LOG"), record, 0o600)
	switch mode {
	case "crash":
		fmt.Fprintln(os.Stderr, "starting\nnot signed in")
		os.Exit(1)
	case "slow":
		time.Sleep(time.Minute)
	case "error":
		fmt.Println(`{"type":"result","is_error":true,"result":"Invalid model"}`)
		os.Exit(1)
	}
	if provider == "claude" {
		fmt.Println(`{"type":"result","subtype":"success","is_error":false,"result":"OK"}`)
	} else {
		fmt.Println("OK")
	}
	os.Exit(0)
}

func TestSendWarmupRunsAMinimalMessage(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "warmup.json")
	t.Setenv("AIS_FAKE_WARMUP_LOG", log)
	old := warmupPingLimit
	warmupPingLimit = 2 * time.Second
	t.Cleanup(func() { warmupPingLimit = old })
	m := newChats(t.TempDir())
	t.Cleanup(m.close)
	mode := "ok"
	m.command = func(provider string, args ...string) *exec.Cmd {
		return exec.Command(executable, append([]string{"-test.run=^TestWarmupAgentProcess$", "--", "ais-fake-warmup", provider, mode}, args...)...)
	}
	read := func() (args []string, dir string) {
		var record struct {
			Args []string `json:"args"`
			Dir  string   `json:"dir"`
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &record); err != nil {
			t.Fatal(err)
		}
		return record.Args, record.Dir
	}

	// A cached read is dropped once a window starts.
	m.usage = map[string]*usageCache{"claude": {gate: make(chan struct{}, 1), at: time.Now()}}
	if err := m.sendWarmup(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	args, dir := read()
	for _, want := range []string{"--no-session-persistence", "haiku", warmupPrompt, "--disable-slash-commands", "--strict-mcp-config"} {
		if !slices.Contains(args, want) {
			t.Errorf("Claude Code args %q lack %q", args, want)
		}
	}
	if i := slices.Index(args, "--tools"); i < 0 || args[i+1] != "" {
		t.Errorf("Claude Code gets no tools: %q", args)
	}
	got, _ := filepath.EvalSymlinks(dir)
	if want, _ := filepath.EvalSymlinks(os.TempDir()); got != want {
		t.Errorf("ran in %s, not outside any project", dir)
	}
	if !m.usage["claude"].at.IsZero() {
		t.Error("the cached usage read was kept")
	}

	if err := m.sendWarmup(context.Background(), "codex"); err != nil {
		t.Fatal(err)
	}
	args, _ = read()
	for _, want := range []string{"exec", "--ephemeral", "--skip-git-repo-check", "read-only", warmupPrompt} {
		if !slices.Contains(args, want) {
			t.Errorf("Codex args %q lack %q", args, want)
		}
	}

	mode = "error"
	if err := m.sendWarmup(context.Background(), "claude"); err == nil || err.Error() != "Invalid model" {
		t.Errorf("Claude Code's error: %v", err)
	}
	mode = "crash"
	if err := m.sendWarmup(context.Background(), "codex"); err == nil || err.Error() != "not signed in" {
		t.Errorf("a crash: %v", err)
	}
	mode = "slow"
	begun := time.Now()
	if err := m.sendWarmup(context.Background(), "codex"); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("a slow agent: %v", err)
	}
	if time.Since(begun) > 10*time.Second {
		t.Error("a slow agent was not stopped")
	}
	m.command = func(string, ...string) *exec.Cmd { return exec.Command("ais-missing-agent-for-tests") }
	if err := m.sendWarmup(context.Background(), "claude"); err == nil || err.Error() != "Claude Code is not installed" {
		t.Errorf("a missing agent: %v", err)
	}
}
