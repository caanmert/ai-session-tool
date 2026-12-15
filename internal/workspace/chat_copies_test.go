package workspace

import (
	"context"
	"path/filepath"
	"testing"
)

func TestWorkCopiesList(t *testing.T) {
	repo := newGitRepo(t)
	m := newChats(t.TempDir())
	t.Cleanup(m.close)
	ctx := context.Background()
	clean, err := m.createCopy(ctx, repo.dir, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := m.createCopy(ctx, repo.dir, "claude", "checkout-retries")
	if err != nil {
		t.Fatal(err)
	}
	gone, err := m.createCopy(ctx, repo.dir, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(changed.Copy.Worktree, "new.txt"), "from the copy\n")
	if err := m.removeCopy(ctx, gone.ID, true); err != nil {
		t.Fatal(err)
	}

	byID := map[string]WorkCopyInfo{}
	for _, info := range m.workCopies(ctx) {
		byID[info.ChatID] = info
	}
	// A removed copy is not listed; the other two are, with their state.
	if len(byID) != 2 {
		t.Fatalf("copies: %+v", byID)
	}
	if _, ok := byID[gone.ID]; ok {
		t.Fatal("a removed copy must not be listed")
	}
	if info := byID[clean.ID]; info.Files != 0 || info.Unbrought || info.Size == 0 || !info.Open || info.Branch != clean.Copy.Branch {
		t.Fatalf("clean copy: %+v", info)
	}
	info := byID[changed.ID]
	if info.Files != 1 || !info.Unbrought || info.Run != "checkout-retries" || info.ChangedAt.IsZero() {
		t.Fatalf("changed copy: %+v", info)
	}
	// Once brought back, removing it would lose nothing.
	if _, err := m.bringBack(ctx, changed.ID); err != nil {
		t.Fatal(err)
	}
	for _, info := range m.workCopies(ctx) {
		if info.ChatID == changed.ID && (info.Unbrought || info.Files != 1) {
			t.Fatalf("after bringing back: %+v", info)
		}
	}
}

func TestCopyUsageSkipsGitData(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), "12345")
	writeFile(t, filepath.Join(dir, ".git"), "gitdir: elsewhere, not counted")
	size, changed := copyUsage(dir)
	if size != 5 || changed.IsZero() {
		t.Fatalf("size %d changed %v", size, changed)
	}
}
