package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Starting a usage window before work. A plan's 5-hour window starts with
// the first message and resets five hours later. When one starts a while
// before the user sits down, it resets partway through their session, so one
// sitting can use nearly two windows. For each agent, ais can send one small
// message a set time before the user usually starts, from the machine's
// daemon on that machine's clock, only when no window is running.
//
// The message goes to the cheapest model, in no project, with no tools or MCP
// servers, and the agent does not save it as a session. It opens no
// conversation and shows no notification. Spending limits hold it as they
// hold scheduled tasks. Like a scheduled task, a time that passes while ais
// isn't running, or that it can't reach within the grace period, is recorded
// as missed and never made up.

const (
	// warmupLead is how long before the usual start the message is sent, so
	// the window resets two and a half hours into the session.
	warmupLead = 150 * time.Minute
	// warmupWindow is the length of a session window.
	warmupWindow = 5 * time.Hour
	// warmupSlack separates a window that is running from an idle one: with
	// nothing used, Codex reports a reset a full window from when it is read.
	warmupSlack = 2 * time.Minute
	// warmupPrompt is all the message says.
	warmupPrompt = "Reply with the single word OK."
	// warmupClaudeModel is Claude Code's alias for its smallest model.
	warmupClaudeModel = "haiku"
)

// warmupPingLimit bounds one message; tests shorten it.
var warmupPingLimit = 2 * time.Minute

// WarmupAgent is one agent's setting and what came of it.
type WarmupAgent struct {
	Enabled bool `json:"enabled"`
	// Start is when the user usually starts, HH:MM on the machine's clock.
	Start string `json:"start"`
	// Days is daily, weekdays, or one weekday: mon, tue … sun.
	Days string `json:"days"`
	// Since is when it was last turned on or changed. Times before it are
	// not considered.
	Since string `json:"since,omitempty"`
	// LastAt is the time last considered, and LastResult what came of it:
	// sent, skipped, held, failed or missed, with LastNote saying why.
	LastAt     string `json:"lastAt,omitempty"`
	LastResult string `json:"lastResult,omitempty"`
	LastNote   string `json:"lastNote,omitempty"`
	// Next is when the next message goes, while on. Worked out on each read.
	Next string `json:"next,omitempty"`
	// Sending is set while a message is on its way.
	Sending bool `json:"sending,omitempty"`
}

// UsageWarmup is the setting for each agent.
type UsageWarmup struct {
	Claude WarmupAgent `json:"claude"`
	Codex  WarmupAgent `json:"codex"`
}

func defaultWarmupAgent() WarmupAgent { return WarmupAgent{Start: "09:00", Days: "weekdays"} }

// nextWarmup is the first time a message is due strictly after after: the
// lead before the first usual start that leaves room for it.
func nextWarmup(a WarmupAgent, after time.Time) time.Time {
	start := nextRun(Schedule{Time: a.Start, Days: a.Days}, after.Add(warmupLead))
	if start.IsZero() {
		return time.Time{}
	}
	return start.Add(-warmupLead)
}

// sessionLimit is the agent's 5-hour window, if it reports one.
func sessionLimit(usage AgentUsage) (UsageLimit, bool) {
	for _, limit := range usage.Limits {
		if limit.Window == "session" {
			return limit, true
		}
	}
	return UsageLimit{}, false
}

// windowRunning says whether a session window was running at the time the
// usage was read, and when it resets. An idle window has nothing used and
// either no reset or one a full window from the read, as Codex reports it.
func windowRunning(limit UsageLimit, at time.Time) (time.Time, bool) {
	resets := parseStamp(limit.ResetsAt)
	if resets.IsZero() {
		return time.Time{}, limit.Percent > 0
	}
	if !resets.After(at) {
		return time.Time{}, false
	}
	if limit.Percent > 0 {
		return resets, true
	}
	return resets, resets.Before(at.Add(warmupWindow - warmupSlack))
}

// warmup keeps the setting and sends the messages when due.
type warmup struct {
	mu       sync.Mutex
	path     string
	settings UsageWarmup
	// started is when ais started; a time before it was missed.
	started time.Time
	now     func() time.Time
	sending map[string]bool
	// usage reads an agent's limits afresh, without starting a turn.
	usage func(ctx context.Context, tool string) AgentUsage
	// hold says why a due message should not be sent, such as a spending
	// limit; it is not asked when the user sends one.
	hold func(ctx context.Context, tool string) error
	// ping sends the message.
	ping func(ctx context.Context, tool string) error
	ctx  context.Context
	wg   sync.WaitGroup
}

func newWarmup(ctx context.Context, path string, now func() time.Time) *warmup {
	return &warmup{
		path:     path,
		settings: UsageWarmup{Claude: defaultWarmupAgent(), Codex: defaultWarmupAgent()},
		started:  now(),
		now:      now,
		sending:  map[string]bool{},
		ctx:      ctx,
	}
}

func (w *warmup) agent(tool string) (*WarmupAgent, error) {
	switch tool {
	case "claude":
		return &w.settings.Claude, nil
	case "codex":
		return &w.settings.Codex, nil
	}
	return nil, errors.New("choose Codex or Claude Code")
}

