package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The backlog spends weekly usage that would be lost at the reset: jobs the
// user wrote, one after another, once an agent's weekly limits are about to
// reset with enough left. docs/design/leftover-usage.md has the decisions.
//
// Each job is a conversation in its own copy of the project, never in the
// project's checkout, bounded like a part of a parallel run and reviewed the
// same way. Nobody is there to answer, so whatever the agent asks is declined
// and counted. The rule is off until the user turns it on. When an agent's
// usage can't be read nothing starts, unlike the spending limits, which hold
// back work the user already asked for.

// BacklogRule says when jobs may start, and how much they may take.
type BacklogRule struct {
	Enabled bool `json:"enabled"`
	// Hours is how long before the weekly reset the first job may start.
	Hours int `json:"hours"`
	// Below is the weekly use, in percent, under which the first job starts.
	Below int `json:"below"`
	// StopAt is the use of any limit, in percent, from which none starts.
	StopAt int `json:"stopAt"`
	// AtOnce is how many jobs work at the same time.
	AtOnce int `json:"atOnce"`
	// PerWeek is how many jobs each agent gets before a reset.
	PerWeek int `json:"perWeek"`
	// Minutes is the longest one job works.
	Minutes int `json:"minutes"`
}

func defaultBacklogRule() BacklogRule {
	return BacklogRule{Hours: 24, Below: 60, StopAt: 80, AtOnce: 1, PerWeek: 3, Minutes: 30}
}

// BacklogJob is one job. Jobs run in the list's order.
type BacklogJob struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Prompt  string `json:"prompt"`
	Mode    string `json:"mode"`
	// Weekly jobs run once before every reset; others run once and are done.
	Weekly bool `json:"weekly"`
	Done   bool `json:"done,omitempty"`
	// Window is the reset the job last ran before.
	Window string `json:"window,omitempty"`
	// Note says why the job could not start, if it couldn't.
	Note string `json:"note,omitempty"`
}

