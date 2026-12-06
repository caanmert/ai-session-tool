package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/caanmert/ai-session-tool/internal/application"
	"github.com/caanmert/ai-session-tool/internal/index"
	"github.com/caanmert/ai-session-tool/internal/meta"
	"github.com/caanmert/ai-session-tool/internal/runner"
)

type App struct {
	ctx          context.Context
	service      *application.Service
	startupError error
	terminals    *terminals
	chats        *chatManager
	chatError    error
	runs         *runner.Manager
	// dockAttention updates the Dock icon; replaced in tests.
	dockAttention func(count int, alert bool)
	// openFolder shows a folder in Finder; replaced in tests.
	openFolder func(path string) error
	// notify posts a notification banner; replaced in tests.
	notify func(title, body, chat string)
	// promptsPath holds the saved prompts; see prompts.go.
	promptsPath string
	// spendingPath holds the spending limits; see spending.go.
	spendingPath  string
	spendingError error
	// schedules runs scheduled tasks while the app is open; see schedules.go.
	schedules     *scheduler
	scheduleError error
	stopSchedules context.CancelFunc
	// emit sends an event to the window; replaced in tests.
	emit func(name string, data any)
}

func NewApp() *App {
	return &App{terminals: newTerminals(), dockAttention: setDockAttention, openFolder: revealFolder, notify: postNotification}
}

// revealFolder opens a folder with the system's file manager. The path is
// passed as an argument, never through a shell.
func revealFolder(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return errors.New("the project folder is not available")
	}
	return exec.Command("open", path).Run()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// A clicked banner brings the window forward on its conversation.
	setBannerOpen(func(chat string) {
		wailsruntime.WindowShow(ctx)
		wailsruntime.EventsEmit(ctx, "notification:open", chat)
	})
	listenForNotificationClicks()
	// Finder does not run the user's shell startup files. Include common CLI
	// install locations without executing shell profiles or changing their files.
	path := filepath.SplitList(os.Getenv("PATH"))
	locations := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if home, err := os.UserHomeDir(); err == nil {
		locations = append([]string{filepath.Join(home, ".local", "bin")}, locations...)
	}
	for _, dir := range locations {
		found := false
		for _, existing := range path {
			found = found || existing == dir
		}
		if !found {
			path = append(path, dir)
		}
	}
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	indexPath, err := index.DefaultPath()
	if err != nil {
		a.startupError = err
		return
	}
	dataDir, err := meta.DefaultDir()
	if err != nil {
		a.startupError = err
		return
	}
	a.service = application.NewService(application.DefaultProviders(), indexPath, dataDir)
	a.chats = newChats(filepath.Join(dataDir, "desktop-chats"))
	a.promptsPath = filepath.Join(dataDir, "desktop-prompts.json")
	a.chatError = a.chats.load()
	a.spendingPath = filepath.Join(dataDir, "desktop-spending.json")
	a.chats.spending, a.spendingError = readSpending(a.spendingPath)
	a.runs = runner.New(filepath.Join(dataDir, "runs"))
	if a.emit == nil {
		a.emit = func(name string, data any) { wailsruntime.EventsEmit(ctx, name, data) }
	}
	a.schedules = newScheduler(filepath.Join(dataDir, "desktop-schedules.json"), time.Now)
	a.schedules.busy = a.chats.chatBusy
	a.schedules.run = a.startSchedule
	a.schedules.hold = func(task Schedule) error {
		return a.chats.spendingHold(ctx, task.Tool)
	}
	a.scheduleError = a.schedules.load()
	if a.chatError == nil && a.scheduleError == nil {
		var scheduleCtx context.Context
		scheduleCtx, a.stopSchedules = context.WithCancel(ctx)
		go a.schedules.loop(scheduleCtx)
	}
}

func (a *App) shutdown(context.Context) {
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
}

func (a *App) ready() error {
	if a.startupError != nil {
		return a.startupError
	}
	if a.service == nil {
		return errors.New("session manager is starting; try again shortly")
	}
	return nil
}

// SetAppearance keeps the native window and WebView surfaces in the same mode.
func (a *App) SetAppearance(theme string) error {
	if theme != "light" && theme != "dark" {
		return errors.New("choose light or dark appearance")
	}
	if a.ctx == nil {
		return errors.New("the window is starting")
	}
	if theme == "dark" {
		wailsruntime.WindowSetDarkTheme(a.ctx)
		wailsruntime.WindowSetBackgroundColour(a.ctx, 14, 15, 17, 255) // --canvas, dark
	} else {
		wailsruntime.WindowSetLightTheme(a.ctx)
		wailsruntime.WindowSetBackgroundColour(a.ctx, 250, 250, 249, 255) // --canvas, light
	}
	return nil
}

