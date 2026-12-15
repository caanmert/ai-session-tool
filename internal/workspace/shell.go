package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
)

// The functions in this file serve the desktop window around a workspace on
// the same machine: native dialogs, Finder and the quit confirmation. They are
// functions rather than methods so that the Dispatcher never offers them.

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
