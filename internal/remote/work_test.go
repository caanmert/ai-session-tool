package remote

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// gitProject makes a Git repository with one commit in the fake home, as a
// project on the other machine.
func gitProject(t *testing.T, w *world) string {
	t.Helper()
	// The test's own git commands read no user configuration.
	for name, value := range map[string]string{
		"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.DevNull,
		"GIT_AUTHOR_NAME": "Fixture", "GIT_AUTHOR_EMAIL": "fixture@example.invalid",
		"GIT_COMMITTER_NAME": "Fixture", "GIT_COMMITTER_EMAIL": "fixture@example.invalid",
	} {
		t.Setenv(name, value)
	}
	// ais runs git without GIT_ variables, so git there reads the identity
	// from the home folder's configuration, as on a real machine.
	writeFile(t, filepath.Join(w.home, ".gitconfig"), "[user]\n\tname = Fixture\n\temail = fixture@example.invalid\n")
	project := filepath.Join(w.home, "app")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatal(err)
	}
	git(t, project, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(project, "app.txt"), "before\n")
	git(t, project, "add", "app.txt")
	git(t, project, "commit", "-qm", "base")
	return project
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type changes struct {
	Available bool `json:"available"`
	Files     []struct {
		Path string `json:"path"`
	} `json:"files"`
}

func (c changes) paths() []string {
	var paths []string
	for _, f := range c.Files {
		paths = append(paths, f.Path)
	}
	return paths
}

// Git on another machine, through ssh: a conversation's changes and diff, a
// review's snapshot, discarding one file and committing another.
func TestGitOverSSH(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	install(t, filepath.Join(w.bin, "claude"), "claude")
	install(t, filepath.Join(w.bin, "codex"), "codex")
	project := gitProject(t, w)
	conn := dial(t, w, Machine{Alias: "homeserver"})
	var state chatState
	callInto(t, conn, &state, "NewChat", project, "claude")

	// What the agent changed there.
	writeFile(t, filepath.Join(project, "app.txt"), "after\n")
	writeFile(t, filepath.Join(project, "scratch.txt"), "throwaway\n")
	var summary changes
	callInto(t, conn, &summary, "ChatChanges", state.ID)
	if !summary.Available || !slices.Equal(summary.paths(), []string{"app.txt", "scratch.txt"}) {
		t.Fatalf("changes: %+v", summary)
	}
	var diff struct {
		Diff string `json:"diff"`
	}
	callInto(t, conn, &diff, "ChatDiff", state.ID)
	if !strings.Contains(diff.Diff, "+after") {
		t.Fatalf("diff: %q", diff.Diff)
	}
	// A review starts from a snapshot of the same changes.
	var draft struct {
		Tool     string `json:"tool"`
		Snapshot struct {
			Diff string `json:"diff"`
		} `json:"snapshot"`
	}
	callInto(t, conn, &draft, "PrepareReview", state.ID)
	if draft.Tool != "codex" || !strings.Contains(draft.Snapshot.Diff, "+after") {
		t.Fatalf("review draft: %+v", draft)
	}

	callInto(t, conn, nil, "DiscardFile", state.ID, "scratch.txt")
	if _, err := os.Stat(filepath.Join(project, "scratch.txt")); !os.IsNotExist(err) {
		t.Fatalf("scratch.txt was not discarded: %v", err)
	}
	var plan struct {
		Branch string `json:"branch"`
	}
	callInto(t, conn, &plan, "CommitPlan", state.ID)
	var commit struct {
		Commit string `json:"commit"`
	}
	callInto(t, conn, &commit, "Commit", state.ID, map[string]any{
		"message": "Change the app", "files": []string{"app.txt"}, "newBranch": "change-the-app",
	})
	if commit.Commit == "" || git(t, project, "log", "-1", "--format=%s") != "Change the app" ||
		git(t, project, "branch", "--show-current") != "change-the-app" {
		t.Fatalf("commit %+v on %s", commit, git(t, project, "log", "--oneline", "-3"))
	}
}

// A work copy on another machine: a conversation in its own worktree, its
// changes, and bringing them back to the project.
func TestCopyOverSSH(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	install(t, filepath.Join(w.bin, "codex"), "codex")
	project := gitProject(t, w)
	conn := dial(t, w, Machine{Alias: "homeserver"})
	var state struct {
		ID   string `json:"id"`
		Copy *struct {
			Worktree string `json:"worktree"`
		} `json:"copy"`
	}
	callInto(t, conn, &state, "NewChatInCopy", project, "codex")
	if state.Copy == nil || state.Copy.Worktree == "" {
		t.Fatalf("no copy: %+v", state)
	}
	writeFile(t, filepath.Join(state.Copy.Worktree, "app.txt"), "from the copy\n")
	var copies []struct {
		ChatID string `json:"chatId"`
	}
	callInto(t, conn, &copies, "WorkCopies")
	if len(copies) != 1 || copies[0].ChatID != state.ID {
		t.Fatalf("copies: %+v", copies)
	}
	var diff struct {
		Diff string `json:"diff"`
	}
	callInto(t, conn, &diff, "CopyChanges", state.ID)
	if !strings.Contains(diff.Diff, "+from the copy") {
		t.Fatalf("copy diff: %q", diff.Diff)
	}
	var brought []string
	callInto(t, conn, &brought, "BringBackCopy", state.ID)
	raw, _ := os.ReadFile(filepath.Join(project, "app.txt"))
	if string(raw) != "from the copy\n" {
		t.Fatalf("brought back %v; app.txt is %q", brought, raw)
	}
}