func (w *warmup) load() error {
	data, err := os.ReadFile(w.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	settings := UsageWarmup{Claude: defaultWarmupAgent(), Codex: defaultWarmupAgent()}
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("the usage window setting could not be read: %w", err)
	}
	for _, a := range []*WarmupAgent{&settings.Claude, &settings.Codex} {
		if checkWarmup(a) != nil {
			*a = defaultWarmupAgent()
		}
	}
	w.mu.Lock()
	w.settings = settings
	w.mu.Unlock()
	return nil
}

// save writes the setting; the caller holds mu.
func (w *warmup) save() error {
	settings := w.settings
	settings.Claude.Next, settings.Codex.Next = "", ""
	settings.Claude.Sending, settings.Codex.Sending = false, false
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(w.path), ".warmup-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), w.path)
}

func checkWarmup(a *WarmupAgent) error {
	if _, day := weekdays[a.Days]; !day && a.Days != "daily" && a.Days != "weekdays" {
		return errors.New("choose every day, weekdays, or one day of the week")
	}
	_, _, err := scheduleClock(a.Start)
	return err
}

// view is the setting with each agent's next message.
func (w *warmup) view() UsageWarmup {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	settings := w.settings
	for tool, a := range map[string]*WarmupAgent{"claude": &settings.Claude, "codex": &settings.Codex} {
		a.Next, a.Sending = "", w.sending[tool]
		if !a.Enabled {
			continue
		}
		after := now
		if since := parseStamp(a.Since); since.After(after) {
			after = since
		}
		if next := nextWarmup(*a, after); !next.IsZero() {
			a.Next = next.Format(time.RFC3339)
		}
	}
	return settings
}

// enabled counts the agents that are switched on.
func (w *warmup) enabled() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	count := 0
	for _, a := range []WarmupAgent{w.settings.Claude, w.settings.Codex} {
		if a.Enabled {
			count++
		}
	}
	return count
}

// put changes an agent's setting. Turning it on or changing it while on
// counts from now, so it does not send for a time already passed.
func (w *warmup) put(tool string, change WarmupAgent) (WarmupAgent, error) {
	if err := checkWarmup(&change); err != nil {
		return WarmupAgent{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	a, err := w.agent(tool)
	if err != nil {
		return WarmupAgent{}, err
	}
	changed := change.Enabled != a.Enabled || change.Start != a.Start || change.Days != a.Days
	a.Enabled, a.Start, a.Days = change.Enabled, change.Start, change.Days
	if a.Enabled && changed {
		a.Since = w.now().Format(time.RFC3339)
	}
	if err := w.save(); err != nil {
		return WarmupAgent{}, err
	}
	return *a, nil
}

// record notes what came of a time; the caller holds mu.
func (w *warmup) record(tool string, at time.Time, result, note string) {
	a, err := w.agent(tool)
	if err != nil {
		return
	}
	a.LastAt, a.LastResult, a.LastNote = at.Format(time.RFC3339), result, note
}

// attempt decides and sends one message. A due message is held by spending
// limits and skipped when a window is running; one the user sends is not.
func (w *warmup) attempt(ctx context.Context, tool string, due bool) (result, note string) {
	if due {
		usage := w.usage(ctx, tool)
		if usage.Reason == "" {
			limit, found := sessionLimit(usage)
			if !found {
				return "skipped", toolName(tool) + " reports no 5-hour window for this sign-in."
			}
			at := parseStamp(usage.ReadAt)
			if at.IsZero() {
				at = w.now()
			}
			if resets, running := windowRunning(limit, at); running {
				if resets.IsZero() {
					return "skipped", "A 5-hour window was already running."
				}
				return "skipped", "A 5-hour window was already running; it resets at " + resets.In(w.now().Location()).Format("15:04") + "."
			}
		}
		if err := w.hold(ctx, tool); err != nil {
			return "held", "Held: " + err.Error() + "."
		}
	}
	if err := w.ping(ctx, tool); err != nil {
		return "failed", "Not sent: " + err.Error()
	}
	return "sent", ""
}

// send runs one message for a time and records it. It refuses when one is
// already on its way for the agent.
func (w *warmup) send(tool string, at time.Time, due bool) (WarmupAgent, error) {
	w.mu.Lock()
	if _, err := w.agent(tool); err != nil {
		w.mu.Unlock()
		return WarmupAgent{}, err
	}
	if w.sending[tool] {
		w.mu.Unlock()
		return WarmupAgent{}, fmt.Errorf("a message to %s is already on its way", toolName(tool))
	}
	w.sending[tool] = true
	w.mu.Unlock()
	ctx, cancel := context.WithTimeout(w.ctx, usageReadLimit+warmupPingLimit+10*time.Second)
	defer cancel()
	result, note := w.attempt(ctx, tool, due)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.sending, tool)
	w.record(tool, at, result, note)
	err := w.save()
	a, _ := w.agent(tool)
	return *a, err
}

// sendNow sends a message at once, on or off, and waits for it.
func (w *warmup) sendNow(tool string) (WarmupAgent, error) {
	a, err := w.send(tool, w.now(), false)
	if err == nil && a.LastResult == "failed" {
		err = errors.New(strings.TrimPrefix(a.LastNote, "Not sent: "))
	}
	return a, err
}

// tick sends the messages that are due and records the ones that were missed.
func (w *warmup) tick() {
	w.mu.Lock()
	now := w.now()
	type due struct {
		tool string
		at   time.Time
	}
	sends := []due{}
	changed := false
	for _, tool := range usageTools {
		a, _ := w.agent(tool)
		if !a.Enabled || w.sending[tool] {
			continue
		}
		after := parseStamp(a.Since)
		if last := parseStamp(a.LastAt); last.After(after) {
			after = last
		}
		at := nextWarmup(*a, after)
		if at.IsZero() || at.After(now) {
			continue
		}
		// Only the latest time that has passed counts; earlier ones are gone.
		for n := 0; n < 400; n++ {
			next := nextWarmup(*a, at)
			if next.IsZero() || next.After(now) {
				break
			}
			at = next
		}
		switch {
		case at.Before(w.started):
			w.record(tool, at, "missed", "ais was not running.")
			changed = true
		case now.Sub(at) > scheduleGrace:
			w.record(tool, at, "missed", "ais could not send it on time, for example while the machine was asleep.")
			changed = true
		default:
			sends = append(sends, due{tool, at})
		}
	}
	if changed {
		_ = w.save()
	}
	w.mu.Unlock()
	for _, s := range sends {
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			_, _ = w.send(s.tool, s.at, true)
		}()
	}
}