// BacklogRun is one run of a job, for the summary.
type BacklogRun struct {
	Job     string `json:"job"`
	Name    string `json:"name"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Chat    string `json:"chat"`
	// Window is the reset it ran before; empty when the user started it.
	Window    string `json:"window,omitempty"`
	StartedAt string `json:"startedAt"`
	EndedAt   string `json:"endedAt,omitempty"`
	// Result is running, finished, stopped or failed, with Note saying why.
	Result string `json:"result"`
	Note   string `json:"note,omitempty"`
	// Files is how many files it changed in its copy, and Declined how many of
	// the agent's requests were turned down.
	Files    int `json:"files"`
	Declined int `json:"declined,omitempty"`
	// Reply is the start of the agent's last message.
	Reply string `json:"reply,omitempty"`
}

// BacklogHold is why an agent's jobs are not starting now.
type BacklogHold struct {
	Tool string `json:"tool"`
	At   string `json:"at"`
	Note string `json:"note"`
}

// Backlog is the rule, the jobs in order, why they wait, and what ran, newest
// first.
type Backlog struct {
	Rule  BacklogRule   `json:"rule"`
	Jobs  []BacklogJob  `json:"jobs"`
	Holds []BacklogHold `json:"holds"`
	Runs  []BacklogRun  `json:"runs"`
}

// BacklogLink ties a conversation to the job that started it.
type BacklogLink struct {
	Job  string `json:"job"`
	Name string `json:"name"`
	// Declined counts the requests turned down while nobody was there.
	Declined int `json:"declined,omitempty"`
}

const (
	backlogJobLimit = 50
	backlogRunLimit = 50
	backlogReply    = 600
	// backlogTurns bounds a job's messages: its prompt, and a failed check
	// sent back twice where the project asks for that.
	backlogTurns = 3
	// backlogReadEvery is how often usage is read while jobs wait.
	backlogReadEvery = 10 * time.Minute
	// backlogSameReset is how far apart two reads of one reset may be.
	backlogSameReset = 12 * time.Hour
)

// unattendedNote follows every job's prompt.
const unattendedNote = `

Nobody is watching this job. Anything that needs approval is declined, so work without it, or say at the end what you could not do. You work in a separate copy of the project: don't commit, push, merge or open anything on GitHub. End with a short summary of what you changed or found.`

func checkBacklogRule(r BacklogRule) error {
	switch {
	case r.Hours < 1 || r.Hours > 6*24:
		return errors.New("jobs start between 1 hour and 6 days before the weekly reset")
	case r.Below < 1 || r.Below > 95:
		return errors.New("choose a weekly use between 1% and 95%")
	case r.StopAt <= r.Below || r.StopAt > 95:
		return errors.New("the stop is above the use jobs start below, and at most 95%")
	case r.AtOnce < 1 || r.AtOnce > 3:
		return errors.New("run between 1 and 3 jobs at once")
	case r.PerWeek < 1 || r.PerWeek > 20:
		return errors.New("run between 1 and 20 jobs a week")
	case r.Minutes < 5 || r.Minutes > 120:
		return errors.New("a job works between 5 minutes and 2 hours")
	}
	return nil
}

// checkBacklogJob validates a job and tidies its text.
func checkBacklogJob(ctx context.Context, j *BacklogJob) error {
	j.Name, j.Prompt = strings.TrimSpace(j.Name), strings.TrimSpace(j.Prompt)
	switch {
	case j.Name == "" || strings.ContainsAny(j.Name, "\r\n"):
		return errors.New("give the job a name of one line")
	case utf8.RuneCountInString(j.Name) > scheduleNameLimit:
		return fmt.Errorf("a job's name is limited to %d characters", scheduleNameLimit)
	case j.Prompt == "":
		return errors.New("write what the agent should do")
	case len(j.Prompt) > promptTextLimit:
		return errors.New("a job's text is limited to 20,000 characters")
	case j.Tool != "claude" && j.Tool != "codex":
		return errors.New("choose Codex or Claude Code")
	case j.Mode == modeAuto || !validMode(j.Tool, j.Mode):
		return errors.New("a job runs in Plan mode, the agent's default mode or Auto-edit")
	}
	root, err := repoRoot(ctx, j.Project)
	if err != nil {
		return err
	}
	j.Project = root
	return nil
}

// backlog keeps the rule, the jobs and the summary, and starts the jobs.
type backlog struct {
	mu    sync.Mutex
	path  string
	state Backlog
	now   func() time.Time
	// nextRead is when an agent's usage is read again.
	nextRead map[string]time.Time
	// startMu keeps two starts from passing the limit together.
	startMu sync.Mutex
	// usage reads an agent's limits afresh, without starting a turn.
	usage func(ctx context.Context, tool string) AgentUsage
	// spending says why the user's own spending limits hold an agent back.
	spending func(ctx context.Context, tool string) error
	// start runs a job and returns its conversation.
	start func(ctx context.Context, job BacklogJob, rule BacklogRule, run string) (string, error)
	// result reads how a job's conversation ended; false while it works.
	result func(ctx context.Context, run BacklogRun) (BacklogRun, bool)
}

func newBacklog(path string, now func() time.Time) *backlog {
	return &backlog{path: path, now: now, nextRead: map[string]time.Time{}, state: Backlog{Rule: defaultBacklogRule(), Jobs: []BacklogJob{}, Holds: []BacklogHold{}, Runs: []BacklogRun{}}}
}

func (b *backlog) load() error {
	data, err := os.ReadFile(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	state := b.state
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("the backlog could not be read: %w", err)
	}
	if err := checkBacklogRule(state.Rule); err != nil {
		return fmt.Errorf("the backlog's saved rule is not valid: %w", err)
	}
	b.mu.Lock()
	b.state = state
	b.mu.Unlock()
	return nil
}

// save writes the backlog; the caller holds mu.
func (b *backlog) save() error { return writeJSON(b.path, b.state) }

func (b *backlog) view() Backlog {
	b.mu.Lock()
	defer b.mu.Unlock()
	view := b.state
	view.Jobs = append([]BacklogJob{}, b.state.Jobs...)
	view.Holds = append([]BacklogHold{}, b.state.Holds...)
	view.Runs = append([]BacklogRun{}, b.state.Runs...)
	return view
}

func (b *backlog) find(id string) int {
	for i := range b.state.Jobs {
		if b.state.Jobs[i].ID == id {
			return i
		}
	}
	return -1
}

// waiting counts the jobs that may still start on their own.
func (b *backlog) waiting() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.state.Rule.Enabled {
		return 0
	}
	count := 0
	for _, job := range b.state.Jobs {
		if !job.Done {
			count++
		}
	}
	return count
}

func (b *backlog) setRule(rule BacklogRule) error {
	if err := checkBacklogRule(rule); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state.Rule = rule
	b.state.Holds = []BacklogHold{}
	b.nextRead = map[string]time.Time{}
	return b.save()
}

