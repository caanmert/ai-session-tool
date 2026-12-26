// Package workspace is the desktop app's backend: sessions, conversations
// with the agents, git, review, copies, runs, schedules and terminals on one
// machine. It has no window. The desktop app calls it through a Dispatcher.
package workspace

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/caanmert/ai-session-tool/internal/application"
	"github.com/caanmert/ai-session-tool/internal/index"
	"github.com/caanmert/ai-session-tool/internal/meta"
	"github.com/caanmert/ai-session-tool/internal/runner"
)

// Workspace serves one machine's sessions and conversations. Its exported
// methods are what the Dispatcher offers; helpers for the window around it
// are functions (see shell.go), so the Dispatcher never offers them.
type Workspace struct {
	ctx          context.Context
	cancel       context.CancelFunc
	service      *application.Service
	startupError error
	terminals    *terminals
	chats        *chatManager
	chatError    error
	runs         *runner.Manager
	// promptsPath holds the saved prompts; see prompts.go.
	promptsPath string
	// spendingPath holds the spending limits; see spending.go.
	spendingPath  string
	spendingError error
	// schedules runs scheduled tasks while the workspace is open; see schedules.go.
	schedules     *scheduler
	scheduleError error
	stopSchedules context.CancelFunc
	// warmup starts a usage window before work; see warmup.go.
	warmup      *warmup
	warmupError error
	// backlog spends leftover weekly usage; see backlog.go.
	backlog      *backlog
	backlogError error
	// emit sends an event to whoever shows the workspace; replaced in tests.
	emit func(name string, data any)
}

// Options are what the window around a workspace provides.
type Options struct {
	// Emit sends an event, such as "schedule:started", to the window.
	Emit func(name string, data any)
}

// New opens the workspace of this machine's user: the session index, saved
// conversations, runs and schedules. A failure is kept and reported by the
// methods that need what failed, so the window can still open.
func New(options Options) *Workspace {
	ctx, cancel := context.WithCancel(context.Background())
	a := &Workspace{ctx: ctx, cancel: cancel, terminals: newTerminals(), emit: options.Emit}
	indexPath, err := index.DefaultPath()
	if err != nil {
		a.startupError = err
		return a
	}
	dataDir, err := meta.DefaultDir()
	if err != nil {
		a.startupError = err
		return a
	}
	a.service = application.NewService(application.DefaultProviders(), indexPath, dataDir)
	a.chats = newChats(filepath.Join(dataDir, "desktop-chats"))
	a.promptsPath = filepath.Join(dataDir, "desktop-prompts.json")
	a.chatError = a.chats.load()
	a.spendingPath = filepath.Join(dataDir, "desktop-spending.json")
	a.chats.spending, a.spendingError = readSpending(a.spendingPath)
	a.chats.autonomy = openAutonomy(filepath.Join(dataDir, "desktop-autonomy.json"))
	a.runs = runner.New(filepath.Join(dataDir, "runs"))
	a.schedules = newScheduler(filepath.Join(dataDir, "desktop-schedules.json"), time.Now)
	a.schedules.busy = a.chats.chatBusy
	a.schedules.run = a.startSchedule
	a.schedules.hold = func(task Schedule) error {
		return a.chats.spendingHold(ctx, task.Tool)
	}
	a.scheduleError = a.schedules.load()
	scheduleCtx, stopSchedules := context.WithCancel(ctx)
	a.stopSchedules = stopSchedules
	if a.chatError == nil && a.scheduleError == nil {
		go a.schedules.loop(scheduleCtx)
	}
	a.warmup = newWarmup(scheduleCtx, filepath.Join(dataDir, "desktop-warmup.json"), time.Now)
	a.warmup.usage = func(ctx context.Context, tool string) AgentUsage { return a.chats.agentUsage(ctx, tool, true) }
	a.warmup.hold = a.chats.spendingHold
	a.warmup.ping = a.chats.sendWarmup
	a.warmupError = a.warmup.load()
	if a.chatError == nil && a.warmupError == nil {
		go a.warmup.loop(scheduleCtx)
	}
	a.openBacklog(dataDir)
	if a.chatError == nil && a.backlogError == nil {
		go a.backlog.loop(scheduleCtx)
	}
	return a
}

// Close stops schedules and usage window messages, terminals and running agents, and closes the index.
func (a *Workspace) Close() {
	if a.stopSchedules != nil {
		a.stopSchedules()
	}
	a.terminals.close()
	if a.chats != nil {
		a.chats.close()
	}
	if a.service != nil {
		_ = a.service.Close()
	}
	if a.cancel != nil {
		a.cancel()
	}
}

func (a *Workspace) ready() error {
	if a.startupError != nil {
		return a.startupError
	}
	if a.service == nil {
		return errors.New("session manager is starting; try again shortly")
	}
	return nil
}

func (a *Workspace) Refresh() (application.Snapshot, error) {
	if err := a.ready(); err != nil {
		return application.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return a.service.Refresh(ctx)
}

// AnnotateSession renames, pins or tags a saved session in ais and returns the
// refreshed snapshot. The agent's own transcript is not modified.
func (a *Workspace) AnnotateSession(key string, change application.AnnotationChange) (application.Snapshot, error) {
	if err := a.ready(); err != nil {
		return application.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return a.service.Annotate(ctx, key, change)
}

func (a *Workspace) Search(query string) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	return a.service.Search(ctx, query)
}

func (a *Workspace) Transcript(key string) (application.Preview, error) {
	if err := a.ready(); err != nil {
		return application.Preview{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	return a.service.Transcript(ctx, key)
}

func (a *Workspace) NewSession(project, tool string) (LiveSession, error) {
	if err := a.ready(); err != nil {
		return LiveSession{}, err
	}
	if project == "" {
		return LiveSession{}, errors.New("choose a project folder")
	}
	cmd, err := a.service.NewSession(tool, project)
	if err != nil {
		return LiveSession{}, err
	}
	return a.terminals.start(cmd, tool, "")
}

func (a *Workspace) ResumeSession(key string) (LiveSession, error) {
	if err := a.ready(); err != nil {
		return LiveSession{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	cmd, err := a.service.Resume(ctx, key)
	if err != nil {
		return LiveSession{}, err
	}
	tool, _, _ := strings.Cut(key, "/")
	return a.terminals.start(cmd, tool, key)
}

func (a *Workspace) LiveSessions() []LiveSession { return a.terminals.list() }
func (a *Workspace) ReadTerminal(id string, cursor int64) (TerminalChunk, error) {
	return a.terminals.poll(id, cursor)
}
func (a *Workspace) WriteTerminal(id, data string) error { return a.terminals.input(id, data) }
func (a *Workspace) ResizeTerminal(id string, cols, rows int) error {
	return a.terminals.resize(id, cols, rows)
}
func (a *Workspace) StopTerminal(id string) error  { return a.terminals.stop(id) }
func (a *Workspace) CloseTerminal(id string) error { return a.terminals.remove(id) }
