package workspace

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// A parallel run is bounded when it starts: how many of its parts work at
// once, and how long and how many turns each part may take. ais enforces the
// bounds itself, so they hold with the window closed. Parts beyond the agent
// limit wait with their task and start, in order, as others finish. A part
// that reaches its time limit is stopped; one that has used its turns takes
// no more messages until the user lifts its limits. Agents' approvals still
// come to the user.

// RunLimits are the bounds chosen for a run. Zero means no limit.
type RunLimits struct {
	// Agents is how many parts work at once.
	Agents int `json:"agents"`
	// Minutes is each part's working time, across its turns.
	Minutes int `json:"minutes"`
	// Turns is how many messages each part takes, its task included.
	Turns int `json:"turns"`
}

// PartLimits are one part's bounds and what it has used of them.
type PartLimits struct {
	// Part is the part's place in the run, from 1; waiting parts start in
	// this order.
	Part    int `json:"part"`
	Agents  int `json:"agents,omitempty"`
	Minutes int `json:"minutes,omitempty"`
	Turns   int `json:"turns,omitempty"`
	// Worked is the working time used, in milliseconds.
	Worked int64 `json:"worked,omitempty"`
	// Sent counts the messages the part has taken.
	Sent int `json:"sent,omitempty"`
	// Waiting holds the part's task while it waits for a free agent.
	Waiting string `json:"waiting,omitempty"`
	// TimedOut is set when the part was stopped at its time limit.
	TimedOut bool `json:"timedOut,omitempty"`
	// Held says why a waiting part was not started when an agent became
	// free, such as a spending limit; see spending.go.
	Held string `json:"held,omitempty"`
}

// RunStart answers StartParallelRun: the parts that were created, and what went
// wrong, if anything, after the first one.
type RunStart struct {
	Chats   []ChatState `json:"chats"`
	Problem string      `json:"problem,omitempty"`
}

const (
	maxRunMinutes = 8 * 60
	maxRunTurns   = 20
)

