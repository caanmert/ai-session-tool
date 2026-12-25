package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootOverSSH(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	machine := Machine{Alias: "homeserver", Name: "Home"}
	if _, err := w.dialer.Boot(ctx, machine); kindOf(err) != KindNotFound {
		t.Fatalf("without ais: %v", err)
	}
	log := filepath.Join(w.home, "log")
	answer := func(script string) {
		t.Helper()
		text := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n" + script + "\n"
		if err := os.WriteFile(filepath.Join(w.bin, "ais"), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// What a login shell prints first is not the answer.
	answer(`echo "Welcome {to} Home"; echo '{"boot":{"supported":true,"on":true,"linger":false,"unit":"a.service","notSaved":["GH_TOKEN"]}}'`)
	b, err := w.dialer.Boot(ctx, machine)
	if err != nil || !b.Supported || !b.On || b.Linger == nil || *b.Linger || b.Unit != "a.service" {
		t.Fatalf("status: %+v %v", b, err)
	}
	if b, err = w.dialer.SetBoot(ctx, machine, true); err != nil || strings.Join(b.NotSaved, "") != "GH_TOKEN" {
		t.Fatalf("on: %+v %v", b, err)
	}
	if _, err = w.dialer.SetBoot(ctx, machine, false); err != nil {
		t.Fatal(err)
	}
	if calls, _ := os.ReadFile(log); string(calls) != "daemon status --json\ndaemon install --json\ndaemon uninstall --json\n" {
		t.Fatalf("ran %q", calls)
	}

	answer(`echo "ais: start at boot was not turned on: no systemd" >&2; exit 1`)
	if _, err = w.dialer.SetBoot(ctx, machine, true); kindOf(err) != KindFailed || !strings.Contains(err.Error(), "turning on start at boot on Home failed") || !strings.Contains(err.Error(), "no systemd") {
		t.Fatalf("refused: %v", err)
	}
	for _, old := range []string{`unknown command "install" for "ais daemon"`, "unknown flag: --json"} {
		answer(`echo 'ais: ` + old + `' >&2; exit 1`)
		var e *Error
		if _, err = w.dialer.Boot(ctx, machine); !errors.As(err, &e) || e.Kind != KindIncompatible || !e.MachineOutdated {
			t.Fatalf("%s: %v", old, err)
		}
	}
	answer("echo hello")
	if _, err = w.dialer.Boot(ctx, machine); kindOf(err) != KindFailed || !strings.Contains(err.Error(), "unexpected answer") {
		t.Fatalf("not JSON: %v", err)
	}
	if _, err = w.dialer.Boot(ctx, Machine{Alias: "denied"}); kindOf(err) != KindAuth {
		t.Fatalf("denied: %v", err)
	}
}