// A parallel run on another machine, read through ssh. A fake tmux stands in
// for the machine's.
func TestRunOverSSH(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	tmux := "#!/bin/sh\ncase \" $* \" in *\" list-panes \"*) printf '%%1\\t1\\t0\\t\\t1\\t0\\ttask-1\\ttask-1\\n' ;; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(w.bin, "tmux"), []byte(tmux), 0o700); err != nil {
		t.Fatal(err)
	}
	project := gitProject(t, w)
	base := git(t, project, "rev-parse", "HEAD")
	worktree := filepath.Join(w.home, "task-1")
	git(t, project, "worktree", "add", "-qb", "fixture-task", worktree, base)
	writeFile(t, filepath.Join(worktree, "app.txt"), "from the run\n")
	run := map[string]any{
		"id": "ais-fixture", "tool": "codex", "repository": project, "base": base, "createdAt": time.Now(),
		"tasks": []map[string]any{{"window": "task-1", "branch": "fixture-task", "path": worktree, "prompt": "Fixture task"}},
	}
	dir := filepath.Join(w.dataDir, "runs", "ais-fixture")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(run)
	writeFile(t, filepath.Join(dir, "run.json"), string(raw))

	conn := dial(t, w, Machine{Alias: "homeserver"})
	var runs []struct {
		ID string `json:"id"`
	}
	callInto(t, conn, &runs, "ListRuns")
	if len(runs) != 1 || runs[0].ID != "ais-fixture" {
		t.Fatalf("runs: %+v", runs)
	}
	var status struct {
		Tasks []struct {
			Task struct {
				Window string `json:"window"`
			} `json:"task"`
		} `json:"tasks"`
	}
	callInto(t, conn, &status, "RunStatus", "ais-fixture")
	if len(status.Tasks) != 1 || status.Tasks[0].Task.Window != "task-1" {
		t.Fatalf("status: %+v", status)
	}
	var patch struct {
		Patch string `json:"patch"`
	}
	callInto(t, conn, &patch, "RunDiff", "ais-fixture", "task-1", "")
	if !strings.Contains(patch.Patch, "+from the run") {
		t.Fatalf("run diff: %q", patch.Patch)
	}
	var attach string
	callInto(t, conn, &attach, "RunAttachCommand", "ais-fixture", "task-1")
	if !strings.Contains(attach, "tmux") {
		t.Fatalf("attach: %q", attach)
	}
}

// A terminal on another machine: what is typed reaches the agent there and
// its output comes back, by cursor, after a reconnect too.
func TestTerminalOverSSH(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	install(t, filepath.Join(w.bin, "claude"), "claude")
	project := gitProject(t, w)
	conn := dial(t, w, Machine{Alias: "homeserver"})
	var session struct {
		ID string `json:"id"`
	}
	callInto(t, conn, &session, "NewSession", project, "claude")
	read := func(c *Conn, cursor int64, want string) int64 {
		t.Helper()
		var seen strings.Builder
		deadline := time.Now().Add(15 * time.Second)
		for {
			var chunk struct {
				Data   []byte `json:"data"`
				Cursor int64  `json:"cursor"`
			}
			callInto(t, c, &chunk, "ReadTerminal", session.ID, cursor)
			seen.Write(chunk.Data)
			cursor = chunk.Cursor
			if strings.Contains(seen.String(), want) {
				return cursor
			}
			if time.Now().After(deadline) {
				t.Fatalf("terminal never showed %q: %q", want, seen.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	cursor := read(conn, 0, "fake claude ready")
	callInto(t, conn, nil, "ResizeTerminal", session.ID, 100, 30)
	callInto(t, conn, nil, "WriteTerminal", session.ID, "hello there\r")
	cursor = read(conn, cursor, "echo: hello there")

	// Another connection carries on from the same cursor.
	_ = conn.Close()
	again := dial(t, w, Machine{Alias: "homeserver"})
	callInto(t, again, nil, "WriteTerminal", session.ID, "still here\r")
	read(again, cursor, "echo: still here")
	callInto(t, again, nil, "StopTerminal", session.ID)
	callInto(t, again, nil, "CloseTerminal", session.ID)
}
