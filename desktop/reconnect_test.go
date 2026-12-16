package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/caanmert/ai-session-tool/internal/remote"
	"github.com/caanmert/ai-session-tool/internal/workspace"
)

// events records what the manager sends the window.
type events struct {
	mu   sync.Mutex
	list []struct {
		name string
		data any
	}
}

func (e *events) emit(name string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = append(e.list, struct {
		name string
		data any
	}{name, data})
}

func (e *events) states(machine string) []MachineStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	var found []MachineStatus
	for _, item := range e.list {
		if status, ok := item.data.(MachineStatus); ok && item.name == "machine:state" && status.Machine == machine {
			found = append(found, status)
		}
	}
	return found
}

func (e *events) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// managedApp has a fake ssh that answers as script says.
func managedApp(t *testing.T, script string) (*App, *events, remote.Machine) {
	t.Helper()
	a := machinesApp(t)
	recorded := &events{}
	a.machines.emit = recorded.emit
	ssh := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	a.machines.dialer.SSH = ssh
	a.machines.dialer.ControlDir = ""
	home, err := a.SaveMachine(remote.Machine{Alias: "homeserver", Name: "Home"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.machines.closeAll)
	return a, recorded, home
}

// A dropped connection to the shown machine is retried with backoff; calls
// meanwhile fail at once; a wake cuts the wait short; showing another
// machine stops it.
func TestReconnectingToTheShownMachine(t *testing.T) {
	a, recorded, home := managedApp(t, `echo "ssh: connect to host homeserver port 22: Connection refused" >&2; exit 255`)
	m := a.machines
	m.backoff = remote.Backoff{Min: time.Hour, Max: time.Hour}
	if err := a.ShowingMachine(home.ID); err != nil {
		t.Fatal(err)
	}
	m.reconnect(home.ID, errors.New("lost the connection to Home"))
	recorded.waitFor(t, "a first failed attempt", func() bool {
		s := recorded.states(home.ID)
		return len(s) > 0 && s[len(s)-1].Attempt == 1
	})
	states := recorded.states(home.ID)
	if states[0].State != "reconnecting" || states[0].Error != "lost the connection to Home" ||
		states[1].State != "reconnecting" || states[1].RetryIn != time.Hour.Milliseconds() || !strings.Contains(states[1].Error, "Connection refused") {
		t.Fatalf("states: %+v", states)
	}
	if status, _ := a.MachineStatus(home.ID); status.State != "reconnecting" {
		t.Fatalf("status: %+v", status)
	}
	if _, err := a.Call(home.ID, "Refresh", json.RawMessage(`[]`)); err == nil || err.Error() != "Reconnecting to Home…" {
		t.Fatalf("a call while reconnecting: %v", err)
	}
	// The Mac woke: the hour's wait is cut short.
	if err := a.ReconnectMachines(); err != nil {
		t.Fatal(err)
	}
	recorded.waitFor(t, "a second attempt", func() bool {
		s := recorded.states(home.ID)
		return s[len(s)-1].Attempt == 2
	})
	// Back to This Mac: Home has no open conversations, so it is let go.
	if err := a.ShowingMachine(localMachine); err != nil {
		t.Fatal(err)
	}
	recorded.waitFor(t, "the retry to stop", func() bool {
		s := recorded.states(home.ID)
		return s[len(s)-1].State == ""
	})
	if _, err := a.Call(home.ID, "Refresh", json.RawMessage(`[]`)); err == nil || strings.Contains(err.Error(), "Reconnecting") {
		t.Fatalf("a call after the retry stopped dials again: %v", err)
	}
}

// A refused login is not retried: the window shows the problem.
func TestReconnectStopsAtAProblem(t *testing.T) {
	a, recorded, home := managedApp(t, `echo "me@homeserver: Permission denied (publickey)." >&2; exit 255`)
	_ = a.ShowingMachine(home.ID)
	a.machines.reconnect(home.ID, errors.New("lost"))
	recorded.waitFor(t, "the problem", func() bool {
		s := recorded.states(home.ID)
		return len(s) > 0 && s[len(s)-1].State == "problem"
	})
	s := recorded.states(home.ID)
	if last := s[len(s)-1]; last.Kind != string(remote.KindAuth) || last.CanInstall {
		t.Fatalf("problem: %+v", last)
	}
}

// ais missing there: installing it is offered when this app carries it.
func TestInstallIsOfferedWhenItHelps(t *testing.T) {
	a, _, home := managedApp(t, `echo "ais-not-found" >&2; exit 127`)
	if _, err := a.ConnectMachine(home.ID); err == nil {
		t.Fatal("connected")
	}
	if status, _ := a.MachineStatus(home.ID); status.State != "problem" || status.Kind != string(remote.KindNotFound) || status.CanInstall {
		t.Fatalf("without binaries: %+v", status)
	}
	m := a.machines
	m.binaries = remote.Binaries{Dir: t.TempDir(), Build: "0.1.0-abc"}
	// Test connection says so too, for a machine not saved yet.
	if test, err := a.TestMachine(remote.Machine{Alias: "homeserver"}); err != nil || test.Problem == nil ||
		test.Problem.Kind != string(remote.KindNotFound) || !test.Problem.CanInstall {
		t.Fatalf("test connection: %+v %v", test, err)
	}
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&remote.Error{Kind: remote.KindNotFound}, true},
		{&remote.Error{Kind: remote.KindIncompatible, MachineOutdated: true}, true},
		{&remote.Error{Kind: remote.KindIncompatible}, false},
		{&remote.Error{Kind: remote.KindAuth}, false},
		{errors.New("plain"), false},
	} {
		if got := m.problem(c.err).CanInstall; got != c.want {
			t.Errorf("%v: CanInstall %v", c.err, got)
		}
	}
	// The app's own builds, from its Resources folder or AIS_HOST_BINARIES.
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "build"), []byte("0.1.0-abc\n"), 0o600)
	t.Setenv("AIS_HOST_BINARIES", dir)
	if b := hostBinaries(); b.Dir != dir || b.Build != "0.1.0-abc" {
		t.Fatalf("binaries: %+v", b)
	}
	t.Setenv("AIS_HOST_BINARIES", t.TempDir())
	if b := hostBinaries(); b.Build != "" {
		t.Fatalf("no build file: %+v", b)
	}
}