// put adds a job at the end, or changes one. A changed job waits to run again.
func (b *backlog) put(job BacklogJob) (BacklogJob, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	saved := BacklogJob{ID: job.ID, Name: job.Name, Project: job.Project, Tool: job.Tool, Prompt: job.Prompt, Mode: job.Mode, Weekly: job.Weekly}
	if i := b.find(job.ID); job.ID != "" && i >= 0 {
		b.state.Jobs[i] = saved
	} else {
		if len(b.state.Jobs) >= backlogJobLimit {
			return BacklogJob{}, fmt.Errorf("keep at most %d jobs", backlogJobLimit)
		}
		saved.ID = uuid.NewString()
		b.state.Jobs = append(b.state.Jobs, saved)
	}
	delete(b.nextRead, saved.Tool)
	return saved, b.save()
}

func (b *backlog) remove(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.find(id)
	if i < 0 {
		return errors.New("that job no longer exists")
	}
	b.state.Jobs = append(b.state.Jobs[:i], b.state.Jobs[i+1:]...)
	return b.save()
}

// move puts a job at a place in the list, from 0.
func (b *backlog) move(id string, to int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.find(id)
	if i < 0 {
		return errors.New("that job no longer exists")
	}
	to = max(0, min(to, len(b.state.Jobs)-1))
	job := b.state.Jobs[i]
	jobs := append([]BacklogJob{}, b.state.Jobs[:i]...)
	jobs = append(jobs, b.state.Jobs[i+1:]...)
	jobs = append(jobs[:to], append([]BacklogJob{job}, jobs[to:]...)...)
	b.state.Jobs = jobs
	return b.save()
}

// sameReset says whether two times are the same weekly reset. Agents may
// report it a little differently on each read.
func sameReset(one, other string) bool {
	a, b := parseStamp(one), parseStamp(other)
	if a.IsZero() || b.IsZero() {
		return false
	}
	return a.Sub(b).Abs() < backlogSameReset
}

// leftover decides whether an agent's next job may start: it returns the
// weekly reset the job would run before, or why not. started is how many jobs
// ran before that reset already.
func leftover(rule BacklogRule, usage AgentUsage, now time.Time, started func(reset string) int) (string, error) {
	name := toolName(usage.Tool)
	if usage.Reason != "" {
		return "", fmt.Errorf("%s's usage can't be read, so nothing starts: %s", name, usage.Reason)
	}
	if usage.Blocked {
		return "", fmt.Errorf("%s says its plan limit is reached", name)
	}
	reset := ""
	for _, limit := range usage.Limits {
		if limit.Window != "weekly" {
			continue
		}
		at := parseStamp(limit.ResetsAt)
		if !at.After(now) {
			return "", fmt.Errorf("%s doesn't say when %s resets", name, limit.Label)
		}
		if from := at.Add(-time.Duration(rule.Hours) * time.Hour); now.Before(from) {
			return "", fmt.Errorf("%s: %s resets on %s; jobs start %s before", name, limit.Label, at.In(now.Location()).Format("Mon 2 Jan 15:04"), countOf(rule.Hours, "hour"))
		}
		if reset == "" {
			reset = limit.ResetsAt
		}
	}
	if reset == "" {
		return "", fmt.Errorf("%s reports no weekly limit for this sign-in", name)
	}
	count := started(reset)
	if count >= rule.PerWeek {
		return "", fmt.Errorf("%s already did %s before this reset, as many as you allow", name, countOf(count, "job"))
	}
	for _, limit := range usage.Limits {
		used := int(limit.Percent)
		if limit.Percent >= float64(rule.StopAt) {
			return "", fmt.Errorf("%s: %s is %d%% used, at or over your stop at %d%%", name, limit.Label, used, rule.StopAt)
		}
		// Once jobs run, only the stop counts: they use some of it themselves.
		if limit.Window == "weekly" && count == 0 && limit.Percent >= float64(rule.Below) {
			return "", fmt.Errorf("%s: %s is %d%% used; jobs start below %d%%", name, limit.Label, used, rule.Below)
		}
	}
	return reset, nil
}

// startedBefore counts an agent's jobs that ran on their own before a reset.
func (b *backlog) startedBefore(tool, reset string) int {
	count := 0
	for _, run := range b.state.Runs {
		if run.Tool == tool && sameReset(run.Window, reset) {
			count++
		}
	}
	return count
}