// loop checks the setting until ctx ends, then waits for messages on their way.
func (w *warmup) loop(ctx context.Context) {
	ticker := time.NewTicker(scheduleTick)
	defer ticker.Stop()
	defer w.wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.tick()
		}
	}
}

// warmupArgs send the message: the smallest model or a quick answer, no
// tools or MCP servers, and no saved session.
func warmupArgs(tool string) []string {
	if tool == "claude" {
		return []string{"-p", warmupPrompt, "--model", warmupClaudeModel, "--no-session-persistence", "--output-format", "json",
			"--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--disable-slash-commands"}
	}
	return []string{"exec", "--ephemeral", "--skip-git-repo-check", "--sandbox", "read-only", "--color", "never", warmupPrompt}
}

// sendWarmup sends the message to an agent outside any project and waits
// for its answer.
func (m *chatManager) sendWarmup(ctx context.Context, tool string) error {
	ctx, cancel := context.WithTimeout(ctx, warmupPingLimit)
	defer cancel()
	cmd := m.command(tool, warmupArgs(tool)...)
	// Not a project: no project settings or hooks apply.
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr tailWriter
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is not installed", toolName(tool))
		}
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	err := cmd.Wait()
	stop()
	if ctx.Err() != nil {
		return fmt.Errorf("%s did not answer within %s", toolName(tool), warmupPingLimit)
	}
	if tool == "claude" {
		var answer struct {
			IsError bool   `json:"is_error"`
			Result  string `json:"result"`
		}
		if json.Unmarshal([]byte(stdout.String()), &answer) == nil && answer.IsError {
			return errors.New(shorten(answer.Result, 300))
		}
	}
	if err != nil {
		detail := stderr.String()
		if detail == "" {
			detail = stdout.String()
		}
		if detail == "" {
			detail = err.Error()
		}
		return errors.New(shorten(lastLine(detail), 300))
	}
	// A new read should see the window that just started.
	m.forgetUsage(tool)
	return nil
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// forgetUsage drops a cached read, so the next one asks the agent.
func (m *chatManager) forgetUsage(tool string) {
	m.mu.Lock()
	cache := m.usage[tool]
	m.mu.Unlock()
	if cache == nil {
		return
	}
	cache.gate <- struct{}{}
	cache.at = time.Time{}
	<-cache.gate
}

func (a *Workspace) warmupReady() error {
	if err := a.chatReady(); err != nil {
		return err
	}
	if a.warmup == nil {
		return errors.New("the usage window setting is starting")
	}
	return a.warmupError
}

// UsageWarmup returns each agent's setting for starting a usage window
// before work, with its next message and what came of the last one.
func (a *Workspace) UsageWarmup() (UsageWarmup, error) {
	if err := a.warmupReady(); err != nil {
		return UsageWarmup{}, err
	}
	return a.warmup.view(), nil
}

// SaveUsageWarmup changes an agent's setting: on or off, when the user
// usually starts, and on which days.
func (a *Workspace) SaveUsageWarmup(tool string, change WarmupAgent) (WarmupAgent, error) {
	if err := a.warmupReady(); err != nil {
		return WarmupAgent{}, err
	}
	return a.warmup.put(tool, change)
}

// SendUsageWarmup sends the message to an agent now, on or off, whether or
// not a window is running, and returns what came of it.
func (a *Workspace) SendUsageWarmup(tool string) (WarmupAgent, error) {
	if err := a.warmupReady(); err != nil {
		return WarmupAgent{}, err
	}
	return a.warmup.sendNow(tool)
}
