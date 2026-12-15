package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	b := Backoff{Min: time.Second, Max: 30 * time.Second, Jitter: 0.2}
	middle := func() float64 { return 0.5 }
	var got []time.Duration
	for attempt := 0; attempt <= 7; attempt++ {
		got = append(got, b.Delay(attempt, middle))
	}
	want := []time.Duration{0, 1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("delays %v, want %v seconds", got, want)
		}
	}
	// Jitter moves a wait up to a fifth either way.
	if low, high := b.Delay(3, func() float64 { return 0 }), b.Delay(3, func() float64 { return 0.999999 }); low != 3200*time.Millisecond || high < 4790*time.Millisecond || high > 4800*time.Millisecond {
		t.Fatalf("jitter: %v %v", low, high)
	}
	for range 100 {
		if d := DefaultBackoff.Delay(10, nil); d < 24*time.Second || d > 36*time.Second {
			t.Fatalf("random jitter out of bounds: %v", d)
		}
	}
	if !Retryable(&Error{Kind: KindLost}) || !Retryable(&Error{Kind: KindUnreachable}) || Retryable(&Error{Kind: KindAuth}) || Retryable(&Error{Kind: KindHostKey}) || Retryable(&Error{Kind: KindNotFound}) || Retryable(errors.New("plain")) {
		t.Fatal("which errors are retried")
	}
}

