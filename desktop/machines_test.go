package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/remote"
	"github.com/caanmert/ai-session-tool/internal/workspace"
)

func machinesApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("AIS_DATA_DIR", t.TempDir())
	a := &App{ctx: context.Background()}
	var err error
	if a.machines, err = newMachines(nil); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMachinesAreSavedOnThisMac(t *testing.T) {
	if _, err := (&App{}).Machines(); err == nil {
		t.Fatal("machines before startup")
	}
	a := machinesApp(t)
	if _, err := a.SaveMachine(remote.Machine{Alias: "-oProxyCommand=x"}); err == nil {
		t.Fatal("saved an alias ssh would read as an option")
	}
	home, err := a.SaveMachine(remote.Machine{Alias: "homeserver", Name: "Home"})
	if err != nil || home.ID == "" {
		t.Fatalf("save: %+v %v", home, err)
	}
	list, err := a.Machines()
	if err != nil || len(list) != 1 || list[0] != home {
		t.Fatalf("list: %+v %v", list, err)
	}
	// The file holds only the settings.
	raw, err := os.ReadFile(filepath.Join(os.Getenv("AIS_DATA_DIR"), "machines.json"))
	if err != nil || !strings.Contains(string(raw), `"alias": "homeserver"`) {
		t.Fatalf("file: %s %v", raw, err)
	}
	if err := a.RemoveMachine(home.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.Machines(); len(list) != 0 {
		t.Fatalf("after remove: %+v", list)
	}
}

func TestOtherMachinesOfferTheWholeWorkspace(t *testing.T) {
	a := machinesApp(t)
	// An ssh that would fail loudly if it ran.
	a.machines.dialer.SSH = "/nonexistent/ssh"
	home, _ := a.SaveMachine(remote.Machine{Alias: "homeserver", Name: "Home"})
	// A Mac-only method is refused before connecting.
	macOnly["PretendMacOnly"] = "it pretends to need this Mac"
	t.Cleanup(func() { delete(macOnly, "PretendMacOnly") })
	if _, err := a.Call(home.ID, "PretendMacOnly", json.RawMessage(`[]`)); err == nil || err.Error() != "PretendMacOnly works only on This Mac: it pretends to need this Mac" {
		t.Fatalf("Mac-only: %v", err)
	}
	if _, err := a.Call("m-missing", "Refresh", json.RawMessage(`[]`)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown machine: %v", err)
	}
}

// A run's attach command, for Terminal on this Mac, goes through ssh.
func TestAttachOverSSH(t *testing.T) {
	raw, _ := json.Marshal("tmux attach-session -t 'ais run:task 1'")
	out, err := attachOverSSH(remote.Machine{Alias: "homeserver"}, raw)
	if err != nil {
		t.Fatal(err)
	}
	var command string
	_ = json.Unmarshal(out, &command)
	want := `ssh -t homeserver 'tmux attach-session -t '"'"'ais run:task 1'"'"''`
	if command != want {
		t.Fatalf("got  %s\nwant %s", command, want)
	}
}

func TestConnectionFailuresReachTheWindow(t *testing.T) {
	a := machinesApp(t)
	ssh := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\necho 'me@homeserver: Permission denied (publickey).' >&2\nexit 255\n"
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a.machines.dialer.SSH = ssh
	home, _ := a.SaveMachine(remote.Machine{Alias: "homeserver"})
	_, err := a.ConnectMachine(home.ID)
	var e *remote.Error
	if !errors.As(err, &e) || e.Kind != remote.KindAuth || !strings.Contains(err.Error(), "ssh said: me@homeserver: Permission denied") {
		t.Fatalf("connect: %v", err)
	}
	if _, err := a.Call(home.ID, "Refresh", json.RawMessage(`[]`)); !errors.As(err, &e) || e.Kind != remote.KindAuth {
		t.Fatalf("call: %v", err)
	}
	if test, err := a.TestMachine(remote.Machine{Alias: "elsewhere"}); err != nil || test.Info != nil || test.Problem == nil ||
		test.Problem.Kind != string(remote.KindAuth) || test.Problem.CanInstall || !strings.Contains(test.Problem.Error, "Permission denied") {
		t.Fatalf("test: %+v %v", test, err)
	}
}

func TestStartingAMachineAtBoot(t *testing.T) {
	a, _, home := managedApp(t, `case "$*" in *"daemon install --json"*) on=true ;; *) on=false ;; esac; echo "{\"boot\":{\"supported\":true,\"on\":$on}}"`)
	if boot, err := a.MachineBoot(home.ID); err != nil || !boot.Supported || boot.On {
		t.Fatalf("read: %+v %v", boot, err)
	}
	if boot, err := a.SetMachineBoot(home.ID, true); err != nil || !boot.On {
		t.Fatalf("on: %+v %v", boot, err)
	}
	if boot, err := a.SetMachineBoot(home.ID, false); err != nil || boot.On {
		t.Fatalf("off: %+v %v", boot, err)
	}
	if _, err := a.MachineBoot("m-gone"); err == nil {
		t.Fatal("a removed machine was asked")
	}
}

func TestAppVersionMatchesWailsConfig(t *testing.T) {
	raw, err := os.ReadFile("wails.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if config.Info.ProductVersion != appVersion {
		t.Fatalf("wails.json says %s, appVersion is %s", config.Info.ProductVersion, appVersion)
	}
}

// Every workspace method is offered on another machine unless it is on the
// Mac-only list, and that list names real workspace methods.
func TestMacOnlyMethods(t *testing.T) {
	methods := workspace.NewDispatcher(&workspace.Workspace{}).Methods()
	for method := range macOnly {
		if !slices.Contains(methods, method) {
			t.Errorf("%s is on the Mac-only list but is not a workspace method", method)
		}
	}
	conn := &remote.Conn{Client: &daemon.Client{}}
	conn.Info.Methods = methods
	offered := info(conn).Methods
	for _, method := range methods {
		_, mac := macOnly[method]
		if slices.Contains(offered, method) == mac {
			t.Errorf("%s: offered=%v, Mac-only=%v", method, !mac, mac)
		}
	}
	// The window's own methods never reach another machine.
	for _, method := range []string{"PickProject", "PickFiles", "RevealProject", "RevealInstruction", "Notify", "OpenURL"} {
		if slices.Contains(methods, method) {
			t.Errorf("%s is the window's, not the workspace's", method)
		}
	}
}
