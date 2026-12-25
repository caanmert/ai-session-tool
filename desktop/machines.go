package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/launch"
	"github.com/caanmert/ai-session-tool/internal/meta"
	"github.com/caanmert/ai-session-tool/internal/remote"
	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// macOnly are workspace methods that act on this Mac itself, so another
// machine never offers them. There are none: the workspace works on the
// machine it runs on, and what needs this Mac (folder and file dialogs,
// Finder, notifications, the Dock) belongs to the window, not the workspace.
// A method that must not reach another machine goes here.
var macOnly = map[string]string{}

// MachineInfo describes a connected machine.
type MachineInfo struct {
	Machine         remote.Machine `json:"machine"`
	Version         string         `json:"version"`
	ProtocolVersion int            `json:"protocolVersion"`
	OS              string         `json:"os"`
	Arch            string         `json:"arch"`
	// Methods are the workspace methods the window may call there.
	Methods []string `json:"methods"`
}

// MachineStatus says where the connection to a machine stands.
type MachineStatus struct {
	Machine string `json:"machine"`
	// State is "connected", "reconnecting", "problem", or empty when the
	// app is not connected and not trying to be.
	State string `json:"state"`
	// Kind is the kind of problem, as remote.Kind names it.
	Kind  string `json:"kind,omitempty"`
	Error string `json:"error,omitempty"`
	// Attempt counts failed attempts to reconnect; RetryIn is the wait
	// before the next, in milliseconds.
	Attempt int   `json:"attempt,omitempty"`
	RetryIn int64 `json:"retryIn,omitempty"`
	// CanInstall says that installing this app's ais there would help.
	CanInstall bool `json:"canInstall,omitempty"`
}