// next is the first job of an agent that has not run before a reset; an empty
// reset asks for any job that may still run.
func (b *backlog) next(tool, reset string) (BacklogJob, bool) {
	for _, job := range b.state.Jobs {
		if job.Tool == tool && !job.Done && !sameReset(job.Window, reset) {
			return job, true
		}
	}
	return BacklogJob{}, false
}

// hold records why an agent's jobs wait; "" clears it. The caller holds mu.
func (b *backlog) hold(tool, note string) {
	holds := []BacklogHold{}
	for _, hold := range b.state.Holds {
		if hold.Tool != tool {
			holds = append(holds, hold)
		}
	}
	if note != "" {
		holds = append(holds, BacklogHold{Tool: tool, At: b.now().Format(time.RFC3339), Note: note})
	}
	b.state.Holds = holds
}

// collect records how the jobs that ended went.
func (b *backlog) collect(ctx context.Context) {
	b.mu.Lock()
	open := []BacklogRun{}
	for _, run := range b.state.Runs {
		if run.EndedAt == "" {
			open = append(open, run)
		}
	}
	b.mu.Unlock()
	for _, run := range open {
		ended, over := b.result(ctx, run)
		if !over {
			continue
		}
		ended.EndedAt = b.now().Format(time.RFC3339)
		b.mu.Lock()
		for i := range b.state.Runs {
			if b.state.Runs[i].Chat == run.Chat {
				b.state.Runs[i] = ended
			}
		}
		// Look again soon: the next job may start.
		delete(b.nextRead, run.Tool)
		_ = b.save()
		b.mu.Unlock()
	}
}

// launch runs one job and records it. reset is empty when the user asked.
func (b *backlog) launch(ctx context.Context, job BacklogJob, reset string) (string, error) {
	b.mu.Lock()
	rule := b.state.Rule
	b.mu.Unlock()
	now := b.now()
	chat, err := b.start(ctx, job, rule, "Leftover usage "+now.Format("2 Jan"))
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.find(job.ID)
	if err != nil {
		if i >= 0 {
			b.state.Jobs[i].Note = "Not started: " + err.Error()
			// Don't try it again before this reset, so the next job may go,
			// unless it only has to wait for a free agent.
			if reset != "" && !errors.Is(err, errAgentsBusy) {
				b.state.Jobs[i].Window = reset
			}
		}
		_ = b.save()
		return "", err
	}
	if i >= 0 {
		b.state.Jobs[i].Note = ""
		if reset != "" {
			b.state.Jobs[i].Window, b.state.Jobs[i].Done = reset, !job.Weekly
		}
	}
	run := BacklogRun{Job: job.ID, Name: job.Name, Project: job.Project, Tool: job.Tool, Chat: chat, Window: reset, StartedAt: now.Format(time.RFC3339), Result: "running"}
	b.state.Runs = append([]BacklogRun{run}, b.state.Runs...)
	for len(b.state.Runs) > backlogRunLimit && b.state.Runs[len(b.state.Runs)-1].EndedAt != "" {
		b.state.Runs = b.state.Runs[:len(b.state.Runs)-1]
	}
	return chat, b.save()
}

func (b *backlog) working() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	count := 0
	for _, run := range b.state.Runs {
		if run.EndedAt == "" {
			count++
		}
	}
	return count
}

// tick records what ended and starts at most one job per agent, if the rule
// allows it.
func (b *backlog) tick(ctx context.Context) {
	b.collect(ctx)
	for _, tool := range usageTools {
		b.mu.Lock()
		rule, now := b.state.Rule, b.now()
		_, any := b.next(tool, "")
		due := rule.Enabled && any && !now.Before(b.nextRead[tool])
		if due {
			b.nextRead[tool] = now.Add(backlogReadEvery)
		}
		b.mu.Unlock()
		if !due {
			continue
		}
		b.startMu.Lock()
		b.startNext(ctx, tool, rule)
		b.startMu.Unlock()
	}
}

