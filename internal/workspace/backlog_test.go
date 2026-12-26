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

var backlogNow = time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)

// weekUsage is an agent's report: its weekly use, when that resets, and the
// session's use.
func weekUsage(weekly float64, resets time.Duration, session float64) AgentUsage {
	return AgentUsage{Tool: "codex", Limits: []UsageLimit{
		{Label: "5-hour session", Window: "session", Percent: session, ResetsAt: backlogNow.Add(time.Hour).Format(time.RFC3339)},
		{Label: "Weekly", Window: "weekly", Percent: weekly, ResetsAt: backlogNow.Add(resets).Format(time.RFC3339)},
	}}
}

func TestLeftover(t *testing.T) {
	rule := BacklogRule{Hours: 24, Below: 60, StopAt: 80, AtOnce: 1, PerWeek: 3, Minutes: 30}
	soon := 10 * time.Hour
	opus := weekUsage(20, soon, 0)
	opus.Limits = append(opus.Limits, UsageLimit{Label: "Weekly · Opus", Window: "weekly", Percent: 70, ResetsAt: opus.Limits[1].ResetsAt})
	silent := weekUsage(20, soon, 0)
	silent.Limits[1].ResetsAt = ""
	for _, test := range []struct {
		name    string
		usage   AgentUsage
		started int
		why     string
	}{
		{"enough left", weekUsage(40, soon, 10), 0, ""},
		{"too early", weekUsage(40, 25*time.Hour, 10), 0, "Weekly resets on Mon 7 Dec 21:00; jobs start 24 hours before"},
		{"too much used", weekUsage(60, soon, 10), 0, "Weekly is 60% used; jobs start below 60%"},
		{"its own jobs used it", weekUsage(75, soon, 10), 1, ""},
		{"at the stop", weekUsage(80, soon, 10), 1, "at or over your stop at 80%"},
		{"a full session", weekUsage(40, soon, 85), 0, "5-hour session is 85% used"},
		{"every weekly limit counts", opus, 0, "Weekly · Opus is 70% used"},
		{"enough jobs", weekUsage(40, soon, 10), 3, "already did 3 jobs"},
		{"blocked", AgentUsage{Tool: "codex", Blocked: true}, 0, "plan limit is reached"},
		{"unreadable", AgentUsage{Tool: "codex", Reason: "Not signed in."}, 0, "can't be read, so nothing starts: Not signed in."},
		{"no weekly limit", AgentUsage{Tool: "codex"}, 0, "reports no weekly limit"},
		{"no reset time", silent, 0, "doesn't say when Weekly resets"},
	} {
		reset, err := leftover(rule, test.usage, backlogNow, func(string) int { return test.started })
		if test.why == "" {
			if err != nil || reset == "" {
				t.Errorf("%s: %q %v", test.name, reset, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), test.why) {
			t.Errorf("%s: %v, want %q", test.name, err, test.why)
		}
	}
}

func TestBacklogRuleAndJobs(t *testing.T) {
	if err := checkBacklogRule(defaultBacklogRule()); err != nil {
		t.Fatalf("the default: %v", err)
	}
	for name, change := range map[string]func(*BacklogRule){
		"hours":   func(r *BacklogRule) { r.Hours = 0 },
		"below":   func(r *BacklogRule) { r.Below = 0 },
		"stop":    func(r *BacklogRule) { r.StopAt = r.Below },
		"full":    func(r *BacklogRule) { r.StopAt = 100 },
		"at once": func(r *BacklogRule) { r.AtOnce = 4 },
		"week":    func(r *BacklogRule) { r.PerWeek = 0 },
		"minutes": func(r *BacklogRule) { r.Minutes = 0 },
	} {
		rule := defaultBacklogRule()
		change(&rule)
		if checkBacklogRule(rule) == nil {
			t.Errorf("%s: a bad rule was accepted", name)
		}
	}
	ctx := context.Background()
	repo := newGitRepo(t)
	good := BacklogJob{Name: " Docs ", Project: repo.dir, Tool: "claude", Prompt: "Update the docs", Mode: modeAutoEdit}
	if err := checkBacklogJob(ctx, &good); err != nil || good.Name != "Docs" {
		t.Fatalf("%+v %v", good, err)
	}
	for name, change := range map[string]func(*BacklogJob){
		"name":     func(j *BacklogJob) { j.Name = "" },
		"prompt":   func(j *BacklogJob) { j.Prompt = " " },
		"tool":     func(j *BacklogJob) { j.Tool = "other" },
		"auto":     func(j *BacklogJob) { j.Mode = modeAuto },
		"no mode":  func(j *BacklogJob) { j.Tool = "codex" },
		"not git":  func(j *BacklogJob) { j.Project = t.TempDir() },
		"no place": func(j *BacklogJob) { j.Project = "" },
	} {
		job := good
		change(&job)
		if checkBacklogJob(ctx, &job) == nil {
			t.Errorf("%s: a bad job was accepted", name)
		}
	}

	path := filepath.Join(t.TempDir(), "backlog.json")
	b := newBacklog(path, func() time.Time { return backlogNow })
	ids := []string{}
	for _, name := range []string{"one", "two", "three"} {
		job := good
		job.Name = name
		saved, err := b.put(job)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.ID)
	}
	order := func(b *backlog) string {
		names := []string{}
		for _, job := range b.view().Jobs {
			names = append(names, job.Name)
		}
		return strings.Join(names, " ")
	}
	if err := errors.Join(b.move(ids[2], 0), b.move(ids[0], 9)); err != nil || order(b) != "three two one" {
		t.Fatalf("order: %s %v", order(b), err)
	}
	if err := b.remove(ids[1]); err != nil {
		t.Fatal(err)
	}
	again := newBacklog(path, b.now)
	if err := again.load(); err != nil || order(again) != "three one" {
		t.Fatalf("saved: %s %v", order(again), err)
	}
	if again.waiting() != 0 {
		t.Fatal("nothing waits while the rule is off")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := newBacklog(path, b.now).load(); err == nil {
		t.Fatal("a damaged file is reported")
	}
}

func TestBacklogTick(t *testing.T) {
	clock := &fakeClock{now: backlogNow}
	b := newBacklog(filepath.Join(t.TempDir(), "backlog.json"), clock.get)
	usage := map[string]AgentUsage{"codex": weekUsage(40, 10*time.Hour, 0), "claude": weekUsage(90, 10*time.Hour, 0)}
	reads, started := 0, []string{}
	over := map[string]bool{}
	b.usage = func(_ context.Context, tool string) AgentUsage { reads++; return usage[tool] }
	b.start = func(_ context.Context, job BacklogJob, _ BacklogRule, run string) (string, error) {
		if job.Name == "broken" {
			return "", errors.New("no commits yet")
		}
		started = append(started, job.Name)
		if !strings.HasPrefix(run, "Leftover usage ") {
			t.Errorf("run: %s", run)
		}
		return "chat-" + job.Name + "-" + clock.now.Format("02"), nil
	}
	b.result = func(_ context.Context, run BacklogRun) (BacklogRun, bool) {
		run.Result = "finished"
		return run, over[run.Chat]
	}
	add := func(name, tool string, weekly bool) {
		if _, err := b.put(BacklogJob{Name: name, Project: "/work", Tool: tool, Prompt: "Do it", Weekly: weekly}); err != nil {
			t.Fatal(err)
		}
	}
	add("broken", "codex", false)
	add("first", "codex", false)
	add("weekly", "codex", true)
	add("claude", "claude", false)
	ctx := context.Background()
	tick := func(after time.Duration) string {
		clock.now = clock.now.Add(after)
		b.tick(ctx)
		return strings.Join(started, " ")
	}
	if got := tick(0); got != "" || reads != 0 {
		t.Fatalf("off: %q, %d reads", got, reads)
	}
	rule := defaultBacklogRule()
	rule.Enabled = true
	if err := b.setRule(rule); err != nil {
		t.Fatal(err)
	}
	// A job that can't start gives way to the next, and says why.
	tick(0)
	if got := tick(30 * time.Second); got != "first" {
		t.Fatalf("started: %q", got)
	}
	view := b.view()
	if view.Jobs[0].Note != "Not started: no commits yet" || view.Jobs[0].Done || !view.Jobs[1].Done {
		t.Fatalf("jobs: %+v", view.Jobs)
	}
	// The other agent has too little left. The reason is kept, and its usage
	// isn't read again at once.
	if len(view.Holds) != 1 || view.Holds[0].Tool != "claude" || !strings.Contains(view.Holds[0].Note, "90% used") {
		t.Fatalf("holds: %+v", view.Holds)
	}
	before := reads
	if got := tick(30 * time.Second); got != "first" || reads != before {
		t.Fatalf("one at a time: %q, %d more reads", got, reads-before)
	}
	// The next starts when the first ends.
	over["chat-first-06"] = true
	if got := tick(30 * time.Second); got != "first weekly" {
		t.Fatalf("started: %q", got)
	}
	if last := b.view().Runs[1]; last.Result != "finished" || last.EndedAt == "" {
		t.Fatalf("run: %+v", last)
	}
	over["chat-weekly-06"] = true
	if got := tick(11 * time.Minute); got != "first weekly" {
		t.Fatalf("once before each reset: %q", got)
	}
	// Before the next reset only the weekly job runs again; the one that
	// could not start is tried again too.
	clock.now = backlogNow.Add(7 * 24 * time.Hour)
	next := weekUsage(10, 7*24*time.Hour+10*time.Hour, 0)
	next.Limits[0].ResetsAt = clock.now.Add(time.Hour).Format(time.RFC3339)
	usage["codex"] = next
	tick(0)
	if got := tick(30 * time.Second); got != "first weekly weekly" {
		t.Fatalf("the next week: %q", got)
	}
	// The user's own spending limits also hold jobs.
	over["chat-weekly-13"] = true
	add("held", "codex", false)
	b.spending = func(context.Context, string) error { return errors.New("over your stop") }
	if got := tick(30 * time.Second); got != "first weekly weekly" || !strings.Contains(b.view().Holds[len(b.view().Holds)-1].Note, "over your stop") {
		t.Fatalf("held: %q %+v", got, b.view().Holds)
	}
	// Run now asks no rule, and leaves the job waiting for its turn.
	jobs := b.view().Jobs
	if chat, err := b.runNow(ctx, jobs[len(jobs)-1].ID); err != nil || chat != "chat-held-13" {
		t.Fatalf("run now: %q %v", chat, err)
	}
	if job := b.view().Jobs[len(jobs)-1]; job.Done || job.Window != "" {
		t.Fatalf("still waiting: %+v", job)
	}
	if _, err := b.runNow(ctx, jobs[len(jobs)-1].ID); err == nil {
		t.Fatal("a job runs once at a time")
	}
}

func TestBacklogJobRunsAlone(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		t.Run(provider, func(t *testing.T) {
			repo := newGitRepo(t)
			head := repo.run("rev-parse", "HEAD")
			m := fakeChats(t, "unattended")
			rule := defaultBacklogRule()
			job := BacklogJob{ID: "j", Name: "Add tests", Project: repo.dir, Tool: provider, Prompt: "Add tests"}
			state, err := m.startBacklogJob(context.Background(), job, rule, "Leftover usage 6 Dec")
			if err != nil {
				t.Fatal(err)
			}
			run := BacklogRun{Chat: state.ID, Result: "running"}
			done := waitChat(t, m, state.ID, func(s ChatState) bool { return !busyChat(s.Status) })
			if done.Status != "idle" || done.Title != "Add tests" || done.Copy == nil || done.Copy.Run != "Leftover usage 6 Dec" || done.Limits.Minutes != rule.Minutes {
				t.Fatalf("job: %s %s %+v %+v", done.Status, done.Error, done.Copy, done.Limits)
			}
			if !strings.Contains(done.Messages[0].Text, "Nobody is watching this job") {
				t.Fatalf("the agent must know: %s", done.Messages[0].Text)
			}
			if notes := systemNotes(done); !strings.Contains(notes, "Declined, as nobody was there") || !strings.Contains(notes, "git push") {
				t.Fatalf("notes: %s", notes)
			}
			result, over := m.backlogResult(context.Background(), run)
			if !over || result.Result != "finished" || result.Files != 1 || result.Declined != 1 || result.Reply != "Hello from "+provider || result.Note != "" {
				t.Fatalf("summary: %+v", result)
			}
			// The project itself is untouched, and nothing was committed.
			if repo.run("status", "--porcelain") != "" || repo.run("rev-parse", "HEAD") != head {
				t.Fatal("the project changed")
			}
			// A commit in the copy is reported.
			for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "by the agent"}} {
				if _, err := gitRun(context.Background(), done.Copy.Worktree, args...); err != nil {
					t.Fatal(err)
				}
			}
			if result, _ := m.backlogResult(context.Background(), run); result.Files != 1 || !strings.Contains(result.Note, "made commits in its copy") {
				t.Fatalf("commit: %+v", result)
			}
			// The user's next message is attended: requests wait again.
			c, _ := m.get(state.ID)
			c.mu.Lock()
			unattended := c.unattended
			c.mu.Unlock()
			if unattended {
				t.Fatal("only the job's own turn is unattended")
			}
		})
	}
	// A job whose agent can't start leaves no copy behind.
	repo := newGitRepo(t)
	m := fakeChats(t, "hold")
	for range 8 {
		if err := m.send(createChat(t, m, repo.dir, "codex", "").ID, "Wait"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.startBacklogJob(context.Background(), BacklogJob{Name: "Ninth", Project: repo.dir, Tool: "codex", Prompt: "x"}, defaultBacklogRule(), "Leftover usage 6 Dec"); err == nil || !strings.Contains(err.Error(), "eight agents") {
		t.Fatalf("ninth: %v", err)
	}
	if list := repo.run("worktree", "list"); strings.Contains(list, "copies") {
		t.Fatalf("a copy was left: %s", list)
	}
}
