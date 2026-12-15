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

func TestOtherMachinesOfferOnlyWhatIsReady(t *testing.T) {
	a := machinesApp(t)
	// An ssh that would fail loudly if it ran.
	a.machines.dialer.SSH = "/nonexistent/ssh"
	home, _ := a.SaveMachine(remote.Machine{Alias: "homeserver", Name: "Home"})
	for _, method := range []string{"Commit", "StartRun", "NewSession", "GitHubOverview", "NewChatInCopy", "StartComparison"} {
		_, err := a.Call(home.ID, method, json.RawMessage(`[]`))
		if err == nil || err.Error() != method+" is not available on Home yet" {
			t.Errorf("%s: %v", method, err)
		}
	}
	if _, err := a.Call("m-missing", "Refresh", json.RawMessage(`[]`)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown machine: %v", err)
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
	if _, err := a.TestMachine(remote.Machine{Alias: "elsewhere"}); !errors.As(err, &e) || e.Kind != remote.KindAuth {
		t.Fatalf("test: %v", err)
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

// Every method offered on another machine exists in the workspace.
func TestRemoteMethodsExist(t *testing.T) {
	methods := workspace.NewDispatcher(&workspace.Workspace{}).Methods()
	for _, method := range remoteMethods {
		if !slices.Contains(methods, method) {
			t.Errorf("%s is not a workspace method", method)
		}
	}
}