func (b *backlog) startNext(ctx context.Context, tool string, rule BacklogRule) {
	if b.working() >= rule.AtOnce {
		return
	}
	usage := b.usage(ctx, tool)
	usage.Tool = tool
	b.mu.Lock()
	reset, err := leftover(rule, usage, b.now(), func(reset string) int { return b.startedBefore(tool, reset) })
	b.mu.Unlock()
	if err == nil && b.spending != nil {
		err = b.spending(ctx, tool)
	}
	b.mu.Lock()
	job, found := b.next(tool, reset)
	switch {
	case err != nil:
		b.hold(tool, err.Error()+".")
	case !found:
		b.hold(tool, "Every "+toolName(tool)+" job already ran before this reset.")
	default:
		b.hold(tool, "")
	}
	_ = b.save()
	b.mu.Unlock()
	if err != nil || !found {
		return
	}
	if _, err := b.launch(ctx, job, reset); errors.Is(err, errAgentsBusy) {
		return
	}
	// Another job may fit beside this one, or replace one that can't start.
	b.mu.Lock()
	delete(b.nextRead, tool)
	b.mu.Unlock()
}

// runNow runs a job at the user's request, whatever the rule says.
func (b *backlog) runNow(ctx context.Context, id string) (string, error) {
	b.startMu.Lock()
	defer b.startMu.Unlock()
	b.mu.Lock()
	i := b.find(id)
	if i < 0 {
		b.mu.Unlock()
		return "", errors.New("that job no longer exists")
	}
	job := b.state.Jobs[i]
	for _, run := range b.state.Runs {
		if run.Job == id && run.EndedAt == "" {
			b.mu.Unlock()
			return "", errors.New("this job is still working")
		}
	}
	b.mu.Unlock()
	return b.launch(ctx, job, "")
}

// loop checks the backlog until ctx ends.
func (b *backlog) loop(ctx context.Context) {
	ticker := time.NewTicker(scheduleTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.tick(ctx)
		}
	}
}

