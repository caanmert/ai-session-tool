package workspace

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// WorkCopyInfo is one work copy as Settings lists it: whose it is, how much
// room it takes and whether removing it would lose anything.
type WorkCopyInfo struct {
	ChatID   string `json:"chatId"`
	Title    string `json:"title"`
	Tool     string `json:"tool"`
	Project  string `json:"project"`
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
	Run      string `json:"run,omitempty"`
	// Open is whether the conversation is open in the app.
	Open bool `json:"open"`
	// Busy is set while the agent works; the copy can't be removed then.
	Busy bool `json:"busy"`
	// Size is the copy's files in bytes, without Git's own data.
	Size int64 `json:"size"`
	// ChangedAt is when a file in the copy last changed.
	ChangedAt time.Time `json:"changedAt"`
	// Files is how many files differ from where the copy started.
	Files int `json:"files"`
	// Unbrought is set when those changes were not brought back, so removing
	// the copy would lose them.
	Unbrought bool `json:"unbrought"`
	// Problem says why the changes could not be read; such a copy is treated
	// as having changes.
	Problem string `json:"problem,omitempty"`
}

// copyUsage adds up a copy's files and finds the newest change, skipping
// Git's data and following no links.
func copyUsage(dir string) (size int64, changed time.Time) {
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.Name() == ".git" && path != dir {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		size += info.Size()
		if info.ModTime().After(changed) {
			changed = info.ModTime()
		}
		return nil
	})
	return size, changed
}

// workCopies lists every conversation's copy that still exists on disk,
// open or closed, newest change first. Nothing is changed.
func (m *chatManager) workCopies(ctx context.Context) []WorkCopyInfo {
	m.mu.Lock()
	sessions := make([]*chatSession, 0, len(m.items))
	for _, c := range m.items {
		sessions = append(sessions, c)
	}
	m.mu.Unlock()
	result := []WorkCopyInfo{}
	for _, c := range sessions {
		c.mu.Lock()
		if c.state.Copy == nil {
			c.mu.Unlock()
			continue
		}
		copy := *c.state.Copy
		info := WorkCopyInfo{
			ChatID: c.state.ID, Title: c.state.Title, Tool: c.state.Tool,
			Project: copy.Project, Branch: copy.Branch, Worktree: copy.Worktree, Run: copy.Run,
			Open: !c.state.Closed, Busy: busyChat(c.state.Status),
		}
		c.mu.Unlock()
		if _, err := os.Stat(copy.Worktree); err != nil {
			continue
		}
		info.Size, info.ChangedAt = copyUsage(copy.Worktree)
		patch, files, err := patchFrom(ctx, copy.Worktree, copy.Base)
		if err != nil {
			info.Problem = "Its changes could not be read: " + err.Error()
			info.Unbrought = true
		} else {
			info.Files = len(files)
			info.Unbrought = len(files) > 0 && fingerprint(patch) != copy.Brought
		}
		result = append(result, info)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].ChangedAt.After(result[j].ChangedAt)
	})
	return result
}

// WorkCopies lists the work copies in the app's data folder, with their size
// and whether removing each would lose changes. Only reads.
func (a *Workspace) WorkCopies() ([]WorkCopyInfo, error) {
	if err := a.chatReady(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	return a.chats.workCopies(ctx), nil
}