// SetAttention shows how many conversations are waiting for the user on the
// Dock icon. With alert set, the icon also bounces once if the app is in the
// background. No notification permission is involved.
func (a *App) SetAttention(count int, alert bool) error {
	if a.ctx == nil {
		return errors.New("the app is still starting")
	}
	if count < 0 {
		count = 0
	}
	if a.dockAttention != nil {
		a.dockAttention(count, alert)
	}
	return nil
}

func (a *App) Refresh() (application.Snapshot, error) {
	if err := a.ready(); err != nil {
		return application.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return a.service.Refresh(ctx)
}

// Notify posts a notification banner, for example when an agent needs the
// user while the app is in the background. macOS asks for permission the first
// time. Text is shortened and stripped of control characters. Clicking the
// banner opens the conversation chat names, if any.
func (a *App) Notify(title, body, chat string) error {
	if a.ctx == nil {
		return errors.New("the app is still starting")
	}
	clean := func(text string, limit int) string {
		text = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return ' '
			}
			return r
		}, text)
		text = strings.Join(strings.Fields(text), " ")
		if len([]rune(text)) > limit {
			text = string([]rune(text)[:limit-1]) + "…"
		}
		return text
	}
	title, body = clean(title, 80), clean(body, 160)
	if title == "" {
		return errors.New("a notification needs a title")
	}
	// Only a conversation ID rides along, to open it when the banner is clicked.
	if len(chat) > 64 || strings.ContainsFunc(chat, func(r rune) bool {
		return !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) {
		chat = ""
	}
	if a.notify != nil {
		a.notify(title, body, chat)
	}
	return nil
}

// AnnotateSession renames, pins or tags a saved session in ais and returns the
// refreshed snapshot. The agent's own transcript is not modified.
func (a *App) AnnotateSession(key string, change application.AnnotationChange) (application.Snapshot, error) {
	if err := a.ready(); err != nil {
		return application.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	return a.service.Annotate(ctx, key, change)
}

func (a *App) Search(query string) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	return a.service.Search(ctx, query)
}

func (a *App) Transcript(key string) (application.Preview, error) {
	if err := a.ready(); err != nil {
		return application.Preview{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	return a.service.Transcript(ctx, key)
}

func (a *App) PickProject() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dir, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "Choose a project folder"})
	if err != nil || dir == "" {
		return "", err
	}
	return a.service.AddProject(a.ctx, dir)
}

func (a *App) NewSession(project, tool string) (LiveSession, error) {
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

func (a *App) ResumeSession(key string) (LiveSession, error) {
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

func (a *App) LiveSessions() []LiveSession { return a.terminals.list() }
func (a *App) ReadTerminal(id string, cursor int64) (TerminalChunk, error) {
	return a.terminals.poll(id, cursor)
}
func (a *App) WriteTerminal(id, data string) error { return a.terminals.input(id, data) }
func (a *App) ResizeTerminal(id string, cols, rows int) error {
	return a.terminals.resize(id, cols, rows)
}
func (a *App) StopTerminal(id string) error  { return a.terminals.stop(id) }
func (a *App) CloseTerminal(id string) error { return a.terminals.remove(id) }

func (a *App) beforeClose(ctx context.Context) bool {
	running := 0
	for _, session := range a.terminals.list() {
		if !session.Exited {
			running++
		}
	}
	if a.chats != nil {
		for _, chat := range a.chats.list() {
			if busyChat(chat.Status) {
				running++
			}
		}
	}
	if running == 0 {
		return false
	}
	title, message := quitConfirmation(running)
	// The safe choice is both the default and the Escape action.
	answer, err := wailsruntime.MessageDialog(ctx, wailsruntime.MessageDialogOptions{
		Type: wailsruntime.QuestionDialog, Title: title, Message: message,
		Buttons: []string{"Cancel", "Quit and stop agents"}, DefaultButton: "Cancel", CancelButton: "Cancel",
	})
	return err != nil || answer != "Quit and stop agents"
}

// quitConfirmation says how many agents quitting would stop and what is kept.
func quitConfirmation(running int) (title, message string) {
	title = "Quit with 1 agent running?"
	if running != 1 {
		title = "Quit with " + strconv.Itoa(running) + " agents running?"
	}
	return title, "Quitting stops their responses. Files they already edited stay as they are, and your conversations, drafts and review snapshots are kept on this Mac."
}