// startBacklogJob opens a job's conversation in its own copy and sends its
// text, with nobody there to approve anything.
func (m *chatManager) startBacklogJob(ctx context.Context, job BacklogJob, rule BacklogRule, run string) (ChatState, error) {
	state, err := m.createCopy(ctx, job.Project, job.Tool, run)
	if err != nil {
		return ChatState{}, err
	}
	part := 1
	for _, other := range m.list() {
		if other.ID != state.ID && other.Copy != nil && other.Copy.Project == state.Copy.Project && other.Copy.Run == run && other.Limits != nil {
			part = max(part, other.Limits.Part+1)
		}
	}
	c, err := m.get(state.ID)
	if err != nil {
		return ChatState{}, err
	}
	c.mu.Lock()
	c.state.Title, c.state.Mode = job.Name, job.Mode
	c.state.Backlog = &BacklogLink{Job: job.ID, Name: job.Name}
	c.state.Limits = &PartLimits{Part: part, Minutes: rule.Minutes, Turns: backlogTurns}
	c.unattended = true
	c.change()
	c.mu.Unlock()
	if err := m.send(state.ID, job.Prompt+unattendedNote); err != nil {
		if undo := m.removeCopy(context.WithoutCancel(ctx), state.ID, true); undo != nil {
			err = fmt.Errorf("%w (its copy could not be removed: %v)", err, undo)
		}
		return ChatState{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneState(c.state), nil
}

// declineUnattended turns down a request while nobody is there, and notes it.
// It reports false when the user is there to answer.
func (c *chatSession) declineUnattended(view ChatApproval) bool {
	c.mu.Lock()
	unattended := c.unattended
	if unattended && c.state.Backlog != nil {
		c.state.Backlog.Declined++
	}
	c.mu.Unlock()
	if !unattended {
		return false
	}
	text := "Declined, as nobody was there to answer: " + view.Title
	switch {
	case view.Plan != "":
		text = "The agent's plan. Nobody was there to approve it, so it stayed in Plan mode.\n\n" + view.Plan
	case len(view.Questions) > 0:
		asked := []string{}
		for _, q := range view.Questions {
			asked = append(asked, "- "+q.Text)
		}
		text = "The agent asked, and nobody was there to answer:\n" + strings.Join(asked, "\n")
	case view.Detail != "":
		fence := "```"
		for strings.Contains(view.Detail, fence) {
			fence += "`"
		}
		text += "\n\n" + fence + "\n" + shorten(view.Detail, 4000) + "\n" + fence
	}
	c.message(ChatMessage{ID: "declined/" + uuid.NewString(), Role: "system", Kind: "text", Text: text}, false)
	return true
}

// backlogResult reads how a job went from its conversation and its copy.
func (m *chatManager) backlogResult(ctx context.Context, run BacklogRun) (BacklogRun, bool) {
	c, err := m.get(run.Chat)
	if err != nil {
		run.Result, run.Note = "stopped", "Its conversation is gone."
		return run, true
	}
	c.mu.Lock()
	state := cloneState(c.state)
	c.mu.Unlock()
	if busyChat(state.Status) {
		return run, false
	}
	switch state.Status {
	case "error":
		run.Result, run.Note = "failed", state.Error
	case "stopped":
		run.Result, run.Note = "stopped", state.Error
	default:
		run.Result = "finished"
	}
	if state.Backlog != nil {
		run.Declined = state.Backlog.Declined
	}
	run.Reply = clip(lastReply(state.Messages), backlogReply)
	if state.Copy == nil {
		return run, true
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	notes := []string{}
	if run.Note != "" {
		notes = append(notes, run.Note)
	}
	if _, err := os.Stat(state.Copy.Worktree); err != nil {
		notes = append(notes, "Its copy was removed.")
	} else if _, files, err := patchFrom(ctx, state.Copy.Worktree, state.Copy.Base); err != nil {
		notes = append(notes, "Its changes could not be read: "+err.Error())
	} else {
		run.Files = len(files)
		if head, err := gitRun(ctx, state.Copy.Worktree, "rev-parse", "HEAD"); err == nil && head != state.Copy.Base {
			notes = append(notes, "The agent made commits in its copy, on "+state.Copy.Branch+".")
		}
	}
	run.Note = strings.Join(notes, " ")
	return run, true
}

func (a *Workspace) backlogReady() error {
	if err := a.chatReady(); err != nil {
		return err
	}
	if a.backlog == nil {
		return errors.New("the backlog is starting")
	}
	return a.backlogError
}

// openBacklog prepares the backlog in the data folder.
func (a *Workspace) openBacklog(dataDir string) {
	a.backlog = newBacklog(filepath.Join(dataDir, "desktop-backlog.json"), time.Now)
	a.backlog.usage = func(ctx context.Context, tool string) AgentUsage { return a.chats.agentUsage(ctx, tool, true) }
	a.backlog.spending = a.chats.spendingHold
	a.backlog.result = a.chats.backlogResult
	a.backlog.start = func(ctx context.Context, job BacklogJob, rule BacklogRule, run string) (string, error) {
		if err := a.checkAgent(job.Tool, job.Project); err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		state, err := a.chats.startBacklogJob(ctx, job, rule, run)
		if err != nil {
			return "", err
		}
		if a.emit != nil {
			a.emit("schedule:started", state)
		}
		return state.ID, nil
	}
	a.backlogError = a.backlog.load()
}

// Backlog is the rule, the jobs, why they wait and what ran.
func (a *Workspace) Backlog() (Backlog, error) {
	if err := a.backlogReady(); err != nil {
		return Backlog{}, err
	}
	a.backlog.collect(a.ctx)
	return a.backlog.view(), nil
}

// SetBacklogRule saves when jobs may start, and turns the backlog on or off.
func (a *Workspace) SetBacklogRule(rule BacklogRule) error {
	if err := a.backlogReady(); err != nil {
		return err
	}
	return a.backlog.setRule(rule)
}

// SaveBacklogJob adds a job at the end of the list or changes one, which then
// waits to run again.
func (a *Workspace) SaveBacklogJob(job BacklogJob) (BacklogJob, error) {
	if err := a.backlogReady(); err != nil {
		return BacklogJob{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	if err := checkBacklogJob(ctx, &job); err != nil {
		return BacklogJob{}, err
	}
	return a.backlog.put(job)
}

// MoveBacklogJob puts a job at a place in the list, from 0.
func (a *Workspace) MoveBacklogJob(id string, to int) error {
	if err := a.backlogReady(); err != nil {
		return err
	}
	return a.backlog.move(id, to)
}

// DeleteBacklogJob removes a job. Conversations it opened stay.
func (a *Workspace) DeleteBacklogJob(id string) error {
	if err := a.backlogReady(); err != nil {
		return err
	}
	return a.backlog.remove(id)
}

// RunBacklogJob runs a job now, as it would run on its own.
func (a *Workspace) RunBacklogJob(id string) (ChatState, error) {
	if err := a.backlogReady(); err != nil {
		return ChatState{}, err
	}
	chat, err := a.backlog.runNow(a.ctx, id)
	if err != nil {
		return ChatState{}, err
	}
	update, err := a.chats.read(chat)
	if err != nil {
		return ChatState{}, err
	}
	return *update.State, nil
}
