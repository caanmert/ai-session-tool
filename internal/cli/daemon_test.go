package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/caanmert/ai-session-tool/internal/daemon"
)

func TestDaemonStatusJSON(t *testing.T) {
	t.Setenv("AIS_DATA_DIR", t.TempDir())
	// No systemctl, whatever this machine has.
	t.Setenv("PATH", t.TempDir())
	out, err := run(t, "daemon", "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Running *daemon.Status `json:"running"`
		Boot    *daemon.Boot   `json:"boot"`
	}
	// The desktop app reads the last line, so it must be a single one.
	if err := json.Unmarshal([]byte(out), &report); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("%q: %v", out, err)
	}
	if report.Running != nil || report.Boot == nil || report.Boot.Supported || report.Boot.On || report.Boot.Reason == "" {
		t.Fatalf("report: %s", out)
	}
	if out, err = run(t, "daemon", "status"); err != nil || out != "Not running.\n" {
		t.Fatalf("status: %q %v", out, err)
	}
	if _, err = run(t, "daemon", "install"); err == nil || !strings.Contains(err.Error(), "start at boot was not turned on: starting at boot needs") {
		t.Fatalf("install: %v", err)
	}
	if out, err = run(t, "daemon", "uninstall"); err != nil || out != "Starts at boot: off.\n" {
		t.Fatalf("uninstall: %q %v", out, err)
	}
}

func TestStatusSaysHowBootStands(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		boot      daemon.Boot
		want, not string
	}{
		{daemon.Boot{Reason: "starting at boot needs Linux with systemd"}, "", "boot"},
		{daemon.Boot{On: true, Reason: "systemd does not answer"}, "on, but systemd does not answer.", "ingering"},
		{daemon.Boot{Supported: true}, "off. Turn it on with: ais daemon install", "ingering"},
		{daemon.Boot{Supported: true, On: true, Linger: &yes, Unit: "a.service"}, "on (a.service).", "ingering"},
		{daemon.Boot{Supported: true, On: true, Linger: &no}, "Lingering is off, so systemd starts it only after you log in. Turn it on with: loginctl enable-linger", "Could not"},
		{daemon.Boot{Supported: true, On: true}, "Could not read whether lingering is on.", "is off"},
	} {
		var out strings.Builder
		printBoot(&App{Out: &out}, c.boot)
		if !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), c.not) || (c.want == "" && out.Len() > 0) {
			t.Errorf("%+v: %q", c.boot, out.String())
		}
	}
}
