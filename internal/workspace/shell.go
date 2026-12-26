package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ExtendPath adds the usual places agents are installed to PATH. Neither an
// app opened from Finder nor a command run over SSH runs the user's shell
// startup files, so their PATH often lacks them. Shell profiles are never
// executed or changed.
func ExtendPath() {
	path := filepath.SplitList(os.Getenv("PATH"))
	locations := []string{"/opt/homebrew/bin", "/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if home, err := os.UserHomeDir(); err == nil {
		locations = append([]string{filepath.Join(home, ".local", "bin")}, locations...)
	}
	for _, dir := range locations {
		if !slices.Contains(path, dir) {
			path = append(path, dir)
		}
	}
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}

// The functions in this file serve whoever owns a workspace: the desktop
// window on the same machine (native dialogs, Finder, the quit confirmation)
// or the daemon (when it may stop). They are functions rather than methods so
// that the Dispatcher never offers them.

// ChatProject is the project folder of a conversation.
func ChatProject(a *Workspace, id string) (string, error) {
	if err := a.chatReady(); err != nil {
		return "", err
	}
	c, err := a.chats.get(id)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Project, nil
}

// AddProject records a folder the user chose as a project and returns its path.
func AddProject(a *Workspace, dir string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.service.AddProject(a.ctx, dir)
}

// InstructionFolder is the folder that holds one of a project's instructions
// files: how user-level files are shown.
func InstructionFolder(a *Workspace, project, name string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	files, err := projectInstructionFiles(ctx, project)
	if err != nil {
		return "", err
	}
	for _, file := range files {
		if file.Name == name {
			return filepath.Dir(file.Path), nil
		}
	}
	return "", fmt.Errorf("%q is not an instructions file ais knows", name)
}

// RunningAgents counts the terminal sessions and conversations that are still
// working, which closing the workspace would stop.
func RunningAgents(a *Workspace) int {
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
	return running
}

// EnabledWarmups counts the agents set to start a usage window before work.
func EnabledWarmups(a *Workspace) int {
	if a.warmup == nil {
		return 0
	}
	return a.warmup.enabled()
}

// WaitingBacklogJobs counts the backlog jobs that may still start on their own.
func WaitingBacklogJobs(a *Workspace) int {
	if a.backlog == nil {
		return 0
	}
	return a.backlog.waiting()
}

// EnabledSchedules counts the scheduled tasks that are switched on.
func EnabledSchedules(a *Workspace) int {
	if a.schedules == nil {
		return 0
	}
	count := 0
	for _, task := range a.schedules.view() {
		if task.Enabled {
			count++
		}
	}
	return count
}