func countOf(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// checkLimits refuses bounds outside what ais allows.
func checkLimits(limits RunLimits) error {
	switch {
	case limits.Agents < 0 || limits.Agents > maxParts:
		return fmt.Errorf("agents at once is between 1 and %d, or all", maxParts)
	case limits.Minutes < 0 || limits.Minutes > maxRunMinutes:
		return fmt.Errorf("time per part is at most %d minutes, or no limit", maxRunMinutes)
	case limits.Turns < 0 || limits.Turns > maxRunTurns:
		return fmt.Errorf("turns per part is at most %d, or no limit", maxRunTurns)
	}
	return nil
}

// runTasks trims a run's tasks and drops empty ones.
func runTasks(tasks []string) ([]string, error) {
	written := []string{}
	for _, task := range tasks {
		if task = strings.TrimSpace(task); task != "" {
			written = append(written, task)
		}
	}
	switch {
	case len(written) == 0:
		return nil, errors.New("write at least one task")
	case len(written) > maxParts:
		return nil, fmt.Errorf("a run has at most %d tasks", maxParts)
	}
	return written, nil
}

// limitReached says why a part takes no new message, if it doesn't.
func (m *chatManager) limitReached(limits *PartLimits) error {
	if limits == nil {
		return nil
	}
	if limits.Waiting != "" {
		return errors.New("this part is waiting for a free agent; it starts when another part of the run finishes")
	}
	if limits.Turns > 0 && limits.Sent >= limits.Turns {
		return fmt.Errorf("this part has used its %s; lift its limits in the run's summary to send more", countOf(limits.Turns, "turn"))
	}
	if limits.Minutes > 0 && time.Duration(limits.Worked)*time.Millisecond >= time.Duration(limits.Minutes)*m.minute {
		return fmt.Errorf("this part has used its %s; lift its limits in the run's summary to send more", countOf(limits.Minutes, "minute"))
	}
	return nil
}

// timeLeft is how long a limited part's next turn may work; 0 is no limit.
func (m *chatManager) timeLeft(limits *PartLimits) time.Duration {
	if limits == nil || limits.Minutes <= 0 {
		return 0
	}
	left := time.Duration(limits.Minutes)*m.minute - time.Duration(limits.Worked)*time.Millisecond
	if left <= 0 {
		return time.Millisecond
	}
	return left
}

// startRun creates a copy for every task, gives each its limits and task, and
// starts as many as the agent limit allows. The rest wait.
func (m *chatManager) startRun(ctx context.Context, project, tool, run string, tasks []string, limits RunLimits) (RunStart, error) {
	return m.startRunAs(ctx, project, tool, run, tasks, limits, modeDefault, "")
}

// startRunAs is startRun with the parts' permission mode and the scheduled
// task that starts them, if any.
func (m *chatManager) startRunAs(ctx context.Context, project, tool, run string, tasks []string, limits RunLimits, mode, schedule string) (RunStart, error) {
	result := RunStart{Chats: []ChatState{}}
	root := ""
	for i, task := range tasks {
		state, err := m.createCopy(ctx, project, tool, run)
		if err != nil {
			if i == 0 {
				return RunStart{}, err
			}
			result.Problem = fmt.Sprintf("Created %d of %d parts. Part %d could not be created: %v", i, len(tasks), i+1, err)
			break
		}
		root = state.Copy.Project
		c, err := m.get(state.ID)
		if err != nil {
			return RunStart{}, err
		}
		c.mu.Lock()
		c.state.Title = shorten(strings.ReplaceAll(task, "\n", " "), 80)
		c.state.Mode, c.state.Schedule = mode, schedule
		c.state.Limits = &PartLimits{Part: i + 1, Agents: limits.Agents, Minutes: limits.Minutes, Turns: limits.Turns, Waiting: task}
		c.change()
		c.mu.Unlock()
		m.saveOrWarn(c)
		result.Chats = append(result.Chats, state)
	}
	if err := m.startWaiting(root, run, false); err != nil && result.Problem == "" {
		result.Problem = err.Error()
	}
	for i, chat := range result.Chats {
		if update, err := m.read(chat.ID); err == nil && update.State != nil {
			result.Chats[i] = *update.State
		}
	}
	return result, nil
}

// startWaiting starts a run's waiting parts, in order, while fewer than its
// agent limit are working. It stops at the first part that can't start, which
// keeps waiting. When ais starts them on its own (auto), a spending limit
// holds them, and each waiting part says why.
func (m *chatManager) startWaiting(project, run string, auto bool) error {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	type waiting struct {
		c    *chatSession
		part int
	}
	queue := []waiting{}
	working, agents := 0, 0
	tool := ""
	m.mu.Lock()
	for _, c := range m.items {
		c.mu.Lock()
		s := c.state
		if s.Copy != nil && s.Copy.Project == project && s.Copy.Run == run && s.Limits != nil {
			if busyChat(s.Status) {
				working++
			}
			if s.Limits.Waiting != "" && !s.Closed {
				queue = append(queue, waiting{c, s.Limits.Part})
			}
			agents = s.Limits.Agents
			tool = s.Tool
		}
		c.mu.Unlock()
	}
	m.mu.Unlock()
	sort.Slice(queue, func(i, j int) bool { return queue[i].part < queue[j].part })
	held := ""
	if auto && len(queue) > 0 && (agents == 0 || working < agents) {
		if err := m.spendingHold(context.Background(), tool); err != nil {
			held = err.Error()
		}
	}
	for _, next := range queue {
		next.c.mu.Lock()
		if next.c.state.Limits != nil && next.c.state.Limits.Held != held {
			next.c.state.Limits.Held = held
			next.c.change()
		}
		next.c.mu.Unlock()
	}
	if held != "" {
		for _, next := range queue {
			m.saveOrWarn(next.c)
		}
		return errors.New(held)
	}
	for _, next := range queue {
		if agents > 0 && working >= agents {
			return nil
		}
		next.c.mu.Lock()
		if next.c.state.Limits == nil || next.c.state.Limits.Waiting == "" {
			next.c.mu.Unlock()
			continue
		}
		task, id := next.c.state.Limits.Waiting, next.c.state.ID
		next.c.state.Limits.Waiting = ""
		next.c.mu.Unlock()
		if err := m.send(id, task); err != nil {
			next.c.mu.Lock()
			if next.c.state.Limits != nil {
				next.c.state.Limits.Waiting = task
			}
			next.c.change()
			next.c.mu.Unlock()
			m.saveOrWarn(next.c)
			return fmt.Errorf("part %d is waiting: %w", next.part, err)
		}
		working++
	}
	return nil
}

// startWaitingFor starts the waiting parts of the run a part belongs to.
func (m *chatManager) startWaitingFor(id string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	work, limits := c.state.Copy, c.state.Limits
	c.mu.Unlock()
	if work == nil || work.Run == "" || limits == nil {
		return errors.New("this conversation is not part of a run with limits")
	}
	return m.startWaiting(work.Project, work.Run, false)
}

// liftLimits removes a part's time and turn limits; what it used is kept.
func (m *chatManager) liftLimits(id string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	limits := c.state.Limits
	if limits == nil {
		c.mu.Unlock()
		return errors.New("this conversation has no limits")
	}
	limits.Minutes, limits.Turns, limits.TimedOut = 0, 0, false
	if c.state.Status == "stopped" && strings.Contains(c.state.Error, "-minute limit") {
		c.state.Error = "Limits lifted. Send a message to continue."
	}
	c.change()
	c.mu.Unlock()
	return m.save(c)
}

// StartParallelRun starts a parallel run: one part per task, each in its own copy of
// the project, within the limits chosen. Parts beyond the agent limit wait.
func (a *Workspace) StartParallelRun(project, tool, run string, tasks []string, limits RunLimits) (RunStart, error) {
	name, err := runName(run)
	if err != nil {
		return RunStart{}, err
	}
	written, err := runTasks(tasks)
	if err != nil {
		return RunStart{}, err
	}
	if err := checkLimits(limits); err != nil {
		return RunStart{}, err
	}
	if err := a.chatReady(); err != nil {
		return RunStart{}, err
	}
	if err := a.checkAgent(tool, project); err != nil {
		return RunStart{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return a.chats.startRun(ctx, project, tool, name, written, limits)
}

// StartWaitingParts starts the waiting parts of a part's run, as the agent
// limit allows; for when nothing in the run is working, such as after ais
// restarted.
func (a *Workspace) StartWaitingParts(chatID string) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	return a.chats.startWaitingFor(chatID)
}

// LiftPartLimits removes a part's time and turn limits.
func (a *Workspace) LiftPartLimits(chatID string) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	return a.chats.liftLimits(chatID)
}
