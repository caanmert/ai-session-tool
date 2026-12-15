package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/workspace"
)

// App is the window around this Mac's workspace. The frontend reaches the
// workspace through Call; App's other methods are what only the window can
// do: native dialogs, Finder, notifications, the Dock and appearance.
type App struct {
	ctx       context.Context
	workspace *workspace.Workspace
	local     *workspace.Dispatcher
	// machines are the other computers the window can show.
	machines *machines
	// machinesError says why they could not be read.
	machinesError error
	// dockAttention updates the Dock icon; replaced in tests.
	dockAttention func(count int, alert bool)
	// openFolder shows a folder in Finder; replaced in tests.
	openFolder func(path string) error
	// notify posts a notification banner; replaced in tests.
	notify func(title, body, chat string)
}

// localMachine names this Mac in Call.
const localMachine = "local"

// appVersion is the app's version, told to other machines' daemons.
const appVersion = "0.1.0"

func NewApp() *App {
	return &App{dockAttention: setDockAttention, openFolder: revealFolder, notify: postNotification}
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
	// Finder does not run the user's shell startup files.
	workspace.ExtendPath()
	a.workspace = workspace.New(workspace.Options{
		Emit: func(name string, data any) { wailsruntime.EventsEmit(ctx, name, data) },
	})
	a.local = workspace.NewDispatcher(a.workspace)
	machines, err := newMachines(func(id string, err error) {
		wailsruntime.EventsEmit(ctx, "machine:lost", map[string]string{"machine": id, "error": err.Error()})
	})
	if machines != nil {
		// Another machine's events, such as a scheduled task starting there,
		// name their machine.
		machines.event = func(id string, e daemon.Event) {
			wailsruntime.EventsEmit(ctx, "machine:event", map[string]any{"machine": id, "name": e.Name, "data": e.Data})
		}
	}
	a.machines, a.machinesError = machines, err
}

func (a *App) shutdown(context.Context) {
	if a.machines != nil {
		// Their daemons keep running, and so do their agents.
		a.machines.closeAll()
	}
	if a.workspace != nil {
		a.workspace.Close()
	}
}

// Call runs a workspace method on a machine, with its arguments as a JSON
// array, and returns the result as JSON. This Mac, "local", runs it in
// process; another machine runs it in its daemon, reached over SSH.
func (a *App) Call(machine, method string, params json.RawMessage) (json.RawMessage, error) {
	if machine != localMachine {
		return a.callRemote(machine, method, params)
	}
	if a.local == nil {
		return nil, errors.New("the app is still starting")
	}
	return a.local.Call(a.ctx, method, params)
}

// ready reports whether the workspace is open, for the window's own methods.
func (a *App) ready() error {
	if a.workspace == nil {
		return errors.New("the app is still starting")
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

func (a *App) PickProject() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	dir, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "Choose a project folder"})
	if err != nil || dir == "" {
		return "", err
	}
	return workspace.AddProject(a.workspace, dir)
}

// RevealProject opens a conversation's project folder in Finder.
func (a *App) RevealProject(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	project, err := workspace.ChatProject(a.workspace, id)
	if err != nil {
		return err
	}
	return a.openFolder(project)
}

// RevealInstruction shows the folder of an instructions file in Finder:
// how user-level files are opened.
func (a *App) RevealInstruction(project, name string) error {
	if err := a.ready(); err != nil {
		return err
	}
	folder, err := workspace.InstructionFolder(a.workspace, project, name)
	if err != nil {
		return err
	}
	return a.openFolder(folder)
}

// OpenURL opens a web page, such as a pull request, in the default browser.
// Only https addresses without embedded credentials are opened.
func (a *App) OpenURL(link string) error {
	if a.ctx == nil {
		return errors.New("the app is still starting")
	}
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return errors.New("only https links can be opened")
	}
	wailsruntime.BrowserOpenURL(a.ctx, parsed.String())
	return nil
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.workspace == nil {
		return false
	}
	running := workspace.RunningAgents(a.workspace)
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