// Reconnecting to a machine that refuses twice, then answers; a machine that
// refuses the login is not tried again.
func TestReconnect(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	var attempts []Attempt
	dial := func(m Machine) func(context.Context) (*Conn, error) {
		return func(ctx context.Context) (*Conn, error) { return w.dialer.Dial(ctx, m, nil) }
	}
	conn, err := Reconnect(context.Background(), dial(Machine{Alias: "flaky"}), Backoff{Min: 10 * time.Millisecond, Max: 20 * time.Millisecond}, nil, func(a Attempt) { attempts = append(attempts, a) })
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if len(attempts) != 2 || attempts[0].Number != 1 || attempts[1].Wait != 20*time.Millisecond || !Retryable(attempts[1].Err) {
		t.Fatalf("attempts: %+v", attempts)
	}

	attempts = nil
	if _, err := Reconnect(context.Background(), dial(Machine{Alias: "denied"}), DefaultBackoff, nil, func(a Attempt) { attempts = append(attempts, a) }); kindOf(err) != KindAuth || len(attempts) != 0 {
		t.Fatalf("a refused login: %v %+v", err, attempts)
	}

	// A wake or a network change cuts an hour's wait short.
	_ = os.Remove(filepath.Join(w.home, ".flaky"))
	now := make(chan struct{}, 1)
	start := time.Now()
	conn, err = Reconnect(context.Background(), dial(Machine{Alias: "flaky"}), Backoff{Min: time.Hour, Max: time.Hour}, now, func(Attempt) { now <- struct{}{} })
	if err != nil || time.Since(start) > time.Minute {
		t.Fatalf("woken: %v after %v", err, time.Since(start))
	}
	_ = conn.Close()

	// Giving up: the app quits or the machine is no longer wanted.
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := Reconnect(ctx, dial(Machine{Alias: "unreachable"}), Backoff{Min: time.Hour, Max: time.Hour}, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

// ssh's questions reach the app, which may take its time; a background dial
// is never asked.
func TestAskpass(t *testing.T) {
	w := setup(t)
	install(t, filepath.Join(w.bin, "ais"), "ais")
	install(t, filepath.Join(w.bin, "askpass"), "askpass")
	var mu sync.Mutex
	var asked []Prompt
	w.dialer.Askpass = filepath.Join(w.bin, "askpass")
	answer := map[bool]string{true: "yes", false: "secret"}
	w.dialer.Ask = func(_ context.Context, m Machine, p Prompt) (string, bool) {
		mu.Lock()
		asked = append(asked, p)
		mu.Unlock()
		return answer[p.Confirm], m.Alias == "asks"
	}
	machine := Machine{Alias: "asks"}
	if _, err := w.dialer.Dial(context.Background(), machine, nil); kindOf(err) != KindHostKey || len(asked) != 0 {
		t.Fatalf("a background dial asked or connected: %v %+v", err, asked)
	}
	conn, err := w.dialer.Dial(Interactive(context.Background()), machine, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if len(asked) != 2 || !asked[0].Confirm || !strings.Contains(asked[0].Text, "SHA256:fake") || asked[1].Confirm || !strings.Contains(asked[1].Text, "passphrase") {
		t.Fatalf("asked: %+v", asked)
	}
	// Declining is a refusal, not a wait.
	w.dialer.Ask = func(context.Context, Machine, Prompt) (string, bool) { return "", false }
	if _, err := w.dialer.Dial(Interactive(context.Background()), machine, nil); kindOf(err) != KindHostKey {
		t.Fatalf("declined: %v", err)
	}
}

// Installing this app's ais on a machine that has none, then connecting to it.
func TestInstall(t *testing.T) {
	w := setup(t)
	bundle := t.TempDir()
	here := runtime.GOOS + "-" + runtime.GOARCH
	install(t, filepath.Join(bundle, here, "ais"), "ais")
	machine := Machine{Alias: "homeserver"}
	if _, err := w.dialer.Dial(context.Background(), machine, nil); kindOf(err) != KindNotFound {
		t.Fatalf("before: %v", err)
	}
	// Two older builds; the oldest goes.
	server := filepath.Join(w.home, ".local", "share", "ais", "server")
	for i, old := range []string{"0.0.8-aaa", "0.0.9-bbb"} {
		if err := os.MkdirAll(filepath.Join(server, old), 0o700); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(time.Duration(i-5) * time.Hour)
		_ = os.Chtimes(filepath.Join(server, old), past, past)
	}
	path, err := w.dialer.Install(context.Background(), machine, Binaries{Dir: bundle, Build: "0.1.0-abc123"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "$HOME/.local/share/ais/server/0.1.0-abc123/ais" {
		t.Fatalf("installed at %s", path)
	}
	entries, _ := os.ReadDir(server)
	var kept []string
	for _, e := range entries {
		kept = append(kept, e.Name())
	}
	if strings.Join(kept, " ") != "0.0.9-bbb 0.1.0-abc123" {
		t.Fatalf("kept %v", kept)
	}
	w.dialer.Build = "0.1.0-abc123"
	conn := dial(t, w, machine)
	if conn.Info.Version != "remote-test" {
		t.Fatalf("connected to %+v", conn.Info)
	}

	// A system the app carries no ais for, and an ais that does not run.
	if _, err := w.dialer.Install(context.Background(), machine, Binaries{Dir: t.TempDir(), Build: "0.1.0-def"}); err == nil || !strings.Contains(err.Error(), "carries no ais for "+runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("no binary: %v", err)
	}
	broken := t.TempDir()
	if err := os.MkdirAll(filepath.Join(broken, here), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, here, "ais"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.dialer.Install(context.Background(), machine, Binaries{Dir: broken, Build: "0.1.0-broken"}); err == nil || !strings.Contains(err.Error(), "does not run") {
		t.Fatalf("broken: %v", err)
	}
	if _, err := os.Stat(filepath.Join(server, "0.1.0-broken", "ais")); !os.IsNotExist(err) {
		t.Fatalf("a broken ais was put in place: %v", err)
	}
	if _, err := w.dialer.Install(context.Background(), machine, Binaries{Build: "x"}); err == nil {
		t.Fatal("installed without binaries")
	}
}

// A dial's clock stops while the user answers ssh, however long that takes.
func TestDialClockPausesForTheUser(t *testing.T) {
	expired := make(chan struct{})
	c := startClock(100*time.Millisecond, func() { close(expired) })
	defer c.stop()
	c.pause()
	time.Sleep(300 * time.Millisecond)
	if c.expired() {
		t.Fatal("the clock ran while the user answered")
	}
	c.pause() // a second question at the same time
	c.resume()
	time.Sleep(150 * time.Millisecond)
	if c.expired() {
		t.Fatal("the clock ran while a question was still open")
	}
	c.resume()
	select {
	case <-expired:
	case <-time.After(2 * time.Second):
		t.Fatal("the clock never ran out")
	}
	if !c.expired() {
		t.Fatal("expired is not reported")
	}
}

// kindOf is the kind of a dial error, or "" for none.
func kindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}
