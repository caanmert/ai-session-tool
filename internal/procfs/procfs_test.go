package procfs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// fakeProc builds a /proc with two processes of this user.
func fakeProc(t *testing.T) (files string) {
	t.Helper()
	root := t.TempDir()
	files = t.TempDir()
	rollout := filepath.Join(files, "rollout.jsonl")
	notes := filepath.Join(files, "notes.txt")
	for _, f := range []string{rollout, notes} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	process := func(pid, comm, stat, cmdline string, fds map[string][2]string) {
		dir := filepath.Join(root, pid)
		for _, sub := range []string{"fd", "fdinfo"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o600)
		for fd, target := range fds {
			if err := os.Symlink(target[0], filepath.Join(dir, "fd", fd)); err != nil {
				t.Fatal(err)
			}
			info := "pos:\t0\nflags:\t" + target[1] + "\nmnt_id:\t21\n"
			_ = os.WriteFile(filepath.Join(dir, "fdinfo", fd), []byte(info), 0o600)
		}
	}
	process("100", "codex", "100 (codex) S 1 100 100 34816 100 0", "codex\x00app-server\x00", map[string][2]string{
		"3": {rollout, "0102001"},   // O_WRONLY|O_APPEND|O_CLOEXEC
		"4": {notes, "0100000"},     // O_RDONLY
		"5": {"socket:[123]", "02"}, // no path
	})
	process("200", "node", "200 (a (b) c) S 100 200 200 0 200 0", "", map[string][2]string{
		"7": {rollout, "02"}, // O_RDWR
	})
	// Not a process.
	_ = os.MkdirAll(filepath.Join(root, "self-ish"), 0o700)
	old := Root
	Root = root
	t.Cleanup(func() { Root = old })
	return files
}

func TestOpenFiles(t *testing.T) {
	files := fakeProc(t)
	rollout := filepath.Join(files, "rollout.jsonl")
	codex, err := OpenFiles(os.Getuid(), func(c string) bool { return c == "codex" })
	if err != nil {
		t.Fatal(err)
	}
	want := []Open{
		{PID: 100, Command: "codex", Path: rollout, Mode: "w"},
		{PID: 100, Command: "codex", Path: filepath.Join(files, "notes.txt"), Mode: "r"},
	}
	if !slices.Equal(codex, want) {
		t.Fatalf("codex files:\n%+v\nwant\n%+v", codex, want)
	}
	openers, err := Openers(os.Getuid(), rollout)
	if err != nil || len(openers) != 2 || openers[1].PID != 200 || openers[1].Mode != "u" {
		t.Fatalf("openers: %+v %v", openers, err)
	}
	// Another user's processes are not read.
	if other, _ := OpenFiles(os.Getuid()+1, nil); len(other) != 0 {
		t.Fatalf("another user: %+v", other)
	}
}

func TestDescribe(t *testing.T) {
	fakeProc(t)
	p, err := Describe(100)
	if err != nil || p.Parent != 1 || !p.HasTerminal || p.CommandLine != "codex app-server" {
		t.Fatalf("100: %+v %v", p, err)
	}
	// A name with spaces and parentheses, no terminal, no command line.
	p, err = Describe(200)
	if err != nil || p.Parent != 100 || p.HasTerminal || p.CommandLine != "node" {
		t.Fatalf("200: %+v %v", p, err)
	}
	if _, err := Describe(999); err == nil {
		t.Fatal("a missing process")
	}
}

// On Linux, the real /proc: this process holding a file open for writing.
func TestRealProc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc is Linux's")
	}
	path := filepath.Join(t.TempDir(), "held.jsonl")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	real, _ := filepath.EvalSymlinks(path)
	openers, err := Openers(os.Getuid(), real)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(openers, func(o Open) bool { return o.PID == os.Getpid() && o.Mode == "w" }) {
		t.Fatalf("this process holding %s for writing: %+v", real, openers)
	}
	self, err := Describe(os.Getpid())
	if err != nil || self.Parent != os.Getppid() || self.CommandLine == "" {
		t.Fatalf("describe self: %+v %v", self, err)
	}
}