// MachinePrompt is a question ssh asks, shown in the window. Done closes it.
type MachinePrompt struct {
	ID      string `json:"id"`
	Machine string `json:"machine"`
	Label   string `json:"label"`
	Text    string `json:"text,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	Done    bool   `json:"done,omitempty"`
}

type promptAnswer struct {
	answer string
	ok     bool
}

// retry is a running attempt to reconnect to a machine.
type retry struct {
	cancel context.CancelFunc
	// now cuts the wait before the next attempt short.
	now chan struct{}
}

// machines are the other computers the window can show, and the open
// connection to each. A dropped connection is retried, with backoff, while
// the machine is shown or has open conversations.
type machines struct {
	store    *remote.Store
	dialer   *remote.Dialer
	binaries remote.Binaries
	backoff  remote.Backoff
	// emit sends an event to the window: machine:state, machine:prompt,
	// machine:event and machine:chats.
	emit func(name string, data any)

	ctx  context.Context
	stop context.CancelFunc

	mu      sync.Mutex
	conns   map[string]*remote.Conn
	dialing map[string]chan struct{}
	status  map[string]MachineStatus
	retries map[string]*retry
	// shown is the machine the window shows; open are machines with open
	// conversations, kept connected for their alerts.
	shown   string
	open    map[string]bool
	prompts map[string]chan promptAnswer
	asked   int
}

func newMachines(emit func(string, any)) (*machines, error) {
	dir, err := meta.DefaultDir()
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	m := &machines{
		store: remote.NewStore(filepath.Join(dir, "machines.json")),
		dialer: &remote.Dialer{
			ControlDir: filepath.Join(dir, "ssh"),
			Client:     daemon.ClientInfo{Name: "ais-desktop", Version: appVersion},
		},
		binaries: hostBinaries(),
		backoff:  remote.DefaultBackoff,
		emit:     emit,
		ctx:      ctx,
		stop:     stop,
		conns:    map[string]*remote.Conn{},
		dialing:  map[string]chan struct{}{},
		status:   map[string]MachineStatus{},
		retries:  map[string]*retry{},
		shown:    localMachine,
		open:     map[string]bool{},
		prompts:  map[string]chan promptAnswer{},
	}
	if m.emit == nil {
		m.emit = func(string, any) {}
	}
	m.dialer.Build = m.binaries.Build
	// ssh asks its questions through this app, run as its SSH_ASKPASS.
	if exe, err := os.Executable(); err == nil {
		m.dialer.Askpass = exe
		m.dialer.Ask = m.ask
	}
	go m.watchClock(ctx)
	return m, nil
}

// hostBinaries finds the ais builds this app carries for other machines:
// in the app's Resources folder, or where AIS_HOST_BINARIES points.
func hostBinaries() remote.Binaries {
	dir := os.Getenv("AIS_HOST_BINARIES")
	if dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return remote.Binaries{}
		}
		dir = filepath.Join(filepath.Dir(exe), "..", "Resources", "ais")
	}
	build, err := os.ReadFile(filepath.Join(dir, "build"))
	if err != nil {
		return remote.Binaries{}
	}
	return remote.Binaries{Dir: dir, Build: strings.TrimSpace(string(build))}
}

func (m *machines) label(id string) string {
	if machine, err := m.store.Get(id); err == nil {
		return machine.Label()
	}
	return id
}

// connect returns the open connection to a machine, connecting when there
// is none. Concurrent callers share one attempt. While the app reconnects
// on its own, calls fail at once rather than dial alongside it.
func (m *machines) connect(ctx context.Context, id string) (*remote.Conn, error) {
	for {
		m.mu.Lock()
		if conn := m.conns[id]; conn != nil {
			m.mu.Unlock()
			return conn, nil
		}
		if m.retries[id] != nil {
			m.mu.Unlock()
			label := m.label(id)
			return nil, &remote.Error{Kind: remote.KindLost, Machine: label, Message: "Reconnecting to " + label + "…"}
		}
		if wait := m.dialing[id]; wait != nil {
			m.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		done := make(chan struct{})
		m.dialing[id] = done
		m.mu.Unlock()

		conn, err := m.dial(ctx, id)
		m.mu.Lock()
		delete(m.dialing, id)
		if err == nil {
			m.conns[id] = conn
		}
		close(done)
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		go m.watch(id, conn)
		return conn, nil
	}
}

func (m *machines) dial(ctx context.Context, id string) (*remote.Conn, error) {
	machine, err := m.store.Get(id)
	if err != nil {
		return nil, err
	}
	return m.dialer.Dial(ctx, machine, func(e daemon.Event) {
		m.emit("machine:event", map[string]any{"machine": id, "name": e.Name, "data": e.Data})
	})
}

// connectNow connects for the user, who may be asked ssh's questions, and
// reports the outcome to the window.
func (m *machines) connectNow(ctx context.Context, id string) (*remote.Conn, error) {
	m.cancelRetry(id)
	conn, err := m.connect(remote.Interactive(ctx), id)
	if err != nil {
		m.setStatus(id, m.problem(err))
		return nil, err
	}
	m.setStatus(id, MachineStatus{State: "connected"})
	return conn, nil
}

// watch forgets a connection once it ends, and reconnects while the
// machine is wanted.
func (m *machines) watch(id string, conn *remote.Conn) {
	<-conn.Done()
	m.mu.Lock()
	current := m.conns[id] == conn
	if current {
		delete(m.conns, id)
	}
	wanted := m.wanted(id)
	m.mu.Unlock()
	_ = conn.Close()
	if !current {
		return
	}
	if wanted && m.ctx.Err() == nil {
		m.reconnect(id, conn.Lost())
		return
	}
	m.setStatus(id, MachineStatus{})
}

// wanted says whether a machine is kept connected. Hold m.mu.
func (m *machines) wanted(id string) bool { return id == m.shown || m.open[id] }

// reconnect tries again, with backoff, until it connects, the error needs
// the user, or the machine is no longer wanted.
func (m *machines) reconnect(id string, cause error) {
	m.mu.Lock()
	if m.retries[id] != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(m.ctx)
	r := &retry{cancel: cancel, now: make(chan struct{}, 1)}
	m.retries[id] = r
	m.mu.Unlock()
	m.setStatus(id, MachineStatus{State: "reconnecting", Error: cause.Error()})
	go func() {
		defer cancel()
		conn, err := remote.Reconnect(ctx, func(ctx context.Context) (*remote.Conn, error) { return m.dial(ctx, id) }, m.backoff, r.now, func(a remote.Attempt) {
			m.setStatus(id, MachineStatus{State: "reconnecting", Error: a.Err.Error(), Attempt: a.Number, RetryIn: a.Wait.Milliseconds()})
		})
		m.mu.Lock()
		mine := m.retries[id] == r
		if mine {
			delete(m.retries, id)
			if err == nil {
				m.conns[id] = conn
			}
		}
		m.mu.Unlock()
		switch {
		case !mine:
			if conn != nil {
				_ = conn.Close()
			}
		case err == nil:
			go m.watch(id, conn)
			m.setStatus(id, MachineStatus{State: "connected"})
		case ctx.Err() != nil:
			m.setStatus(id, MachineStatus{})
		default:
			m.setStatus(id, m.problem(err))
		}
	}()
}

// cancelRetry stops reconnecting to a machine, and says so.
func (m *machines) cancelRetry(id string) {
	m.mu.Lock()
	r := m.retries[id]
	delete(m.retries, id)
	m.mu.Unlock()
	if r != nil {
		r.cancel()
		m.setStatus(id, MachineStatus{})
	}
}

// problem describes an error for the window.
func (m *machines) problem(err error) MachineStatus {
	status := MachineStatus{State: "problem", Error: err.Error()}
	var remoteErr *remote.Error
	if errors.As(err, &remoteErr) {
		status.Kind = string(remoteErr.Kind)
		status.CanInstall = m.binaries.Build != "" &&
			(remoteErr.Kind == remote.KindNotFound || remoteErr.MachineOutdated)
	}
	return status
}

func (m *machines) setStatus(id string, status MachineStatus) {
	status.Machine = id
	m.mu.Lock()
	m.status[id] = status
	m.mu.Unlock()
	m.emit("machine:state", status)
}

func (m *machines) statusOf(id string) MachineStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := m.status[id]
	status.Machine = id
	if m.conns[id] != nil {
		status.State = "connected"
	}
	return status
}

// show records the machine the window shows. A machine no longer shown
// stays connected only while it has open conversations.
func (m *machines) show(id string) {
	m.mu.Lock()
	previous := m.shown
	m.shown = id
	stop := previous != id && !m.wanted(previous)
	m.mu.Unlock()
	if stop {
		m.cancelRetry(previous)
	}
}

// setOpen records whether a machine has open conversations. One without,
// and not shown, is let go.
func (m *machines) setOpen(id string, open bool) {
	m.mu.Lock()
	m.open[id] = open
	release := !m.wanted(id)
	m.mu.Unlock()
	if release {
		m.cancelRetry(id)
		m.drop(id)
	}
}

// wake tries again at once: the Mac woke, a network came back, or the user
// asked. Connections that went quiet meanwhile are checked and dropped, which
// reconnects them.
func (m *machines) wake() {
	m.mu.Lock()
	for _, r := range m.retries {
		select {
		case r.now <- struct{}{}:
		default:
		}
	}
	conns := make([]*remote.Conn, 0, len(m.conns))
	for _, conn := range m.conns {
		conns = append(conns, conn)
	}
	m.mu.Unlock()
	for _, conn := range conns {
		go func() {
			ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
			defer cancel()
			if _, err := conn.Status(ctx); err != nil && m.ctx.Err() == nil {
				_ = conn.Close()
			}
		}()
	}
}

// watchClock notices the Mac sleeping: the wall clock moves on during sleep,
// and Go's monotonic clock does not.
func (m *machines) watchClock(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if slept(last, now) {
				m.wake()
			}
			last = now
		}
	}
}

// slept says whether the computer slept between two readings of the clock.
func slept(before, after time.Time) bool {
	return asleep(after.Round(0).Sub(before.Round(0)), after.Sub(before))
}

// asleep compares the time that passed on the wall clock with the time the
// computer was awake.
func asleep(wall, awake time.Duration) bool { return wall-awake > 10*time.Second }

// ask shows ssh's question in the window and waits for the user.
func (m *machines) ask(ctx context.Context, machine remote.Machine, p remote.Prompt) (string, bool) {
	m.mu.Lock()
	m.asked++
	id := fmt.Sprintf("prompt-%d", m.asked)
	answer := make(chan promptAnswer, 1)
	m.prompts[id] = answer
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.prompts, id)
		m.mu.Unlock()
	}()
	m.emit("machine:prompt", MachinePrompt{ID: id, Machine: machine.ID, Label: machine.Label(), Text: p.Text, Confirm: p.Confirm})
	select {
	case a := <-answer:
		return a.answer, a.ok
	case <-ctx.Done():
	case <-time.After(5 * time.Minute):
	}
	m.emit("machine:prompt", MachinePrompt{ID: id, Machine: machine.ID, Done: true})
	return "", false
}

func (m *machines) answer(id, answer string, ok bool) error {
	m.mu.Lock()
	waiting := m.prompts[id]
	m.mu.Unlock()
	if waiting == nil {
		return errors.New("ssh is no longer asking")
	}
	select {
	case waiting <- promptAnswer{answer: answer, ok: ok}:
	default:
	}
	return nil
}

// drop closes a machine's connection, as when its settings change.
func (m *machines) drop(id string) {
	m.mu.Lock()
	conn := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (m *machines) closeAll() {
	m.stop()
	m.mu.Lock()
	ids := make([]string, 0, len(m.conns))
	for id := range m.conns {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.drop(id)
	}
}

func info(conn *remote.Conn) MachineInfo {
	allowed := []string{}
	for _, method := range conn.Info.Methods {
		if _, ok := macOnly[method]; !ok {
			allowed = append(allowed, method)
		}
	}
	return MachineInfo{
		Machine:         conn.Machine(),
		Version:         conn.Info.Version,
		ProtocolVersion: conn.Info.ProtocolVersion,
		OS:              conn.Info.OS,
		Arch:            conn.Info.Arch,
		Methods:         allowed,
	}
}

// others returns the machines, once the window has started.
func (a *App) others() (*machines, error) {
	if a.machinesError != nil {
		return nil, fmt.Errorf("other machines are unavailable: %w", a.machinesError)
	}
	if a.machines == nil {
		return nil, errors.New("the app is still starting")
	}
	return a.machines, nil
}

// callRemote runs a workspace method on another machine.
func (a *App) callRemote(id, method string, params json.RawMessage) (json.RawMessage, error) {
	machines, err := a.others()
	if err != nil {
		return nil, err
	}
	if why, ok := macOnly[method]; ok {
		return nil, fmt.Errorf("%s works only on This Mac: %s", method, why)
	}
	conn, err := machines.connect(a.ctx, id)
	if err != nil {
		return nil, err
	}
	result, err := conn.CallRaw(a.ctx, method, params)
	if errors.Is(err, rpc.ErrClosed) {
		return nil, conn.Lost()
	}
	if err == nil && method == "RunAttachCommand" {
		return attachOverSSH(conn.Machine(), result)
	}
	return result, err
}

// attachOverSSH turns a run's attach command, as the machine gives it, into
// one for Terminal on this Mac: ssh with a terminal, running the command
// there. The command is quoted once more, as ssh hands it to the machine's
// shell as one string.
func attachOverSSH(machine remote.Machine, raw json.RawMessage) (json.RawMessage, error) {
	var command string
	if err := json.Unmarshal(raw, &command); err != nil {
		return nil, err
	}
	return json.Marshal("ssh -t " + launch.Quote(machine.Alias) + " " + launch.Quote(command))
}

// Machines lists the other machines, in the order they were added.
func (a *App) Machines() ([]remote.Machine, error) {
	machines, err := a.others()
	if err != nil {
		return nil, err
	}
	return machines.store.List()
}

// SaveMachine adds a machine, or changes one; a machine without an ID is new.
// Only these settings are kept on this Mac.
func (a *App) SaveMachine(machine remote.Machine) (remote.Machine, error) {
	machines, err := a.others()
	if err != nil {
		return remote.Machine{}, err
	}
	saved, err := machines.store.Save(machine)
	if err != nil {
		return remote.Machine{}, err
	}
	// The next call connects with the new settings.
	machines.drop(saved.ID)
	return saved, nil
}

// RemoveMachine forgets a machine. Nothing on it changes, and its agents keep
// running there.
func (a *App) RemoveMachine(id string) error {
	machines, err := a.others()
	if err != nil {
		return err
	}
	machines.drop(id)
	return machines.store.Remove(id)
}

// MachineTest is what Test connection found: what the machine offers, or
// why it could not connect and whether installing ais would fix that.
type MachineTest struct {
	Info    *MachineInfo   `json:"info,omitempty"`
	Problem *MachineStatus `json:"problem,omitempty"`
}

// TestMachine connects to a machine with the settings given, saved or not,
// and says what it found.
func (a *App) TestMachine(machine remote.Machine) (MachineTest, error) {
	machines, err := a.others()
	if err != nil {
		return MachineTest{}, err
	}
	conn, err := machines.dialer.Dial(a.ctx, machine, nil)
	if err != nil {
		problem := machines.problem(err)
		return MachineTest{Problem: &problem}, nil
	}
	defer conn.Close()
	found := info(conn)
	return MachineTest{Info: &found}, nil
}

// ConnectMachine connects to a saved machine, if not connected yet, and says
// what the window may do there. ssh may ask the user questions on the way.
func (a *App) ConnectMachine(id string) (MachineInfo, error) {
	machines, err := a.others()
	if err != nil {
		return MachineInfo{}, err
	}
	conn, err := machines.connectNow(a.ctx, id)
	if err != nil {
		return MachineInfo{}, err
	}
	return info(conn), nil
}

// MachineStatus says where the connection to a machine stands, and whether
// installing ais there would fix a problem.
func (a *App) MachineStatus(id string) (MachineStatus, error) {
	machines, err := a.others()
	if err != nil {
		return MachineStatus{}, err
	}
	return machines.statusOf(id), nil
}

// ShowingMachine tells the app which machine the window shows: it is kept
// connected, and its alerts come from the window itself.
func (a *App) ShowingMachine(id string) error {
	machines, err := a.others()
	if err != nil {
		return err
	}
	machines.show(id)
	a.forgetChats(id)
	return nil
}

// ReconnectMachines tries dropped connections again at once, as when a
// network comes back.
func (a *App) ReconnectMachines() error {
	machines, err := a.others()
	if err != nil {
		return err
	}
	machines.wake()
	return nil
}

// AnswerPrompt answers a question ssh asked: ok false declines it. The
// answer goes to ssh and is not kept.
func (a *App) AnswerPrompt(id, answer string, ok bool) error {
	machines, err := a.others()
	if err != nil {
		return err
	}
	return machines.answer(id, answer, ok)
}

// InstallAIS installs or updates ais on a machine with the build this app
// carries, then connects. A daemon of the previous build that is still
// running agents keeps running until they finish.
func (a *App) InstallAIS(id string) (MachineInfo, error) {
	machines, err := a.others()
	if err != nil {
		return MachineInfo{}, err
	}
	machine, err := machines.store.Get(id)
	if err != nil {
		return MachineInfo{}, err
	}
	machines.cancelRetry(id)
	machines.drop(id)
	if _, err := machines.dialer.Install(a.ctx, machine, machines.binaries); err != nil {
		machines.setStatus(id, machines.problem(err))
		return MachineInfo{}, err
	}
	return a.ConnectMachine(id)
}

// MachineBoot says whether ais starts there when the machine does.
func (a *App) MachineBoot(id string) (daemon.Boot, error) {
	machines, machine, err := a.other(id)
	if err != nil {
		return daemon.Boot{}, err
	}
	return machines.dialer.Boot(a.ctx, machine)
}

// SetMachineBoot turns starting ais with the machine on or off. A running
// daemon there and its agents keep running.
func (a *App) SetMachineBoot(id string, on bool) (daemon.Boot, error) {
	machines, machine, err := a.other(id)
	if err != nil {
		return daemon.Boot{}, err
	}
	return machines.dialer.SetBoot(a.ctx, machine, on)
}

// other returns a saved machine, with the manager that reaches it.
func (a *App) other(id string) (*machines, remote.Machine, error) {
	machines, err := a.others()
	if err != nil {
		return nil, remote.Machine{}, err
	}
	machine, err := machines.store.Get(id)
	return machines, machine, err
}