// ssh's questions go to the window and back; one nobody answers is closed.
func TestPromptsReachTheWindow(t *testing.T) {
	a, recorded, home := managedApp(t, "exit 1")
	m := a.machines
	type result struct {
		answer string
		ok     bool
	}
	done := make(chan result, 1)
	go func() {
		answer, ok := m.ask(context.Background(), home, remote.Prompt{Text: "Are you sure you want to continue connecting (yes/no/[fingerprint])?", Confirm: true})
		done <- result{answer, ok}
	}()
	var prompt MachinePrompt
	recorded.waitFor(t, "the prompt", func() bool {
		recorded.mu.Lock()
		defer recorded.mu.Unlock()
		for _, e := range recorded.list {
			if p, ok := e.data.(MachinePrompt); ok {
				prompt = p
				return true
			}
		}
		return false
	})
	if prompt.Machine != home.ID || prompt.Label != "Home" || !prompt.Confirm {
		t.Fatalf("prompt: %+v", prompt)
	}
	if err := a.AnswerPrompt(prompt.ID, "yes", true); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.answer != "yes" || !r.ok {
		t.Fatalf("answer: %+v", r)
	}
	if err := a.AnswerPrompt(prompt.ID, "yes", true); err == nil {
		t.Fatal("answered twice")
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, ok := m.ask(ctx, home, remote.Prompt{Text: "Enter passphrase"}); ok {
		t.Fatal("a canceled question was answered")
	}
	recorded.mu.Lock()
	last := recorded.list[len(recorded.list)-1].data.(MachinePrompt)
	recorded.mu.Unlock()
	if !last.Done {
		t.Fatalf("the window was not told the question is gone: %+v", last)
	}
}

func TestSleepIsNoticed(t *testing.T) {
	if asleep(5*time.Second, 5*time.Second) || asleep(14*time.Second, 5*time.Second) || !asleep(time.Hour, 5*time.Second) {
		t.Fatal("asleep")
	}
	now := time.Now()
	if slept(now, now.Add(5*time.Second)) {
		t.Fatal("awake time read as sleep")
	}
}

// This Mac's open conversations reach the window while another machine is
// shown, once per change.
func TestThisMacsChatsWhileAnotherMachineIsShown(t *testing.T) {
	a, recorded, home := managedApp(t, "exit 1")
	a.workspace = workspace.New(workspace.Options{})
	t.Cleanup(a.workspace.Close)
	chats := func() int {
		recorded.mu.Lock()
		defer recorded.mu.Unlock()
		n := 0
		for _, e := range recorded.list {
			if e.name == "machine:chats" && e.data.(map[string]any)["machine"] == localMachine {
				n++
			}
		}
		return n
	}
	a.readChats(context.Background())
	if chats() != 0 {
		t.Fatal("This Mac's chats were sent while it is shown")
	}
	_ = a.ShowingMachine(home.ID)
	a.readChats(context.Background())
	a.readChats(context.Background())
	if chats() != 1 {
		t.Fatalf("sent %d times", chats())
	}
}
