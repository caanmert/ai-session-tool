package remote

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/caanmert/ai-session-tool/internal/daemon"
)

// Boot says whether the machine's daemon starts when the machine does.
func (d *Dialer) Boot(ctx context.Context, m Machine) (daemon.Boot, error) {
	return d.boot(ctx, m, "reading whether ais starts with the machine", "status")
}

// SetBoot turns starting the machine's daemon at boot on or off, and says how
// it stands then. A running daemon and its agents keep running.
func (d *Dialer) SetBoot(ctx context.Context, m Machine, on bool) (daemon.Boot, error) {
	if on {
		return d.boot(ctx, m, "turning on start at boot", "install")
	}
	return d.boot(ctx, m, "turning off start at boot", "uninstall")
}

// boot runs one of ais's daemon commands there. It is a command of its own
// rather than a request to the daemon, so it works with this app's ais while
// a daemon of an older one still runs.
func (d *Dialer) boot(ctx context.Context, m Machine, doing, command string) (daemon.Boot, error) {
	if err := m.Validate(); err != nil {
		return daemon.Boot{}, &Error{Kind: KindSettings, Machine: m.Label(), Message: err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := d.run(ctx, m, doing, aisScript(m.AIS, d.Build, "daemon "+command+" --json"), nil)
	if err != nil {
		return daemon.Boot{}, err
	}
	// A login shell may print lines of its own first.
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var report struct {
		Boot *daemon.Boot `json:"boot"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &report); err != nil || report.Boot == nil {
		return daemon.Boot{}, &Error{Kind: KindFailed, Machine: m.Label(), Message: doing + " on " + m.Label() + " gave an unexpected answer", Output: strings.TrimSpace(out)}
	}
	return *report.Boot, nil
}
